package hotbars

import (
	"slices"
	"testing"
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
	if err := restarted.Unremove("c"); err != nil {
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
