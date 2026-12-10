package mcpswitch

import (
	"os"
	"path/filepath"
	"testing"
	"time"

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

// When the switch went off is kept across a restart, so a credential revoked
// then stays revoked.
func TestWhenTheSwitchWentOffIsKept(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, nil)
	if !s.OffAt().IsZero() {
		t.Fatalf("a switch never turned off reads off at %v", s.OffAt())
	}
	at := time.Unix(1_800_000_000, 0)
	s.now = func() time.Time { return at }
	if err := s.Set(true); err != nil {
		t.Fatal(err)
	}
	if !s.OffAt().IsZero() {
		t.Fatalf("turning the switch on set its off time to %v", s.OffAt())
	}
	if err := s.Set(false); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(true); err != nil {
		t.Fatal(err)
	}
	if got := New(dir, nil).OffAt(); !got.Equal(at) {
		t.Fatalf("after a restart the switch went off at %v; want %v", got, at)
	}
}
