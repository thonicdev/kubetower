package runtimeinspect

import (
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"

	"github.com/thonicdev/kubetower/extension"
)

// The Go process view without pprof: /proc read by fixed scripts, and the
// build information read block by block from the binary.

const goProcPath = "/x/kind/runtime/pod/shop/api-0/app/goproc"

var goBuildFixtures = []string{"go1.21-plain", "go1.21-stripped", "go1.22-plain", "go1.22-stripped",
	"go1.23-plain", "go1.23-stripped", "go1.24-plain", "go1.24-stripped", "go1.25-plain", "go1.25-stripped"}

func TestTheBuildInformationOfEveryGoVersionIsReadStrippedOrNot(t *testing.T) {
	for _, name := range goBuildFixtures {
		t.Run(name, func(t *testing.T) {
			var asked [][2]int64
			build := readGoBuild(fetchFrom(readBlocks(t, name), &asked))
			minor := strings.TrimSuffix(strings.TrimSuffix(name, "-plain"), "-stripped")
			if build.State != "read" || !strings.HasPrefix(build.Version, minor+".") {
				t.Fatalf("%+v", build)
			}
			if build.Path != "example.com/noprof" || build.Main == nil || build.Main.Path != "example.com/noprof" {
				t.Errorf("path %q, main %+v", build.Path, build.Main)
			}
			if len(build.Deps) != 1 || build.Deps[0] != (GoModule{Path: "golang.org/x/sync", Version: "v0.10.0"}) {
				t.Errorf("deps %+v", build.Deps)
			}
			// Only the blocks the fixture holds were asked for (any other
			// would have failed the read), in a few reads.
			if len(asked) == 0 || len(asked) > elfMaxReads {
				t.Errorf("%d reads", len(asked))
			}
		})
	}
}

// No build setting leaves the route: they hold the flags the binary was
// built with (-ldflags here), which can carry a path or a secret.
func TestNoBuildSettingIsKept(t *testing.T) {
	var asked [][2]int64
	build := readGoBuild(fetchFrom(readBlocks(t, "go1.25-stripped"), &asked))
	raw, err := json.Marshal(build)
	if err != nil {
		t.Fatal(err)
	}
	for _, setting := range []string{"ldflags", "-trimpath", "CGO_ENABLED", "GOARCH", "vcs", "-s -w"} {
		if strings.Contains(string(raw), setting) {
			t.Errorf("%q is in %s", setting, raw)
		}
	}
}

// The binary is read a block range at a time and never whole: a reader that
// keeps asking is stopped at the bounds.
func TestTheBinaryIsReadWithinItsBounds(t *testing.T) {
	reads := 0
	r := &blockReader{blocks: map[int64][]byte{}, fetch: func(first, count int64) ([]byte, error) {
		reads++
		return make([]byte, count*elfBlock), nil
	}}
	p := make([]byte, 64)
	var err error
	for i := int64(0); err == nil && i < 1000; i++ {
		_, err = r.ReadAt(p, i*elfBlock)
	}
	if !errors.Is(err, errBinaryRead) || reads > elfMaxReads {
		t.Errorf("%d reads, %v", reads, err)
	}
	big := &blockReader{blocks: map[int64][]byte{}, fetch: func(first, count int64) ([]byte, error) {
		t.Fatal("a read past the byte bound was sent")
		return nil, nil
	}}
	if n, err := big.ReadAt(make([]byte, 8), math.MaxInt64-4); n != 0 || !errors.Is(err, errBinaryRead) {
		t.Errorf("an offset that overflows read %d, %v", n, err)
	}
	if _, err := big.ReadAt(make([]byte, elfMaxBytes+1), 0); !errors.Is(err, errBinaryRead) {
		t.Errorf("a read past the byte bound answered %v", err)
	}
}

func TestABlockReadAcrossBlocksAndAtTheEndIsWhole(t *testing.T) {
	file := make([]byte, 3*elfBlock+100)
	for i := range file {
		file[i] = byte(i % 251)
	}
	r := &blockReader{blocks: map[int64][]byte{}, fetch: fetchFile(file)}
	p := make([]byte, 2*elfBlock)
	n, err := r.ReadAt(p, elfBlock-10)
	if err != nil || n != len(p) || string(p) != string(file[elfBlock-10:3*elfBlock-10]) {
		t.Fatalf("read %d, %v", n, err)
	}
	tail := make([]byte, 200)
	n, err = r.ReadAt(tail, 3*elfBlock)
	if n != 100 || err == nil || string(tail[:n]) != string(file[3*elfBlock:]) {
		t.Errorf("the tail read %d, %v", n, err)
	}
}

func TestABinaryThatIsNotGoOrCannotBeReadIsSaidSo(t *testing.T) {
	notGo := readGoBuild(fetchFile([]byte("#!/bin/sh\necho this is not a binary\n")))
	if notGo.State != "unknown" || !strings.Contains(notGo.Reason, "Not a Go binary") {
		t.Errorf("%+v", notGo)
	}
	noDD := readGoBuild(func(int64, int64) ([]byte, error) { return nil, extension.ErrNoSuchCommand })
	if noDD.State != "unknown" || !strings.Contains(noDD.Reason, "No dd") {
		t.Errorf("%+v", noDD)
	}
	failed := readGoBuild(func(int64, int64) ([]byte, error) { return nil, errors.New("planted-secret-value") })
	if failed.State != "unknown" || !strings.Contains(failed.Reason, "could not be read") {
		t.Errorf("%+v", failed)
	}
}

func readProcFixture(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "goproc", "read.txt"))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestAProcessIsReadFromItsProcFiles(t *testing.T) {
	p := parseGoProc(7, readProcFixture(t))
	if p.PID != 7 || p.PPID != 1 || p.Comm != "noprof" || p.Exe != "/app/noprof" || p.State != "S" {
		t.Errorf("%+v", p)
	}
	if p.Threads != 6 || p.ThreadStates["S"] != 6 || p.ThreadsTruncated {
		t.Errorf("threads %d %v", p.Threads, p.ThreadStates)
	}
	m := p.Memory
	if m.RSS == nil || *m.RSS != 2812<<10 || m.HWM == nil || *m.HWM != 2812<<10 || m.PSS == nil || *m.PSS != 2804<<10 ||
		m.Anonymous == nil || *m.Anonymous != 816<<10 || m.Swap == nil || *m.Swap != 0 || m.Virtual == nil {
		t.Errorf("memory %+v", m)
	}
	if p.FDs != (GoProcFDs{Total: 6, Files: 2, Sockets: 2, Anon: 2}) {
		t.Errorf("fds %+v", p.FDs)
	}
	// Only the process's own socket, of the lines of every inode.
	if len(p.Sockets) != 1 || p.Sockets[0] != (GoProcSocket{Proto: "tcp", Local: "127.0.0.1:39429", Remote: "0.0.0.0:0", State: "LISTEN"}) {
		t.Errorf("sockets %+v", p.Sockets)
	}
	if l := p.Limits.OpenFiles; l == nil || l.Soft == nil || *l.Soft != 524288 || l.Hard == nil || *l.Hard != 524288 {
		t.Errorf("open files %+v", l)
	}
	if l := p.Limits.AddressSpace; l == nil || l.Soft != nil || l.Hard != nil {
		t.Errorf("address space %+v", l)
	}
	c := p.CPU
	if c.UserSeconds == nil || c.SystemSeconds == nil || c.RunSeconds == nil || *c.RunSeconds <= 0 ||
		c.Voluntary == nil || *c.Voluntary != 3 || c.Involuntary == nil {
		t.Errorf("cpu %+v", c)
	}
	want := time.Unix(1796500601, 0).Add(78111440 * time.Millisecond).UTC().Format(time.RFC3339)
	if p.StartedAt != want {
		t.Errorf("started %q, want %q", p.StartedAt, want)
	}
}

func TestSocketAddressesAreReadInTheKernelsOrder(t *testing.T) {
	for in, want := range map[string]string{
		"0100007F:1F90":                         "127.0.0.1:8080",
		"0102000A:C350":                         "10.0.2.1:50000",
		"00000000000000000000000000000000:0050": "[::]:80",
		"0000000000000000FFFF00000100007F:0050": "127.0.0.1:80",
		"B80D0120000000000000000001000000:01BB": "[2001:db8::1]:443",
	} {
		if got, ok := procAddress(in); !ok || got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
	for _, bad := range []string{"", "0100007F", "ZZ00007F:1F90", "0100007F:XYZ", "01007F:1F90"} {
		if _, ok := procAddress(bad); ok {
			t.Errorf("%q read", bad)
		}
	}
}

func TestBoundedReadsSayTheyWereCut(t *testing.T) {
	p := parseGoProc(1, "task S\ntasksmore\nfd file\nfdmore\n")
	if !p.ThreadsTruncated || !p.FDs.Truncated {
		t.Errorf("%+v", p)
	}
	var lines []string
	for i := 0; i < goProcSockets+5; i++ {
		lines = append(lines, "sock "+strconv.Itoa(100+i), "net tcp 0100007F:"+strings.ToUpper(strconv.FormatInt(int64(2000+i), 16))+" 00000000:0000 0A "+strconv.Itoa(100+i))
	}
	if p := parseGoProc(1, strings.Join(lines, "\n")); len(p.Sockets) != goProcSockets || !p.SocketsTruncated {
		t.Errorf("%d sockets, cut %v", len(p.Sockets), p.SocketsTruncated)
	}
	// The table of tcp cut: tcp6 is still read, and the socket list says it
	// was cut, though every socket matched fits.
	p = parseGoProc(1, "sock 5\nsock 6\nnetmore tcp\nnet tcp6 00000000000000000000000000000000:1F90 00000000000000000000000000000000:0000 0A 6\n")
	if !p.SocketsTruncated || len(p.Sockets) != 1 || p.Sockets[0].Local != "[::]:8080" {
		t.Errorf("after netmore: %+v, cut %v", p.Sockets, p.SocketsTruncated)
	}
}

// Each protocol has its own line limit: a long tcp table leaves tcp6 read.
func TestEachProtocolHasItsOwnLineLimit(t *testing.T) {
	script := goProcScript(goProcReadScript)
	at := strings.Index(script, "for k in tcp tcp6; do")
	if at < 0 || !strings.HasPrefix(script[at:], "for k in tcp tcp6; do\n  n=0\n") ||
		!strings.Contains(script, `echo "netmore $k"`) {
		t.Errorf("the net loop does not count per protocol:\n%s", script[max(at, 0):])
	}
}

// A path with a line end in it stays one line: the exe is cut there, so it
// cannot print a line of the protocol.
func TestAnExecutableNameCannotWriteALineOfTheProtocol(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	for _, script := range []string{goProcListScript, goProcReadScript} {
		at := strings.Index(script, "nl='")
		if at < 0 {
			t.Fatal("a script does not define nl")
		}
	}
	out, err := exec.Command(sh, "-c", "nl='\n'\ne='/app/x\nnet tcp 0100007F:1F90 00000000:0000 0A 5'\necho \"P 1 ${e%%\"$nl\"*}\"").Output()
	if err != nil || string(out) != "P 1 /app/x\n" {
		t.Errorf("the cut printed %q, %v", out, err)
	}
}

// The scripts run as they are written, in a real sh, against this test's own
// process: every line they print is one the parser knows.
func TestTheScriptsRunInARealShell(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	out, err := exec.Command(sh, "-c", goProcScript(goProcReadScript), "sh", strconv.Itoa(os.Getpid())).Output()
	if err != nil {
		t.Fatalf("the read script: %v", err)
	}
	p := parseGoProc(os.Getpid(), string(out))
	if p.Exe == "" || p.Threads == 0 || p.Memory.RSS == nil || p.FDs.Total == 0 {
		t.Errorf("read %+v", p)
	}
	list, err := exec.Command(sh, "-c", goProcListScript, "sh", "").Output()
	if err != nil || !strings.Contains(string(list), "P "+strconv.Itoa(os.Getpid())+" ") {
		t.Errorf("the list script did not list this process: %v", err)
	}
}

func TestTheScriptsReadNoMemoryAndSendNoSignal(t *testing.T) {
	for _, script := range []string{goProcListScript, goProcReadScript, goProcBlocksScript} {
		for _, bad := range []string{"/mem", "kill", "cmdline", "environ", "ptrace", "gdb"} {
			if strings.Contains(script, bad) {
				t.Errorf("a script holds %q", bad)
			}
		}
	}
}

// goProcHost is a host with a Go pod, whose container runs the scripts.
func goProcHost(t *testing.T, listing string) *fakeHost {
	h := newHost(t, goPod(nil, goContainer()))
	h.execs = map[string]execAnswer{"sh -c " + goProcListScript + " sh ": {res: extension.ExecResult{Stdout: []byte(listing)}}}
	return h
}

// addGoProcReads answers the read of pid with the fixture, and the binary's
// blocks with a build fixture, through wrap (the tool container's Command,
// or none).
func addGoProcReads(t *testing.T, h *fakeHost, pid int, build string, wrap func(...string) []string) {
	t.Helper()
	h.execs[strings.Join(wrap("sh", "-c", goProcScript(goProcReadScript), "sh", strconv.Itoa(pid)), " ")] =
		execAnswer{res: extension.ExecResult{Stdout: []byte(readProcFixture(t))}}
	blocks := readBlocks(t, build)
	var asked [][2]int64
	fetch := fetchFrom(blocks, &asked)
	readGoBuild(fetch)
	for _, a := range asked {
		got, _ := fetch(a[0], a[1])
		argv := wrap("sh", "-c", goProcBlocksScript, "sh", strconv.Itoa(pid), strconv.FormatInt(a[0], 10), strconv.FormatInt(a[1], 10))
		h.execs[strings.Join(argv, " ")] = execAnswer{res: extension.ExecResult{Stdout: got}}
	}
}

func plain(argv ...string) []string { return argv }

func decodeGoProc(t *testing.T, body []byte) goProcAnswer {
	t.Helper()
	var got goProcAnswer
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestOneGoProcessIsReadWithItsBuild(t *testing.T) {
	h := goProcHost(t, "P 7 /app/noprof\ncomm noprof\n")
	addGoProcReads(t, h, 7, "go1.24-stripped", plain)
	rec := post(t, h, goProcPath, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
	}
	got := decodeGoProc(t, rec.Body.Bytes())
	if got.State != "read" || got.Process == nil || got.Process.PID != 7 || got.Build == nil ||
		got.Build.State != "read" || !strings.HasPrefix(got.Build.Version, "go1.24.") {
		t.Fatalf("answered %s", rec.Body.String())
	}
	if strings.Join(h.ran[0], " ") != "sh -c "+goProcListScript+" sh " {
		t.Errorf("first ran %q", h.ran[0])
	}
	for _, argv := range h.ran {
		if h.containers[0] != "app" || strings.Contains(strings.Join(argv, " "), "/mem") {
			t.Errorf("ran %q in %q", argv, h.containers)
		}
	}
}

func TestSeveralProcessesAreListedForAChoice(t *testing.T) {
	h := goProcHost(t, "P 9 /app/worker\ncomm worker\nP 7 /app/noprof\ncomm noprof\n")
	rec := post(t, h, goProcPath, "")
	got := decodeGoProc(t, rec.Body.Bytes())
	if rec.Code != http.StatusOK || got.State != "choose" || len(got.Processes) != 2 || got.Processes[0].PID != 7 ||
		got.Processes[1].Comm != "worker" || len(h.ran) != 1 {
		t.Fatalf("answered %d %s, ran %d", rec.Code, rec.Body.String(), len(h.ran))
	}
	addGoProcReads(t, h, 9, "go1.21-plain", plain)
	rec = post(t, h, goProcPath+"?pid=9", "")
	if got := decodeGoProc(t, rec.Body.Bytes()); rec.Code != http.StatusOK || got.Process == nil || got.Process.PID != 9 {
		t.Fatalf("pid 9 answered %d %s", rec.Code, rec.Body.String())
	}
	if rec := post(t, h, goProcPath+"?pid=12", ""); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), CodeProcessGone) {
		t.Errorf("an unlisted pid answered %d %s", rec.Code, rec.Body.String())
	}
}

// Processes that run and cannot be read are not gone.
func TestNoReadableProcessIsNotAGoneOne(t *testing.T) {
	h := goProcHost(t, "")
	if rec := post(t, h, goProcPath, ""); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), CodeProcessUnreadable) {
		t.Errorf("answered %d %s", rec.Code, rec.Body.String())
	}
}

// Shared processes are said in the container's own read too, and for a pod
// on the host's processes.
func TestSharedProcessesAreSaidWhateverTheWayIn(t *testing.T) {
	for name, set := range map[string]func(*corev1.Pod){
		"shareProcessNamespace": func(p *corev1.Pod) { yes := true; p.Spec.ShareProcessNamespace = &yes },
		"hostPID":               func(p *corev1.Pod) { p.Spec.HostPID = true },
	} {
		t.Run(name, func(t *testing.T) {
			p := goPod(nil, goContainer())
			set(p)
			h := newHost(t, p)
			h.execs = map[string]execAnswer{"sh -c " + goProcListScript + " sh ": {res: extension.ExecResult{
				Stdout: []byte("P 7 /app/a\ncomm a\nP 9 /app/b\ncomm b\n")}}}
			rec := post(t, h, goProcPath, "")
			if got := decodeGoProc(t, rec.Body.Bytes()); rec.Code != http.StatusOK || !got.SharedProcesses {
				t.Errorf("answered %d %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestAProcessThatEndsWhileReadIsSaidGone(t *testing.T) {
	h := goProcHost(t, "P 7 /app/noprof\ncomm noprof\n")
	h.execs["sh -c "+goProcScript(goProcReadScript)+" sh 7"] = execAnswer{res: extension.ExecResult{ExitCode: 4}}
	if rec := post(t, h, goProcPath, ""); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), CodeProcessGone) {
		t.Errorf("answered %d %s", rec.Code, rec.Body.String())
	}
}

func TestANonGoContainerIsRefused(t *testing.T) {
	h := newHost(t, pod("shop", "api-0", corev1.Container{Name: "app", Image: "eclipse-temurin:21-jre"}))
	if rec := post(t, h, goProcPath, ""); rec.Code != http.StatusUnprocessableEntity || len(h.ran) != 0 {
		t.Errorf("answered %d %s", rec.Code, rec.Body.String())
	}
}

func TestAGoContainerWithNoShellAsksForAToolContainer(t *testing.T) {
	h := goProcHost(t, "")
	h.execs["sh -c "+goProcListScript+" sh "] = execAnswer{err: extension.ErrNoSuchCommand}
	rec := post(t, h, goProcPath, "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"code":"`+CodeNeedsTools+`"`) || len(h.toolsAsked) != 0 {
		t.Errorf("answered %d %s, asked %+v", rec.Code, rec.Body.String(), h.toolsAsked)
	}
	off := &toolboxHost{fakeHost: goProcHost(t, ""), settings: map[string]string{SettingTools: toolsOff}}
	off.execs["sh -c "+goProcListScript+" sh "] = execAnswer{err: extension.ErrNoSuchCommand}
	if rec := post(t, off, goProcPath, ""); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), CodeNoProcessReader) {
		t.Errorf("tools off answered %d %s", rec.Code, rec.Body.String())
	}
}

// A distroless Go image: every script runs in the tool container of purpose
// proc, bounded by its Command, and nothing is added by this route.
func TestAToolContainerReadsTheProcessWithNoCapability(t *testing.T) {
	h := newHost(t, goPod(nil, corev1.Container{Name: "app", Image: "gcr.io/distroless/static:nonroot", Env: envNamed("GOMEMLIMIT")}))
	tc := extension.ToolContainer{Name: "kt-tools-proc-abcde", Reused: true, Planned: true, UserKnown: true, User: 65532,
		Group: 65532, Budget: extension.ToolBudgets[extension.ToolsProc]}
	h.tools = tc
	wrap := func(argv ...string) []string { return tc.Command(goProcToolsTimeout, argv...) }
	h.execs = map[string]execAnswer{strings.Join(wrap("sh", "-c", goProcListScript, "sh", "tools"), " "): {res: extension.ExecResult{Stdout: []byte("P 1 /server\ncomm server\n")}}}
	addGoProcReads(t, h, 1, "go1.25-plain", wrap)
	rec := post(t, h, goProcPath+"?via=tools", "")
	got := decodeGoProc(t, rec.Body.Bytes())
	if rec.Code != http.StatusOK || got.Via != "tools" || got.Build == nil || got.Build.State != "read" {
		t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
	}
	if len(h.toolsAsked) != 1 || !h.toolsAsked[0].Plan || h.toolsAsked[0].Purpose != extension.ToolsProc {
		t.Errorf("asked %+v", h.toolsAsked)
	}
	if len(extension.ToolBudgets[extension.ToolsProc].Capabilities) != 0 {
		t.Error("the proc purpose carries a capability")
	}
	for i, argv := range h.ran {
		if h.containers[i] != tc.Name || !extension.IsToolCommand(extension.ToolsProc, argv) {
			t.Errorf("%q in %q is not a bounded tool command", argv, h.containers[i])
		}
	}
	none := newHost(t, goPod(nil, goContainer()))
	none.tools = extension.ToolContainer{Planned: true}
	if rec := post(t, none, goProcPath+"?via=tools", ""); rec.Code != http.StatusConflict || len(none.ran) != 0 {
		t.Errorf("with none running answered %d %s", rec.Code, rec.Body.String())
	}
}
