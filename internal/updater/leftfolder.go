package updater

import (
	"os"
	"path/filepath"
)

// uninstallKey is the setup's Apps & features key (kubetower.nsi, UNINSTALL_KEY).
const uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\KubeTower`

// leftFoldersKey is the subkey, under the setup's Apps & features key, whose
// values name the folders upgrades moved away from while their executable
// was held (packaging/windows/kubetower.nsi, ASIDE_KEY), one value each: the
// executable was set aside there, so the folder could not be removed.
const leftFoldersKey = "AsideIn"

// sweepLeftFolder removes from dir the executables an upgrade set aside there
// (AsideNames), once nothing runs them, then dir itself if that leaves it
// empty: never anything else of the person's, a file at dir included. It
// reports whether nothing set aside is known to be left in dir, so the mark
// naming it may go. A dir that is not an absolute path names nothing, and its
// mark may go too; a dir on a drive that cannot be reached now (unplugged, a
// network share down), or a file that cannot be read, keeps its mark for a
// later start.
func sweepLeftFolder(dir string) bool {
	if !filepath.IsAbs(dir) {
		return true
	}
	if !volumeReachable(dir) {
		return false
	}
	at, err := os.Lstat(dir)
	if err != nil {
		return NotThere(err)
	}
	exe := filepath.Join(dir, "kubetower.exe")
	SweepAside(exe)
	for _, name := range AsideNames(exe) {
		// Still there and KubeTower's, so held; or not read, so not known.
		if ours, err := isKubeTower(name); ours || err != nil && !NotThere(err) {
			return false
		}
	}
	// Only an empty folder: os.Remove refuses one that holds anything, but
	// takes a file, or a link to a folder.
	if at.IsDir() {
		_ = os.Remove(dir)
	}
	return true
}

// volumeReachable says whether the root of dir's volume answers: a folder
// reported missing on a drive that is not there is not known to be gone.
var volumeReachable = func(dir string) bool {
	_, err := os.Stat(filepath.VolumeName(dir) + string(filepath.Separator))
	return err == nil
}
