package launch

import (
	"errors"
	"slices"
	"testing"

	"github.com/thonicdev/kubetower/internal/hotbars"
)

type fakeConnections struct {
	contexts []string
	refuse   string
	off      []string
}

func (f *fakeConnections) Contexts() []string { return f.contexts }

func (f *fakeConnections) Disconnect(name string) error {
	if name == f.refuse {
		return errors.New("refused")
	}
	f.off = append(f.off, name)
	return nil
}

// A cluster removed from the rail is hidden on disk and disconnected in
// memory; after a restart it is disconnected again, so nothing asks it.
func TestARemovedClusterStaysDisconnectedAfterARestart(t *testing.T) {
	dir := t.TempDir()
	contexts := []string{"a", "b", "c"}
	if _, err := hotbars.New(dir, nil).Hide("b", contexts); err != nil {
		t.Fatal(err)
	}
	restarted := hotbars.New(dir, nil)
	conns := &fakeConnections{contexts: contexts}
	got := disconnectHidden(conns, restarted, false)
	if !slices.Equal(got, []string{"b"}) || !slices.Equal(conns.off, []string{"b"}) {
		t.Fatalf("disconnected %v (said %v), want [b]", conns.off, got)
	}
}

// Under the server profile a disconnect would be every person's: nothing.
func TestTheServerProfileDisconnectsNothingAtStartup(t *testing.T) {
	dir := t.TempDir()
	contexts := []string{"a", "b"}
	if _, err := hotbars.New(dir, nil).Hide("a", contexts); err != nil {
		t.Fatal(err)
	}
	conns := &fakeConnections{contexts: contexts}
	if got := disconnectHidden(conns, hotbars.New(dir, nil), true); len(got) != 0 || len(conns.off) != 0 {
		t.Fatalf("disconnected %v under the server profile", conns.off)
	}
}

// One refusal does not stop the others, and is not reported as done.
func TestARefusedDisconnectIsNotCountedAndTheOthersGoOn(t *testing.T) {
	dir := t.TempDir()
	contexts := []string{"a", "b", "c"}
	store := hotbars.New(dir, nil)
	for _, name := range []string{"a", "c"} {
		if _, err := store.Hide(name, contexts); err != nil {
			t.Fatal(err)
		}
	}
	conns := &fakeConnections{contexts: contexts, refuse: "a"}
	if got := disconnectHidden(conns, hotbars.New(dir, nil), false); !slices.Equal(got, []string{"c"}) {
		t.Fatalf("said %v, want [c]", got)
	}
}
