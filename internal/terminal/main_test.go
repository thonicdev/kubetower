package terminal

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/thonicdev/kubetower/internal/statefile"
)

// TestMain points the temporary directory - and with it workRoot(), which New
// uses when a test gives no WorkRoot - at a directory of this run's own.
//
// New sweeps its work root (sweepSessions), and nineteen New calls in this
// package give none, so every run would otherwise sweep the developer's real
// %TEMP%\kubetower or $TMPDIR/kubetower-<uid> - the root a running KubeTower's
// open sessions are in. Here a test can only ever sweep a
// root this run made, which it removes at the end.
//
// The state directory goes under that root too. New keeps the node shell's
// image in nodeshell.json there (Options.StateDir, else statefile.Dir()), and
// a test that gives no StateDir would otherwise write ~/.kubetower of whoever
// runs the tests. The home is this run's too, for the same reason (below).
func TestMain(m *testing.M) {
	root, err := os.MkdirTemp("", "kubetower-terminal-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "making the test's temporary root:", err)
		os.Exit(1)
	}
	if err := os.Chmod(root, 0o700); err != nil {
		fmt.Fprintln(os.Stderr, "securing the test's temporary root:", err)
		os.Exit(1)
	}
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		_ = os.Setenv(name, root)
	}
	_ = os.Setenv(statefile.EnvDir, filepath.Join(root, "state"))
	// The home goes there as well: where a claude binary is on the PATH, New
	// prepares Claude Code's config (.claude.json, its config directory) in the
	// home, and that would be the developer's own.
	home := filepath.Join(root, "home")
	if err := os.Mkdir(home, 0o700); err != nil {
		fmt.Fprintln(os.Stderr, "making the test's home:", err)
		os.Exit(1)
	}
	for _, name := range []string{"HOME", "USERPROFILE"} {
		_ = os.Setenv(name, home)
	}
	for _, name := range []string{"CLAUDE_CONFIG_DIR", "XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME"} {
		_ = os.Unsetenv(name)
	}
	// workRoot prefers $XDG_RUNTIME_DIR, which would be the developer's own.
	_ = os.Unsetenv("XDG_RUNTIME_DIR")
	// The AWS homes' base is in the cache directory (cluster.PerUserCacheDir),
	// which every cluster.NewManager here would otherwise name as the
	// developer's own.
	_ = os.Setenv("XDG_CACHE_HOME", root)
	_ = os.Setenv("LocalAppData", root)
	code := m.Run()
	_ = os.RemoveAll(root)
	os.Exit(code)
}
