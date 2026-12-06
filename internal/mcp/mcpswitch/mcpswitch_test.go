package mcpswitch

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/thonicdev/kubetower/internal/statefile"
)

func TestTheSwitchIsOffUntilTurnedOnAndSurvivesARestart(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, nil)
	if s.Enabled() {
		t.Fatal("a fresh switch is on")
	}
	if err := s.Set(true); err != nil {
		t.Fatal(err)
	}
	if !New(dir, nil).Enabled() {
		t.Fatal("on did not survive a restart")
	}
	info, err := os.Stat(filepath.Join(dir, FileName))
	if err != nil || info.Mode().Perm() != statefile.FilePerm {
		t.Fatalf("%v %v", info, err)
	}
	if err := s.Set(false); err != nil {
		t.Fatal(err)
	}
	if New(dir, nil).Enabled() {
		t.Fatal("off did not survive a restart")
	}
}

func TestAnUnreadableFileIsOff(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if New(dir, nil).Enabled() {
		t.Fatal("a damaged file reads as on")
	}
	var none *Store
	if none.Enabled() {
		t.Fatal("a nil store is on")
	}
}
