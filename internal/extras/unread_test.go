package extras

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/statefile"
)

// A state file that is there and cannot be read, or not used: what it holds is
// never lost to a switch.

const (
	bravoOn   = `{"format":3,"extensions":{"bravo":true}}`
	unusable  = `{"format":3,"extensions":{"alfa":tru`
	unusable2 = `{"format":3,"extensions":{"bravo":tru`
)

// refuseReads makes reading the file fail with an input error, which no mode
// and no user changes, until the test ends or the function returned is called.
func refuseReads(t *testing.T) (allow func()) {
	t.Helper()
	readState = func(path string) ([]byte, error) {
		return nil, &os.PathError{Op: "read", Path: path, Err: errors.New("input/output error")}
	}
	allow = func() { readState = os.ReadFile }
	t.Cleanup(allow)
	return allow
}

// logTo gathers what a store says.
func logTo(said *[]string) func(string, ...any) {
	return func(f string, a ...any) { *said = append(*said, fmt.Sprintf(f, a...)) }
}

// unreadableCopies is the files kept in dir because they could not be read or
// used, name to content.
func unreadableCopies(t *testing.T, dir string) map[string]string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "extras.unreadable*"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, path := range paths {
		if err := os.Chmod(path, 0o600); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		out[filepath.Base(path)] = string(raw)
	}
	return out
}

// everyWrite is each way a choice is changed, and whether it is in force.
var everyWrite = map[string]struct {
	write func(*Store) error
	done  func(*Store) bool
}{
	"switch": {
		func(s *Store) error { return s.Set(Alfa, true) },
		func(s *Store) bool { return s.Enabled(Alfa) },
	},
	"setting": {
		func(s *Store) error { return s.SetSetting(alpha, Echo, echoCompact, true) },
		func(s *Store) bool { return s.Setting(alpha, Echo, echoCompact) },
	},
	"text": {
		func(s *Store) error { return s.SetText(alpha, Foxtrot, foxtrotServer, "ops/cron") },
		func(s *Store) bool { return s.Text(alpha, Foxtrot, foxtrotServer) != "" },
	},
	"page": {
		func(s *Store) error { return s.SetPage(alpha, PageApplications, true) },
		func(s *Store) bool { return s.PageOn(alpha, PageApplications) },
	},
}

// A file that cannot be read is set aside whole before any write makes a new
// one, and the log names it.
func TestAFileThatCannotBeReadIsSetAsideWhole(t *testing.T) {
	for name, one := range everyWrite {
		for _, how := range []string{"input error", "mode 000"} {
			t.Run(name+", "+how, func(t *testing.T) {
				dir := stateDir(t, bravoOn)
				if how == "mode 000" {
					if os.Geteuid() <= 0 {
						t.Skip("a mode does not stop this user from reading")
					}
					if err := os.Chmod(filepath.Join(dir, FileName), 0o000); err != nil {
						t.Fatal(err)
					}
				} else {
					refuseReads(t)
				}
				var said []string
				s := New(dir, threeClusters(), logTo(&said))
				if kept := unreadableCopies(t, dir); len(kept) != 0 {
					t.Fatalf("the start set the file aside: %q", kept)
				}
				if err := one.write(s); err != nil {
					t.Fatal(err)
				}
				if !one.done(s) {
					t.Error("the change is not in force")
				}
				if kept := unreadableCopies(t, dir); len(kept) != 1 || kept[UnreadableName] != bravoOn {
					t.Errorf("set aside as %q, want %s with what the file held", kept, UnreadableName)
				}
				if doc := readDoc(t, dir); doc.Format != formatGlobal || doc.Extensions[Bravo] {
					t.Errorf("the new file is %+v", doc)
				}
				if !strings.Contains(strings.Join(said, "\n"), "is kept as it was, as "+UnreadableName) {
					t.Errorf("the log does not name the file set aside: %q", said)
				}
				// Once: the next change is an ordinary one.
				if err := s.Set(Charlie, true); err != nil {
					t.Fatal(err)
				}
				if kept := unreadableCopies(t, dir); len(kept) != 1 {
					t.Errorf("a second change set aside another file: %q", kept)
				}
			})
		}
	}
}

// Where it cannot be set aside either, every change is refused for that
// reason, in one line, with nothing changed on disk or in memory.
func TestAFileNeitherReadNorSetAsideRefusesEveryChange(t *testing.T) {
	for how, block := range map[string]func(t *testing.T, dir string) (same func() bool){
		// Reads and renames over a file both fail, whoever runs this.
		"a directory": func(t *testing.T, dir string) func() bool {
			path := filepath.Join(dir, FileName)
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(path, "x"), 0o700); err != nil {
				t.Fatal(err)
			}
			return func() bool { info, err := os.Stat(filepath.Join(path, "x")); return err == nil && info.IsDir() }
		},
		"a folder that cannot be written": func(t *testing.T, dir string) func() bool {
			if os.Geteuid() <= 0 {
				t.Skip("a mode does not stop this user from writing")
			}
			refuseReads(t)
			if err := os.Chmod(dir, 0o500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
			return func() bool { now, _ := os.ReadFile(filepath.Join(dir, FileName)); return string(now) == bravoOn }
		},
	} {
		t.Run(how, func(t *testing.T) {
			dir := stateDir(t, bravoOn)
			same := block(t, dir)
			var said []string
			s := New(dir, threeClusters(), logTo(&said))
			atStart := len(said)
			for name, one := range everyWrite {
				err := one.write(s)
				if !errors.Is(err, ErrFileUnread) || errors.Is(err, statefile.ErrNotSaved) {
					t.Errorf("%s answered %v, want ErrFileUnread alone", name, err)
					continue
				}
				if text := err.Error(); !strings.HasPrefix(text, FileName+" cannot be read") ||
					strings.Contains(text, dir) || strings.Contains(text, "\n") {
					t.Errorf("%s gives the reason %q", name, text)
				}
				if one.done(s) {
					t.Errorf("%s was refused and is in force", name)
				}
			}
			if !same() {
				t.Error("the file was changed")
			}
			if kept, _ := filepath.Glob(filepath.Join(dir, "extras.unreadable*")); len(kept) != 0 {
				t.Errorf("a refusal left %v", kept)
			}
			if n := len(said) - atStart; n != 1 {
				t.Errorf("%d lines for one standing condition, want 1: %q", n, said)
			}
		})
	}
}

// A file that can be read again is read, not written over nor set aside: its
// choices are taken, and the change is made on them.
func TestAFileThatCanBeReadAgainIsReadBeforeTheChange(t *testing.T) {
	for name, body := range map[string]string{
		"current format": bravoOn,
		"per cluster":    `{"format":2,"on":{"beta":{"bravo":true}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := stateDir(t, body)
			allow := refuseReads(t)
			var said []string
			s := New(dir, threeClusters(), logTo(&said))
			if s.Enabled(Bravo) {
				t.Fatal("a file that was not read turned bravo on")
			}
			allow()
			if err := s.Set(Alfa, true); err != nil {
				t.Fatal(err)
			}
			if !s.Enabled(Alfa) || !s.Enabled(Bravo) {
				t.Errorf("alfa %v, bravo %v, want both on", s.Enabled(Alfa), s.Enabled(Bravo))
			}
			if doc := readDoc(t, dir); !doc.Extensions[Alfa] || !doc.Extensions[Bravo] {
				t.Errorf("the file lost a choice: %+v", doc)
			}
			if kept := unreadableCopies(t, dir); len(kept) != 0 {
				t.Errorf("a file that was read was set aside: %q", kept)
			}
			if !strings.Contains(strings.Join(said, "\n"), "can be read again") {
				t.Errorf("the log does not say the choices were taken: %q", said)
			}
		})
	}
	// Read again and not usable: kept, as at a start.
	dir := stateDir(t, unusable)
	allow := refuseReads(t)
	s := New(dir, threeClusters(), nil)
	allow()
	if err := s.Set(Alfa, true); err != nil {
		t.Fatal(err)
	}
	if kept := unreadableCopies(t, dir); len(kept) != 1 || kept[UnreadableName] != unusable {
		t.Errorf("kept as %q", kept)
	}
}

// A file gone since the start leaves nothing to set aside.
func TestAnUnreadFileThatIsGoneRefusesNothing(t *testing.T) {
	dir := stateDir(t, bravoOn)
	allow := refuseReads(t)
	s := New(dir, threeClusters(), nil)
	allow()
	if err := os.Remove(filepath.Join(dir, FileName)); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(Alfa, true); err != nil {
		t.Fatal(err)
	}
	if kept := unreadableCopies(t, dir); len(kept) != 0 || !readDoc(t, dir).Extensions[Alfa] {
		t.Errorf("kept %q", kept)
	}
}

// The copy of an earlier file is never written over: the next one takes a
// dated name, which the log gives.
func TestASecondFileSetAsideKeepsTheFirst(t *testing.T) {
	setAside := func(t *testing.T, dir, body string, unread bool) string {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, FileName), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if unread {
			defer refuseReads(t)()
		}
		var said []string
		if err := New(dir, threeClusters(), logTo(&said)).Set(Alfa, true); err != nil {
			t.Fatal(err)
		}
		return strings.Join(said, "\n")
	}
	for name, unread := range map[string]bool{"read and unusable": false, "not read": true} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			setAside(t, dir, unusable, unread)
			log := setAside(t, dir, unusable2, unread)
			kept := unreadableCopies(t, dir)
			if len(kept) != 2 || kept[UnreadableName] != unusable {
				t.Fatalf("kept %q, want the first under %s and the second beside it", kept, UnreadableName)
			}
			for at, body := range kept {
				if at != UnreadableName && (body != unusable2 || !strings.Contains(log, at)) {
					t.Errorf("%s holds %q, and the log says %q", at, body, log)
				}
			}
			if unread {
				return
			}
			// Either of them again, and nothing more is written.
			setAside(t, dir, unusable, false)
			setAside(t, dir, unusable2, false)
			if again := unreadableCopies(t, dir); len(again) != 2 {
				t.Errorf("an identical file was kept twice: %q", again)
			}
		})
	}
}

// A copy that cannot be made stops the write that would replace the file.
func TestAnUnusableFileIsNotReplacedWithoutItsCopy(t *testing.T) {
	for _, taken := range []bool{false, true} {
		dir := stateDir(t, unusable)
		if taken {
			if err := os.WriteFile(filepath.Join(dir, UnreadableName), []byte(unusable2), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		refuseCopies(t, func(string) bool { return true })
		if err := New(dir, threeClusters(), nil).Set(Alfa, true); !errors.Is(err, statefile.ErrNotSaved) {
			t.Errorf("name taken %v: answered %v, want ErrNotSaved", taken, err)
		}
		if now, _ := os.ReadFile(filepath.Join(dir, FileName)); string(now) != unusable {
			t.Errorf("name taken %v: the file became %q", taken, now)
		}
		writeCopy = statefile.Write
	}
}

// refuseWrites makes writing the file fail as a full disk does, after before
// has run, until the test ends or the function returned is called.
func refuseWrites(t *testing.T, before func()) (allow func()) {
	t.Helper()
	writeState = func(path string, _ []byte) error {
		before()
		return fmt.Errorf("%w: writing %s (no space left on device)", statefile.ErrNotSaved, path)
	}
	allow = func() { writeState = statefile.Write }
	t.Cleanup(allow)
	return allow
}

// The write that follows a file set aside fails: the file is back under its
// name, the change is refused, and a restart has the choices it held.
func TestAFailedWritePutsTheFileBack(t *testing.T) {
	dir := stateDir(t, bravoOn)
	readable := refuseReads(t)
	writable := refuseWrites(t, func() {})
	var said []string
	s := New(dir, threeClusters(), logTo(&said))
	atStart := len(said)
	for name, one := range everyWrite {
		if err := one.write(s); !errors.Is(err, ErrFileUnread) || errors.Is(err, statefile.ErrNotSaved) {
			t.Errorf("%s answered %v, want ErrFileUnread alone", name, err)
		}
		if one.done(s) {
			t.Errorf("%s was refused and is in force", name)
		}
	}
	if now, _ := os.ReadFile(filepath.Join(dir, FileName)); string(now) != bravoOn {
		t.Errorf("the file is %q", now)
	}
	if kept := unreadableCopies(t, dir); len(kept) != 0 {
		t.Errorf("left beside it: %q", kept)
	}
	if n := len(said) - atStart; n != 1 || !strings.Contains(said[len(said)-1], "no space left") {
		t.Errorf("%d lines for one standing condition, want 1 with its cause: %q", n, said)
	}

	readable()
	said = nil
	if again := New(dir, threeClusters(), logTo(&said)); !again.Enabled(Bravo) || len(said) != 0 {
		t.Errorf("after a restart, bravo %v, and the log says %q", again.Enabled(Bravo), said)
	}
	// The same console takes the file's choices with the next change.
	writable()
	if err := s.Set(Alfa, true); err != nil || !s.Enabled(Alfa) || !s.Enabled(Bravo) {
		t.Errorf("answered %v, alfa %v, bravo %v", err, s.Enabled(Alfa), s.Enabled(Bravo))
	}
}

// It cannot be put back either: the log says where the content is, and so does
// the next start, once, where no file has taken its place.
func TestAFileThatCannotBePutBackIsNamed(t *testing.T) {
	for how, appeared := range map[string]bool{"the rename fails": false, "another file is there": true} {
		t.Run(how, func(t *testing.T) {
			dir := stateDir(t, bravoOn)
			path := filepath.Join(dir, FileName)
			readable := refuseReads(t)
			refuseWrites(t, func() {
				if appeared {
					if err := os.WriteFile(path, []byte(convertFile), 0o600); err != nil {
						t.Fatal(err)
					}
					return
				}
				renameFile = func(string, string) error { return errors.New("no rename") }
			})
			t.Cleanup(func() { renameFile = os.Rename })
			var said []string
			s := New(dir, threeClusters(), logTo(&said))
			if err := s.Set(Alfa, true); !errors.Is(err, statefile.ErrNotSaved) || !s.Enabled(Alfa) {
				t.Errorf("answered %v with alfa %v, want ErrNotSaved and in force", err, s.Enabled(Alfa))
			}
			if kept := unreadableCopies(t, dir); len(kept) != 1 || kept[UnreadableName] != bravoOn {
				t.Errorf("set aside as %q", kept)
			}
			log := strings.Join(said, "\n")
			if !strings.Contains(log, "could not be put back") || !strings.Contains(log, "as "+UnreadableName) {
				t.Errorf("the log does not say where the content is: %q", said)
			}
			if now, err := os.ReadFile(path); appeared && string(now) != convertFile {
				t.Errorf("the file that appeared became %q", now)
			} else if !appeared && !os.IsNotExist(err) {
				t.Errorf("a name taken and not used was left: %q, %v", now, err)
			}

			readable()
			writeState, renameFile = statefile.Write, os.Rename
			said = nil
			New(dir, threeClusters(), logTo(&said))
			lines := strings.Count(strings.Join(said, "\n"), "is not there, no extra is enabled; an earlier one is kept as "+UnreadableName)
			if want := map[bool]int{false: 1, true: 0}[appeared]; lines != want {
				t.Errorf("the start names the copy %d times, want %d: %q", lines, want, said)
			}
		})
	}
	// An ordinary first run says nothing.
	var said []string
	New(t.TempDir(), threeClusters(), logTo(&said))
	if len(said) != 0 {
		t.Errorf("a first run says %q", said)
	}
}

// A file that can be read again and is of no use gives no choices, and the log
// does not say that the change is made on it.
func TestAFileReadAgainOfNoUseIsNotSaidTaken(t *testing.T) {
	for name, body := range map[string]string{
		"cut short": unusable, "empty": "", "newer": `{"format":9,"extensions":{"bravo":true}}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := stateDir(t, body)
			allow := refuseReads(t)
			var said []string
			s := New(dir, threeClusters(), logTo(&said))
			allow()
			if err := s.Set(Alfa, true); err != nil {
				t.Fatal(err)
			}
			log := strings.Join(said, "\n")
			if strings.Contains(log, "can be read again") || !strings.Contains(log, "no extra is enabled; it is left as it is") {
				t.Errorf("the log says %q", said)
			}
			if kept := unreadableCopies(t, dir); len(kept) != 1 || kept[UnreadableName] != body {
				t.Errorf("kept as %q", kept)
			}
		})
	}
}

// A refusal that was said does not silence a write that fails after it.
func TestARefusalDoesNotSilenceAFailedWrite(t *testing.T) {
	dir := stateDir(t, bravoOn)
	readable := refuseReads(t)
	renameFile = func(string, string) error { return errors.New("no rename") }
	t.Cleanup(func() { renameFile = os.Rename })
	var said []string
	s := New(dir, threeClusters(), logTo(&said))
	if err := s.Set(Alfa, true); !errors.Is(err, ErrFileUnread) {
		t.Fatalf("answered %v, want ErrFileUnread", err)
	}
	readable()
	refuseWrites(t, func() {})
	for range 2 {
		if err := s.Set(Alfa, true); !errors.Is(err, statefile.ErrNotSaved) {
			t.Fatalf("answered %v, want ErrNotSaved", err)
		}
	}
	log := strings.Join(said, "\n")
	if strings.Count(log, "so no change is taken") != 1 || strings.Count(log, "no space left") != 1 {
		t.Errorf("want the refusal once and the failed write once: %q", said)
	}
}

// A rename reported as failed that happened counts as done. The reserved name is
// not removed then, nor where something else has written to it: it may be the
// only copy.
func TestAReservedNameIsRemovedOnlyWhileEmpty(t *testing.T) {
	failed := errors.New("no answer")
	for how, c := range map[string]struct {
		rename func(from, to string) error
		holds  string // what the new name holds after, or nothing there
		left   bool
		done   bool // no error is answered
	}{
		"nothing happened": {func(string, string) error { return failed }, "", false, false},
		"it happened": {func(from, to string) error {
			if err := os.Rename(from, to); err != nil {
				return err
			}
			return failed
		}, bravoOn, true, true},
		"it happened to an empty file": {func(from, to string) error {
			if err := os.Truncate(from, 0); err != nil {
				return err
			}
			if err := os.Rename(from, to); err != nil {
				return err
			}
			return failed
		}, "", true, true},
		"written to since": {func(_, to string) error {
			if err := os.WriteFile(to, []byte(unusable), 0o600); err != nil {
				return err
			}
			return failed
		}, unusable, true, false},
		"another empty file took it": {func(_, to string) error {
			if err := os.WriteFile(to+"-other", nil, 0o600); err != nil {
				return err
			}
			if err := os.Rename(to+"-other", to); err != nil {
				return err
			}
			return failed
		}, "", true, false},
		"the old name is gone": {func(from, _ string) error {
			if err := os.Remove(from); err != nil {
				return err
			}
			return failed
		}, "", true, false},
	} {
		t.Run(how, func(t *testing.T) {
			dir := stateDir(t, bravoOn)
			to := filepath.Join(dir, UnreadableName)
			renameFile = c.rename
			t.Cleanup(func() { renameFile = os.Rename })
			if err := moveToFree(filepath.Join(dir, FileName), to); c.done != (err == nil) || !c.done && !errors.Is(err, failed) {
				t.Fatalf("answered %v, want done: %v", err, c.done)
			}
			held, err := os.ReadFile(to)
			if c.left != (err == nil) || string(held) != c.holds {
				t.Errorf("the new name holds %q, %v; want it left: %v", held, err, c.left)
			}
		})
	}
}

// Under a path that is not a directory there is no file to lose: a change is
// in force and not saved, never refused.
func TestAStatePathUnderAFileRefusesNothing(t *testing.T) {
	blocked := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := New(filepath.Join(blocked, "state"), threeClusters(), nil)
	if err := s.Set(Alfa, true); !errors.Is(err, statefile.ErrNotSaved) || !s.Enabled(Alfa) {
		t.Errorf("answered %v with alfa %v, want ErrNotSaved and in force", err, s.Enabled(Alfa))
	}
}
