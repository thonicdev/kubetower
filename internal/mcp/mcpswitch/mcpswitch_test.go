package mcpswitch

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

// The latest stamp outlives a restart and a clock set back: a sign-in then saves
// no earlier one over it, and a switch-off is no earlier than it. A sign-in
// never writes the switch's file, and none is stamped while the switch is off.
func TestTheLatestStampOutlivesARestartAndAClockSetBack(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, nil)
	if err := s.Set(true); err != nil {
		t.Fatal(err)
	}
	saved := func() string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, FileName))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	before := saved()
	at := time.Unix(1_800_000_000, 0)
	latest, ok := s.Issue(at.Add(time.Hour))
	if !ok || !latest.Equal(at.Add(time.Hour)) {
		t.Fatalf("stamped %v (%v), want %v", latest, ok, at.Add(time.Hour))
	}
	s = New(dir, nil)
	if stamp, ok := s.Issue(at); !ok || !stamp.Equal(at) {
		t.Fatalf("after a restart, with the clock set back, stamped %v (%v), want %v", stamp, ok, at)
	}
	if after := saved(); after != before {
		t.Fatalf("a sign-in wrote the switch: %s, was %s", after, before)
	}
	s = New(dir, nil)
	s.Now = func() time.Time { return at.Add(time.Minute) }
	if err := s.Set(false); err != nil {
		t.Fatal(err)
	}
	if s.OffAt().Before(latest) {
		t.Fatalf("the switch went off at %v, before a session stamped %v", s.OffAt(), latest)
	}
	var none *Store
	for _, off := range []*Store{s, none} {
		if stamp, ok := off.Issue(at); ok || !stamp.IsZero() {
			t.Fatalf("a switch that is off stamped %v", stamp)
		}
	}
}

// A damaged file of stamps costs neither the switch nor the sign-in.
func TestADamagedFileOfStampsIsReplaced(t *testing.T) {
	dir := t.TempDir()
	s := New(dir, nil)
	if err := s.Set(true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, IssuedFileName), []byte("{not json"), 0o600); err != nil {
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

// Sign-ins and switch-offs at once: under -race, each is one step, and the last
// switch-off is no earlier than any stamp.
func TestSignInsAndSwitchOffsAtOnce(t *testing.T) {
	s := New("", nil)
	at := time.Unix(1_800_000_000, 0)
	s.Now = func() time.Time { return at }
	if err := s.Set(true); err != nil {
		t.Fatal(err)
	}
	const each = 200
	stamps := make([][]time.Time, 4)
	var wg sync.WaitGroup
	for i := range stamps {
		wg.Go(func() {
			for n := range each {
				if stamp, ok := s.Issue(at.Add(time.Duration(n) * time.Second)); ok {
					stamps[i] = append(stamps[i], stamp)
				}
			}
		})
	}
	wg.Go(func() {
		for range each {
			_, _ = s.Set(false), s.Set(true)
		}
	})
	wg.Wait()
	if err := s.Set(false); err != nil {
		t.Fatal(err)
	}
	for _, some := range stamps {
		for _, stamp := range some {
			if s.OffAt().Before(stamp) {
				t.Fatalf("the switch went off at %v, before a session stamped %v", s.OffAt(), stamp)
			}
		}
	}
}

// The stamps' file failing is said once, and does not silence the switch's own
// failure; one that works again arms its own complaint again.
func TestEachFileHasItsOwnComplaint(t *testing.T) {
	dir := t.TempDir()
	var said []string
	s := New(dir, func(format string, args ...any) { said = append(said, fmt.Sprintf(format, args...)) })
	if err := s.Set(true); err != nil {
		t.Fatal(err)
	}
	// A directory in a file's place can be neither read nor written over.
	block := func(name string) {
		t.Helper()
		if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dir, name, "full"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Unix(1_800_000_000, 0)
	issue := func() {
		t.Helper()
		at = at.Add(time.Minute)
		if _, ok := s.Issue(at); !ok {
			t.Fatal("no session stamped")
		}
	}

	block(IssuedFileName)
	issue()
	issue()
	if len(said) != 1 || !strings.Contains(said[0], IssuedFileName) {
		t.Fatalf("two sign-ins whose stamp was not saved said %q, want one line on it", said)
	}
	block(FileName)
	for range 2 {
		if err := s.Set(true); err == nil {
			t.Fatal("the switch was saved over a directory")
		}
	}
	if len(said) != 3 || !strings.Contains(said[2], "neither read nor replaced") {
		t.Fatalf("two failed writes of the switch after that said %q, want its read and its write, once each", said)
	}
	for _, name := range []string{IssuedFileName, FileName} {
		if err := os.RemoveAll(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Set(true); err != nil {
		t.Fatal(err)
	}
	said = said[:3]
	issue()
	block(IssuedFileName)
	issue()
	if len(said) != 4 || !strings.Contains(said[3], IssuedFileName) {
		t.Fatalf("a stamp not saved again after one that was said %q, want one line more on it", said)
	}
}
