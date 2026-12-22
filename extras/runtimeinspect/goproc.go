package runtimeinspect

// A Go process read from /proc, for a process that serves no pprof: its
// threads, memory, file descriptors and sockets, limits, CPU time and start,
// and the Go version and modules its binary was built with.
//
// Nothing here signals the process or reads its memory: every file is one
// /proc gives any process of the same user (status, stat, schedstat,
// smaps_rollup, limits, fd links, net/tcp), and /proc/<pid>/mem is never
// opened. The binary is read in pieces, never whole: debug/buildinfo is
// handed a ReaderAt that fetches the 4 KiB blocks it asks for with dd, so
// only the ELF header, the program and section headers, the section names
// and .go.buildinfo cross the wire. Of the build information only the Go
// version and the module paths and versions are kept: no build setting,
// which can hold a path or a linker flag with a secret in it.
//
// A container with no sh is read from a tool container beside it
// (`?via=tools`, purpose proc: no capability, the target's user), the same
// scripts wrapped by ToolContainer.Command, as perfdata.go does.

import (
	"bytes"
	"context"
	"debug/buildinfo"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/thonicdev/kubetower/extension"
)

// CodeProcessGone: the process chosen is no longer there.
const CodeProcessGone = "process_gone"

// CodeProcessUnreadable: processes run, and none could be read.
const CodeProcessUnreadable = "process_unreadable"

// Bounds, variables so that the tests can reach them.
var (
	// goProcTasks is the most threads whose state is read, goProcFDs the
	// most file descriptors whose kind is, goProcNetLines the most lines of
	// /proc/<pid>/net/tcp and tcp6 read, goProcSockets the most sockets
	// answered.
	goProcTasks    = 4096
	goProcFDs      = 4096
	goProcNetLines = 8192
	goProcSockets  = 64
	// goProcDeps is the most modules answered.
	goProcDeps = 400
	// elfBlock is the unit the binary is read in, elfMaxBytes the most read
	// in all and elfMaxReads the most reads of one binary.
	elfBlock    = int64(4096)
	elfMaxBytes = int64(512 << 10)
	elfMaxReads = 12
)

// goProcToolsTimeout bounds each command in the tool container, and
// goProcBudget the whole view: the list, the read and the binary's blocks.
const (
	goProcToolsTimeout = 20 * time.Second
	goProcBudget       = 60 * time.Second
)

// goProcListScript prints `P <pid> <exe>` and `comm <comm>` for each process
// but the script's own shell and any process of the same executable (a shell
// of the image's, or on Alpine any BusyBox applet: all are /bin/busybox). Run
// in a tool container ($1 = tools), it also leaves out every process of the
// tool container itself - its sleep, the timeout around this script - which
// share its mount namespace, while busybox's applets, each a link of its own,
// do not share its executable's path. Every command
// is a shell builtin or readlink.
const goProcListScript = `nl='
'
me=$(readlink "/proc/$$/exe" 2>/dev/null)
ns=; [ "$1" = tools ] && ns=$(readlink "/proc/$$/ns/mnt" 2>/dev/null)
for d in /proc/[0-9]*; do
  p=${d#/proc/}
  [ "$p" = "$$" ] && continue
  e=$(readlink "$d/exe" 2>/dev/null) || continue
  [ -n "$me" ] && [ "$e" = "$me" ] && continue
  [ -n "$ns" ] && [ "$(readlink "$d/ns/mnt" 2>/dev/null)" = "$ns" ] && continue
  c=; { read -r c < "$d/comm"; } 2>/dev/null
  e=${e%%"$nl"*}
  echo "P $p $e"; echo "comm $c"
done
exit 0
`

// goProcReadScript reads one process ($1, digits the route checked) out of
// /proc. It exits 4 where the process is gone.
const goProcReadScript = `d=/proc/$1
[ -d "$d" ] || exit 4
e=$(readlink "$d/exe" 2>/dev/null) || exit 4
nl='
'
echo "exe ${e%%"$nl"*}"
c=; { read -r c < "$d/comm"; } 2>/dev/null; echo "comm $c"
{ while read -r k v _; do
  case "$k" in PPid:|VmRSS:|VmHWM:|VmSize:|Threads:|voluntary_ctxt_switches:|nonvoluntary_ctxt_switches:) echo "st $k $v";; esac
done < "$d/status"; } 2>/dev/null
s=; { read -r s < "$d/stat"; } 2>/dev/null
s=${s##*) }; set -- $s
[ $# -ge 20 ] && echo "stat $1 ${12} ${13} ${20}"
{ read -r a b c2 < "$d/schedstat" && echo "sched $a $b $c2"; } 2>/dev/null
n=0
for t in "$d"/task/*; do
  n=$((n+1)); [ $n -gt TASKS ] && { echo "tasksmore"; break; }
  ts=; { read -r ts < "$t/stat"; } 2>/dev/null || continue
  ts=${ts##*) }; echo "task ${ts%% *}"
done
{ while read -r k v _; do
  case "$k" in Rss:|Pss:|Pss_Anon:|Pss_File:|Shared_Clean:|Shared_Dirty:|Private_Clean:|Private_Dirty:|Anonymous:|Swap:) echo "sm $k $v";; esac
done < "$d/smaps_rollup"; } 2>/dev/null
n=0
for f in "$d"/fd/*; do
  [ -e "$f" ] || [ -L "$f" ] || continue
  n=$((n+1)); [ $n -gt FDS ] && { echo "fdmore"; break; }
  l=$(readlink "$f" 2>/dev/null) || continue
  case "$l" in
    socket:\[*\]) l=${l#socket:[}; echo "sock ${l%]}";;
    pipe:*) echo "fd pipe";;
    anon_inode:*) echo "fd anon";;
    *) echo "fd file";;
  esac
done
{ while read -r l; do
  case "$l" in "Max open files"*|"Max address space"*) echo "lim $l";; esac
done < "$d/limits"; } 2>/dev/null
for k in tcp tcp6; do
  n=0
  { while read -r sl loc rem st q1 q2 q3 uid to ino _; do
    n=$((n+1)); [ $n -gt NET ] && { echo "netmore $k"; break; }
    echo "net $k $loc $rem $st $ino"
  done < "$d/net/$k"; } 2>/dev/null
done
{ while read -r k v; do [ "$k" = btime ] && echo "btime $v"; done < /proc/stat; } 2>/dev/null
exit 0
`

// goProcBlocksScript prints $3 blocks of 4 KiB of the process's executable
// from block $2: the only read of the binary, never of its memory.
const goProcBlocksScript = `[ -d "/proc/$1" ] || exit 4
exec dd if="/proc/$1/exe" bs=4096 skip="$2" count="$3" 2>/dev/null`

func goProcScript(script string) string {
	return strings.NewReplacer("TASKS", strconv.Itoa(goProcTasks), "FDS", strconv.Itoa(goProcFDs),
		"NET", strconv.Itoa(goProcNetLines)).Replace(script)
}

// GoProcess is what /proc says of one process.
type GoProcess struct {
	PID   int    `json:"pid"`
	PPID  int    `json:"ppid"`
	Comm  string `json:"comm"`
	Exe   string `json:"exe"`
	State string `json:"state,omitempty"`
	// Threads is the status line; ThreadStates counts the threads read by
	// their state letter, ThreadsTruncated where there were more.
	Threads          int            `json:"threads"`
	ThreadStates     map[string]int `json:"threadStates"`
	ThreadsTruncated bool           `json:"threadsTruncated,omitempty"`
	Memory           GoProcMemory   `json:"memory"`
	FDs              GoProcFDs      `json:"fds"`
	// Sockets are the process's TCP sockets, listening first.
	Sockets          []GoProcSocket `json:"sockets"`
	SocketsTruncated bool           `json:"socketsTruncated,omitempty"`
	Limits           GoProcLimits   `json:"limits"`
	CPU              GoProcCPU      `json:"cpu"`
	// StartedAt is when it started (RFC 3339), empty where not read.
	StartedAt string `json:"startedAt,omitempty"`
}

// GoProcMemory is the process's memory in bytes; nil where not read.
type GoProcMemory struct {
	RSS          *int64 `json:"rss"`
	HWM          *int64 `json:"hwm"`
	Virtual      *int64 `json:"virtual"`
	PSS          *int64 `json:"pss"`
	PSSAnon      *int64 `json:"pssAnon"`
	PSSFile      *int64 `json:"pssFile"`
	Anonymous    *int64 `json:"anonymous"`
	PrivateDirty *int64 `json:"privateDirty"`
	PrivateClean *int64 `json:"privateClean"`
	SharedDirty  *int64 `json:"sharedDirty"`
	SharedClean  *int64 `json:"sharedClean"`
	Swap         *int64 `json:"swap"`
}

// GoProcFDs counts the open file descriptors by kind.
type GoProcFDs struct {
	Total     int  `json:"total"`
	Files     int  `json:"files"`
	Sockets   int  `json:"sockets"`
	Pipes     int  `json:"pipes"`
	Anon      int  `json:"anon"`
	Truncated bool `json:"truncated,omitempty"`
}

// GoProcSocket is one TCP socket of the process.
type GoProcSocket struct {
	Proto  string `json:"proto"`
	Local  string `json:"local"`
	Remote string `json:"remote"`
	State  string `json:"state"`
}

// GoProcLimit is one limit: nil is unlimited.
type GoProcLimit struct {
	Soft *int64 `json:"soft"`
	Hard *int64 `json:"hard"`
}

// GoProcLimits are the two limits read; nil where not read.
type GoProcLimits struct {
	OpenFiles    *GoProcLimit `json:"openFiles"`
	AddressSpace *GoProcLimit `json:"addressSpace"`
}

// GoProcCPU is the CPU time and the context switches; nil where not read.
type GoProcCPU struct {
	UserSeconds   *float64 `json:"userSeconds"`
	SystemSeconds *float64 `json:"systemSeconds"`
	// RunSeconds and WaitSeconds are schedstat's: on a CPU, and waiting for
	// one.
	RunSeconds  *float64 `json:"runSeconds"`
	WaitSeconds *float64 `json:"waitSeconds"`
	Voluntary   *int64   `json:"voluntary"`
	Involuntary *int64   `json:"involuntary"`
}

// GoModule is a module path and its version.
type GoModule struct {
	Path    string `json:"path"`
	Version string `json:"version"`
}

// GoBuild is what the binary says it was built with. State is `read`, or
// `unknown` with Reason.
type GoBuild struct {
	State         string     `json:"state"`
	Reason        string     `json:"reason,omitempty"`
	Version       string     `json:"version,omitempty"`
	Path          string     `json:"path,omitempty"`
	Main          *GoModule  `json:"main,omitempty"`
	Deps          []GoModule `json:"deps"`
	DepsTruncated bool       `json:"depsTruncated,omitempty"`
}

// goProcChoice is one process of the listing.
type goProcChoice struct {
	PID  int    `json:"pid"`
	Comm string `json:"comm"`
	Exe  string `json:"exe"`
}

// goProcAnswer is the route's answer: State `read` with Process and Build,
// or `choose` with Processes where several run.
type goProcAnswer struct {
	Cluster   string         `json:"cluster"`
	Namespace string         `json:"namespace"`
	Pod       string         `json:"pod"`
	Container string         `json:"container"`
	Via       string         `json:"via,omitempty"`
	State     string         `json:"state"`
	Processes []goProcChoice `json:"processes"`
	Process   *GoProcess     `json:"process,omitempty"`
	Build     *GoBuild       `json:"build,omitempty"`
	// SharedProcesses is a pod whose containers share one process namespace,
	// read from a tool container: the processes may be another container's.
	SharedProcesses bool `json:"sharedProcesses,omitempty"`
}

// parseGoProcList reads the listing script's output.
func parseGoProcList(out string) []goProcChoice {
	var list []goProcChoice
	for _, line := range strings.Split(out, "\n") {
		key, rest, _ := strings.Cut(line, " ")
		switch key {
		case "P":
			pid, exe, _ := strings.Cut(rest, " ")
			n, err := strconv.Atoi(pid)
			if err != nil || n <= 0 {
				continue
			}
			list = append(list, goProcChoice{PID: n, Exe: exe})
		case "comm":
			if len(list) > 0 {
				list[len(list)-1].Comm = rest
			}
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].PID < list[j].PID })
	return list
}

// tcpStates are the kernel's TCP states, as /proc/net/tcp numbers them.
var tcpStates = map[string]string{
	"01": "ESTABLISHED", "02": "SYN_SENT", "03": "SYN_RECV", "04": "FIN_WAIT1", "05": "FIN_WAIT2",
	"06": "TIME_WAIT", "07": "CLOSE", "08": "CLOSE_WAIT", "09": "LAST_ACK", "0A": "LISTEN", "0B": "CLOSING",
}

// procAddress reads an address of /proc/net/tcp or tcp6: the address in the
// kernel's byte order, 32 bits at a time, then the port in hex.
func procAddress(s string) (string, bool) {
	hexIP, hexPort, ok := strings.Cut(s, ":")
	if !ok || (len(hexIP) != 8 && len(hexIP) != 32) {
		return "", false
	}
	raw, err := hex.DecodeString(hexIP)
	if err != nil {
		return "", false
	}
	port, err := strconv.ParseUint(hexPort, 16, 16)
	if err != nil {
		return "", false
	}
	ip := make(net.IP, len(raw))
	for i := 0; i < len(raw); i += 4 {
		ip[i], ip[i+1], ip[i+2], ip[i+3] = raw[i+3], raw[i+2], raw[i+1], raw[i]
	}
	if isMapped(ip) {
		ip = ip.To4()
	}
	return net.JoinHostPort(ip.String(), strconv.FormatUint(port, 10)), true
}

// isMapped is an IPv4-mapped IPv6 address.
func isMapped(ip net.IP) bool {
	return len(ip) == 16 && bytes.Equal(ip[:12], []byte{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0xff, 0xff})
}

// clockTicksPerSecond is USER_HZ (clockTicks, python.go).
const clockTicksPerSecond = float64(clockTicks)

// parseGoProc reads the read script's output.
func parseGoProc(pid int, out string) GoProcess {
	p := GoProcess{PID: pid, ThreadStates: map[string]int{}, Sockets: []GoProcSocket{}}
	sockets := map[string]bool{}
	type netLine struct{ proto, local, remote, state, inode string }
	var lines []netLine
	var start, btime int64 = -1, -1
	for _, line := range strings.Split(out, "\n") {
		key, rest, _ := strings.Cut(line, " ")
		f := strings.Fields(rest)
		switch key {
		case "exe":
			p.Exe = rest
		case "comm":
			p.Comm = rest
		case "st":
			if len(f) < 2 {
				continue
			}
			n, err := strconv.ParseInt(f[1], 10, 64)
			if err != nil {
				continue
			}
			switch f[0] {
			case "PPid:":
				p.PPID = int(n)
			case "Threads:":
				p.Threads = int(n)
			case "VmRSS:":
				p.Memory.RSS = ptr(n << 10)
			case "VmHWM:":
				p.Memory.HWM = ptr(n << 10)
			case "VmSize:":
				p.Memory.Virtual = ptr(n << 10)
			case "voluntary_ctxt_switches:":
				p.CPU.Voluntary = ptr(n)
			case "nonvoluntary_ctxt_switches:":
				p.CPU.Involuntary = ptr(n)
			}
		case "stat":
			if len(f) < 4 {
				continue
			}
			p.State = f[0]
			if n, err := strconv.ParseInt(f[1], 10, 64); err == nil {
				p.CPU.UserSeconds = ptr(float64(n) / clockTicksPerSecond)
			}
			if n, err := strconv.ParseInt(f[2], 10, 64); err == nil {
				p.CPU.SystemSeconds = ptr(float64(n) / clockTicksPerSecond)
			}
			if n, err := strconv.ParseInt(f[3], 10, 64); err == nil {
				start = n
			}
		case "sched":
			if len(f) < 2 {
				continue
			}
			if n, err := strconv.ParseInt(f[0], 10, 64); err == nil {
				p.CPU.RunSeconds = ptr(float64(n) / 1e9)
			}
			if n, err := strconv.ParseInt(f[1], 10, 64); err == nil {
				p.CPU.WaitSeconds = ptr(float64(n) / 1e9)
			}
		case "task":
			if len(f) == 1 && len(f[0]) == 1 {
				p.ThreadStates[f[0]]++
			}
		case "tasksmore":
			p.ThreadsTruncated = true
		case "sm":
			if len(f) < 2 {
				continue
			}
			n, err := strconv.ParseInt(f[1], 10, 64)
			if err != nil {
				continue
			}
			v := ptr(n << 10)
			switch f[0] {
			case "Pss:":
				p.Memory.PSS = v
			case "Pss_Anon:":
				p.Memory.PSSAnon = v
			case "Pss_File:":
				p.Memory.PSSFile = v
			case "Anonymous:":
				p.Memory.Anonymous = v
			case "Private_Dirty:":
				p.Memory.PrivateDirty = v
			case "Private_Clean:":
				p.Memory.PrivateClean = v
			case "Shared_Dirty:":
				p.Memory.SharedDirty = v
			case "Shared_Clean:":
				p.Memory.SharedClean = v
			case "Swap:":
				p.Memory.Swap = v
			}
		case "sock":
			if len(f) == 1 {
				p.FDs.Total++
				p.FDs.Sockets++
				sockets[f[0]] = true
			}
		case "fd":
			if len(f) != 1 {
				continue
			}
			p.FDs.Total++
			switch f[0] {
			case "pipe":
				p.FDs.Pipes++
			case "anon":
				p.FDs.Anon++
			default:
				p.FDs.Files++
			}
		case "netmore":
			p.SocketsTruncated = true
		case "fdmore":
			p.FDs.Truncated = true
		case "lim":
			name, limit, ok := parseLimit(rest)
			switch {
			case !ok:
			case name == "Max open files":
				p.Limits.OpenFiles = &limit
			case name == "Max address space":
				p.Limits.AddressSpace = &limit
			}
		case "net":
			if len(f) == 5 {
				lines = append(lines, netLine{f[0], f[1], f[2], f[3], f[4]})
			}
		case "btime":
			if n, err := strconv.ParseInt(rest, 10, 64); err == nil {
				btime = n
			}
		}
	}
	for _, l := range lines {
		if !sockets[l.inode] || l.inode == "0" {
			continue
		}
		local, ok1 := procAddress(l.local)
		remote, ok2 := procAddress(l.remote)
		state, ok3 := tcpStates[strings.ToUpper(l.state)]
		if !ok1 || !ok2 || !ok3 {
			continue
		}
		p.Sockets = append(p.Sockets, GoProcSocket{Proto: l.proto, Local: local, Remote: remote, State: state})
	}
	sort.SliceStable(p.Sockets, func(i, j int) bool {
		li, lj := p.Sockets[i].State == "LISTEN", p.Sockets[j].State == "LISTEN"
		if li != lj {
			return li
		}
		return p.Sockets[i].Local < p.Sockets[j].Local
	})
	if len(p.Sockets) > goProcSockets {
		p.Sockets, p.SocketsTruncated = p.Sockets[:goProcSockets], true
	}
	if start >= 0 && btime > 0 {
		at := time.Unix(btime, 0).Add(time.Duration(float64(start) / clockTicksPerSecond * float64(time.Second)))
		p.StartedAt = at.UTC().Format(time.RFC3339)
	}
	return p
}

// parseLimit reads one line of /proc/<pid>/limits as the script prints it:
// the name, then soft, hard and the unit, in columns.
func parseLimit(line string) (string, GoProcLimit, bool) {
	f := strings.Fields(line)
	if len(f) < 5 {
		return "", GoProcLimit{}, false
	}
	// The name is every word before the two values and the unit.
	name := strings.Join(f[:len(f)-3], " ")
	if f[len(f)-1] != "files" && f[len(f)-1] != "bytes" {
		// A line with no unit column (none of the two kept has none).
		return "", GoProcLimit{}, false
	}
	value := func(s string) (*int64, bool) {
		if s == "unlimited" {
			return nil, true
		}
		n, err := strconv.ParseInt(s, 10, 64)
		return ptr(n), err == nil
	}
	soft, ok1 := value(f[len(f)-3])
	hard, ok2 := value(f[len(f)-2])
	return name, GoProcLimit{Soft: soft, Hard: hard}, ok1 && ok2
}

func ptr[T any](v T) *T { return &v }

// errBinaryRead is a block of the binary that could not be read.
var errBinaryRead = errors.New("the binary could not be read")

// blockReader is the io.ReaderAt debug/buildinfo reads the binary through:
// each miss fetches the 4 KiB blocks covering it, in one command, and keeps
// them. It stops at elfMaxReads commands or elfMaxBytes read.
type blockReader struct {
	fetch  func(first, count int64) ([]byte, error)
	blocks map[int64][]byte
	reads  int
	bytes  int64
	err    error
}

func (b *blockReader) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 || off > math.MaxInt64-int64(len(p)) {
		return 0, fmt.Errorf("%w: an offset past the end", errBinaryRead)
	}
	first, last := off/elfBlock, (off+int64(len(p))-1)/elfBlock
	if len(p) == 0 {
		return 0, nil
	}
	// Fetch the run of missing blocks, from the first missing one.
	missing := int64(-1)
	for i := first; i <= last; i++ {
		if _, ok := b.blocks[i]; !ok {
			missing = i
			break
		}
	}
	if missing >= 0 {
		count := last - missing + 1
		if b.reads >= elfMaxReads || b.bytes+count*elfBlock > elfMaxBytes {
			b.err = fmt.Errorf("%w: more than %d KiB or %d reads", errBinaryRead, elfMaxBytes>>10, elfMaxReads)
			return 0, b.err
		}
		b.reads++
		got, err := b.fetch(missing, count)
		if err != nil {
			b.err = err
			return 0, err
		}
		b.bytes += int64(len(got))
		for i := int64(0); i < count; i++ {
			lo := i * elfBlock
			if lo >= int64(len(got)) {
				b.blocks[missing+i] = nil
				continue
			}
			hi := min(lo+elfBlock, int64(len(got)))
			b.blocks[missing+i] = got[lo:hi]
		}
	}
	n := 0
	for i := first; i <= last && n < len(p); i++ {
		block := b.blocks[i]
		from := int64(0)
		if i == first {
			from = off - i*elfBlock
		}
		from = min(from, int64(len(block)))
		n += copy(p[n:], block[from:])
		if int64(len(block)) < elfBlock && n < len(p) {
			return n, io.EOF
		}
	}
	return n, nil
}

// readGoBuild reads what the binary was built with, through fetch.
func readGoBuild(fetch func(first, count int64) ([]byte, error)) GoBuild {
	return readGoBuildFrom(&blockReader{fetch: fetch, blocks: map[int64][]byte{}})
}

// readGoBuildFrom is readGoBuild over the reader r.
func readGoBuildFrom(r *blockReader) GoBuild {
	info, err := buildinfo.Read(r)
	if err != nil {
		reason := "Not a Go binary, or one built without module information."
		switch {
		case errors.Is(r.err, extension.ErrNoSuchCommand):
			reason = "No dd in this container to read the binary's build information with."
		case r.err != nil:
			reason = "The binary's build information could not be read: " + firstLine(r.err.Error())
		}
		return GoBuild{State: "unknown", Reason: reason, Deps: []GoModule{}}
	}
	out := GoBuild{State: "read", Version: info.GoVersion, Path: info.Path, Deps: []GoModule{}}
	if info.Main.Path != "" {
		out.Main = &GoModule{Path: info.Main.Path, Version: info.Main.Version}
	}
	for _, d := range info.Deps {
		if d == nil {
			continue
		}
		if len(out.Deps) == goProcDeps {
			out.DepsTruncated = true
			break
		}
		out.Deps = append(out.Deps, GoModule{Path: d.Path, Version: d.Version})
	}
	return out
}

func (JVM) goProcess(h extension.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chosen, err := pidParam(r)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, CodeBadRequest, err.Error(), nil)
			return
		}
		via := r.URL.Query().Get("via")
		if via != "" && via != "tools" {
			writeProblem(w, http.StatusBadRequest, CodeBadRequest, quote(via)+" is not a way to read the process.", nil)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), goProcBudget)
		defer cancel()
		r = r.WithContext(ctx)
		g, ok := resolveGo(w, r, h)
		if !ok {
			return
		}
		t := g.target
		var tools *extension.ToolContainer
		if via == "tools" {
			tc, err := toolContainer(h, r, t, extension.ToolsProc, true)
			if err != nil {
				writeToolsFailure(w, t.cluster, err)
				return
			}
			if !tc.Reused || tc.Name == "" {
				writeProblem(w, http.StatusConflict, CodeNeedsTools, "No tool container runs beside this container.", nil)
				return
			}
			tools = &tc
		}
		run := func(argv ...string) (extension.ExecResult, error) {
			q := extension.ExecQuery{Namespace: t.namespace, Pod: t.name, Container: t.container, Command: argv}
			if tools != nil {
				q.Container, q.Command, q.Timeout = tools.Name, tools.Command(goProcToolsTimeout, argv...), goProcToolsTimeout+5*time.Second
			}
			started := time.Now()
			res, err := h.Exec(r, t.cluster, q)
			if err == nil && res.ExitCode == 127 {
				err = extension.ErrNoSuchCommand
			}
			if err == nil && toolsTimedOut(tools, q.Command, started, res.ExitCode) {
				// The tool container's own timeout fired, before the exec's.
				err = extension.ErrExecTimedOut
			}
			return res, err
		}

		mode := ""
		if tools != nil {
			mode = "tools"
		}
		res, err := run("sh", "-c", goProcListScript, "sh", mode)
		if errors.Is(err, extension.ErrNoSuchCommand) {
			if tools == nil && toolsAllowed(h, r, t.cluster) {
				writeProblem(w, http.StatusConflict, CodeNeedsTools, "No sh in this container: read it from a tool container.", nil)
				return
			}
			writeProblem(w, http.StatusUnprocessableEntity, CodeNoProcessReader, "This container has no sh to read its processes with.", nil)
			return
		}
		if err != nil {
			writePythonExecFailure(w, t.cluster, err)
			return
		}
		if res.ExitCode != 0 {
			// The script ends in exit 0: it was stopped, and what it printed is
			// not the whole list.
			writeProblem(w, http.StatusBadGateway, CodeProcessReadFailed, "The container's processes could not be read.",
				errors.New(firstLine(strings.TrimSpace(string(res.Stderr)))))
			return
		}
		out := goProcAnswer{Cluster: t.cluster, Namespace: t.namespace, Pod: t.name, Container: t.container, Via: via,
			State: "read", Processes: parseGoProcList(string(res.Stdout)), SharedProcesses: t.sharedPIDs}
		pid := chosen
		switch {
		case chosen > 0:
			found := false
			for _, p := range out.Processes {
				found = found || p.PID == chosen
			}
			if !found {
				writeProblem(w, http.StatusNotFound, CodeProcessGone, fmt.Sprintf("No process %d runs in this container.", chosen), nil)
				return
			}
		case len(out.Processes) == 0:
			// Every executable unreadable - another user's, or one with more
			// privileges than the reader, the container's own sh or a tool
			// container's - or only processes of the reader's own executable,
			// which the list leaves out: a shell, or on Alpine any BusyBox
			// applet. Not gone.
			writeProblem(w, http.StatusUnprocessableEntity, CodeProcessUnreadable,
				"No process to read: the reader lacks the rights to read those here, or they run the same executable as its shell.", nil)
			return
		case len(out.Processes) > 1:
			out.State = "choose"
			writeJSON(w, http.StatusOK, out)
			return
		default:
			pid = out.Processes[0].PID
		}

		res, err = run("sh", "-c", goProcScript(goProcReadScript), "sh", strconv.Itoa(pid))
		if err != nil {
			writePythonExecFailure(w, t.cluster, err)
			return
		}
		if res.ExitCode == 4 {
			writeProblem(w, http.StatusNotFound, CodeProcessGone, fmt.Sprintf("Process %d is no longer there.", pid), nil)
			return
		}
		if res.ExitCode != 0 {
			writeProblem(w, http.StatusBadGateway, CodeProcessReadFailed, "The process could not be read.",
				errors.New(firstLine(strings.TrimSpace(string(res.Stderr)))))
			return
		}
		proc := parseGoProc(pid, string(res.Stdout))
		out.Process = &proc

		var timeout error
		build := readGoBuild(func(first, count int64) ([]byte, error) {
			res, err := run("sh", "-c", goProcBlocksScript, "sh", strconv.Itoa(pid),
				strconv.FormatInt(first, 10), strconv.FormatInt(count, 10))
			switch {
			case errors.Is(err, extension.ErrExecTimedOut):
				timeout = err
				return nil, err
			case err != nil:
				return nil, err
			case res.ExitCode == 4:
				return nil, fmt.Errorf("%w: the process is gone", errBinaryRead)
			case res.ExitCode != 0:
				return nil, fmt.Errorf("%w: dd exited %d", errBinaryRead, res.ExitCode)
			case res.Truncated:
				return nil, fmt.Errorf("%w: the answer was cut", errBinaryRead)
			}
			return res.Stdout, nil
		})
		if timeout != nil {
			// The budget ran out in the binary's reads: a timeout, not a
			// build that could not be read.
			writePythonExecFailure(w, t.cluster, timeout)
			return
		}
		out.Build = &build
		writeJSON(w, http.StatusOK, out)
	})
}
