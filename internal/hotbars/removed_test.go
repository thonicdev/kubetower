package hotbars

import (
	"runtime"
	"slices"
	"sync"
	"testing"

	"github.com/thonicdev/kubetower/internal/statefile"
)

// Remove is Hide plus a mark that survives a restart; Hide alone leaves none.
// Reveal and Unremove clear it.
func TestRemoveIsMarkedAcrossARestartAndHideIsNot(t *testing.T) {
	dir := t.TempDir()
	contexts := []string{"a", "b", "c"}
	store := New(dir, nil)
	if _, err := store.Remove("a", contexts); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Hide("b", contexts); err != nil {
		t.Fatal(err)
	}
	restarted := New(dir, nil)
	if got := restarted.Removed(contexts); !slices.Equal(got, []string{"a"}) {
		t.Fatalf("removed %v after a restart, want [a]: a hide is not a removal", got)
	}
	if got := restarted.Arrangement(contexts).Hidden; !slices.Contains(got, "a") || !slices.Contains(got, "b") {
		t.Fatalf("hidden %v, want a and b", got)
	}

	if _, err := restarted.Reveal("a", contexts); err != nil {
		t.Fatal(err)
	}
	if got := New(dir, nil).Removed(contexts); len(got) != 0 {
		t.Fatalf("removed %v after Reveal, want none", got)
	}

	if _, err := restarted.Remove("c", contexts); err != nil {
		t.Fatal(err)
	}
	if err := restarted.Unremove("c", restarted.Stamp()); err != nil {
		t.Fatal(err)
	}
	again := New(dir, nil)
	if got := again.Removed(contexts); len(got) != 0 {
		t.Fatalf("removed %v after Unremove, want none", got)
	}
	if !slices.Contains(again.Arrangement(contexts).Hidden, "c") {
		t.Fatal("Unremove revealed the tile: it only clears the mark")
	}
}

// A connect clears only the marks written before it started: a Remove that
// lands while it runs keeps its mark, and a mark from the file (stamp 0) or
// from before the stamp is cleared.
func TestUnremoveKeepsAMarkWrittenAfterItsStamp(t *testing.T) {
	dir := t.TempDir()
	contexts := []string{"a", "b"}
	if _, err := New(dir, nil).Remove("a", contexts); err != nil {
		t.Fatal(err)
	}
	store := New(dir, nil)
	if _, err := store.Remove("b", contexts); err != nil {
		t.Fatal(err)
	}

	stamp := store.Stamp()
	// a was marked before the restart and b before the stamp: both cleared.
	for _, name := range []string{"a", "b"} {
		if err := store.Unremove(name, stamp); err != nil {
			t.Fatal(err)
		}
	}
	if got := store.Removed(contexts); len(got) != 0 {
		t.Fatalf("removed %v, want none: both marks predate the stamp", got)
	}

	stamp = store.Stamp()
	if _, err := store.Remove("a", contexts); err != nil {
		t.Fatal(err)
	}
	if err := store.Unremove("a", stamp); err != nil {
		t.Fatal(err)
	}
	if got := New(dir, nil).Removed(contexts); !slices.Equal(got, []string{"a"}) {
		t.Fatalf("removed %v after a restart, want [a]: the Remove came after the connect began", got)
	}
}

// Remove and Unremove from two goroutines: the Remove started after the
// stamp, so whichever takes the lock first, the mark stays.
func TestARemoveDuringAConnectKeepsItsMarkUnderConcurrency(t *testing.T) {
	contexts := []string{"a"}
	for range 200 {
		store := New("", nil)
		stamp := store.Stamp()
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := store.Remove("a", contexts); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			if err := store.Unremove("a", stamp); err != nil {
				t.Error(err)
			}
		}()
		wg.Wait()
		if got := store.Removed(contexts); !slices.Equal(got, []string{"a"}) {
			t.Fatalf("removed %v, want [a]", got)
		}
	}
}

// markedButShown names a context marked removed and not hidden: a tile on the
// rail that the next start disconnects. Read under the lock, as one state.
func (s *Store) markedButShown() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, name := range s.removed {
		if !statefile.Contains(s.hidden, name) {
			return name
		}
	}
	return ""
}

// Remove and Reveal racing on one context: at no moment, and not at the end,
// is a visible tile marked removed. The hide and the mark are one write, and
// Reveal clears both in one.
func TestARevealDuringARemoveLeavesNoVisibleMarkedTile(t *testing.T) {
	contexts := []string{"a", "b"}
	// In memory: the race is between the locks, not in the file.
	store := New("", nil)
	stop := make(chan struct{})
	seen := make(chan string, 1)
	var watch sync.WaitGroup
	watch.Add(1)
	go func() {
		defer watch.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			if name := store.markedButShown(); name != "" {
				select {
				case seen <- name:
				default:
				}
				return
			}
			runtime.Gosched()
		}
	}()

	for range 2000 {
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := store.Remove("a", contexts); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			if _, err := store.Reveal("a", contexts); err != nil {
				t.Error(err)
			}
		}()
		wg.Wait()
		if name := store.markedButShown(); name != "" {
			close(stop)
			watch.Wait()
			t.Fatalf("%s is on the rail and marked removed after a Remove and a Reveal", name)
		}
	}
	close(stop)
	watch.Wait()
	select {
	case name := <-seen:
		t.Fatalf("%s was on the rail and marked removed while a Remove ran", name)
	default:
	}
}

// RemovedSince tells a mark written after a stamp from one written before it,
// and answers no for a context with no mark at all.
func TestRemovedSinceTellsAMarkWrittenDuringAConnect(t *testing.T) {
	s := New("", nil)
	all := []string{"a", "b", "c"}
	if _, err := s.Remove("a", all); err != nil {
		t.Fatal(err)
	}
	stamp := s.Stamp()
	if s.RemovedSince("a", stamp) {
		t.Error("a mark written before the stamp reads as written since")
	}
	if _, err := s.Remove("b", all); err != nil {
		t.Fatal(err)
	}
	if !s.RemovedSince("b", stamp) {
		t.Error("a mark written after the stamp reads as older")
	}
	if s.RemovedSince("c", stamp) {
		t.Error("a context never removed reads as removed")
	}
	if _, err := s.Reveal("b", all); err != nil {
		t.Fatal(err)
	}
	if s.RemovedSince("b", stamp) {
		t.Error("a revealed context still reads as removed")
	}
}
