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
// (asideNames), once nothing runs them, then dir itself if that leaves it
// empty: never anything else of the person's. It reports whether nothing set
// aside is known to be left in dir, so the mark naming it may go. A dir that
// is not an absolute path names nothing, and its mark may go too; a dir on a
// drive that cannot be reached now (unplugged, a network share down), or a
// file that cannot be read, keeps its mark for a later start.
func sweepLeftFolder(dir string) bool {
	if !filepath.IsAbs(dir) {
		return true
	}
	if !volumeReachable(dir) {
		return false
	}
	if _, err := os.Lstat(dir); err != nil {
		return os.IsNotExist(err)
	}
	exe := filepath.Join(dir, "kubetower.exe")
	sweepAside(exe)
	for _, name := range asideNames(exe) {
		info, err := os.Lstat(name)
		if err == nil && info.Mode().IsRegular() || err != nil && !os.IsNotExist(err) {
			return false
		}
	}
	// Only an empty folder: os.Remove refuses any other.
	_ = os.Remove(dir)
	return true
}

// volumeReachable says whether the root of dir's volume answers: a folder
// reported missing on a drive that is not there is not known to be gone.
var volumeReachable = func(dir string) bool {
	_, err := os.Stat(filepath.VolumeName(dir) + string(filepath.Separator))
	return err == nil
}
