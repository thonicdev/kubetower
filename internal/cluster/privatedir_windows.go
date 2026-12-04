//go:build windows

package cluster

import "os"

// oNoFollow has no flag on Windows; O_EXCL there is CREATE_NEW, which fails on
// any existing entry, a link included.
const oNoFollow = 0

// fileOwner has no user id to read on Windows: ownership there is a security
// descriptor, and the per-user directories sit in the per-account temp
// directory.
func fileOwner(os.FileInfo) (uid int, ok bool) { return 0, false }
