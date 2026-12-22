//go:build windows

package cluster

import "golang.org/x/sys/windows"

// processAlive is whether pid names a running process. In doubt, yes: a
// marker kept for a process that is gone only skips one sweep.
//
// A process that has exited can still be opened while anything holds a handle
// on it, so opening it proves nothing: its handle is signalled once it has
// exited, and that is what is asked, without waiting. One that cannot be opened
// is gone only when the error says so (saysNoProcess).
func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return !saysNoProcess(err)
	}
	defer func() { _ = windows.CloseHandle(h) }()
	event, err := windows.WaitForSingleObject(h, 0)
	return err != nil || event != windows.WAIT_OBJECT_0
}
