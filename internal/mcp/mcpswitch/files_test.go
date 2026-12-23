package mcpswitch

// What the switch keeps when one of its files is unreadable, damaged or lost.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/statefile"
)

// Turned off while its file can be neither read nor replaced, the switch stays
// off once an earlier file is back, whatever was tried in between, and follows
// the next one set.
func TestTurnedOffOverAnUnreadableFileItStaysOff(t *testing.T) {
	for name, back := range map[string]string{
		"never off": `{"enabled":true}`, "off before": `{"enabled":true,"offAt":1799999000}`,
		"another write": `{"enabled":true,"offAt":1799999000,"write":"A"}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			unblock := blocked(t, dir, FileName)
			s := console(dir, sharedAt)
			if err := s.Set(false); !errors.Is(err, statefile.ErrNotSaved) {
				t.Fatalf("turned off: %v, want %v", err, statefile.ErrNotSaved)
			}
			if err := s.Set(true); err == nil {
				t.Fatal("turned on over a file that cannot be replaced")
			}
			unblock()
			written(t, dir, back, time.Now())
			for range 2 {
				if s.Enabled() || !s.OffAt().Equal(sharedAt) {
					t.Errorf("on %v, off at %v, want off since %v", s.Enabled(), s.OffAt(), sharedAt)
				}
			}
			other := console(dir, sharedAt.Add(time.Minute))
			for _, next := range []bool{true, false, true} {
				set(t, other, next)
				if s.Enabled() != next {
					t.Errorf("set %v by another console: on %v", next, s.Enabled())
				}
			}
		})
	}
}

// A file put back that holds a later switch-off than the one made here is
// followed.
func TestALaterSwitchIsFollowedOverOneNotSaved(t *testing.T) {
	dir := t.TempDir()
	unblock := blocked(t, dir, FileName)
	s := console(dir, sharedAt)
	if err := s.Set(false); !errors.Is(err, statefile.ErrNotSaved) {
		t.Fatalf("turned off: %v, want %v", err, statefile.ErrNotSaved)
	}
	unblock()
	written(t, dir, `{"enabled":true,"offAt":1800000060}`, time.Now())
	if want := sharedAt.Add(time.Minute); !s.Enabled() || !s.OffAt().Equal(want) {
		t.Errorf("on %v, off at %v, want on, off at %v", s.Enabled(), s.OffAt(), want)
	}
}

// Turned on by another console over a file still damaged, the switch is followed
// in the second of a switch-off made here and not saved, and with that console's
// clock behind.
func TestASwitchTurnedOnElsewhereIsFollowedWhateverItsClock(t *testing.T) {
	for _, step := range []time.Duration{0, 500 * time.Millisecond, time.Second, -time.Hour, time.Hour} {
		dir := t.TempDir()
		unblock := blocked(t, dir, FileName)
		s := console(dir, sharedAt)
		if err := s.Set(false); !errors.Is(err, statefile.ErrNotSaved) {
			t.Fatalf("turned off: %v, want %v", err, statefile.ErrNotSaved)
		}
		unblock()
		written(t, dir, `{"enabled":`, time.Now())
		if s.Enabled() {
			t.Fatal("on over a damaged file")
		}
		set(t, console(dir, sharedAt.Add(step)), true)
		if !s.Enabled() {
			t.Errorf("a clock %v apart: off, want on as the other console set it", step)
		}
	}
}

// The latest second, when it could not be written, is written by the next act,
// whatever the act.
func TestASecondThatWasNotKeptIsKeptByTheNextAct(t *testing.T) {
	for name, act := range map[string]func(*Store) error{
		"on":      func(s *Store) error { return s.Set(true) },
		"off":     func(s *Store) error { return s.Set(false) },
		"session": func(s *Store) error { s.Issue(sharedAt.Add(-time.Hour)); return nil },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			s := console(dir, sharedAt)
			set(t, s, false)
			set(t, s, true)
			unblock := blocked(t, dir, IssuedFileName)
			if name == "session" {
				s.Issue(sharedAt.Add(time.Minute))
			} else {
				set(t, s, false)
			}
			unblock()
			want := s.lastIssued
			if err := act(s); err != nil {
				t.Fatal(err)
			}
			next := console(dir, sharedAt)
			next.readIssued()
			if next.lastIssued.Before(want) {
				t.Errorf("the directory holds %v, want %v or later", next.lastIssued, want)
			}
		})
	}
}

// No session is stamped past the last second a switch-off can have.
func TestNoSessionIsStampedPastTheLastSecond(t *testing.T) {
	for off, opens := range map[string]bool{"253402300799": false, "253402300798": true} {
		dir := t.TempDir()
		written(t, dir, `{"enabled":true,"offAt":`+off+`}`, time.Now())
		s := console(dir, sharedAt)
		stamp, ok := s.Issue(sharedAt)
		if ok != opens {
			t.Errorf("off at %s: stamped %v, want %v", off, ok, opens)
		}
		set(t, s, false)
		if ok && s.OffAt().Before(stamp) {
			t.Errorf("off at %v, before the session stamped %v", s.OffAt(), stamp)
		}
	}
}

// A switch saved here ends a switch-off that was not: the next one set by another
// console is followed.
func TestASavedSwitchEndsOneThatWasNot(t *testing.T) {
	dir := t.TempDir()
	unblock := blocked(t, dir, FileName)
	s := console(dir, sharedAt)
	if err := s.Set(false); !errors.Is(err, statefile.ErrNotSaved) {
		t.Fatalf("turned off: %v, want %v", err, statefile.ErrNotSaved)
	}
	unblock()
	set(t, s, true)
	set(t, console(dir, sharedAt), true)
	if !s.Enabled() {
		t.Error("off after two consoles turned it on")
	}
}

// Turning the switch on keeps the latest second there is, that of a session
// stamped after the last switch-off.
func TestTurningOnKeepsTheLatestSecond(t *testing.T) {
	dir := t.TempDir()
	one := console(dir, sharedAt)
	set(t, one, false)
	set(t, one, true)
	stamp, ok := one.Issue(sharedAt.Add(time.Hour))
	if !ok {
		t.Fatal("no session stamped")
	}
	set(t, console(dir, sharedAt), true)
	next := console(dir, sharedAt)
	set(t, next, false)
	if next.OffAt().Before(stamp) {
		t.Errorf("off at %v, before a session stamped %v", next.OffAt(), stamp)
	}
}

// The second of the last switch-off is kept apart from the switch's file: that
// file lost, the switch turned on again is dated from then on.
func TestTheLastSwitchOffOutlivesTheSwitchsFile(t *testing.T) {
	for name, acts := range map[string][]bool{"off": {false}, "off and on": {false, true}, "on, once off": {true}} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			before := sharedAt
			if len(acts) == 1 && acts[0] {
				before = sharedAt.Add(-time.Hour)
				written(t, dir, `{"enabled":false,"offAt":1799996400}`, time.Now())
			} else {
				written(t, dir, `{"enabled":true}`, time.Now())
			}
			one := console(dir, sharedAt)
			for _, on := range acts {
				set(t, one, on)
			}
			if err := os.Remove(filepath.Join(dir, FileName)); err != nil {
				t.Fatal(err)
			}
			two := console(dir, sharedAt.Add(-2*time.Hour))
			set(t, two, true)
			if !two.Enabled() || two.OffAt().Before(before) {
				t.Errorf("on %v, off at %v, want on, off at %v or later", two.Enabled(), two.OffAt(), before)
			}
		})
	}
}

// A second kept that is no date is not taken for one, and the log says so; the
// latest date there is still leaves a switch that can be turned on.
func TestTheSwitchTurnsOnAgainWhateverSecondWasKept(t *testing.T) {
	for kept, says := range map[string]int{
		`{"issuedAt":253402300800}`: 1, `{"issuedAt":300000000000}`: 1, `{"issuedAt":-1}`: 1,
		`{"issuedAt":253402300799}`: 0,
	} {
		t.Run(kept, func(t *testing.T) {
			dir := t.TempDir()
			written(t, dir, `{"enabled":true}`, time.Now())
			if err := os.WriteFile(filepath.Join(dir, IssuedFileName), []byte(kept), 0o600); err != nil {
				t.Fatal(err)
			}
			s, said := heard(dir)
			for range 2 {
				set(t, s, false)
				set(t, s, true)
				if !s.Enabled() || !New(dir, nil).Enabled() {
					t.Errorf("on %v, in a new console %v, want on in both", s.Enabled(), New(dir, nil).Enabled())
				}
			}
			if len(*said) != says || says == 1 && !strings.Contains((*said)[0], IssuedFileName) {
				t.Errorf("said %q, want %d line(s) on %s", *said, says, IssuedFileName)
			}
		})
	}
}

// Two writes of one same switch differ, and a console reads the second even
// where the file's time and size are those of the first, on a file system whose
// clock is behind too.
func TestASwitchSetAgainIsReadOnTheSameTimeAndSize(t *testing.T) {
	dir := t.TempDir()
	path, old := filepath.Join(dir, FileName), sharedAt.Add(-24*365*10*time.Hour)
	write := func(on bool) string {
		t.Helper()
		set(t, console(dir, sharedAt), on)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	first := write(true)
	s := console(dir, sharedAt)
	unread := s.seen
	second := write(true)
	if first == second || len(first) != len(second) {
		t.Fatalf("wrote %s then %s, want two texts of one length", first, second)
	}
	if !s.Enabled() || string(s.seen) == string(unread) {
		t.Errorf("on %v, still at %s, want on, read again", s.Enabled(), s.seen)
	}
}
