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
