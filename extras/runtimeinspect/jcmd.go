package runtimeinspect

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/textutil"
)

// What this extra runs in a container, and nothing else.
//
// Host.Exec runs whatever argv it is handed: the review answers whether the
// person may exec in the pod, which is a shell there, not whether a command
// is harmless. So the list of what may be sent is held here, and **it is
// structural**: argv is built by jcmdArgv from a fixed map, and the routes
// take no command from the client - only which pod, which container and,
// where there are several, which JVM.

// diagnostic is one jcmd diagnostic command this extra may send, with its
// fixed arguments.
type diagnostic struct {
	name string
	args []string
}

// The diagnostic commands, by the name the answer files them under. Each is
// Low or Medium in jcmd's own manual, except Thread.print (a short stop of the
// world) and GC.class_histogram (a full GC), each behind a button of its own.
// Every other command - a heap dump, loading an agent,
// changing a flag, starting a management agent - is absent, and jcmdArgv
// refuses it.
const (
	dcmdVersion     = "VM.version"
	dcmdUptime      = "VM.uptime"
	dcmdFlags       = "VM.flags"
	dcmdCommandLine = "VM.command_line"
	dcmdProperties  = "VM.system_properties"
	dcmdHeap        = "GC.heap_info"
	dcmdMetaspace   = "VM.metaspace"
	dcmdCodeCache   = "Compiler.codecache"
	dcmdNMT         = "VM.native_memory"
	dcmdPerf        = "PerfCounter.print"
	dcmdThreads     = "Thread.print"
	dcmdHistogram   = "GC.class_histogram"
)

var diagnostics = map[string]diagnostic{
	dcmdVersion:     {name: "VM.version"},
	dcmdUptime:      {name: "VM.uptime"},
	dcmdFlags:       {name: "VM.flags"},
	dcmdCommandLine: {name: "VM.command_line"},
	dcmdProperties:  {name: "VM.system_properties"},
	dcmdHeap:        {name: "GC.heap_info"},
	// `basic` needs no safepoint (JDK 11 and later; JDK 8 does not know it).
	dcmdMetaspace: {name: "VM.metaspace", args: []string{"basic"}},
	dcmdCodeCache: {name: "Compiler.codecache"},
	dcmdNMT:       {name: "VM.native_memory", args: []string{"summary"}},
	// The performance counters, read from the JVM's shared memory without a
	// safepoint. Their output holds the command line and the system
	// properties, so it is never returned: perf.go reads the GC counters out
	// of it and drops the rest.
	dcmdPerf: {name: "PerfCounter.print"},
	// The thread dump, with the locked ownable synchronizers: a short stop of
	// the world, in proportion to the number of threads. It comes with its own
	// button, its own route and its own sentence, and is not sent from the
	// inspection.
	dcmdThreads: {name: "Thread.print", args: []string{"-l"}},
	// The class histogram: **a full GC**, and the application pauses while it
	// runs, in proportion to the heap. Sent on a confirmed click of its own
	// button and from nowhere else. Never with `-all`, which skips the GC and
	// counts the objects nothing refers to: the argv has no variable part.
	dcmdHistogram: {name: "GC.class_histogram"},
}

// inspection is the order the inspection runs them in: the version first, so
// an attach that is refused is found on the first one.
var inspection = []string{
	dcmdVersion, dcmdUptime, dcmdFlags, dcmdCommandLine, dcmdProperties,
	dcmdHeap, dcmdMetaspace, dcmdCodeCache, dcmdNMT, dcmdPerf,
}

// jcmd runs with the container's environment, and is itself a small JVM: it
// reads JAVA_TOOL_OPTIONS and JDK_JAVA_OPTIONS as the application did, says so
// on stderr, warns when they ask for native memory tracking, and would load a
// -javaagent they name. env unsets both first; an image with no env runs jcmd
// as is, and the answer says the options were inherited.
var withoutOptions = []string{"env", "-u", "JAVA_TOOL_OPTIONS", "-u", "JDK_JAVA_OPTIONS"}

// jcmdArgv is the argv that sends diagnostic command name to pid. Anything
// that is not in diagnostics is refused: this is the only way an argv with a
// command is built.
func jcmdArgv(plain bool, pid int, name string) ([]string, error) {
	d, ok := diagnostics[name]
	if !ok {
		return nil, fmt.Errorf("%q is not a command the Runtime Inspector sends", name)
	}
	if pid <= 0 {
		return nil, fmt.Errorf("a JVM's process id is a positive number, not %d", pid)
	}
	argv := prefix(plain)
	argv = append(argv, strconv.Itoa(pid), d.name)
	return append(argv, d.args...), nil
}

// listArgv lists the JVMs jcmd can see.
func listArgv(plain bool) []string { return append(prefix(plain), "-l") }

func prefix(plain bool) []string {
	if plain {
		return []string{"jcmd"}
	}
	return append(append([]string{}, withoutOptions...), "jcmd")
}

// The deadlines, tighter than Host.Exec's default: listing reads files, an
// attach may wait ten seconds for a JVM that does not answer, and every
// command of the inspection answers in well under a second on a JVM that does.
// The whole inspection has a budget of its own, so nine slow commands cannot
// hold a request for minutes.
const (
	listTimeout   = 10 * time.Second
	dcmdTimeout   = 15 * time.Second
	inspectBudget = 60 * time.Second
	revealBudget  = 20 * time.Second
	// threadsTimeout is Thread.print's: the safepoint is short, but writing
	// thousands of stacks through the attach socket is not instant.
	threadsTimeout = 30 * time.Second
	threadsBudget  = 45 * time.Second
	// histogramTimeout is GC.class_histogram's: a full GC of a large heap
	// takes seconds, and the answer is up to 4 MiB of text.
	histogramTimeout = 45 * time.Second
	histogramBudget  = 60 * time.Second
	maxProperties    = 1000
	maxFlags         = 500
	maxNMTRows       = 64
	maxListedJVMs    = 32
)

// runner runs jcmd in one container for one request.
type runner struct {
	h         extension.Host
	r         *http.Request
	cluster   string
	namespace string
	pod       string
	container string
	// sharedPIDs is a pod whose containers share one process namespace.
	sharedPIDs bool
	// plain is set once env was found missing: every later command runs jcmd
	// without it, and inherits the container's Java options.
	plain bool

	// tools is the tool container (purpose jvm) the commands run in, through
	// jattach, for a container with no JDK; nil runs jcmd in the container.
	tools *extension.ToolContainer
	// decided is the way to each JVM, read once per request.
	decided map[int]decision
}

// decision is a JVM's way in, or why there is none.
type decision struct {
	way   way
	nspid int
	err   error
}

// run runs a jcmd argv. With env missing from the image, it runs the same jcmd
// once more without it.
func (x *runner) run(argv func(plain bool) ([]string, error), timeout time.Duration) (extension.ExecResult, error) {
	cmd, err := argv(x.plain)
	if err != nil {
		return extension.ExecResult{}, err
	}
	// An attach is decided before it is sent: never a signal the cluster
	// and the person did not allow.
	if pid := attachPID(cmd); pid > 0 {
		d := x.decide(pid)
		if d.err != nil {
			return extension.ExecResult{}, d.err
		}
		if d.way == wayJ2 {
			// One signal at a time per JVM: a second, sent while the first
			// is answered, would print a thread dump to its stdout.
			release, ok := holdSignal(x.signalKey(d.nspidOr(pid)))
			if !ok {
				return extension.ExecResult{}, &attachProblem{CodeAttachBusy, busyText}
			}
			defer release()
		}
		if x.tools != nil {
			return x.jattach(cmd, d, timeout)
		}
		if d.way == wayJ1 {
			return x.jcmdOnSocket(argv, cmd, d, timeout)
		}
	}
	res, err := x.exec(cmd, timeout)
	if err != nil && !x.plain && errors.Is(err, extension.ErrNoSuchCommand) {
		x.plain = true
		return x.run(argv, timeout)
	}
	return res, err
}

// jcmdOnSocket runs a jcmd argv on J1 behind jcmdRecheckScript. The script
// starts the argv itself, so an image with no env answers 127 rather than
// ErrNoSuchCommand: read the same way, once.
func (x *runner) jcmdOnSocket(argv func(plain bool) ([]string, error), cmd []string, d decision, timeout time.Duration) (extension.ExecResult, error) {
	wrapped := append([]string{"sh", "-c", jcmdRecheckScript, "sh", strconv.Itoa(d.nspidOr(attachPID(cmd)))}, cmd...)
	res, err := x.exec(wrapped, timeout)
	switch {
	case err != nil:
		return res, err
	case res.ExitCode == exitSocketGone:
		return extension.ExecResult{}, x.socketGone()
	case res.ExitCode == 127 && !x.plain:
		x.plain = true
		next, err := argv(true)
		if err != nil {
			return extension.ExecResult{}, err
		}
		return x.jcmdOnSocket(argv, next, d, timeout)
	}
	return res, nil
}

// socketGone is the answer when the socket closed between the guard and the
// attach: decided again without it, which is never J1.
func (x *runner) socketGone() error {
	_, why := decideWay(guard{sigKnown: false, flags: true, hotspot: true, maps: true}, x.signalAllowed(), false)
	return why
}

// nspidOr is the JVM's own pid, or pid where the guard did not read it.
func (d decision) nspidOr(pid int) int {
	if d.nspid > 0 {
		return d.nspid
	}
	return pid
}

// signalsSent holds the JVMs a signal is on its way to, by signalKey. It is
// this console process's: two replicas of the console do not share it.
var signalsSent sync.Map

// signalKey names the JVM whose own pid is nspid: its cluster, namespace,
// pod and container, since two containers each have their own pid 1. Where the
// pod's containers share their processes, one JVM is reached through any of
// them, under one pid: the container is left out.
func (x *runner) signalKey(nspid int) string {
	container := x.container
	if x.sharedPIDs {
		container = ""
	}
	return x.cluster + "/" + x.namespace + "/" + x.pod + "/" + container + "/" + strconv.Itoa(nspid)
}

// holdSignal takes key for one signal; ok is false while another holds it.
func holdSignal(key string) (release func(), ok bool) {
	if _, taken := signalsSent.LoadOrStore(key, struct{}{}); taken {
		return nil, false
	}
	return func() { signalsSent.Delete(key) }, true
}

// exec is the one call to Host.Exec. A heap dump's cat and rm (heapdump.go)
// come through it too, with the argv fileArgv builds, and no env. With a tool
// container, the command runs there, wrapped by its Command.
func (x *runner) exec(cmd []string, timeout time.Duration) (extension.ExecResult, error) {
	q := extension.ExecQuery{Namespace: x.namespace, Pod: x.pod, Container: x.container, Command: cmd, Timeout: timeout}
	if x.tools != nil {
		inner, outer := toolsDeadlines(timeout, extension.MaxExecTimeout)
		q.Container, q.Command, q.Timeout = x.tools.Name, x.tools.Command(inner, cmd...), outer
	}
	res, err := x.h.Exec(x.r, x.cluster, q)
	if err == nil && x.tools != nil && res.ExitCode == exitToolsTimeout {
		// The tool container's own timeout fired, 5 seconds before the
		// exec's: a deadline passed, as the exec's would have said.
		return res, extension.ErrExecTimedOut
	}
	return res, err
}

// exitToolsTimeout is timeout(1)'s exit, around every tool container command.
const exitToolsTimeout = 124

// toolsDeadlines are a command's deadline in a tool container, and the exec's
// around it, 5 seconds longer: both under ceiling, the exec's own.
func toolsDeadlines(timeout, ceiling time.Duration) (inner, outer time.Duration) {
	inner = min(timeout, ceiling-5*time.Second)
	return inner, inner + 5*time.Second
}

// signalAllowed is the cluster's attach-signal setting (attach.go).
func (x *runner) signalAllowed() bool { return signalOn(x.h, x.r, x.cluster) }

// confirmed is whether the request carries the person's word for the signal,
// `?signal=` with the confirmation word: asked only where a signal would go.
func (x *runner) confirmed() bool {
	word := x.r.URL.Query().Get("signal")
	return word != "" && word == x.h.ConfirmToken(x.r)
}

// decide reads, once per JVM, how it may be attached to (attach.go).
func (x *runner) decide(pid int) decision {
	if d, ok := x.decided[pid]; ok {
		return d
	}
	root := ""
	if x.tools != nil {
		root = "/proc/" + strconv.Itoa(pid) + "/root"
	}
	res, err := x.exec([]string{"sh", "-c", attachGuardScript, "sh", strconv.Itoa(pid), root}, listTimeout)
	var d decision
	noShell := errors.Is(err, extension.ErrNoSuchCommand) || (err == nil && (res.ExitCode == 127 || res.ExitCode == 126))
	switch {
	case err != nil && !errors.Is(err, extension.ErrNoSuchCommand):
		d.err = err
	case err == nil && res.ExitCode == 4:
		d.err = &attachProblem{CodeNoJVM, "There is no process " + strconv.Itoa(pid) + " to attach to."}
	case noShell && x.tools == nil:
		// No sh reads nothing, so nothing is attached from here: a tool
		// container can read it.
		d.err = &attachProblem{CodeNeedsTools, unreadText}
	default:
		// A script that failed reads nothing: no socket is known, so no
		// attach goes unless the signal is allowed - and whether the JVM
		// catches it is not known either, so it is not sent.
		var g guard
		if err == nil && res.ExitCode == 0 {
			g = parseGuard(res.Stdout)
		}
		d.nspid = g.nspid
		d.way, d.err = decideWay(g, x.signalAllowed(), x.confirmed())
		if p := asAttachProblem(d.err); p != nil && p.code == CodeNeedsTools && x.tools != nil {
			d.err = &attachProblem{CodeAttachUnread, "What decides the attach could not be read."}
		}
	}
	if x.decided == nil {
		x.decided = map[int]decision{}
	}
	x.decided[pid] = d
	return d
}

// jattach sends cmd to the JVM through jattach in the tool container.
func (x *runner) jattach(cmd []string, d decision, timeout time.Duration) (extension.ExecResult, error) {
	argv, err := jattachArgv(cmd, d.nspid, d.way)
	if err != nil {
		return extension.ExecResult{}, err
	}
	res, err := x.exec(argv, timeout)
	switch {
	case err != nil:
		return res, err
	case res.ExitCode == exitSocketGone && d.way == wayJ1:
		return extension.ExecResult{}, x.socketGone()
	case res.ExitCode == exitSocketGone && d.way == wayJ9:
		return extension.ExecResult{}, &attachProblem{CodeAttachDisabled, j9ClosedText}
	case res.ExitCode == 127:
		return extension.ExecResult{}, &attachProblem{CodeNoJattach, noJattachText}
	}
	return fromJattach(res), nil
}

// toolsJVMs is the java processes a tool container sees, OpenJ9 ones named
// so: perfdata.go's listing, which reads /proc and the performance files'
// names, never a command line.
func (x *runner) toolsJVMs() ([]listedJVM, error) {
	// The same listing, and the same bound, as perfdata.go's.
	res, err := x.exec([]string{"sh", "-c", perfToolsListScript}, perfToolsTimeout)
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return nil, fmt.Errorf("the listing exited %d", res.ExitCode)
	}
	l := parsePerfListing(string(res.Stdout), true)
	pids := make([]int, 0, len(l.java)+len(l.j9))
	for pid := range l.java {
		pids = append(pids, pid)
	}
	for pid := range l.j9 {
		if !l.java[pid] {
			pids = append(pids, pid)
		}
	}
	sort.Ints(pids)
	out := make([]listedJVM, 0, len(pids))
	for _, pid := range pids {
		main := "java"
		if l.j9[pid] {
			main = "java (OpenJ9)"
		}
		out = append(out, listedJVM{PID: pid, MainClass: main})
		if len(out) == maxListedJVMs {
			break
		}
	}
	return out, nil
}

func (x *runner) list() (extension.ExecResult, error) {
	return x.run(func(plain bool) ([]string, error) { return listArgv(plain), nil }, listTimeout)
}

func (x *runner) dcmd(pid int, name string) (extension.ExecResult, error) {
	return x.dcmdWithin(pid, name, dcmdTimeout)
}

func (x *runner) dcmdWithin(pid int, name string, timeout time.Duration) (extension.ExecResult, error) {
	return x.run(func(plain bool) ([]string, error) { return jcmdArgv(plain, pid, name) }, timeout)
}

// missingJcmd is env's answer when it could not start jcmd: the program is not
// in the image, which env reports with 127 (126 when it is there and cannot be
// run).
func missingJcmd(res extension.ExecResult) bool {
	return res.ExitCode == 127 || res.ExitCode == 126
}

// --- reading what jcmd wrote ---------------------------------------------------

// listedJVM is one line of `jcmd -l`: the process id and its main class. The
// arguments after the main class are dropped - they may carry secrets - and
// never leave this package.
type listedJVM struct {
	PID       int    `json:"pid"`
	MainClass string `json:"mainClass"`
}

// parseList is the JVMs `jcmd -l` lists, jcmd's own line left out.
func parseList(stdout []byte) []listedJVM {
	var out []listedJVM
	for _, line := range lines(stdout) {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil || pid <= 0 {
			continue
		}
		main := ""
		if len(fields) > 1 {
			main = fields[1]
		}
		if strings.HasSuffix(main, "sun.tools.jcmd.JCmd") {
			continue
		}
		switch {
		case main == "", strings.HasPrefix(main, "--"):
			// `-- process information unavailable`, or a JVM started with no
			// main class jcmd could read.
			main = "unknown main class"
		case strings.HasSuffix(main, ".jar"):
			// A jar's path: its name alone.
			main = main[strings.LastIndexByte(main, '/')+1:]
		}
		out = append(out, listedJVM{PID: pid, MainClass: textutil.Clip(main, 120)})
		if len(out) == maxListedJVMs {
			break
		}
	}
	return out
}

// lines splits output into lines without their line ends.
func lines(b []byte) []string {
	var out []string
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 0, 64<<10), extension.ExecOutputLimit)
	for sc.Scan() {
		out = append(out, strings.TrimRight(sc.Text(), "\r"))
	}
	return out
}

// body is what a diagnostic command answered: the lines after the `<pid>:`
// line jcmd starts with. A line before it - a warning the jcmd JVM printed on
// stdout - is not part of the answer. With no such line, every line is.
func body(stdout []byte) []string {
	all := lines(stdout)
	for i, line := range all {
		if pidLine(line) {
			return all[i+1:]
		}
	}
	return all
}

func pidLine(line string) bool {
	head, ok := strings.CutSuffix(strings.TrimSpace(line), ":")
	if !ok || head == "" {
		return false
	}
	_, err := strconv.Atoi(head)
	return err == nil
}

// What jcmd writes when it could not reach the JVM, on either stream.
var attachRefusals = []string{"AttachNotSupportedException", "Unable to open socket file", "Operation not permitted"}

// attachDisabled is the JVM's own answer to an attach it was told to refuse
// (-XX:+DisableAttachMechanism): unlike a refusal from the system, it proves a
// JVM runs there, even in process 1 when jcmd lists none.
func attachDisabled(res extension.ExecResult) bool {
	for _, s := range [][]byte{res.Stdout, res.Stderr} {
		if bytes.Contains(s, []byte("does not support the attach mechanism")) {
			return true
		}
	}
	return false
}

func attachRefused(res extension.ExecResult) bool {
	for _, s := range [][]byte{res.Stdout, res.Stderr} {
		for _, marker := range attachRefusals {
			if bytes.Contains(s, []byte(marker)) {
				return true
			}
		}
	}
	return false
}

// unknownCommand is JDK 8's answer to a command it does not have.
func unknownCommand(res extension.ExecResult) bool {
	return bytes.Contains(res.Stdout, []byte("Unknown diagnostic command"))
}

// nmtOff is the answer of a JVM started without native memory tracking.
func nmtOff(res extension.ExecResult) bool {
	return bytes.Contains(res.Stdout, []byte("Native memory tracking is not enabled"))
}

// said is the first line a failed command wrote, stderr first, for a failure
// sentence; empty when it wrote nothing. Never parsed.
func said(res extension.ExecResult) string {
	for _, s := range [][]byte{res.Stderr, res.Stdout} {
		for _, line := range lines(s) {
			line = strings.TrimSpace(line)
			if line == "" || pidLine(line) || strings.HasPrefix(line, "Picked up ") {
				continue
			}
			return textutil.Clip(line, 300)
		}
	}
	return ""
}
