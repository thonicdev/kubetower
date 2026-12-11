//go:build windows

package launch

import (
	"os"
	"syscall"
)

// openShared opens a generation of the audit file for reading, sharing its
// deletion as well as its reads and writes. os.Open does not share deletion,
// and Windows then refuses to rename a file that is open: a rotation of the
// audit file that landed while Settings › Audit read it back would fail, and
// the strict file would refuse every later read of `kubetower mcp` until the
// console restarts.
func openShared(name string) (*os.File, error) {
	path, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: name, Err: err}
	}
	h, err := syscall.CreateFile(path, syscall.GENERIC_READ,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: name, Err: err}
	}
	return os.NewFile(uintptr(h), name), nil
}
