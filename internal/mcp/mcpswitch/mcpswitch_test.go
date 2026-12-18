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

// Each switch-off is a whole second past the one before, in the same second
// and with the clock set back, and that is what is kept across a restart.
func TestEachSwitchOffIsASecondPastThePrevious(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, nil)
	at := time.Unix(1_800_000_000, 300_000_000)
	s.now = func() time.Time { return at }
	off := func() time.Time {
		t.Helper()
		if err := s.Set(false); err != nil {
			t.Fatal(err)
		}
		if err := s.Set(true); err != nil {
			t.Fatal(err)
		}
		return s.OffAt()
	}
	if got := off(); !got.Equal(at) {
		t.Fatalf("the first switch-off is at %v, want %v", got, at)
	}
	if got, want := off(), time.Unix(1_800_000_001, 0); !got.Equal(want) {
		t.Fatalf("a switch-off in the same second is at %v, want %v", got, want)
	}
	at = time.Unix(1_800_000_000-3600, 0) // the clock set back an hour
	if got, want := off(), time.Unix(1_800_000_002, 0); !got.Equal(want) {
		t.Fatalf("a switch-off after the clock went back is at %v, want %v", got, want)
	}
	at = time.Unix(1_800_000_100, 500_000_000)
	if got := off(); !got.Equal(at) {
		t.Fatalf("a switch-off well after the last one is at %v, want %v", got, at)
	}
	if got := New(dir, nil).OffAt(); !got.Equal(time.Unix(1_800_000_100, 0)) {
		t.Fatalf("after a restart the switch went off at %v", got)
	}
}
