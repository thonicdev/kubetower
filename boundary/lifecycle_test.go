package boundary_test

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/app"
	"go.uber.org/goleak"
	"golang.org/x/crypto/bcrypt"
)

// isolatedConsole prepares the environment app.Run reads - a state directory, a
// kubeconfig whose one context reaches nothing, a password - with every KT_
// variable of the machine running the test unset first, and returns the
// address it will listen on.
func isolatedConsole(t *testing.T) string {
	t.Helper()
	app.Reset()
	t.Cleanup(app.Reset)

	// Not t.TempDir, for the reason TestAnExtensionHandedToRunIsMountedBehindTheGate
	// gives: the log file inside it stays open on Windows.
	state, err := os.MkdirTemp("", "kubetower-lifecycle-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(state) })
	kubeconfig := filepath.Join(state, "kubeconfig")
	writeFile(t, kubeconfig, `apiVersion: v1
kind: Config
clusters:
- name: nowhere
  cluster:
    server: https://127.0.0.1:1
users:
- name: nobody
  user:
    token: not-a-token
contexts:
- name: nowhere
  context: {cluster: nowhere, user: nobody}
current-context: nowhere
`)
	hash, err := bcrypt.GenerateFromPassword([]byte("lifecycle"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}

	for _, kv := range os.Environ() {
		if name, _, ok := strings.Cut(kv, "="); ok && strings.HasPrefix(name, "KT_") {
			t.Setenv(name, "")
			if err := os.Unsetenv(name); err != nil {
				t.Fatal(err)
			}
		}
	}
	addr := freeAddress(t)
	t.Setenv("KT_IN_CONTAINER", "0")
	t.Setenv("KT_STATE_DIR", state)
	t.Setenv("KUBECONFIG", kubeconfig)
	t.Setenv("KT_LISTEN", addr)
	t.Setenv("KT_PASSWORD_HASH", string(hash))
	t.Setenv("KT_SESSION_SECRET", strings.Repeat("s", 32))
	return addr
}

// An address somebody else holds is an error app.Run returns, with the
// sentence that names the way out - never the process ending under the binary
// that embedded the console.
func TestRunOnAPortInUseReturnsAnError(t *testing.T) {
	addr := isolatedConsole(t)
	held, err := net.Listen("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Close() }()

	done := make(chan error, 1)
	go func() {
		done <- app.Run(context.Background(), app.Options{Args: []string{"--no-window", "--unattended"}})
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "cannot listen on "+addr) {
			t.Errorf("app.Run on a port in use returned %v, want the sentence naming %s", err, addr)
		}
	case <-time.After(60 * time.Second):
		t.Fatal("app.Run on a port in use did not return within 60s")
	}
}

// Started, answering, then stopped through its context: app.Run returns nil,
// and nothing it started is still running afterwards - the server, the update
// check, the archive, the forwards, the recorder, single sign-on's discovery.
// Goroutines that were already running before it started are not its own.
func TestRunLeavesNothingRunningOnceItReturns(t *testing.T) {
	before := goleak.IgnoreCurrent()
	addr := isolatedConsole(t)

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	done := make(chan error, 1)
	go func() {
		done <- app.Run(ctx, app.Options{Args: []string{"--no-window", "--unattended"}})
	}()
	waitForConsole(t, "http://"+addr, done)

	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("app.Run returned %v after its context was canceled, want nil", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("app.Run did not return within 15s of its context being canceled")
	}

	goleak.VerifyNone(t, before,
		// The signal relay the os/signal package starts on the first Notify and
		// keeps for the life of the process; it is the runtime's, not Run's.
		goleak.IgnoreTopFunction("os/signal.signal_recv"),
		goleak.IgnoreAnyFunction("os/signal.loop"),
	)
}

// The console marks itself live under the AWS homes as it starts
// (the sweep), and takes the marker back out when app.Run returns: a marker
// left behind, its pid later reused, would hold off every later sweep.
func TestRunTakesItsAWSHomesMarkerOutWhenItReturns(t *testing.T) {
	addr := isolatedConsole(t)
	// A cache directory under one others may change is refused, so the root
	// is made where none is above it: the temporary root, or /tmp (sticky)
	// when the temporary root sits under a directory open to the group.
	parent := ""
	if open := openAbove(os.TempDir()); open != "" && runtime.GOOS != "windows" {
		if other := openAbove("/tmp/x"); other != "" {
			t.Fatalf("the temporary root is under %s and /tmp under %s, which others can change: no cache directory can be made", open, other)
		}
		parent = "/tmp"
	}
	root, err := os.MkdirTemp(parent, "kubetower-cache-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	t.Setenv("XDG_CACHE_HOME", root)
	t.Setenv("LocalAppData", root)
	if runtime.GOOS == "darwin" {
		t.Setenv("HOME", root)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	// The base exists before the start, as it does once any AWS home was
	// built: the sweep reads it and writes the marker.
	base := filepath.Join(cache, "kubetower", "aws")
	if err := os.MkdirAll(base, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{cache, filepath.Dir(base), base} {
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	marker := filepath.Join(base, ".live-"+strconv.Itoa(os.Getpid()))

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	done := make(chan error, 1)
	go func() {
		done <- app.Run(ctx, app.Options{Args: []string{"--no-window", "--unattended"}})
	}()
	waitForConsole(t, "http://"+addr, done)
	if _, err := os.Lstat(marker); err != nil {
		t.Fatalf("the running console wrote no marker under %s (%v)", base, err)
	}

	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("app.Run returned %v after its context was canceled, want nil", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("app.Run did not return within 15s of its context being canceled")
	}
	if _, err := os.Lstat(marker); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("after app.Run returned, its marker %s is still there (%v)", marker, err)
	}
}

// openAbove is the first directory from dir up that the group or others may
// write to without the sticky bit, or "" when there is none (and on Windows).
func openAbove(dir string) string {
	if runtime.GOOS == "windows" {
		return ""
	}
	for p := filepath.Clean(dir); ; p = filepath.Dir(p) {
		if info, err := os.Stat(p); err == nil && info.Mode().Perm()&0o022 != 0 && info.Mode()&os.ModeSticky == 0 {
			return p
		}
		if filepath.Dir(p) == p {
			return ""
		}
	}
}
