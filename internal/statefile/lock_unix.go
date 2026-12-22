//go:build unix

package statefile

import (
	"os"

	sysunix "golang.org/x/sys/unix"
)

// lockFile takes f exclusively, waiting for another process holding it.
func lockFile(f *os.File) error {
	for {
		err := sysunix.Flock(int(f.Fd()), sysunix.LOCK_EX)
		if err != sysunix.EINTR {
			return err
		}
	}
}

// unlockFile lets f go; closing it would as well.
func unlockFile(f *os.File) error { return sysunix.Flock(int(f.Fd()), sysunix.LOCK_UN) }
