package custom

import (
	"fmt"
	"sync"
	"testing"
)

// named is the valid manifest under another id.
func named(t *testing.T, id string) []byte {
	t.Helper()
	return edit(t, func(m map[string]any) { m["id"] = id })
}

// Two consoles on one state directory each install from a store opened before
// the other's install: neither writes the other's pin away.
func TestTwoStoresOnOneDirectoryKeepEachOthersPins(t *testing.T) {
	dir := t.TempDir()
	a, b := Open(dir, t.Logf), Open(dir, t.Logf)
	install(t, a, named(t, "from-a"))
	install(t, b, named(t, "from-b"))
	if _, err := a.Enable("from-a", false); err != nil {
		t.Fatalf("Enable: %v", err)
	}

	got := map[string]State{}
	for _, e := range Open(dir, t.Logf).Load() {
		got[e.ID] = e.State
	}
	if got["from-a"] != StateDisabled || got["from-b"] != StateActive || len(got) != 2 {
		t.Errorf("a third store loads %v, want from-a disabled and from-b active", got)
	}
}

// The same, at once: the lock keeps one store's read-modify-write from
// interleaving with the other's.
func TestTwoStoresInstallingAtOnceKeepEveryPin(t *testing.T) {
	dir := t.TempDir()
	stores := []*Store{Open(dir, t.Logf), Open(dir, t.Logf)}
	const each = 20
	var wg sync.WaitGroup
	for i, s := range stores {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := range each {
				if _, err := s.Install(named(t, fmt.Sprintf("store-%d-extra-%d", i, n))); err != nil {
					t.Errorf("Install: %v", err)
				}
			}
		}()
	}
	wg.Wait()

	all := Open(dir, t.Logf).Load()
	if len(all) != len(stores)*each {
		t.Fatalf("a third store loads %d extras, want %d", len(all), len(stores)*each)
	}
	for _, e := range all {
		if e.State != StateActive {
			t.Errorf("%s: %s %v", e.ID, e.State, e.Reasons)
		}
	}
}
