package extras

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/statefile"
)

// A change is made on the file as it is, not as it was when it was last read: a
// person edited it, or another console on the same state directory wrote it.

func write(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func content(t *testing.T, dir string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// The copy of a per-cluster file is refused at the start, the file is edited,
// and copies are allowed again: every kind of change is made on the edit, which
// is kept where it had to be converted too.
func TestAnEditMadeWhileTheCopyIsPendingIsKept(t *testing.T) {
	const old, edited = `{"format":2,"on":{"alpha":{"charlie":true}}}`, `{"format":2,"on":{"alpha":{"bravo":true}}}`
	for body, copies := range map[string]string{edited: edited, bravoOn: ""} {
		for name, one := range everyWrite {
			t.Run(name+" over "+body, func(t *testing.T) {
				dir := stateDir(t, old)
				refuseCopies(t, func(string) bool { return true })
				var said []string
				s := New(dir, threeClusters(), logTo(&said))
				write(t, dir, body)
				if copies != "" {
					// Still no copy: the edit is left as it is.
					if err := one.write(s); !errors.Is(err, statefile.ErrNotSaved) || content(t, dir) != body {
						t.Errorf("with no copy, answered %v and the file is %q", err, content(t, dir))
					}
				}
				writeCopy = statefile.Write
				if err := one.write(s); err != nil {
					t.Fatal(err)
				}
				again := New(dir, threeClusters(), nil)
				if !again.Enabled(Bravo) || again.Enabled(Charlie) || !one.done(again) {
					t.Errorf("bravo %v, charlie %v, the change %v; want the edit and the change", again.Enabled(Bravo),
						again.Enabled(Charlie), one.done(again))
				}
				if kept, _ := os.ReadFile(filepath.Join(dir, BeforeGlobalName)); string(kept) != copies {
					t.Errorf("kept as %q, want %q", kept, copies)
				}
				if n := strings.Count(strings.Join(said, "\n"), "was changed since it was read"); n != 1 {
					t.Errorf("the log says %d times that the file changed, want once: %q", n, said)
				}
			})
		}
	}
}

// Two consoles start on one directory, and each makes a change: both are in
// force, whatever the file held, and what could not be used is kept once.
func TestTwoConsolesOnOneFileKeepEachOthersChoices(t *testing.T) {
	const newer = `{"format":99,"extensions":{"alfa":true}}`
	for name, body := range map[string]string{"cannot be parsed": unusable, "of a newer build": newer, "none": "", "usable": `{"format":3}`} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if body != "" {
				dir = stateDir(t, body)
			}
			one, two := New(dir, threeClusters(), nil), New(dir, threeClusters(), nil)
			for _, step := range []struct {
				s   *Store
				key string
			}{{one, Alfa}, {two, Bravo}, {one, Charlie}} {
				if err := step.s.Set(step.key, true); err != nil {
					t.Fatal(err)
				}
			}
			for at, s := range []*Store{one, New(dir, threeClusters(), nil)} {
				if !s.Enabled(Alfa) || !s.Enabled(Bravo) || !s.Enabled(Charlie) {
					t.Errorf("store %d: alfa %v, bravo %v, charlie %v, want all on", at, s.Enabled(Alfa), s.Enabled(Bravo), s.Enabled(Charlie))
				}
			}
			kept := unreadableCopies(t, dir)
			if want := body == unusable || body == newer; want != (len(kept) == 1) || want && kept[UnreadableName] != body {
				t.Errorf("kept %q", kept)
			}
		})
	}
}

// An edit this build cannot use does not take the choices in force with it: they
// stand, and the edit is kept before it is replaced.
func TestAnEditThatCannotBeUsedIsKeptAndTheChoicesStand(t *testing.T) {
	for _, body := range []string{unusable, `{"format":99}`} {
		dir := stateDir(t, bravoOn)
		s := New(dir, threeClusters(), nil)
		write(t, dir, body)
		if err := s.Set(Alfa, true); err != nil {
			t.Fatal(err)
		}
		if again := New(dir, threeClusters(), nil); !again.Enabled(Alfa) || !again.Enabled(Bravo) {
			t.Errorf("over %q: alfa %v, bravo %v, want both on", body, again.Enabled(Alfa), again.Enabled(Bravo))
		}
		if kept := unreadableCopies(t, dir); len(kept) != 1 || kept[UnreadableName] != body {
			t.Errorf("over %q, kept %q", body, kept)
		}
	}
}

// A choice that was not saved stands while the file is as this console left it -
// read, converted or written - and is saved with the next one.
func TestAChoiceNotSavedStandsOverAnUnchangedFile(t *testing.T) {
	const converted = `{"format":2,"on":{"alpha":{"bravo":true}}}`
	for name, c := range map[string]struct {
		body  string
		saves bool
	}{"read": {bravoOn, false}, "converted": {converted, false}, "written": {bravoOn, true}} {
		t.Run(name, func(t *testing.T) {
			dir := stateDir(t, c.body)
			var said []string
			s := New(dir, threeClusters(), logTo(&said))
			if c.saves {
				if err := s.SetSetting(alpha, Echo, echoCompact, true); err != nil {
					t.Fatal(err)
				}
			}
			writable := refuseWrites(t, func() {})
			if err := s.Set(Alfa, true); !errors.Is(err, statefile.ErrNotSaved) {
				t.Fatalf("answered %v, want ErrNotSaved", err)
			}
			writable()
			if err := s.Set(Charlie, true); err != nil {
				t.Fatal(err)
			}
			if again := New(dir, threeClusters(), nil); !again.Enabled(Alfa) || !again.Enabled(Bravo) || !again.Enabled(Charlie) {
				t.Errorf("alfa %v, bravo %v, charlie %v, want all on", again.Enabled(Alfa), again.Enabled(Bravo), again.Enabled(Charlie))
			}
			if strings.Contains(strings.Join(said, "\n"), "was changed since") {
				t.Errorf("the log says that the file changed: %q", said)
			}
		})
	}
}

// A file set aside is put back by a rename that happened and is reported as
// failed: the change is refused, and the next one saved is made on what the file
// holds.
func TestAFilePutBackByARenameReportedAsFailed(t *testing.T) {
	dir := stateDir(t, bravoOn)
	readable := refuseReads(t)
	writable := refuseWrites(t, func() {})
	renameFile = func(from, to string) error {
		if err := os.Rename(from, to); err != nil {
			return err
		}
		if filepath.Base(to) == FileName {
			return errors.New("no answer")
		}
		return nil
	}
	t.Cleanup(func() { renameFile = os.Rename })
	var said []string
	s := New(dir, threeClusters(), logTo(&said))
	err := s.Set(Alfa, true)
	if !errors.Is(err, ErrFileUnread) || s.Enabled(Alfa) {
		t.Errorf("answered %v with alfa %v, want the change refused", err, s.Enabled(Alfa))
	}
	if log := strings.Join(said, "\n"); strings.Contains(log, UnreadableName) {
		t.Errorf("the log names a copy that is not there: %q", said)
	}
	readable()
	writable()
	if err := s.Set(Alfa, true); err != nil {
		t.Fatal(err)
	}
	if again := New(dir, threeClusters(), nil); !again.Enabled(Alfa) || !again.Enabled(Bravo) {
		t.Errorf("alfa %v, bravo %v, want both on", again.Enabled(Alfa), again.Enabled(Bravo))
	}
}

// A stop while a file set aside is put back leaves an empty file beside the
// copy: the next start names the copy, and only where there is one.
func TestAStartOnAnEmptyFileNamesTheCopy(t *testing.T) {
	for _, beside := range []bool{true, false} {
		dir := stateDir(t, "")
		if beside {
			if err := os.WriteFile(filepath.Join(dir, UnreadableName), []byte(bravoOn), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		var said []string
		s := New(dir, threeClusters(), logTo(&said))
		if named := strings.Contains(strings.Join(said, "\n"), "an earlier one is kept as "+UnreadableName); named != beside {
			t.Errorf("a copy there: %v, named: %v: %q", beside, named, said)
		}
		if err := s.Set(Alfa, true); err != nil {
			t.Fatal(err)
		}
		if kept := unreadableCopies(t, dir)[UnreadableName]; beside && kept != bravoOn {
			t.Errorf("after a change the copy holds %q", kept)
		}
	}
	// One that holds something is not called empty.
	dir := stateDir(t, unusable)
	if err := os.WriteFile(filepath.Join(dir, UnreadableName), []byte(bravoOn), 0o600); err != nil {
		t.Fatal(err)
	}
	var said []string
	New(dir, threeClusters(), logTo(&said))
	if strings.Contains(strings.Join(said, "\n"), "is empty") {
		t.Errorf("a damaged file is said to be empty: %q", said)
	}
}

// The file can no longer be read when a change is made: it is set aside whole
// first, with what another console wrote in it, and the choices in memory stand.
func TestAFileThatCannotBeReadAnymoreIsSetAsideBeforeTheChange(t *testing.T) {
	for name, one := range everyWrite {
		t.Run(name, func(t *testing.T) {
			dir := stateDir(t, bravoOn)
			var said []string
			s := New(dir, threeClusters(), logTo(&said))
			if err := New(dir, threeClusters(), nil).Set(Charlie, true); err != nil {
				t.Fatal(err)
			}
			theirs := content(t, dir)
			allow := refuseReads(t)
			if err := one.write(s); err != nil {
				t.Fatal(err)
			}
			allow()
			if kept := unreadableCopies(t, dir); len(kept) != 1 || kept[UnreadableName] != theirs {
				t.Errorf("kept %q, want %q", kept, theirs)
			}
			again := New(dir, threeClusters(), nil)
			if !one.done(s) || !one.done(again) || !s.Enabled(Bravo) || !again.Enabled(Bravo) {
				t.Errorf("the change %v, after a restart %v; bravo %v and %v, want all in force",
					one.done(s), one.done(again), s.Enabled(Bravo), again.Enabled(Bravo))
			}
			if !strings.Contains(strings.Join(said, "\n"), "is kept as it was, as "+UnreadableName) {
				t.Errorf("the log does not name the copy: %q", said)
			}
		})
	}
}

// Still the file this console knows, it is replaced with no copy: nothing in it
// would be lost.
func TestAKnownFileThatCannotBeReadAnymoreLeavesNoCopy(t *testing.T) {
	dir := stateDir(t, bravoOn)
	s := New(dir, threeClusters(), nil)
	allow := refuseReads(t)
	for _, on := range []bool{true, false, true} {
		if err := s.Set(Alfa, on); err != nil {
			t.Fatal(err)
		}
	}
	allow()
	if kept := unreadableCopies(t, dir); len(kept) != 0 {
		t.Errorf("kept %q", kept)
	}
	if doc := readDoc(t, dir); !doc.Extensions[Alfa] || !doc.Extensions[Bravo] {
		t.Errorf("the file holds %+v", doc)
	}
}

// It can be neither read nor set aside, or the new one cannot be written: the
// change is refused, the choices are those of before it, and the next change
// starts from what the file holds once it can be read.
func TestAChangeRefusedOverAFileNoLongerReadLeavesTheChoices(t *testing.T) {
	for how, block := range map[string]func(t *testing.T) (allow func()){
		"not set aside": func(t *testing.T) func() {
			renameFile = func(string, string) error { return errors.New("no rename") }
			allow := func() { renameFile = os.Rename }
			t.Cleanup(allow)
			return allow
		},
		"not written": func(t *testing.T) func() { return refuseWrites(t, func() {}) },
	} {
		t.Run(how, func(t *testing.T) {
			dir := stateDir(t, bravoOn)
			var said []string
			s := New(dir, threeClusters(), logTo(&said))
			for round, theirs := range []bool{true, false} {
				said = nil
				if err := New(dir, threeClusters(), nil).Set(Charlie, theirs); err != nil {
					t.Fatal(err)
				}
				held := s.Enabled(Charlie)
				readable, possible := refuseReads(t), block(t)
				for name, one := range everyWrite {
					if err := one.write(s); !errors.Is(err, ErrFileUnread) {
						t.Errorf("%s answered %v, want ErrFileUnread", name, err)
					}
					if one.done(s) != (round > 0 && name == "switch") || !s.Enabled(Bravo) || s.Enabled(Charlie) != held {
						t.Errorf("%s was refused: in force %v, bravo %v, charlie %v", name, one.done(s), s.Enabled(Bravo), s.Enabled(Charlie))
					}
				}
				if len(said) != 1 {
					t.Errorf("%d lines for one standing condition, want 1: %q", len(said), said)
				}
				readable()
				possible()
				if err := s.Set(Alfa, true); err != nil {
					t.Fatal(err)
				}
				if doc := readDoc(t, dir); !doc.Extensions[Alfa] || !doc.Extensions[Bravo] || doc.Extensions[Charlie] != theirs || s.Enabled(Charlie) != theirs {
					t.Errorf("after the refusals: %+v, charlie %v, want %v", doc, s.Enabled(Charlie), theirs)
				}
				if kept := unreadableCopies(t, dir); len(kept) != 0 {
					t.Errorf("left beside it: %q", kept)
				}
			}
		})
	}
}
