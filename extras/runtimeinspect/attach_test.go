package runtimeinspect

import (
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/extension"
)

func TestTheGuardIsRead(t *testing.T) {
	g := parseGuard([]byte("nspid 7\nuid 1000\nme 1000\nsigcgt 0000000000000004\nsocket\ntmpw\nflags\nj9\n"))
	if g.nspid != 7 || g.uid != "1000" || !g.sigKnown || !g.sigQuit || !g.socket || !g.tmpW || !g.flags || !g.j9 {
		t.Errorf("%+v", g)
	}
	if g := parseGuard([]byte("sigcgt 0000000000004000\n")); !g.sigKnown || g.sigQuit {
		t.Errorf("a mask without SIGQUIT: %+v", g)
	}
	if g := parseGuard([]byte("sigcgt\n")); g.sigKnown {
		t.Errorf("an empty mask was read: %+v", g)
	}
}

// Every way, and every refusal, in the guard's order: the signal is sent only
// where the JVM catches it, the cluster allows it and the person confirmed it.
func TestTheWayIsDecidedBeforeAnySignal(t *testing.T) {
	open := guard{uid: "1000", me: "1000", sigKnown: true, sigQuit: true, socket: true, tmpW: true}
	closed := open
	closed.socket = false
	for name, c := range map[string]struct {
		g                  guard
		allowed, confirmed bool
		way                way
		code               string
	}{
		"socket open":              {open, false, false, wayJ1, ""},
		"socket open, signal on":   {open, true, true, wayJ1, ""},
		"openj9":                   {guard{j9: true}, false, false, wayJ9, ""},
		"attach disabled":          {guard{disabled: true, socket: true}, true, true, "", CodeAttachDisabled},
		"another user":             {guard{uid: "1000", me: "2000", socket: true}, true, true, "", CodeUIDMismatch},
		"root attaches":            {guard{uid: "1000", me: "0", socket: true}, false, false, wayJ1, ""},
		"no socket, setting off":   {closed, false, true, "", CodeAttachNeedsSignal},
		"no socket, not confirmed": {closed, true, false, "", CodeConfirmSignal},
		"no socket, confirmed":     {closed, true, true, wayJ2, ""},
		"-Xrs":                     {guard{sigKnown: true, uid: "1", me: "1", tmpW: true}, true, true, "", CodeReducedSignals},
		"mask unread":              {guard{uid: "1", me: "1", tmpW: true}, true, true, "", CodeReducedSignals},
		"tmp not writable":         {guard{sigKnown: true, sigQuit: true, uid: "1", me: "1"}, true, true, "", CodeTmpNotWritable},
	} {
		w, err := decideWay(c.g, c.allowed, c.confirmed)
		p := asAttachProblem(err)
		switch {
		case c.code == "" && (err != nil || w != c.way):
			t.Errorf("%s: %q, %v", name, w, err)
		case c.code != "" && (p == nil || p.code != c.code || w != ""):
			t.Errorf("%s: %q, %v, want %s", name, w, err, c.code)
		}
	}
}

func TestJattachSpeaksAsJcmd(t *testing.T) {
	res := fromJattach(extension.ExecResult{Stdout: []byte("Connected to remote JVM\nJVM response code = 0\nFull thread dump\n")})
	if string(res.Stdout) != "Full thread dump\n" || res.ExitCode != 0 {
		t.Errorf("%q %d", res.Stdout, res.ExitCode)
	}
	res = fromJattach(extension.ExecResult{Stdout: []byte("Connected to remote JVM\nJVM response code = 1\nUnknown command\n")})
	if string(res.Stdout) != "Unknown command\n" || res.ExitCode != 1 {
		t.Errorf("a refusal: %q %d", res.Stdout, res.ExitCode)
	}
	if res := fromJattach(extension.ExecResult{Stdout: []byte("Connected to remote JVM\n")}); len(res.Stdout) != 0 {
		t.Errorf("a header alone left %q", res.Stdout)
	}
}

func TestJattachArgvKeepsTheCommandWords(t *testing.T) {
	argv, err := jattachArgv([]string{"env", "-u", "JAVA_TOOL_OPTIONS", "jcmd", "42", "Thread.print", "-l"}, 1, wayJ1)
	want := []string{"sh", "-c", jattachScript, "sh", "42", "1", "j1", "Thread.print", "-l"}
	if err != nil || !slices.Equal(argv, want) {
		t.Errorf("%q, %v", argv, err)
	}
	for _, bad := range [][]string{{"jcmd", "-l"}, {"cat", "/etc/passwd"}, {"jcmd", "0", "VM.version"}} {
		if _, err := jattachArgv(bad, 1, wayJ1); err == nil {
			t.Errorf("%q was turned into an attach", bad)
		}
	}
	if attachPID([]string{"env", "jcmd", "-l"}) != 0 || attachPID([]string{"jcmd", "7", "VM.version"}) != 7 {
		t.Error("attachPID")
	}
}

// The guard, run in a real sh against this test's own process: it prints
// the words it promises, and never the command line.
func TestTheGuardRunsInARealShell(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	cmd := exec.Command(sh, "-c", attachGuardScript, "sh", strconv.Itoa(os.Getpid()), "")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("the guard: %v", err)
	}
	g := parseGuard(out)
	if g.nspid == 0 || g.uid == "" || g.uid != g.me || !g.sigKnown || g.disabled {
		t.Errorf("read %+v from %q", g, out)
	}
	if strings.Contains(string(out), "-test.") {
		t.Errorf("the command line was printed: %q", out)
	}
	if b, _ := exec.Command(sh, "-c", attachGuardScript, "sh", "999999999", "").CombinedOutput(); len(b) != 0 {
		t.Errorf("a gone process printed %q", b)
	}
}

// A JVM with no open socket, on a cluster that does not allow the signal: the
// guard refuses before jcmd attaches.
func TestNoSignalIsSentUnlessAllowedAndConfirmed(t *testing.T) {
	closed := execAnswer{res: extension.ExecResult{Stdout: []byte("nspid 1\nuid 1000\nme 1000\nsigcgt 0000000000000004\ntmpw\nflags\n")}}
	h := threadsHost(t, "jdk21", "")
	h.guard = &closed
	rec := post(t, h, threadsPath, "")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), CodeAttachNeedsSignal) {
		t.Fatalf("setting off: %d %s", rec.Code, rec.Body)
	}
	if got := ran(h); !slices.Equal(got, []string{envPrefix + "jcmd -l"}) || len(h.guards) != 1 {
		t.Fatalf("ran %q, guards %d", got, len(h.guards))
	}

	h = threadsHost(t, "jdk21", "")
	h.guard, h.settings, h.token = &closed, map[string]string{SettingAttachSignal: toolsOn}, "word"
	rec = post(t, h, threadsPath, "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), CodeConfirmSignal) || len(ran(h)) != 1 {
		t.Fatalf("not confirmed: %d %s, ran %q", rec.Code, rec.Body, ran(h))
	}
	if rec := post(t, h, threadsPath+"?signal=wrong", ""); rec.Code != http.StatusConflict {
		t.Fatalf("a wrong word answered %d", rec.Code)
	}

	h = threadsHost(t, "jdk21", "")
	h.guard, h.settings, h.token = &closed, map[string]string{SettingAttachSignal: toolsOn}, "word"
	if rec := post(t, h, threadsPath+"?signal=word", ""); rec.Code != http.StatusOK || len(ran(h)) != 2 {
		t.Fatalf("confirmed: %d %s, ran %q", rec.Code, rec.Body, ran(h))
	}
}

// A container with no JDK, read from the tool container beside it: the JVM
// is found in /proc, the guard reads under its root, and jattach carries the
// same command, its own lines dropped.
func TestAToolContainerAttachesThroughJattach(t *testing.T) {
	h, tc := toolsPerfHost(t, "perf 4242 /proc/4242/root/tmp/hsperfdata_app/1\njava 4242\n", nil)
	h.guard = &execAnswer{res: extension.ExecResult{Stdout: []byte("nspid 1\nuid 1000\nme 1000\nsigcgt 0000000000000004\nsocket\ntmpw\nflags\n")}}
	dump := append([]byte("Connected to remote JVM\nJVM response code = 0\n"), fixture(t, "jdk21-Thread-print_-l")...)
	attach, err := jattachArgv([]string{"jcmd", "4242", "Thread.print", "-l"}, 1, wayJ1)
	if err != nil {
		t.Fatal(err)
	}
	h.execs[strings.Join(tc.Command(threadsTimeout, attach...), " ")] = execAnswer{res: extension.ExecResult{Stdout: dump}}
	rec := post(t, h, threadsPath+"?via=tools", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("answered %d %s, ran %q", rec.Code, rec.Body, h.ran)
	}
	got := decode[threadsAnswer](t, rec)
	if got.PID != 4242 || got.Total == 0 || strings.Contains(got.Raw, "Connected to remote JVM") {
		t.Errorf("answer: pid %d, %d threads, raw %q", got.PID, got.Total, got.Raw[:min(60, len(got.Raw))])
	}
	if len(h.guards) != 1 || !slices.Contains(h.guards[0], "/proc/4242/root") || !extension.IsToolCommand(extension.ToolsJVM, h.guards[0]) {
		t.Errorf("guard %q", h.guards)
	}
	for i, argv := range h.ran {
		if h.containers[i] != tc.Name || !extension.IsToolCommand(extension.ToolsJVM, argv) {
			t.Errorf("%q ran in %s", argv, h.containers[i])
		}
	}
}

// The socket closed between the guard and the attach: jattach is not left to
// send the signal, and the refusal is the one the setting gives.
func TestASocketThatClosedIsNotSignalled(t *testing.T) {
	h, tc := toolsPerfHost(t, "java 4242\n", nil)
	h.guard = &execAnswer{res: extension.ExecResult{Stdout: []byte("nspid 1\nuid 1000\nme 1000\nsigcgt 0000000000000004\nsocket\ntmpw\nflags\n")}}
	attach, _ := jattachArgv([]string{"jcmd", "4242", "Thread.print", "-l"}, 1, wayJ1)
	h.execs[strings.Join(tc.Command(threadsTimeout, attach...), " ")] = execAnswer{res: extension.ExecResult{ExitCode: exitSocketGone}}
	rec := post(t, h, threadsPath+"?via=tools", "")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), CodeAttachNeedsSignal) {
		t.Errorf("answered %d %s", rec.Code, rec.Body)
	}
	h.execs[strings.Join(tc.Command(threadsTimeout, attach...), " ")] = execAnswer{res: extension.ExecResult{ExitCode: 127}}
	if rec := post(t, h, threadsPath+"?via=tools", ""); !strings.Contains(rec.Body.String(), CodeNoJattach) {
		t.Errorf("no jattach answered %d %s", rec.Code, rec.Body)
	}
}

// A command at the exec's ceiling keeps the tool container's wrapper under it.
func TestToolsDeadlinesStayUnderTheExecCeiling(t *testing.T) {
	for _, c := range []struct{ d, ceiling time.Duration }{{time.Second, extension.MaxExecTimeout},
		{heapDumpTimeout, extension.MaxExecTimeout}, {heapReadTimeout, extension.MaxExecStreamTimeout}} {
		inner, outer := toolsDeadlines(c.d, c.ceiling)
		if outer > c.ceiling || inner > c.d || outer-inner != 5*time.Second {
			t.Errorf("%s: %s inside %s", c.d, inner, outer)
		}
	}
	if inner, _ := toolsDeadlines(time.Second, extension.MaxExecTimeout); inner != time.Second {
		t.Errorf("a short deadline became %s", inner)
	}
}
