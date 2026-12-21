package updater

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/updater/updatertest"
)

// The folder an upgrade moved away from: once nothing runs what it set aside
// there, the set-aside files go, then the folder, and the mark may go. A
// person's own file keeps the folder, and a file still set aside keeps the
// mark; an empty folder named like a set-aside file is the person's.
func TestTheFolderAnUpgradeLeftIsSweptAndNothingElse(t *testing.T) {
	kubetower := updatertest.KubeTower(t, "windows")
	put := func(path string) {
		t.Helper()
		content := kubetower
		if !strings.HasSuffix(path, ".old") {
			content = []byte("x")
		}
		if err := os.WriteFile(path, content, 0o600); err != nil {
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

	// A person's own file at a set-aside name stays, with its folder, and is
	// not waited for: the mark goes.
	named := t.TempDir()
	notes := filepath.Join(named, "kubetower.exe.old")
	if err := os.WriteFile(notes, []byte("my notes"), 0o600); err != nil {
		t.Fatal(err)
	}
	put(filepath.Join(named, "kubetower.exe.1.old"))
	if !sweepLeftFolder(named) {
		t.Error("a person's file keeps the mark")
	}
	if got, err := os.ReadFile(notes); err != nil || string(got) != "my notes" {
		t.Errorf("the person's file: %q, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(named, "kubetower.exe.1.old")); !os.IsNotExist(err) {
		t.Errorf("the executable set aside beside it is still there: %v", err)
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

// A mark whose path is now a file, or lies under one, names no folder any
// more: the mark goes, on every platform, and the file stays.
func TestAMarkOnAPathThatIsNowAFileGoes(t *testing.T) {
	file := filepath.Join(t.TempDir(), "KubeTower")
	if err := os.WriteFile(file, []byte("a person's"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{file, filepath.Join(file, "under")} {
		if !sweepLeftFolder(dir) {
			t.Errorf("the mark on %s is kept", dir)
		}
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != "a person's" {
		t.Errorf("the file: %q, %v", got, err)
	}
}

// A set-aside file that cannot be read may be KubeTower's: the mark stays for
// a later start.
func TestASetAsideFileThatCannotBeReadKeepsTheMark(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "kubetower.exe.old")
	if err := os.WriteFile(path, []byte("x"), 0o200); err != nil {
		t.Fatal(err)
	}
	if f, err := os.Open(path); err == nil {
		_ = f.Close()
		t.Skip("this user reads a file with no read permission (Windows, or root): UNCHECKED here")
	}
	if sweepLeftFolder(dir) {
		t.Error("a file nobody could read lost its mark")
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
