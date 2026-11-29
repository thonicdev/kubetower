package storage

import (
	"net/http"
	"sync"
	"testing"
	"time"
)

const page = "/x/kind/" + Key + "/"

// One read per person, cluster and namespace while it is fresh: the
// Overview's tile, the page and the tabs, asked again, read the cluster once;
// another person, or another namespace, is another read.
func TestAReadIsHeldPerPersonForAMinute(t *testing.T) {
	at(t)
	h := shop(t)
	s := New()
	serveAs(t, s, h, page, "alice")
	serveAs(t, s, h, page, "alice")
	if n := h.listsOf("persistentvolumeclaims"); n != 1 {
		t.Errorf("alice asked twice: %d claim reads", n)
	}
	serveAs(t, s, h, page+"claim/shop/cache", "alice")
	serveAs(t, s, h, page+"pod/shop/db-0", "alice")
	if n := h.listsOf("persistentvolumeclaims"); n != 2 { // the namespace's, once for both tabs
		t.Errorf("the two tabs of shop: %d claim reads, want 2", n)
	}
	serveAs(t, s, h, page, "bob")
	if n := h.listsOf("persistentvolumeclaims"); n != 3 {
		t.Errorf("bob was served alice's read: %d claim reads", n)
	}

	was := now
	now = func() time.Time { return testNow.Add(59 * time.Second) }
	serveAs(t, s, h, page, "alice")
	if n := h.listsOf("persistentvolumeclaims"); n != 3 {
		t.Errorf("at 59 s: %d claim reads", n)
	}
	now = func() time.Time { return testNow.Add(61 * time.Second) }
	serveAs(t, s, h, page, "alice")
	if n := h.listsOf("persistentvolumeclaims"); n != 4 {
		t.Errorf("at 61 s: %d claim reads, want a fresh one", n)
	}
	now = was
}

// A request with nobody behind it is read every time and never held.
func TestARequestWithNoSessionIsReadEachTime(t *testing.T) {
	at(t)
	h := shop(t)
	s := New()
	serveAs(t, s, h, page, "")
	serveAs(t, s, h, page, "")
	if n := h.listsOf("persistentvolumeclaims"); n != 2 || s.cache.Len() != 0 {
		t.Errorf("%d claim reads, %d held", n, s.cache.Len())
	}
}

// N viewers opening the Overview together make one read of the cluster.
func TestConcurrentViewersShareOneRead(t *testing.T) {
	at(t)
	h := shop(t)
	h.hold = make(chan struct{})
	s := New()
	const viewers = 8
	codes := make(chan int, viewers)
	var wg sync.WaitGroup
	for i := 0; i < viewers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes <- serveAs(t, s, h, page, "alice").Code
		}()
	}
	deadline := time.Now().Add(5 * time.Second)
	for h.listsOf("persistentvolumeclaims") == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	close(h.hold)
	wg.Wait()
	close(codes)
	for code := range codes {
		if code != http.StatusOK {
			t.Errorf("a viewer was answered %d", code)
		}
	}
	if n := h.listsOf("persistentvolumeclaims"); n != 1 {
		t.Errorf("%d viewers made %d claim reads, want 1", viewers, n)
	}
}

// The pods and the StatefulSets are read at most listLimit each, like the
// claims, the volumes and the classes.
func TestEveryListIsCapped(t *testing.T) {
	at(t)
	h := shop(t)
	serve(t, h, page)
	for _, resource := range []string{"pods", "statefulsets", "persistentvolumeclaims", "persistentvolumes", "storageclasses"} {
		found := false
		for _, q := range h.listed {
			if q.GVR.Resource != resource {
				continue
			}
			found = true
			if q.Limit != listLimit {
				t.Errorf("%s read with limit %d, want %d", resource, q.Limit, listLimit)
			}
		}
		if !found {
			t.Errorf("%s not read", resource)
		}
	}
}
