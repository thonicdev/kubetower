package hotbars

import (
	"runtime"
	"slices"
	"sync"
	"testing"

	"github.com/thonicdev/kubetower/internal/statefile"
)

// Remove is Hide plus a mark that survives a restart; Hide alone leaves none.
// Reveal clears it.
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

}

// IsRemoved answers yes for a mark of any age, read from the file or written
// since, and no once Reveal cleared it, for a hidden context, and for one
// never removed.
func TestIsRemovedReadsAMarkOfAnyAge(t *testing.T) {
	dir := t.TempDir()
	contexts := []string{"a", "b", "c", "d"}
	if _, err := New(dir, nil).Remove("a", contexts); err != nil {
		t.Fatal(err)
	}
	store := New(dir, nil)
	if _, err := store.Remove("b", contexts); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Hide("c", contexts); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"a": true, "b": true, "c": false, "d": false} {
		if got := store.IsRemoved(name); got != want {
			t.Errorf("IsRemoved(%s) = %v, want %v", name, got, want)
		}
	}
	if _, err := store.Reveal("a", contexts); err != nil {
		t.Fatal(err)
	}
	if store.IsRemoved("a") {
		t.Error("a revealed context still reads as removed")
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

// Back on the rail is back from a Remove, whichever way it came back: an
// Assign (a bar typed in Arrange) and a Place (a drag) clear the mark as
// Reveal does, in the same write, so a tile the rail draws is never one
// every connect refuses.
func TestAssignAndPlaceClearTheRemovedMark(t *testing.T) {
	contexts := []string{"a", "b", "c"}
	for name, back := range map[string]func(*Store) (Layout, error){
		"assign":            func(s *Store) (Layout, error) { return s.Assign("a", 2, contexts) },
		"place beside":      func(s *Store) (Layout, error) { return s.Place("a", "b", true, contexts) },
		"place onto itself": func(s *Store) (Layout, error) { return s.Place("a", "a", false, contexts) },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			store := New(dir, nil)
			if _, err := store.Remove("a", contexts); err != nil {
				t.Fatal(err)
			}
			layout, err := back(store)
			if err != nil {
				t.Fatal(err)
			}
			if slices.Contains(layout.Hidden, "a") {
				t.Fatalf("a is still hidden: %v", layout.Hidden)
			}
			if store.IsRemoved("a") {
				t.Error("a is back on the rail and still marked removed")
			}
			if got := New(dir, nil).Removed(contexts); len(got) != 0 {
				t.Errorf("removed %v after a restart, want none", got)
			}
		})
	}
}

// 0.8.0's Assign and Place put a removed tile back on the rail and kept its
// mark. Such a file loads with the mark dropped: a tile on the rail is never
// one every connect refuses. A mark on a hidden context still stands.
func TestAMarkOnAVisibleTileFromAnOlderFileIsDropped(t *testing.T) {
	dir := t.TempDir()
	contexts := []string{"a", "prod", "gone"}
	raw := `{"bars":[["a"],["prod"],null],"hidden":["gone"],"removed":["prod","gone"]}`
	if err := statefile.Write(New(dir, nil).path, []byte(raw)); err != nil {
		t.Fatal(err)
	}
	store := New(dir, nil)
	if store.IsRemoved("prod") {
		t.Error("prod is on the rail and still marked removed")
	}
	if !store.IsRemoved("gone") {
		t.Error("gone is hidden and lost its removed mark")
	}
	if got := store.Removed(contexts); !slices.Equal(got, []string{"gone"}) {
		t.Errorf("removed %v, want [gone]", got)
	}
}
