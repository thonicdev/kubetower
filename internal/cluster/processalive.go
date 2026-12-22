package cluster

import (
	"errors"
	"syscall"
)

// invalidParameter is Windows' ERROR_INVALID_PARAMETER, what opening a process
// answers when no process has the pid.
const invalidParameter = syscall.Errno(87)

// saysNoProcess is whether err, from opening a process on Windows, says that
// none has the pid. Any other error does not: access refused is a process that
// may well run, a console started as administrator say. It is here and not
// with its only caller (processalive_windows.go) so that every platform tests it.
func saysNoProcess(err error) bool {
	return errors.Is(err, invalidParameter)
}
