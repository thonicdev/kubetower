package terminal

// A debug container ends with its session. The commands the console puts in
// the PATCH and in each exec are run on this machine, by a `sh` standing in for
// the image's: the keeper when the PATCH adds a container, the shell and the
// stop when they are exec-ed. The fake runtime keeps an exec-ed shell running
// when its stream drops, as containerd does, so a session that ends any other
// way than `exit` is only cleaned up by the console's stop.

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/remotecommand"
)

// localRuntime runs a debug container's processes on this machine.
type localRuntime struct {
	t *testing.T

	mu sync.Mutex
	// keepers is each container's keeper, by name, closed when it exits.
	keepers map[string]chan struct{}
	// execs is every exec's container and command, in order.
	execs [][]string
	procs []*exec.Cmd
	// lateIn, when set, holds each keeper back until the shell has written
	// its pid into lateIn/<container>.shell: a container whose sh is slower
	// to read its first line than the console is to exec the shell.
	lateIn string
}

func newLocalRuntime(t *testing.T) *localRuntime {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the debug container's commands are POSIX sh")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh on this machine")
	}
	rt := &localRuntime{t: t, keepers: map[string]chan struct{}{}}
	t.Cleanup(func() {
		rt.mu.Lock()
		defer rt.mu.Unlock()
		for _, p := range rt.procs {
			if p.Process != nil {
				_ = p.Process.Kill()
			}
		}
	})
	return rt
}

// add starts the keeper of a container the PATCH added.
func (rt *localRuntime) add(c corev1.EphemeralContainer) {
	command := append([]string(nil), c.Command...)
	if rt.lateIn != "" {
		command[2] = fmt.Sprintf(`until [ -s %s/%s.shell ]; do sleep 0.05; done
`, rt.lateIn, c.Name) + command[2]
	}
	cmd := exec.Command(command[0], command[1:]...)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	if err := cmd.Start(); err != nil {
		rt.t.Errorf("the keeper did not start: %v", err)
		return
	}
	done := make(chan struct{})
	rt.mu.Lock()
	rt.keepers[c.Name] = done
	rt.procs = append(rt.procs, cmd)
	rt.mu.Unlock()
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
}

// state is the kubelet's report on a container: running while its keeper is.
func (rt *localRuntime) state(name string) corev1.ContainerState {
	rt.mu.Lock()
	done := rt.keepers[name]
	rt.mu.Unlock()
	if done == nil {
		return corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ContainerCreating"}}
	}
	select {
	case <-done:
		return corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "Completed"}}
	default:
		return running
	}
}

// running counts the keepers still up.
func (rt *localRuntime) running() int {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	n := 0
	for _, done := range rt.keepers {
		select {
		case <-done:
		default:
			n++
		}
	}
	return n
}

// endMargin is what a keeper is given past the bound of what ends it: it
// follows its shell within a second, and a loaded machine is slower.
const endMargin = 5 * time.Second

// stopWindow is how long a test waits for containers whose session closed:
// the console's stop is allowed debugStopTimeout, so a shorter window fails a
// slow machine with nothing wrong.
const stopWindow = debugStopTimeout + endMargin

// allEnded waits for every keeper to exit, or fails naming how many still run.
// within is never shorter than what ends them: stopWindow after a session
// closes, the grace plus endMargin for a shell that never started.
func (rt *localRuntime) allEnded(t *testing.T, within time.Duration) {
	t.Helper()
	deadline := time.Now().Add(within)
	for rt.running() > 0 {
		if time.Now().After(deadline) {
			t.Fatalf("%d debug container(s) still running %s after their session closed", rt.running(), within)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// executor is the exec of one command, run here.
func (rt *localRuntime) executor(target *url.URL) remotecommand.Executor {
	q := target.Query()
	rt.mu.Lock()
	rt.execs = append(rt.execs, append([]string{q.Get("container")}, q["command"]...))
	rt.mu.Unlock()
	return localExec{rt: rt, command: q["command"]}
}

func (rt *localRuntime) execCount() int {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return len(rt.execs)
}

type localExec struct {
	rt      *localRuntime
	command []string
}

func (e localExec) Stream(remotecommand.StreamOptions) error { return nil }

// StreamWithContext runs the command. Its stdin is fed from the stream and,
// like a runtime's, is **not** closed when the stream ends: a shell whose
// socket went keeps running, which is what the console's stop is for.
func (e localExec) StreamWithContext(ctx context.Context, opts remotecommand.StreamOptions) error {
	cmd := exec.Command(e.command[0], e.command[1:]...)
	out := opts.Stdout
	if out == nil {
		out = io.Discard
	}
	cmd.Stdout, cmd.Stderr = out, io.Discard
	var feed *os.File
	if opts.Stdin != nil {
		r, w, err := os.Pipe()
		if err != nil {
			return err
		}
		cmd.Stdin, feed = r, w
		defer r.Close()
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	e.rt.mu.Lock()
	e.rt.procs = append(e.rt.procs, cmd)
	e.rt.mu.Unlock()
	if feed != nil {
		go func() { _, _ = io.Copy(feed, opts.Stdin) }()
		e.rt.t.Cleanup(func() { _ = feed.Close() })
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	select {
	case err := <-ended:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func b64(text string) string { return base64.StdEncoding.EncodeToString([]byte(text)) }

// decoded is a data frame's bytes, or "" for any other frame.
func decoded(t *testing.T, f serverFrame) string {
	t.Helper()
	if f.Type != "data" {
		return ""
	}
	raw, err := base64.StdEncoding.DecodeString(f.Data)
	if err != nil {
		t.Fatalf("a data frame that is not base64: %v", err)
	}
	return string(raw)
}

// newLifeRig is a debug rig whose container and execs run on this machine.
func newLifeRig(t *testing.T) (*debugRig, *localRuntime) {
	t.Helper()
	rt := newLocalRuntime(t)
	api := &debugAPI{onAdd: rt.add, stateOf: rt.state}
	rig := newDebugRig(t, api, nil, false)
	rig.term.debugDir = t.TempDir()
	// Long enough for a loaded machine to exec the shell; the grace has its
	// own test.
	rig.term.debugGrace = 30
	rig.term.openExec = func(_ *rest.Config, target *url.URL) (remotecommand.Executor, error) {
		return rt.executor(target), nil
	}
	return rig, rt
}

// openShell dials a debug session and waits until its shell answers, so the
// shell has written its pid and the keeper is bound to it.
func openShell(t *testing.T, rig *debugRig) func(text string) {
	t.Helper()
	conn := dialFramed(t, rig.address(debugQuery))
	send := func(text string) {
		t.Helper()
		if err := conn.WriteJSON(map[string]string{"type": "data", "data": b64(text)}); err != nil {
			t.Fatalf("typing into the debug shell: %v", err)
		}
	}
	send("echo ready-$$\n")
	_ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))
	var seen strings.Builder
	for !strings.Contains(seen.String(), "ready-") {
		var f serverFrame
		if err := conn.ReadJSON(&f); err != nil {
			t.Fatalf("the debug shell never answered: %v (output so far %q)", err, seen.String())
		}
		if f.Type == "state" && f.Reason != nil {
			t.Fatalf("the debug session was refused: %+v", f.Reason)
		}
		seen.WriteString(decoded(t, f))
	}
	t.Cleanup(func() { _ = conn.Close() })
	closeIt := func(how string) {
		switch how {
		case "drop":
			// The browser going away: the socket closes under the shell.
			_ = conn.Close()
		default:
			send(how)
		}
	}
	return closeIt
}

// Closing a debug session ends its container's process, even though the
// runtime keeps the shell running when its stream drops: the console's stop
// ends the shell, and the keeper follows it.
func TestClosingADebugSessionEndsItsContainer(t *testing.T) {
	rig, rt := newLifeRig(t)
	closeIt := openShell(t, rig)
	if rt.running() != 1 {
		t.Fatalf("%d containers running during the session, want 1", rt.running())
	}

	closeIt("drop")
	rt.allEnded(t, stopWindow)
	if !rig.log.has("debug container", "stopped") {
		t.Errorf("the stop was not logged: %v", rig.log.lines)
	}
}

// A keeper that starts after the shell has written its pid keeps it: the
// shell is exec-ed as soon as the container is reported running, which can
// be before its sh has read a line. The session's container still ends with
// it, within the stop's bound rather than at the end of the keeper's grace.
func TestAKeeperSlowerThanItsShellStillEndsWithTheSession(t *testing.T) {
	rig, rt := newLifeRig(t)
	rt.lateIn = rig.term.debugDir
	closeIt := openShell(t, rig)
	if rt.running() != 1 {
		t.Fatalf("%d containers running during the session, want 1", rt.running())
	}

	closeIt("drop")
	rt.allEnded(t, stopWindow)
	if !rig.log.has("debug container", "stopped") {
		t.Errorf("the stop was not logged: %v", rig.log.lines)
	}
}

// A second session adds a second container and leaves the first ended: never
// two running, and none once both are closed.
func TestASecondDebugSessionDoesNotLeaveTwoRunning(t *testing.T) {
	rig, rt := newLifeRig(t)
	first := openShell(t, rig)
	first("drop")
	rt.allEnded(t, stopWindow)

	second := openShell(t, rig)
	if got := rt.running(); got != 1 {
		t.Fatalf("%d containers running during the second session, want 1", got)
	}
	if len(rt.keepers) != 2 {
		t.Fatalf("%d containers added over two sessions, want 2", len(rt.keepers))
	}
	second("drop")
	rt.allEnded(t, stopWindow)
}

// A shell that exits takes its container with it, with no stop: the session
// ended on its own, and nothing is left to end.
func TestADebugShellThatExitsEndsItsContainer(t *testing.T) {
	rig, rt := newLifeRig(t)
	closeIt := openShell(t, rig)
	closeIt("exit\n")
	rt.allEnded(t, stopWindow)
	// The shell's exec, and no stop after it.
	deadline := time.Now().Add(stopWindow)
	for time.Now().Before(deadline) && !rig.log.has("debug closed") {
		time.Sleep(20 * time.Millisecond)
	}
	if n := rt.execCount(); n != 1 {
		t.Errorf("%d execs for a shell that exited, want 1 (no stop): %v", n, rt.execs)
	}
}

// A keeper whose shell never says it started (the browser left during the
// pull) ends after its grace rather than staying up with nobody in it.
func TestADebugContainerWithNoShellEndsAfterItsGrace(t *testing.T) {
	rt := newLocalRuntime(t)
	life := debugLife{file: t.TempDir() + "/kt-debug-abcde.shell", grace: 1}
	rt.add(corev1.EphemeralContainer{EphemeralContainerCommon: corev1.EphemeralContainerCommon{
		Name: "kt-debug-abcde", Command: life.container(),
	}})
	rt.allEnded(t, time.Duration(life.grace)*time.Second+endMargin)
}

// The keeper and the stop name the shell by the pid it wrote, never pid 1:
// with a target, pid 1 is the target's own process.
func TestTheDebugCommandsNeverNamePid1(t *testing.T) {
	life := debugLife{file: "/tmp/kt-debug-abcde.shell", grace: 60}
	for _, command := range [][]string{life.container(), life.shell(), life.stop()} {
		script := strings.Join(command, " ")
		for _, bad := range []string{"kill 1", "kill -9 1", "kill -KILL 1", "kill -TERM 1", "kill -- -1", "kill -1"} {
			if strings.Contains(script, bad) {
				t.Errorf("%q contains %q", script, bad)
			}
		}
	}
	if !strings.Contains(strings.Join(life.stop(), " "), `kill -KILL "$p"`) {
		t.Errorf("the stop does not kill the pid it read: %q", life.stop())
	}
}

// The stop and the keeper act only on a pid above 1: a file holding 1, 0, a
// negative number or anything else kills nothing, and the keeper ends rather
// than watching it. `kill` is a function here that says what it was asked.
func TestTheStopAndTheKeeperActOnlyOnAPidAbove1(t *testing.T) {
	newLocalRuntime(t)
	dir := t.TempDir()
	run := func(command []string, content string) string {
		t.Helper()
		file := dir + "/kt-debug-abcde.shell"
		if err := os.WriteFile(file, []byte(content+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		script := `kill() { echo "kill $*"; [ "$1" = -0 ] && return 1; return 0; }
` + command[2]
		out, _ := exec.Command("sh", "-c", script).Output()
		return strings.TrimSpace(string(out))
	}
	life := debugLife{file: dir + "/kt-debug-abcde.shell", grace: 1}
	for _, bad := range []string{"1", "0", "-1", "", "1 2", "abc", "$$"} {
		if got := run(life.stop(), bad); got != "" {
			t.Errorf("the stop on %q ran %q, want nothing", bad, got)
		}
		if got := run(life.container(), bad); got != "" {
			t.Errorf("the keeper on %q ran %q, want it to end", bad, got)
		}
	}
	if got := run(life.stop(), "4242"); got != "kill -KILL 4242" {
		t.Errorf("the stop on 4242 ran %q, want kill -KILL 4242", got)
	}
}

// slowExec is an exec that waits before it runs: a stop on a slow API server.
type slowExec struct {
	remotecommand.Executor
	wait time.Duration
}

func (e slowExec) StreamWithContext(ctx context.Context, opts remotecommand.StreamOptions) error {
	select {
	case <-time.After(e.wait):
	case <-ctx.Done():
		return ctx.Err()
	}
	return e.Executor.StreamWithContext(ctx, opts)
}

// Shutting down waits for a debug container's stop past its usual bound: a
// stop cut short would leave the container running.
func TestShuttingDownWaitsForADebugStop(t *testing.T) {
	rig, rt := newLifeRig(t)
	rig.term.closeWaitFor = 100 * time.Millisecond
	rig.term.openExec = func(_ *rest.Config, target *url.URL) (remotecommand.Executor, error) {
		ex := rt.executor(target)
		if strings.Contains(strings.Join(target.Query()["command"], " "), "kill -KILL") {
			return slowExec{Executor: ex, wait: time.Second}, nil
		}
		return ex, nil
	}
	openShell(t, rig)
	rig.term.Close()
	if !rig.log.has("debug container", "stopped") {
		t.Errorf("Close returned before the stop finished: %v", rig.log.lines)
	}
	rt.allEnded(t, stopWindow)
}
