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
	s.Now = func() time.Time { return at }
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
	s.Now = func() time.Time { return at }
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

// Two consoles on one state directory, and a clock set back: a switch-off in
// one is at the latest second a session was stamped in either, and a sign-in
// writes nothing over the switch the other one saved.
func TestASwitchOffIsNoEarlierThanASessionStampedByAnotherConsole(t *testing.T) {
	dir := t.TempDir()
	one := New(dir, nil)
	if err := one.Set(true); err != nil {
		t.Fatal(err)
	}
	two := New(dir, nil)
	at := time.Unix(1_800_000_000, 0)
	one.Now = func() time.Time { return at.Add(-time.Hour) }

	stamp, ok := two.Issue(at)
	if !ok || !stamp.Equal(at) {
		t.Fatalf("stamped %v (%v), want %v", stamp, ok, at)
	}
	if err := one.Set(false); err != nil {
		t.Fatal(err)
	}
	if got := one.OffAt(); got.Before(stamp) {
		t.Fatalf("the switch went off at %v, before a session stamped %v", got, stamp)
	}
	if _, ok := two.Issue(at.Add(time.Minute)); !ok {
		t.Fatal("the other console reads its own switch as off")
	}
	if s := New(dir, nil); s.Enabled() || !s.OffAt().Equal(one.OffAt()) {
		t.Fatalf("a sign-in wrote the switch back: on %v, off at %v", s.Enabled(), s.OffAt())
	}
	// Turned off, or absent, no session is stamped.
	var none *Store
	for _, s := range []*Store{one, none} {
		if stamp, ok := s.Issue(at); ok || !stamp.IsZero() {
			t.Fatalf("a switch that is off stamped %v", stamp)
		}
	}
}

// A damaged file of stamps costs neither the switch nor the sign-in.
func TestADamagedFileOfStampsIsReplaced(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, IssuedFileName), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := New(dir, nil)
	if err := s.Set(true); err != nil {
		t.Fatal(err)
	}
	at := time.Unix(1_800_000_000, 0)
	if stamp, ok := s.Issue(at); !ok || !stamp.Equal(at) {
		t.Fatalf("stamped %v (%v), want %v", stamp, ok, at)
	}
	next := New(dir, nil)
	next.Now = func() time.Time { return at.Add(-time.Hour) }
	if err := next.Set(false); err != nil {
		t.Fatal(err)
	}
	if !next.OffAt().Equal(at) {
		t.Fatalf("after a restart the switch went off at %v, want %v", next.OffAt(), at)
	}
}
