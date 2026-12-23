package mcpswitch

// Several consoles on one state directory go by one switch.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/statefile"
)

var sharedAt = time.Unix(1_800_000_000, 0)

// console is a store on dir, its clock at at.
func console(dir string, at time.Time) *Store {
	s := New(dir, nil)
	s.Now = func() time.Time { return at }
	return s
}

func set(t *testing.T, s *Store, on bool) {
	t.Helper()
	if err := s.Set(on); err != nil {
		t.Fatal(err)
	}
}

// Consoles on one state directory share one switch: whichever writes it, with its
// clock ahead, behind or the same, they all read the same one, a new one too.
func TestConsolesShareOneSwitch(t *testing.T) {
	for _, step := range []time.Duration{0, time.Hour, -time.Hour} {
		t.Run(step.String(), func(t *testing.T) {
			dir := t.TempDir()
			one, two := console(dir, sharedAt), console(dir, sharedAt.Add(step))
			for n, on := range []bool{true, false, true, false} {
				writer := []*Store{one, two}[n/2]
				set(t, writer, on)
				for name, s := range map[string]*Store{"the first": one, "the second": two, "a new one": New(dir, nil)} {
					if s.Enabled() != on {
						t.Errorf("set %v: %s reads %v", on, name, s.Enabled())
					}
				}
			}
		})
	}
}

// A running console reads the switch another one set, off and on again, and
// stamps no session while it is off; a stamp is past the switch-off it read.
func TestARunningConsoleReadsTheSwitchAnotherSet(t *testing.T) {
	dir := t.TempDir()
	one := console(dir, sharedAt)
	set(t, one, true)
	running := console(dir, sharedAt)
	if !running.Enabled() {
		t.Fatal("the switch is off at the start")
	}
	set(t, one, false)
	if _, ok := running.Issue(sharedAt); ok {
		t.Error("a session was stamped while the switch is off")
	}
	if running.Enabled() {
		t.Error("on after another console turned it off")
	}
	set(t, one, true)
	if !running.Enabled() || !running.OffAt().Equal(one.OffAt()) {
		t.Errorf("on %v, off at %v, want on, off at %v", running.Enabled(), running.OffAt(), one.OffAt())
	}
	if stamp, ok := running.Issue(sharedAt); !ok || !stamp.After(one.OffAt()) {
		t.Errorf("stamped %v (%v), want past %v", stamp, ok, one.OffAt())
	}
}

// A running console's switch-off is no earlier than a stamp another saved after
// it started, and a sign-in leaves the switch's file as another console wrote
// it.
func TestARunningConsoleReadsTheStampAnotherSaved(t *testing.T) {
	dir := t.TempDir()
	one := console(dir, sharedAt.Add(-time.Hour))
	set(t, one, true)
	two := console(dir, sharedAt)
	stamp, ok := two.Issue(sharedAt)
	if !ok || !stamp.Equal(sharedAt) {
		t.Fatalf("stamped %v (%v), want %v", stamp, ok, sharedAt)
	}
	set(t, one, false)
	if one.OffAt().Before(stamp) {
		t.Errorf("off at %v, before the stamp %v", one.OffAt(), stamp)
	}
	before, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	two.Issue(sharedAt.Add(time.Minute))
	after, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil || string(after) != string(before) {
		t.Errorf("a sign-in left the switch's file %s (%v), was %s", after, err, before)
	}
}

// Consoles setting the switch and stamping sessions at once: each act is one
// step.
func TestConsolesWritingAtOnce(t *testing.T) {
	dir := t.TempDir()
	set(t, New(dir, nil), true)
	const consoles, each = 4, 15
	var wg sync.WaitGroup
	stamps := make([]time.Time, consoles)
	for i := range consoles {
		s := console(dir, sharedAt)
		wg.Go(func() {
			for range each {
				if err := s.Set(false); err != nil {
					t.Error(err)
				}
				if err := s.Set(true); err != nil {
					t.Error(err)
				}
				if stamp, ok := s.Issue(sharedAt); ok {
					stamps[i] = stamp
				}
			}
		})
	}
	wg.Wait()
	last := console(dir, sharedAt)
	// Every switch-off is a second past the one before, on a clock that stands
	// still: the last one counts them.
	if want := sharedAt.Add((consoles*each - 1) * time.Second); last.OffAt().Before(want) {
		t.Errorf("off at %v after %d switch-offs, want %v or later", last.OffAt(), consoles*each, want)
	}
	set(t, last, false)
	for _, stamp := range stamps {
		if last.OffAt().Before(stamp) {
			t.Errorf("off at %v, before the stamp %v", last.OffAt(), stamp)
		}
	}
}

// While the switch's file cannot be read, or is gone, the switch is off, the
// last switch-off stands and the log says it once; the file back, so is the
// switch.
func TestTheSwitchIsOffWhileItsFileCannotBeRead(t *testing.T) {
	for name, damage := range map[string]func(string) error{
		"not a switch": func(path string) error { return os.WriteFile(path, []byte("{not json"), 0o600) },
		"empty":        func(path string) error { return os.WriteFile(path, nil, 0o600) },
		"gone":         os.Remove,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			var said []string
			s := New(dir, func(format string, args ...any) { said = append(said, fmt.Sprintf(format, args...)) })
			s.Now = func() time.Time { return sharedAt }
			set(t, s, false)
			set(t, s, true)
			path := filepath.Join(dir, FileName)
			good, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := damage(path); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if _, ok := s.Issue(sharedAt); ok || s.Enabled() || !s.OffAt().Equal(sharedAt) {
					t.Errorf("stamped %v, on %v, off at %v, want off since %v", ok, s.Enabled(), s.OffAt(), sharedAt)
				}
			}
			if len(said) != 1 || !strings.Contains(said[0], "the MCP server is off") {
				t.Errorf("said %q, want one line", said)
			}
			if err := os.WriteFile(path, good, 0o600); err != nil {
				t.Fatal(err)
			}
			if !s.Enabled() || !s.OffAt().Equal(sharedAt) {
				t.Errorf("the file back: on %v, off at %v, want on, off at %v", s.Enabled(), s.OffAt(), sharedAt)
			}
			if err := damage(path); err != nil {
				t.Fatal(err)
			}
			if s.Enabled() || len(said) != 2 {
				t.Errorf("a second time: on %v, said %q, want off and one line more", s.Enabled(), said)
			}
		})
	}
}

// Turned on over a file that holds no switch, the switch starts anew, and the log
// says so.
func TestTurnedOnOverAnUnreadableFileTheSwitchStartsAnew(t *testing.T) {
	for name, damaged := range map[string]string{
		"not JSON": "{not json", "empty": "", "null": "null", "no position": "{}",
		"a negative date": `{"enabled":true,"offAt":-5}`,
		"no date":         `{"enabled":true,"offAt":9223372036854775807}`,
		"missing":         "missing",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			one := console(dir, sharedAt)
			set(t, one, true)
			stamp, _ := one.Issue(sharedAt.Add(time.Hour))
			path := filepath.Join(dir, FileName)
			if err := os.WriteFile(path, []byte(damaged), 0o600); err != nil {
				t.Fatal(err)
			}
			if damaged == "missing" {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			s, said := heard(dir)
			if s.Enabled() {
				t.Error("on before it was set")
			}
			set(t, s, true)
			if !s.Enabled() || s.OffAt().Before(stamp) || New(dir, nil).OffAt().Before(stamp) {
				t.Errorf("on %v, off at %v, want on, off at %v or later", s.Enabled(), s.OffAt(), stamp)
			}
			if len(*said) != 2 || !strings.Contains((*said)[1], "the switch starts anew") {
				t.Errorf("said %q, want the file, then the switch anew", *said)
			}
		})
	}
}

// A state directory with nothing in it, or with a switch and no stamp yet, as
// earlier versions leave it, is read and set without a word in the log.
func TestAStateDirectoryWithNoStampYet(t *testing.T) {
	for name, file := range map[string]string{
		"nothing": "", "off": `{"enabled":false}`, "on": `{"enabled":true}`, "off and on": `{"enabled":true,"offAt":1799999000}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if file != "" {
				if err := os.WriteFile(filepath.Join(dir, FileName), []byte(file), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			s, said := heard(dir)
			if want := strings.Contains(file, "true"); s.Enabled() != want {
				t.Errorf("on %v, want %v", s.Enabled(), want)
			}
			before := s.OffAt()
			set(t, s, true)
			if stamp, ok := s.Issue(sharedAt); !ok || !stamp.Equal(sharedAt) || !s.OffAt().Equal(before) {
				t.Errorf("stamped %v (%v), off at %v, want %v, off at %v", stamp, ok, s.OffAt(), sharedAt, before)
			}
			if !New(dir, nil).Enabled() || len(*said) != 0 {
				t.Errorf("a new console reads on %v; said %q, want on and nothing", New(dir, nil).Enabled(), *said)
			}
		})
	}
}

// heard is a store on dir, its clock at sharedAt, and what it logged.
func heard(dir string) (*Store, *[]string) {
	said := &[]string{}
	s := New(dir, func(format string, args ...any) { *said = append(*said, fmt.Sprintf(format, args...)) })
	s.Now = func() time.Time { return sharedAt }
	return s, said
}

// blocked puts a directory in the place of dir's file name, which can then be
// neither read nor replaced, until the func it answers takes it away.
func blocked(t *testing.T, dir, name string) (unblock func()) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(path, "full"), 0o700); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if err := os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
	}
}

// written puts raw in dir's switch file, dated at.
func written(t *testing.T, dir, raw string, at time.Time) {
	t.Helper()
	path := filepath.Join(dir, FileName)
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// settle has s take its file, as it now is, for one it has seen long enough.
func settle(s *Store) {
	s.seenSince, s.dates.since = s.seenSince.Add(-time.Hour), s.dates.since.Add(-time.Hour)
	s.Enabled()
}

// A switch set here and not saved stands here while its file is as it was, and
// follows the next one written.
func TestASwitchThatWasNotSavedStandsUntilTheNextOne(t *testing.T) {
	for _, on := range []bool{false, true} {
		dir := t.TempDir()
		s := console(dir, sharedAt)
		set(t, s, !on)
		good, err := os.ReadFile(filepath.Join(dir, FileName))
		if err != nil {
			t.Fatal(err)
		}
		if on {
			// The file can be read, and no file made beside it.
			if os.Getuid() <= 0 {
				continue // The mode binds neither root nor Windows.
			}
			if err := os.Chmod(dir, 0o500); err != nil {
				t.Fatal(err)
			}
			err = s.Set(on)
			if err := os.Chmod(dir, 0o700); err != nil {
				t.Fatal(err)
			}
		} else {
			unblock := blocked(t, dir, FileName)
			err = s.Set(on)
			unblock()
			written(t, dir, string(good), time.Now())
		}
		if !errors.Is(err, statefile.ErrNotSaved) {
			t.Fatalf("set %v answered %v, want %v", on, err, statefile.ErrNotSaved)
		}
		if s.Enabled() != on || !s.OffAt().Equal(sharedAt) {
			t.Errorf("on %v, off at %v, want %v, off at %v", s.Enabled(), s.OffAt(), on, sharedAt)
		}
		if !on {
			written(t, dir, `{"enabled":true,"offAt":5}`, time.Now())
			if s.Enabled() || !s.OffAt().Equal(sharedAt) {
				t.Errorf("on %v, off at %v, want off, off at %v", s.Enabled(), s.OffAt(), sharedAt)
			}
		}
		other := console(dir, sharedAt.Add(time.Minute))
		for _, next := range []bool{on, !on, on} {
			set(t, other, next)
			if s.Enabled() != next || s.OffAt().Before(sharedAt) {
				t.Errorf("set %v by another console: on %v, off at %v", next, s.Enabled(), s.OffAt())
			}
		}
	}
}

// Turned on over a file that can be neither read nor replaced, the switch stays
// off and the error says so; turned off, it is off and only not saved. The file
// that cannot be read and the write that failed are each said, once.
func TestSetOverAFileThatCannotBeReplaced(t *testing.T) {
	dir := t.TempDir()
	s, said := heard(dir)
	set(t, s, true)
	unblock := blocked(t, dir, FileName)
	for range 2 {
		err := s.Set(true)
		if err == nil || errors.Is(err, statefile.ErrNotSaved) || !strings.Contains(err.Error(), "stays off") ||
			strings.Contains(err.Error(), statefile.ErrNotSaved.Error()) {
			t.Errorf("turned on: %v, want an error that says it stays off", err)
		}
		if _, ok := s.Issue(sharedAt); ok || s.Enabled() || !s.OffAt().IsZero() {
			t.Errorf("stamped %v, on %v, off at %v, want off and nothing changed", ok, s.Enabled(), s.OffAt())
		}
	}
	if len(*said) != 2 || !strings.Contains((*said)[0], "could not be read") || !strings.Contains((*said)[1], "stays off") {
		t.Errorf("said %q, want the read and the write, once each", *said)
	}
	if err := s.Set(false); !errors.Is(err, statefile.ErrNotSaved) {
		t.Errorf("turned off: %v, want %v", err, statefile.ErrNotSaved)
	}
	unblock()
	set(t, s, true)
	if !s.Enabled() {
		t.Error("off once it was saved")
	}
	blocked(t, dir, FileName)
	_ = s.Enabled()
	if len(*said) != 4 {
		t.Errorf("said %q, want the switch anew, then the read again", *said)
	}
}

// Setting the switch and stamping a session each wait for the console that holds
// the lock.
func TestEachActWaitsForTheLock(t *testing.T) {
	for name, act := range map[string]func(*Store){
		"set":   func(s *Store) { _ = s.Set(true) },
		"stamp": func(s *Store) { s.Issue(sharedAt) },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			s := console(dir, sharedAt)
			set(t, s, true)
			release, err := statefile.Lock(filepath.Join(dir, LockFileName))
			if err != nil {
				t.Fatal(err)
			}
			done := make(chan struct{})
			go func() { act(s); close(done) }()
			select {
			case <-done:
				t.Error("done while another held the lock")
			case <-time.After(100 * time.Millisecond):
			}
			if !s.Enabled() {
				t.Error("the switch cannot be read while the lock is held")
			}
			release()
			<-done
		})
	}
}

// Where there is no lock the files are written all the same, and the log says
// so, once.
func TestWithoutALockTheFilesAreWritten(t *testing.T) {
	dir := t.TempDir()
	blocked(t, dir, LockFileName)
	once := func(said []string) {
		t.Helper()
		if len(said) != 1 || !strings.Contains(said[0], "written without a lock") || strings.Contains(said[0], "restart") {
			t.Errorf("said %q, want one line that the files are written without a lock", said)
		}
	}
	s, said := heard(dir)
	set(t, s, true)
	set(t, s, false)
	set(t, s, true)
	once(*said)
	next, said := heard(dir)
	if !next.Enabled() || !next.OffAt().Equal(sharedAt) {
		t.Errorf("a new console reads on %v, off at %v, want on, off at %v", next.Enabled(), next.OffAt(), sharedAt)
	}
	for n := range 2 {
		if _, ok := next.Issue(sharedAt.Add(time.Duration(n+1) * time.Minute)); !ok {
			t.Error("no session stamped")
		}
	}
	once(*said)
	if _, err := os.Stat(filepath.Join(dir, IssuedFileName)); err != nil {
		t.Error(err)
	}
}

// A console reads its file again when the time or the size changed, and not
// otherwise once the file is old enough; damaged and restored too.
func TestAFileIsReadAgainWhenItsTimeOrItsSizeChanged(t *testing.T) {
	const first, second, longer = `{"enabled":true,"offAt":1700000001}`, `{"enabled":true,"offAt":1700000002}`, `{"enabled":true,"offAt": 1700000003}`
	old := time.Now().Add(-time.Hour)
	dir := t.TempDir()
	written(t, dir, first, old)
	s := New(dir, nil)
	reads := func(what string, want int64) {
		t.Helper()
		if !s.Enabled() || s.OffAt().Unix() != want {
			t.Errorf("%s: on %v, off at %d, want on, off at %d", what, s.Enabled(), s.OffAt().Unix(), want)
		}
	}
	reads("at the start", 1700000001)
	written(t, dir, second, old.Add(time.Minute))
	reads("another time", 1700000002)
	written(t, dir, longer, old.Add(time.Minute))
	reads("another size", 1700000003)
	written(t, dir, "{not json", old.Add(2*time.Minute))
	if s.Enabled() {
		t.Error("on over a damaged file")
	}
	written(t, dir, longer, old.Add(time.Minute))
	reads("restored", 1700000003)
	if os.Getuid() <= 0 {
		return // The mode binds neither root nor Windows.
	}
	settle(s)
	// Its mode is neither its time nor its size.
	if err := os.Chmod(filepath.Join(dir, FileName), 0); err != nil {
		t.Fatal(err)
	}
	reads("unchanged", 1700000003)
}

// Setting the switch and stamping a session read the file itself.
func TestEachActReadsTheFile(t *testing.T) {
	const first, second = `{"enabled":true,"offAt":1700000001}`, `{"enabled":true,"offAt":1700000002}`
	old := time.Now().Add(-time.Hour)
	for name, act := range map[string]func(*Store){
		"set":   func(s *Store) { set(t, s, true) },
		"stamp": func(s *Store) { s.Issue(sharedAt) },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			written(t, dir, first, old)
			s := New(dir, nil)
			written(t, dir, second, old)
			act(s)
			for _, s := range []*Store{s, New(dir, nil)} {
				if got := s.OffAt().Unix(); got != 1700000002 {
					t.Errorf("off at %d, want 1700000002", got)
				}
			}
		})
	}
}

// A file just written is read again even where its time and size are those of
// the one before: a file system may not tell two close writes apart.
func TestAFileJustWrittenIsReadAgainOnTheSameTimeAndSize(t *testing.T) {
	dir := t.TempDir()
	path, now := filepath.Join(dir, FileName), time.Now()
	write := func(raw string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, now, now); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"enabled":true,"offAt":1800000000}`)
	s := New(dir, nil)
	write(`{"enabled":true,"offAt":1800000001}`)
	if want := time.Unix(1_800_000_001, 0); !s.OffAt().Equal(want) {
		t.Errorf("off at %v, want %v", s.OffAt(), want)
	}
}

// Unchanged files cost a request one os.Stat each.
func BenchmarkOffAtUnchanged(b *testing.B) {
	dir := b.TempDir()
	if err := New(dir, nil).Set(true); err != nil {
		b.Fatal(err)
	}
	s := New(dir, nil)
	settle(s)
	for b.Loop() {
		s.OffAt()
	}
}
