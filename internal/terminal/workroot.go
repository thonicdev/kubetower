package terminal

import (
	"fmt"
	"os"

	"github.com/thonicdev/kubetower/internal/cluster"
)

// The terminal's work root holds the read-only overrides (the `kubectl` and
// `helm` shims a read-only session's PATH points at, which the fence probe runs
// at start-up), so whoever can write into it chooses what a read-only session
// runs. It also holds every live session's directory, which sweepStale deletes
// from.
//
// So it is a private directory as internal/cluster defines one, the same as the
// per-context AWS homes: named per user (workRoot) and read back before use
// (secureWorkRoot).

// workRoot is the default directory: $XDG_RUNTIME_DIR/kubetower when that
// directory is usable, otherwise kubetower-<uid> in os.TempDir, and the bare
// name in the per-account temp directory on Windows (cluster.PerUserDir).
func workRoot() string {
	return cluster.PerUserDir("kubetower", "kubetower")
}

// secureWorkRoot creates the work root and then reads it back rather than
// trusting the creation: not a symbolic link, a directory, and on Unix owned by
// this account with no group or other bits (cluster.SecurePrivateDir).
func secureWorkRoot(path string) error {
	return secureWorkRootAs(path, os.Getuid())
}

// secureWorkRootAs is secureWorkRoot for the account uid, so a test can ask
// about an owner it cannot create.
func secureWorkRootAs(path string, uid int) error {
	if err := cluster.SecurePrivateDir(path, uid); err != nil {
		return fmt.Errorf("terminal work directory, which holds the kubectl and helm overrides "+
			"a read-only session executes: %w", err)
	}
	return nil
}
