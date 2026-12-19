package runtimeinspect

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A helper process, not a test: started by the test below, it makes itself
// non-dumpable and waits to be killed.
func TestNonDumpableProcess(t *testing.T) {
	if os.Getenv("KUBETOWER_NONDUMPABLE") != "1" {
		t.Skip("a helper the next test starts")
	}
	const prSetDumpable = 4
	if _, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, prSetDumpable, 0, 0); errno != 0 {
		os.Exit(3)
	}
	time.Sleep(time.Minute)
	os.Exit(0)
}

// A non-dumpable process's mappings pass access(2) and refuse an open: the
// guard says it could not read them, so the attach asks for a tool container
// rather than answering that no JVM runs there.
func TestUnreadableMappingsAreNotNoJVM(t *testing.T) {
	needSh(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestNonDumpableProcess$")
	cmd.Env = append(os.Environ(), "KUBETOWER_NONDUMPABLE=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	maps := "/proc/" + strconv.Itoa(cmd.Process.Pid) + "/maps"
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		f, err := os.Open(maps)
		if err != nil {
			break
		}
		_ = f.Close()
		if time.Now().After(deadline) {
			t.Skip("the helper never became non-dumpable")
		}
	}
	out, code := runScript(t, attachGuardScript, strconv.Itoa(cmd.Process.Pid), "")
	if code != 0 || strings.Contains(out, "\nmaps\n") || strings.Contains(out, "\nflags\n") {
		t.Fatalf("the guard, exit %d, printed:\n%s", code, out)
	}
	if _, err := decideWay(parseGuard([]byte(out)), true, true); asAttachProblem(err) == nil || asAttachProblem(err).code == CodeNoJVM {
		t.Errorf("decided %v", err)
	}
}
