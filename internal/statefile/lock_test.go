package statefile

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A lock held is waited for, and let go once; its file is made and stays.
func TestLockWaitsForTheOneThatHoldsIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state", "some.lock")
	release, err := Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	taken := make(chan func())
	go func() {
		next, err := Lock(path)
		if err != nil {
			t.Error(err)
			next = func() {}
		}
		taken <- next
	}()
	select {
	case <-taken:
		t.Fatal("taken while it was held")
	case <-time.After(100 * time.Millisecond):
	}
	release()
	select {
	case next := <-taken:
		next()
	case <-time.After(10 * time.Second):
		t.Fatal("not taken once it was let go")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}
