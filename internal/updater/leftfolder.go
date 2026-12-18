package updater

import (
	"os"
	"path/filepath"
)

// leftFoldersKey is the subkey, under the setup's Apps & features key, whose
// values name the folders upgrades moved away from while their executable
// was held (packaging/windows/kubetower.nsi, ASIDE_KEY), one value each: the
// executable was set aside there, so the folder could not be removed.
const leftFoldersKey = "AsideIn"

// sweepLeftFolder removes from dir the executables an upgrade set aside there
// (asideNames), once nothing runs them, then dir itself if that leaves it
// empty: never anything else of the person's. It reports whether nothing set
// aside is left in dir, so the mark naming it may go. A dir that is not an
// absolute path names nothing, and its mark may go too.
func sweepLeftFolder(dir string) bool {
	if !filepath.IsAbs(dir) {
		return true
	}
	exe := filepath.Join(dir, "kubetower.exe")
	sweepAside(exe)
	for _, name := range asideNames(exe) {
		if info, err := os.Lstat(name); err == nil && info.Mode().IsRegular() {
			return false
		}
	}
	// Only an empty folder: os.Remove refuses any other.
	_ = os.Remove(dir)
	return true
}
