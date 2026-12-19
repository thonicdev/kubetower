package updater

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The folder an upgrade moved away from: once nothing runs what it set aside
// there, the set-aside files go, then the folder, and the mark may go. A
// person's own file keeps the folder, and a file still set aside keeps the
// mark; an empty folder named like a set-aside file is the person's.
func TestTheFolderAnUpgradeLeftIsSweptAndNothingElse(t *testing.T) {
	put := func(path string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	left := t.TempDir()
	put(filepath.Join(left, "kubetower.exe.old"))
	put(filepath.Join(left, "kubetower.exe.3.old"))
	if !sweepLeftFolder(left) {
		t.Fatal("nothing is left set aside, yet the mark is kept")
	}
	if _, err := os.Stat(left); !os.IsNotExist(err) {
		t.Fatalf("the emptied folder is still there: %v", err)
	}

	kept := t.TempDir()
	put(filepath.Join(kept, "kubetower.exe.old"))
	put(filepath.Join(kept, "notes.txt"))
	if err := os.Mkdir(filepath.Join(kept, "kubetower.exe.1.old"), 0o700); err != nil {
		t.Fatal(err)
	}
	if !sweepLeftFolder(kept) {
		t.Fatal("a person's file or folder was taken for one set aside")
	}
	for _, name := range []string{"notes.txt", "kubetower.exe.1.old"} {
		if _, err := os.Stat(filepath.Join(kept, name)); err != nil {
			t.Errorf("%s, the person's, is gone: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(kept, "kubetower.exe.old")); !os.IsNotExist(err) {
		t.Errorf("the set-aside file is still there: %v", err)
	}

	// A set-aside file that cannot be removed yet (held, on Windows; a
	// read-only folder here): the folder and the mark stay.
	held := t.TempDir()
	put(filepath.Join(held, "kubetower.exe.2.old"))
	if err := os.Chmod(held, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(held, 0o700) })
	if os.Remove(filepath.Join(held, "kubetower.exe.2.old")) == nil {
		t.Skip("this user removes files from a read-only folder (root?): the held case is UNCHECKED here")
	}
	if sweepLeftFolder(held) {
		t.Error("a set-aside file is still there, yet the mark may go")
	}

	if !sweepLeftFolder("") || !sweepLeftFolder("relative") {
		t.Error("a mark naming no absolute folder is kept")
	}
}

// A folder on a drive that cannot be reached now keeps its mark, and what it
// holds, for a later start; once the drive answers and the folder is gone,
// the mark goes.
func TestAFolderOnADriveNotThereKeepsItsMark(t *testing.T) {
	up := volumeReachable
	t.Cleanup(func() { volumeReachable = up })
	gone := filepath.Join(t.TempDir(), "moved away")
	volumeReachable = func(string) bool { return false }
	if sweepLeftFolder(gone) {
		t.Error("a folder on a drive not there lost its mark")
	}
	volumeReachable = up
	if !sweepLeftFolder(gone) {
		t.Error("a folder that is gone keeps its mark")
	}
}

// The subkey the console sweeps is the one the setup writes
// (packaging/windows/kubetower.nsi, ASIDE_KEY under UNINSTALL_KEY).
func TestTheLeftFoldersKeyIsTheSetups(t *testing.T) {
	script, err := os.ReadFile(filepath.Join("..", "..", "packaging", "windows", "kubetower.nsi"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`!define UNINSTALL_KEY "` + uninstallKey + `"`,
		`!define ASIDE_KEY "${UNINSTALL_KEY}\` + leftFoldersKey + `"`,
	} {
		if !strings.Contains(string(script), want) {
			t.Errorf("the setup has no %s", want)
		}
	}
}
