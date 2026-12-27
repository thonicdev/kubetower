package cluster

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

// A private directory is one only this account can change: the terminal's work
// root, which holds the kubectl and helm overrides a read-only session runs,
// and the per-context AWS homes, which hold live STS credentials. Both are
// named per user (PerUserDir; the AWS homes in the cache directory first,
// PerUserCacheDir) and read back before use (SecurePrivateDir).
//
// `os.MkdirAll(path, 0o700)` alone is wrong twice on a shared Unix host: /tmp
// is writable by every account, and MkdirAll accepts an existing directory of
// any owner and any mode, so another account could make the path first and
// then plant, replace or read what goes in it.

// PerUserDir names a directory of this account's: on Unix
// $XDG_RUNTIME_DIR/runtimeName when that variable names a usable directory
// (runtimeDir), otherwise tempName-<uid> in os.TempDir. The user id is not a
// security control by itself (a uid is public); it keeps two legitimate
// accounts on one host from contending for one path, so the strict check
// cannot turn into one user denying the other a start-up.
//
// Windows keeps the bare tempName in its temp directory: that is already
// per-account, and os.Getuid returns -1 there.
func PerUserDir(runtimeName, tempName string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(os.TempDir(), tempName)
	}
	uid := os.Getuid()
	if dir := runtimeDir(uid); dir != "" {
		return filepath.Join(dir, runtimeName)
	}
	name := tempName
	if uid >= 0 {
		name = fmt.Sprintf("%s-%d", tempName, uid)
	}
	return filepath.Join(os.TempDir(), name)
}

// PerUserCacheDir is this account's cache directory (os.UserCacheDir:
// $XDG_CACHE_HOME or ~/.cache, ~/Library/Caches, %LocalAppData%) when it is an
// absolute path to a directory that already exists and that no other account
// can change (trustedCacheDir), and "" otherwise.
//
// **Only one that exists**: this names a place, it creates nothing. A
// container whose HOME is not writable has none, and its caller then keeps
// its temporary directory rather than failing on a path it cannot make. What
// is created under it is a private directory of its own, read back like any
// other (SecurePrivateDir).
func PerUserCacheDir() string {
	dir, err := os.UserCacheDir()
	// os.UserCacheDir refuses a relative $XDG_CACHE_HOME, but takes
	// %LocalAppData% as it is written.
	if err != nil || !filepath.IsAbs(dir) {
		return ""
	}
	if trustedCacheDir(dir, os.Getuid()) != nil {
		return ""
	}
	return dir
}

// trustedCacheDir checks that dir is a directory only uid can change, and that
// no other account can move it: it is not a symbolic link, uid owns it, and
// neither group nor others may write to it. Each directory above it, as written
// and once links are resolved, belongs to uid or to root, and one that others
// may write to carries the sticky bit, so only its owner (uid or root) can
// rename what is in it.
//
// **Writing, not reading**: a cache directory is often 0755, and refusing it
// would send most accounts back to the temporary directory. What is put under
// it is a 0700 directory of its own, read back (checkPrivateDir), so nothing
// in it can be read by another account.
//
// Windows checks only that it is a directory and not a link: %LocalAppData% is
// per-account, and there is no owner or mode to read (checkPrivateDir).
func trustedCacheDir(dir string, uid int) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is a symbolic link", dir)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", dir)
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	if err := ownedAndClosed(dir, info, uid, false); err != nil {
		return err
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	for _, start := range []string{filepath.Clean(dir), resolved} {
		for p := filepath.Dir(start); ; p = filepath.Dir(p) {
			up, err := os.Stat(p)
			if err != nil {
				return err
			}
			if err := ownedAndClosed(p, up, uid, true); err != nil {
				return err
			}
			if parent := filepath.Dir(p); parent == p {
				break
			}
		}
	}
	return nil
}

// ownedAndClosed is trustedCacheDir's check of one directory: owned by uid, or
// by root when above is set (a directory above the cache one), and writable by
// group or others only when above is set and it carries the sticky bit.
func ownedAndClosed(path string, info os.FileInfo, uid int, above bool) error {
	owner, ok := fileOwner(info)
	if !ok {
		return fmt.Errorf("%s: its owner could not be read", path)
	}
	if owner != uid && (!above || owner != 0) {
		return fmt.Errorf("%s is owned by user id %d, not by this account (%d)", path, owner, uid)
	}
	if info.Mode().Perm()&0o022 != 0 && (!above || info.Mode()&os.ModeSticky == 0) {
		return fmt.Errorf("%s is mode %#o, so another account can rename what is in it", path, info.Mode().Perm())
	}
	return nil
}

// runtimeDir returns $XDG_RUNTIME_DIR when it can hold a private directory: an
// absolute path to a directory (not a symbolic link) owned by uid, with no
// group or other permission bits. Anything else is "".
func runtimeDir(uid int) string {
	dir := os.Getenv("XDG_RUNTIME_DIR")
	if dir == "" || !filepath.IsAbs(dir) {
		return ""
	}
	if checkPrivateDir(dir, uid) != nil {
		return ""
	}
	return dir
}

// SecurePrivateDir creates path (0700) and then reads it back rather than
// trusting the creation; see checkPrivateDir for what it checks.
func SecurePrivateDir(path string, uid int) error {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return err
	}
	return checkPrivateDir(path, uid)
}

// checkPrivateDir reads an existing path back, checking, in order:
//
//   - that it is not a symbolic link (os.Lstat, so one planted in its place is
//     seen rather than followed);
//   - that it is a directory;
//   - on Unix, that it is owned by uid. The owner of a directory can change its
//     mode, or rename what is in it, at any time after the mode was read, so a
//     directory another account made is refused however its mode reads now;
//   - on Unix, that no other account may write to or read it (no group or
//     other bits).
//
// The owner and mode checks are Unix-only: Go on Windows reports a writable
// directory as 0777 whatever its ACL, and its stat carries no user id, so the
// checks would refuse every start-up or prove nothing; the shared temp
// directory is a Unix exposure. A path that does not exist is an error that
// matches fs.ErrNotExist.
func checkPrivateDir(path string, uid int) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s is a symbolic link, so whatever it points at would be used in its place. Remove it", path)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s exists and is not a directory", path)
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	owner, ok := fileOwner(info)
	if !ok {
		return fmt.Errorf("%s: its owner could not be read, so it may belong to another account", path)
	}
	if owner != uid {
		return fmt.Errorf("%s is owned by user id %d, not by this account (%d), so its owner can change its "+
			"mode or replace what is in it at any time. It was not created by this process. Remove it and start again",
			path, owner, uid)
	}
	if perm := info.Mode().Perm(); perm&0o077 != 0 {
		return fmt.Errorf("%s is mode %#o, so another account on this host can reach into it. "+
			"It was not created by this process. Remove it and start again", path, perm)
	}
	return nil
}

// createNoFollow creates path holding text, failing if anything is already
// there, a symbolic link included: O_EXCL never follows a link at the last
// component, and O_NOFOLLOW says so again where the platform has it.
func createNoFollow(path, text string, perm fs.FileMode) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|oNoFollow, perm)
	if err != nil {
		return err
	}
	_, err = f.WriteString(text)
	return errors.Join(err, f.Close())
}
