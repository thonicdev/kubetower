package statefile

import (
	"fmt"
	"os"
	"path/filepath"
)

// Lock holds the file at path locked against every other process that locks
// it, waiting for the one that does, until release is called. The file is made
// if it is missing, and stays. The system lets the lock go when the process
// that holds it ends.
//
// Advisory: it binds the processes that call Lock, not a program that opens the
// files it stands for. path is not a state file's name plus a suffix, or Write
// would sweep it as a stranded temporary file.
//
// The error does not wrap ErrNotSaved: nothing was written yet, or refused.
func Lock(path string) (release func(), err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, DirPerm); err != nil {
		return nil, fmt.Errorf("%s cannot be created (%w)", dir, err)
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, FilePerm)
	if err != nil {
		return nil, fmt.Errorf("%s cannot be opened (%w)", path, err)
	}
	if err := lockFile(f); err != nil {
		f.Close()
		return nil, fmt.Errorf("%s cannot be locked (%w)", path, err)
	}
	return func() {
		_ = unlockFile(f)
		f.Close()
	}, nil
}
