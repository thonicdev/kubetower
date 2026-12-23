package mcpswitch

// What the switch keeps when one of its files is unreadable, damaged or lost.

import (
	"encoding/json"
	"errors"
	"fmt"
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

// issued is what dir's file of dates holds.
func issued(t *testing.T, dir string) persistedIssued {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, IssuedFileName))
	if err != nil {
		t.Fatal(err)
	}
	var file persistedIssued
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	return file
}

// The last switch-off is kept with the latest stamp, and a stamp keeps it.
func TestTheLastSwitchOffIsKeptWithTheLatestStamp(t *testing.T) {
	dir := t.TempDir()
	s := console(dir, sharedAt)
	set(t, s, true)
	set(t, s, false)
	off := s.OffAt().Unix()
	if got := issued(t, dir); got.OffAt != off || got.IssuedAt != off {
		t.Errorf("turned off: %+v, want both at %d", got, off)
	}
	set(t, s, true)
	stamp, ok := s.Issue(sharedAt.Add(time.Minute))
	if got := issued(t, dir); !ok || got.OffAt != off || got.IssuedAt != stamp.Unix() {
		t.Errorf("stamped %v: %+v, want off at %d, issued at %d", ok, got, off, stamp.Unix())
	}
}

// Files that say nothing of it, an earlier version's, are followed as they are.
func TestDatesWithNoSwitchOffAreFollowed(t *testing.T) {
	for _, on := range []bool{true, false} {
		dir := t.TempDir()
		written(t, dir, fmt.Sprintf(`{"enabled":%t,"offAt":100}`, on), time.Now())
		if err := os.WriteFile(filepath.Join(dir, IssuedFileName), []byte(`{"issuedAt":5000}`), 0o600); err != nil {
			t.Fatal(err)
		}
		if s := console(dir, sharedAt); s.Enabled() != on || s.OffAt().Unix() != 100 {
			t.Errorf("on %t, off at %v, want on %t, off at 100", s.Enabled(), s.OffAt(), on)
		}
	}
}

// A switch-off whose date cannot be kept there is made and saved all the same,
// and the next act keeps it.
func TestASwitchOffIsMadeWhereItsDateCannotBeKept(t *testing.T) {
	dir := t.TempDir()
	s := console(dir, sharedAt)
	set(t, s, true)
	unblock := blocked(t, dir, IssuedFileName)
	set(t, s, false)
	for name, c := range map[string]*Store{"running": s, "new": console(dir, sharedAt)} {
		if c.Enabled() || !c.OffAt().Equal(sharedAt) {
			t.Errorf("%s: on %t, off at %v, want off at %v", name, c.Enabled(), c.OffAt(), sharedAt)
		}
	}
	unblock()
	set(t, s, true)
	if got := issued(t, dir); got.OffAt != sharedAt.Unix() || !console(dir, sharedAt).Enabled() {
		t.Errorf("the next act kept %+v, want off at %d, and on", got, sharedAt.Unix())
	}
}

// With the clock set back between them, each switch-off is past the previous one
// and each switch-on is followed.
func TestTheSwitchIsFollowedWithTheClockSetBack(t *testing.T) {
	dir := t.TempDir()
	s := console(dir, sharedAt)
	set(t, s, true)
	for n := range 3 {
		before := s.OffAt()
		s.Now = func() time.Time { return sharedAt.Add(-time.Duration(n) * time.Hour) }
		for _, on := range []bool{false, true} {
			set(t, s, on)
			for name, c := range map[string]*Store{"running": s, "new": console(dir, sharedAt.Add(-24*time.Hour))} {
				if c.Enabled() != on || !c.OffAt().After(before) {
					t.Errorf("%d, %s: on %t, off at %v, want on %t, off past %v", n, name, c.Enabled(), c.OffAt(), on, before)
				}
			}
		}
	}
}

// A switch-off the dates hold and the switch's file does not is followed by a
// running console and by a new one, and so is the next switch-on.
func TestTheSwitchFollowsTheSwitchOffTheDatesHold(t *testing.T) {
	for _, settled := range []bool{false, true} {
		dir := t.TempDir()
		s := console(dir, sharedAt)
		set(t, s, true)
		if s.Enabled(); settled {
			settle(s)
		}
		off := sharedAt.Add(time.Minute)
		dates := fmt.Sprintf(`{"issuedAt":%d,"offAt":%d}`, off.Unix(), off.Unix())
		if err := os.WriteFile(filepath.Join(dir, IssuedFileName), []byte(dates), 0o600); err != nil {
			t.Fatal(err)
		}
		for name, c := range map[string]*Store{"running": s, "new": console(dir, sharedAt)} {
			if c.Enabled() || !c.OffAt().Equal(off) {
				t.Errorf("settled %t, %s: on %t, off at %v, want off at %v", settled, name, c.Enabled(), c.OffAt(), off)
			}
		}
		if _, ok := s.Issue(sharedAt.Add(time.Hour)); ok {
			t.Errorf("settled %t: a session was stamped", settled)
		}
		set(t, s, true)
		for name, c := range map[string]*Store{"running": s, "new": console(dir, sharedAt)} {
			if !c.Enabled() || c.OffAt().Before(off) {
				t.Errorf("settled %t, %s: on %t, off at %v, want on, off at %v", settled, name, c.Enabled(), c.OffAt(), off)
			}
		}
	}
}

// Dates that cannot be read at the start are left as they are, and followed once
// they can be, their time and size the same.
func TestDatesUnreadableAtTheStartAreReadLater(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("the mode binds neither root nor Windows")
	}
	dir := t.TempDir()
	written(t, dir, `{"enabled":true,"offAt":100}`, time.Now())
	path := filepath.Join(dir, IssuedFileName)
	if err := os.WriteFile(path, []byte(`{"issuedAt":5000,"offAt":5000}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	s := console(dir, sharedAt)
	settle(s)
	if !s.Enabled() {
		t.Fatal("off, want on as the switch's file says")
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if s.Enabled() || s.OffAt().Unix() != 5000 {
		t.Errorf("on %t, off at %v, want off at 5000", s.Enabled(), s.OffAt())
	}
}

// Damaged dates are left by a start: only an act replaces them.
func TestAStartLeavesDamagedDates(t *testing.T) {
	dir := t.TempDir()
	written(t, dir, `{"enabled":true,"offAt":100}`, time.Now())
	path := filepath.Join(dir, IssuedFileName)
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := console(dir, sharedAt)
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "{" {
		t.Errorf("the dates are now %q, %v", raw, err)
	}
	set(t, s, true)
	if got := issued(t, dir); got.OffAt != 100 {
		t.Errorf("the next act kept %+v, want off at 100", got)
	}
}

// Turned off then on where nothing can be written, the switch is on here.
func TestTheLastOfTwoSwitchesNotSavedStands(t *testing.T) {
	if os.Getuid() <= 0 {
		t.Skip("the mode binds neither root nor Windows")
	}
	dir := t.TempDir()
	s := console(dir, sharedAt)
	set(t, s, true)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	for _, on := range []bool{false, true} {
		if err := s.Set(on); !errors.Is(err, statefile.ErrNotSaved) || s.Enabled() != on {
			t.Errorf("set %t: %v, on %t", on, err, s.Enabled())
		}
	}
}

// A start adds to the dates the switch-off they do not have, and leaves the switch
// as it is; so does a switch started anew.
func TestAStartKeepsTheLastSwitchOffWithTheDates(t *testing.T) {
	for _, on := range []bool{true, false} {
		for _, dates := range []string{"", `{"issuedAt":50}`, `{"issuedAt":5000}`} {
			dir := t.TempDir()
			raw := fmt.Sprintf(`{"enabled":%t,"offAt":100}`, on)
			written(t, dir, raw, time.Now())
			if dates != "" {
				if err := os.WriteFile(filepath.Join(dir, IssuedFileName), []byte(dates), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			s := console(dir, sharedAt)
			if got := issued(t, dir); s.Enabled() != on || got.OffAt != 100 || got.IssuedAt < 100 {
				t.Errorf("dates %q: on %t, kept %+v, want on %t, off at 100", dates, s.Enabled(), got, on)
			}
			if kept, err := os.ReadFile(filepath.Join(dir, FileName)); err != nil || string(kept) != raw {
				t.Errorf("the switch's file is now %q, %v", kept, err)
			}
		}
	}
	dir := t.TempDir()
	written(t, dir, "{", time.Now())
	s := console(dir, sharedAt)
	set(t, s, true)
	if got := issued(t, dir); got.OffAt != s.OffAt().Unix() {
		t.Errorf("started anew: kept %+v, want off at %d", got, s.OffAt().Unix())
	}
}
