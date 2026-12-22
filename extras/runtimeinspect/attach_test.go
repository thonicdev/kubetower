package runtimeinspect

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"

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
	open := guard{uid: "1000", me: "1000", sigKnown: true, sigQuit: true, socket: true, tmpW: true, flags: true, maps: true, hotspot: true}
	closed := open
	closed.socket = false
	for name, c := range map[string]struct {
		g                  guard
		allowed, confirmed bool
		way                way
		code               string
	}{
		"socket open":                {open, false, false, wayJ1, ""},
		"socket open, signal on":     {open, true, true, wayJ1, ""},
		"openj9 with its attach API": {guard{j9: true, j9attach: true}, false, false, wayJ9, ""},
		// jattach takes HotSpot's way, and signals, where attachInfo is
		// missing: refused, whatever the setting and the word.
		"openj9 without attachInfo":        {guard{j9: true, maps: true, sigKnown: true, flags: true, tmpW: true}, true, true, "", CodeAttachDisabled},
		"openj9 without attachInfo, -Xrs":  {guard{j9: true, maps: true, sigKnown: true}, false, false, "", CodeAttachDisabled},
		"openj9, a hotspot-looking socket": {guard{j9: true, socket: true}, false, false, "", CodeAttachDisabled},
		"not a JVM, signal allowed":        {guard{uid: "1", me: "1", maps: true, sigKnown: true, sigQuit: true, tmpW: true, flags: true}, true, true, "", CodeNoJVM},
		"flags unread, signal allowed":     {guard{uid: "1", me: "1", maps: true, hotspot: true, sigKnown: true, sigQuit: true, tmpW: true}, true, true, "", CodeNeedsTools},
		"mappings unread, signal allowed":  {guard{uid: "1", me: "1", sigKnown: true, sigQuit: true, tmpW: true, flags: true}, true, true, "", CodeNeedsTools},
		"attach disabled":                  {guard{disabled: true, socket: true}, true, true, "", CodeAttachDisabled},
		"another user":                     {guard{uid: "1000", me: "2000", socket: true}, true, true, "", CodeUIDMismatch},
		"root attaches":                    {guard{uid: "1000", me: "0", socket: true}, false, false, wayJ1, ""},
		"no socket, setting off":           {closed, false, true, "", CodeAttachNeedsSignal},
		"no socket, not confirmed":         {closed, true, false, "", CodeConfirmSignal},
		"no socket, confirmed":             {closed, true, true, wayJ2, ""},
		"-Xrs":                             {guard{sigKnown: true, uid: "1", me: "1", tmpW: true}, true, true, "", CodeReducedSignals},
		"mask unread":                      {guard{uid: "1", me: "1", tmpW: true}, true, true, "", CodeReducedSignals},
		"tmp not writable":                 {guard{sigKnown: true, sigQuit: true, uid: "1", me: "1", flags: true, maps: true, hotspot: true}, true, true, "", CodeTmpNotWritable},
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
	closed := execAnswer{res: extension.ExecResult{Stdout: []byte("nspid 1\nuid 1000\nme 1000\nsigcgt 0000000000000004\ntmpw\nflags\nmaps\nhotspot\n")}}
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
	h.guard = &execAnswer{res: extension.ExecResult{Stdout: []byte("nspid 1\nuid 1000\nme 1000\nsigcgt 0000000000000004\nsocket\ntmpw\nflags\nmaps\nhotspot\n")}}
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
	h.guard = &execAnswer{res: extension.ExecResult{Stdout: []byte("nspid 1\nuid 1000\nme 1000\nsigcgt 0000000000000004\nsocket\ntmpw\nflags\nmaps\nhotspot\n")}}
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

// The guard reads -XX:+DisableAttachMechanism from the environment too
// (JAVA_TOOL_OPTIONS), says a process that maps no JVM, and finds OpenJ9's
// attachInfo under the root it is given.
func TestTheGuardReadsTheEnvironmentAndOpenJ9sAttachInfo(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep")
	}
	target := exec.Command(sleep, "30")
	target.Env = []string{"JAVA_TOOL_OPTIONS=-XX:+DisableAttachMechanism"}
	if err := target.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = target.Process.Kill(); _ = target.Wait() }()
	pid := strconv.Itoa(target.Process.Pid)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "tmp", ".com_ibm_tools_attach", pid), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tmp", ".com_ibm_tools_attach", pid, "attachInfo"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(sh, "-c", attachGuardScript, "sh", pid, root).Output()
	if err != nil {
		t.Fatalf("the guard: %v", err)
	}
	g := parseGuard(out)
	if !g.disabled || !g.flags || !g.maps || g.hotspot || g.j9 || !g.j9attach {
		t.Errorf("read %+v from %q", g, out)
	}
	if strings.Contains(string(out), "JAVA_TOOL_OPTIONS") {
		t.Errorf("the environment was printed: %q", out)
	}
	// sleep is no JVM: refused before any signal, whatever is allowed.
	g.disabled, g.sigKnown, g.sigQuit, g.tmpW = false, true, true, true
	if _, err := decideWay(g, true, true); asAttachProblem(err) == nil || asAttachProblem(err).code != CodeNoJVM {
		t.Errorf("a process that is no JVM: %v", err)
	}
}

// J1 in the JVM's own container: the socket is checked again, in a real sh,
// just before jcmd starts.
func TestTheJcmdRecheckRunsOnlyOnAnOpenSocket(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	ns := strconv.Itoa(900000000 + os.Getpid()%99999)
	path := "/tmp/.java_pid" + ns
	_ = os.Remove(path)
	run := func() int {
		err := exec.Command(sh, "-c", jcmdRecheckScript, "sh", ns, "true").Run()
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode()
		}
		if err != nil {
			t.Fatal(err)
		}
		return 0
	}
	if got := run(); got != exitSocketGone {
		t.Errorf("no socket: exit %d", got)
	}
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Skipf("no unix socket in /tmp: %v", err)
	}
	defer l.Close()
	if got := run(); got != 0 {
		t.Errorf("an open socket: exit %d", got)
	}
}

// The socket closed between the guard and jcmd, in the JVM's own container:
// jcmd is not run, and the refusal is the setting's.
func TestJcmdIsNotRunOnASocketThatClosed(t *testing.T) {
	h := threadsHost(t, "jdk21", "")
	h.socketGone = true
	rec := post(t, h, threadsPath, "")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), CodeAttachNeedsSignal) {
		t.Errorf("answered %d %s", rec.Code, rec.Body)
	}
	if h.rechecks != 1 || slices.ContainsFunc(ran(h), func(a string) bool { return strings.Contains(a, "Thread.print") }) {
		t.Errorf("rechecks %d, ran %q", h.rechecks, ran(h))
	}
}

// An OpenJ9 attachInfo gone between the guard and jattach: refused, never
// left to jattach's HotSpot way.
func TestAnOpenJ9AttachInfoThatWentIsNotSignalled(t *testing.T) {
	h, tc := toolsPerfHost(t, "j9 4242\n", nil)
	h.guard = &execAnswer{res: extension.ExecResult{Stdout: []byte("nspid 1\nuid 1000\nme 1000\nsigcgt 0000000000000004\ntmpw\nflags\nmaps\nj9\nj9attach\n")}}
	attach, _ := jattachArgv([]string{"jcmd", "4242", "Thread.print", "-l"}, 1, wayJ9)
	h.execs[strings.Join(tc.Command(threadsTimeout, attach...), " ")] = execAnswer{res: extension.ExecResult{ExitCode: exitSocketGone}}
	rec := post(t, h, threadsPath+"?via=tools", "")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), CodeAttachDisabled) {
		t.Errorf("answered %d %s", rec.Code, rec.Body)
	}
}

// The tool container's own timeout reads as a deadline, not as jcmd failing;
// a command stopped sooner does not.
func TestAToolContainerTimeoutIsADeadline(t *testing.T) {
	for _, c := range toolsEnds(threadsTimeout) {
		h, tc := toolsPerfHost(t, "java 4242\n", nil)
		attach, _ := jattachArgv([]string{"jcmd", "4242", "Thread.print", "-l"}, 7, wayJ1)
		h.execs[strings.Join(tc.Command(threadsTimeout, attach...), " ")] = execAnswer{res: extension.ExecResult{ExitCode: c.code}}
		execTakes(t, c.took)
		rec := post(t, h, threadsPath+"?via=tools", "")
		if got := strings.Contains(rec.Body.String(), `"code":"`+CodeExecTimedOut+`"`); got != c.timeout ||
			got != (rec.Code == http.StatusGatewayTimeout) || rec.Code == http.StatusOK {
			t.Errorf("exit %d after %s answered %d %s", c.code, c.took, rec.Code, rec.Body)
		}
	}
}

// One signal at a time per JVM: a second request while the first holds it is
// refused before anything is run.
func TestOneSignalAtATimePerJVM(t *testing.T) {
	closed := execAnswer{res: extension.ExecResult{Stdout: []byte("nspid 1\nuid 1000\nme 1000\nsigcgt 0000000000000004\ntmpw\nflags\nmaps\nhotspot\n")}}
	release, ok := holdSignal("kind/shop/billing-0/app/1")
	if !ok {
		t.Fatal("the key was already held")
	}
	h := threadsHost(t, "jdk21", "")
	h.guard, h.settings, h.token = &closed, map[string]string{SettingAttachSignal: toolsOn}, "word"
	rec := post(t, h, threadsPath+"?signal=word", "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), CodeAttachBusy) || len(ran(h)) != 1 {
		t.Errorf("held: %d %s, ran %q", rec.Code, rec.Body, ran(h))
	}
	release()
	if _, ok := holdSignal("kind/shop/billing-0/app/1"); !ok {
		t.Error("a released key is still held")
	}
	signalsSent.Delete("kind/shop/billing-0/app/1")
	h = threadsHost(t, "jdk21", "")
	h.guard, h.settings, h.token = &closed, map[string]string{SettingAttachSignal: toolsOn}, "word"
	// Another container's pid 1 is another JVM.
	other, ok := holdSignal("kind/shop/billing-0/sidecar/1")
	if !ok {
		t.Fatal("the sidecar's key was already held")
	}
	defer other()
	if rec := post(t, h, threadsPath+"?signal=word", ""); rec.Code != http.StatusOK {
		t.Errorf("released: %d %s", rec.Code, rec.Body)
	}
	if _, held := signalsSent.Load("kind/shop/billing-0/app/1"); held {
		t.Error("the signal's hold outlived its request")
	}
}

// Where a pod's containers share their processes, one JVM is one key,
// whichever container it is asked through.
func TestOneSignalAtATimePerJVMOfASharedPod(t *testing.T) {
	yes := true
	for name, c := range map[string]struct {
		spec   func(*corev1.Pod)
		shared bool
	}{
		"shareProcessNamespace": {func(p *corev1.Pod) { p.Spec.ShareProcessNamespace = &yes }, true},
		"hostPID":               {func(p *corev1.Pod) { p.Spec.HostPID = true }, true},
		"neither":               {func(*corev1.Pod) {}, false},
	} {
		keys := map[string]bool{}
		for _, container := range []string{"app", "sidecar"} {
			p := pod("shop", "billing-0", corev1.Container{Name: "app"}, corev1.Container{Name: "sidecar"})
			c.spec(p)
			h := newHost(t, p)
			r := httptest.NewRequest(http.MethodPost, "/", nil)
			for k, v := range map[string]string{"cluster": "kind", "namespace": "shop", "name": "billing-0", "container": container} {
				r.SetPathValue(k, v)
			}
			tg, ok := resolve(httptest.NewRecorder(), r, h)
			if !ok {
				t.Fatalf("%s: %s was not resolved", name, container)
			}
			keys[tg.runner(h, r).signalKey(7)] = true
		}
		if got := len(keys) == 1; got != c.shared {
			t.Errorf("%s: keys %v", name, keys)
		}
	}
}

// jattachScript in a real sh, against this test's own process, whose root is
// /: jattach (a stand-in on PATH) starts only while the socket - on j1 - or
// OpenJ9's attachInfo - on j9 - is there.
func TestTheJattachScriptChecksAgainBeforeJattach(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "jattach"), []byte("#!/bin/sh\necho attached\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	pid := strconv.Itoa(os.Getpid())
	ns := strconv.Itoa(910000000 + os.Getpid()%99999)
	run := func(m way) (int, string) {
		cmd := exec.Command(sh, "-c", jattachScript, "sh", pid, ns, string(m), "Thread.print")
		cmd.Env = []string{"PATH=" + bin + ":/usr/bin:/bin"}
		out, err := cmd.Output()
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return exit.ExitCode(), string(out)
		}
		if err != nil {
			t.Fatal(err)
		}
		return 0, string(out)
	}
	socket := "/tmp/.java_pid" + ns
	info := filepath.Join("/tmp", ".com_ibm_tools_attach", ns)
	_ = os.Remove(socket)
	_ = os.RemoveAll(info)
	for _, m := range []way{wayJ1, wayJ9} {
		if code, out := run(m); code != exitSocketGone || out != "" {
			t.Errorf("%s with nothing open: exit %d, %q", m, code, out)
		}
	}
	if code, out := run(wayJ2); code != 0 || out != "attached\n" {
		t.Errorf("j2, decided already: exit %d, %q", code, out)
	}
	l, err := net.Listen("unix", socket)
	if err != nil {
		t.Skipf("no unix socket in /tmp: %v", err)
	}
	defer l.Close()
	if code, out := run(wayJ1); code != 0 || out != "attached\n" {
		t.Errorf("j1 on an open socket: exit %d, %q", code, out)
	}
	if err := os.MkdirAll(info, 0o755); err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(info)
	if err := os.WriteFile(filepath.Join(info, "attachInfo"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if code, out := run(wayJ9); code != 0 || out != "attached\n" {
		t.Errorf("j9 with attachInfo: exit %d, %q", code, out)
	}
}

// From a tool container a file is read back only when it is a regular file
// and no link: an absolute link under the target's /tmp would resolve in the
// tool container's own root.
func TestAFileReadFromAToolContainerIsNoLink(t *testing.T) {
	tc := extension.ToolContainer{Name: "kt-tools-jvm-x"}
	tg := target{tools: &tc}.at(4242)
	argv, err := tg.fileArgv("cat", "/tmp/kubetower-heap-0123456789abcdef.hprof")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(argv, []string{"sh", "-c", perfReadScript, "sh", "/proc/4242/root/tmp/kubetower-heap-0123456789abcdef.hprof"}) {
		t.Fatalf("argv %q", argv)
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	root := t.TempDir()
	tree(t, root, map[string]string{
		"tmp/hsperfdata_app/7": "data", "tmp/kubetower-heap-0123456789abcdef.hprof": "heap",
		"elsewhere/hsperfdata_app/7": "other", "elsewhere/7": "other",
	})
	links(t, root, map[string]string{
		"tmp/hsperfdata_link":        "../elsewhere/hsperfdata_app",
		"tmp/hsperfdata_app/8":       "../../elsewhere/7",
		"linkroot/tmp":               "../elsewhere",
		"tmp/kubetower-heap-x.hprof": "../elsewhere/7",
	})
	for path, want := range map[string]string{
		"/tmp/hsperfdata_app/7":                      "data",
		"/tmp/kubetower-heap-0123456789abcdef.hprof": "heap",
	} {
		if out, code := runScript(t, perfReadScript, root+path); code != 0 || out != want {
			t.Errorf("%s: %q, exit %d", path, out, code)
		}
	}
	// In the container's own root, /tmp may be a link; nothing below it may.
	own := root + "/linkroot"
	links(t, root, map[string]string{"elsewhere/hsperfdata_link": "hsperfdata_app", "elsewhere/hsperfdata_app/8": "7"})
	if out, code := runScript(t, perfReadScript, own+"/tmp/hsperfdata_app/7", own); code != 0 || out != "other" {
		t.Errorf("through the container's own linked /tmp: %q, exit %d", out, code)
	}
	for _, path := range []string{"/tmp/hsperfdata_link/7", "/tmp/hsperfdata_app/8"} {
		if out, code := runScript(t, perfReadScript, own+path, own); code != 3 || out != "" {
			t.Errorf("%s in the container's own root was read: %q, exit %d", path, out, code)
		}
	}
	for _, path := range []string{
		"/tmp/hsperfdata_link/7",         // a linked directory
		"/tmp/hsperfdata_app/8",          // a linked file
		"/linkroot/tmp/hsperfdata_app/7", // a linked /tmp
		"/tmp/kubetower-heap-x.hprof",    // a linked dump
		"/tmp/hsperfdata_app/9",          // nothing there
		"/tmp/hsperfdata_app",            // a directory
	} {
		if out, code := runScript(t, perfReadScript, root+path); code != 3 || out != "" {
			t.Errorf("%s was read: %q, exit %d", path, out, code)
		}
	}
	// A path with no /tmp/ in it is not read, even one a relative open would
	// find.
	cmd := exec.Command("sh", "-c", perfReadScript, "sh", "elsewhere/7")
	cmd.Dir = root
	if out, err := cmd.Output(); len(out) != 0 || err == nil {
		t.Errorf("a path with no /tmp/ was read: %q, %v", out, err)
	}
}
