//go:build !windows

package launch

import "os"

// openShared opens a generation of the audit file for reading. Off Windows an
// open file never stops a rename, so the rotation can set the file aside while
// it is read.
func openShared(name string) (*os.File, error) { return os.Open(name) }
