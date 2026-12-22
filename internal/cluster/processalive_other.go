//go:build !windows

package cluster

import (
	"errors"
	"os"
	"syscall"
)

// processAlive is whether pid names a running process. In doubt, yes: a
// marker kept for a process that is gone only skips one sweep.
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = p.Signal(syscall.Signal(0))
	return err == nil || errors.Is(err, syscall.EPERM)
}
