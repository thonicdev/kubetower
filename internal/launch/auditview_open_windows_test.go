//go:build windows

package launch

import (
	"os"
	"path/filepath"
	"testing"
)

// A generation held open by the audit view does not stop the rotation from
// setting it aside, and the open file still reads what it held.
func TestAGenerationOpenForReadingCanBeSetAside(t *testing.T) {
	path := filepath.Join(t.TempDir(), auditFileName)
	if err := os.WriteFile(path, []byte("held\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := openShared(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := os.Rename(path, path+".1"); err != nil {
		t.Fatalf("a generation open for reading stopped its rename: %v", err)
	}
	raw := make([]byte, 5)
	if n, err := file.Read(raw); err != nil || string(raw[:n]) != "held\n" {
		t.Errorf("the open generation read %q (%v) after its rename, want what it held", raw[:n], err)
	}
}
