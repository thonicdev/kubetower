package custom

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// damage installs validManifest in a new store, then makes its state file
// unreadable with bad, and opens the directory again.
func damage(t *testing.T, bad []byte) *Store {
	t.Helper()
	dir := t.TempDir()
	install(t, Open(dir, t.Logf), []byte(validManifest))
	if err := os.WriteFile(filepath.Join(dir, FileName), bad, 0o600); err != nil {
		t.Fatal(err)
	}
	return Open(dir, t.Logf)
}

// A state file that cannot be read - damaged, or written by a newer build -
// is said by Unreadable, and Load lists nothing beside it: the two together
// are "not known", never "nothing installed".
func TestAnUnreadableStateFileIsSaid(t *testing.T) {
	for name, bad := range map[string][]byte{
		"damaged":        []byte("{not json"),
		"a newer format": []byte(`{"format":99,"extras":{}}`),
	} {
		s := damage(t, bad)
		err := s.Unreadable()
		if !errors.Is(err, ErrStateUnreadable) || !strings.Contains(err.Error(), s.Path()) {
			t.Errorf("%s: Unreadable() = %v, want ErrStateUnreadable naming %s", name, err, s.Path())
		}
		if all := s.Load(); len(all) != 0 {
			t.Errorf("%s: Load listed %+v", name, all)
		}
	}
	if err := Open(t.TempDir(), t.Logf).Unreadable(); err != nil {
		t.Errorf("a new store: %v", err)
	}
	var none *Store
	if err := none.Unreadable(); err != nil {
		t.Errorf("a nil store: %v", err)
	}
}

// A view of an installed extra whose state file cannot be read answers that,
// not "no such view", and nothing is sent or recorded.
func TestAViewOnAnUnreadableStateFileSaysSo(t *testing.T) {
	e, prom, objs, rec := engine(t, validManifest)
	e.Store = damage(t, []byte("{not json"))
	for _, view := range []string{"latency", "now", "list"} {
		if _, err := e.Draw(anna(), "prod", "ingress-latency", view); !errors.Is(err, ErrStateUnreadable) ||
			errors.Is(err, ErrNoSuchView) {
			t.Errorf("%s: %v, want ErrStateUnreadable", view, err)
		}
	}
	if len(prom.sent)+len(objs.sent)+len(rec.got) != 0 {
		t.Errorf("sent %q %q, recorded %d", prom.sent, objs.sent, len(rec.got))
	}
}

// The state file another console replaced, while this one runs, with one this
// build cannot read: the act is refused, the file is left as it is, and the
// store says so from then on.
func TestAStateFileTurnedUnreadableIsNotWrittenOver(t *testing.T) {
	for name, bad := range map[string][]byte{
		"damaged":        []byte("{not json"),
		"a newer format": []byte(`{"format":99,"extras":{}}`),
	} {
		s := Open(t.TempDir(), t.Logf)
		e := install(t, s, []byte(validManifest))
		if err := os.WriteFile(s.Path(), bad, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Enable(e.ID, false); !errors.Is(err, ErrStateUnreadable) {
			t.Errorf("%s: Enable: %v, want ErrStateUnreadable", name, err)
		}
		if got, err := os.ReadFile(s.Path()); err != nil || string(got) != string(bad) {
			t.Errorf("%s: the file is now %q (%v)", name, got, err)
		}
		if err := s.Unreadable(); !errors.Is(err, ErrStateUnreadable) {
			t.Errorf("%s: Unreadable() = %v", name, err)
		}
	}
}

// A read that fails refuses its act alone: the extras stay listed, and the
// next act reads the file again and keeps what another console wrote in it.
func TestAFailedReadRefusesOneActOnly(t *testing.T) {
	dir := t.TempDir()
	s := Open(dir, t.Logf)
	install(t, s, named(t, "from-a"))
	install(t, Open(dir, t.Logf), named(t, "from-b"))

	// A directory in the file's place: a read fails, whoever runs the test.
	aside := s.Path() + "-aside"
	if err := os.Rename(s.Path(), aside); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(s.Path(), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enable("from-a", false); !errors.Is(err, ErrStateUnreadable) {
		t.Errorf("Enable: %v, want ErrStateUnreadable", err)
	}
	if err := s.Unreadable(); err != nil {
		t.Errorf("Unreadable() = %v after one failed read", err)
	}
	if all := s.Load(); len(all) != 1 || all[0].State != StateActive {
		t.Errorf("Load after one failed read: %+v", all)
	}

	if err := os.Remove(s.Path()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(aside, s.Path()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enable("from-a", false); err != nil {
		t.Errorf("Enable, the file readable again: %v", err)
	}
	if all := s.Load(); len(all) != 2 {
		t.Errorf("Load lists %d extras, want both consoles'", len(all))
	}
}
