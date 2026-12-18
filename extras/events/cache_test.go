package events

import (
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestTheCacheIsKeyedByPerson(t *testing.T) {
	h := rolloutCluster(t, testNow.Add(-20*time.Minute), testNow.Add(-15*time.Minute))
	e := newExt()

	for i := 0; i < 3; i++ {
		if rec := serve(t, e, h, "/?namespace=shop", "alice"); rec.Code != 200 {
			t.Fatal(rec.Body.String())
		}
	}
	if n := h.listsOf("events"); n != 2 { // the namespace's Events and the nodes' NodeNotReady, once
		t.Errorf("alice asked three times: %d event reads, want one build (2 reads)", n)
	}
	// Another person is never served what was read for alice.
	serve(t, e, h, "/?namespace=shop", "bob")
	if n := h.listsOf("events"); n != 4 {
		t.Errorf("bob was served alice's aggregate: %d event reads", n)
	}
	// Another namespace or window is another aggregate.
	serve(t, e, h, "/?namespace=shop&window=3h", "alice")
	serve(t, e, h, "/", "alice")
	if n := e.cache.Len(); n != 4 {
		t.Errorf("cache holds %d, want 4 (alice x3, bob)", n)
	}
	// The page, the object and the line share one aggregate.
	before := h.listsOf("events")
	serve(t, e, h, "/object/deployments/shop/web", "alice")
	serve(t, e, h, "/line/deployments/shop/web", "alice")
	if h.listsOf("events") != before {
		t.Errorf("object and line did not reuse the aggregate: %d -> %d", before, h.listsOf("events"))
	}
}

func TestARequestWithNoSessionIsNeverCached(t *testing.T) {
	h := rolloutCluster(t, testNow.Add(-20*time.Minute), testNow.Add(-15*time.Minute))
	e := newExt()
	serve(t, e, h, "/", "")
	serve(t, e, h, "/", "")
	if e.cache.Len() != 0 || h.listsOf("events") != 2 {
		t.Errorf("cache %d, event reads %d: with nobody to key on, each answer is read again", e.cache.Len(), h.listsOf("events"))
	}
}

func TestTheCacheExpiresAfterItsTimeToLive(t *testing.T) {
	h := rolloutCluster(t, testNow.Add(-20*time.Minute), testNow.Add(-15*time.Minute))
	now := testNow
	e := newExt()
	e.now = func() time.Time { return now }
	serve(t, e, h, "/", "alice")
	now = now.Add(CacheTTL - time.Second)
	serve(t, e, h, "/", "alice")
	if n := h.listsOf("events"); n != 1 {
		t.Errorf("a second before %v: %d reads", CacheTTL, n)
	}
	now = now.Add(2 * time.Second)
	serve(t, e, h, "/", "alice")
	if n := h.listsOf("events"); n != 2 {
		t.Errorf("a second after %v: %d reads, want a fresh one", CacheTTL, n)
	}
}

func TestTheCacheHoldsThirtyTwoLeastRecentlyUsedOut(t *testing.T) {
	h := newHost(t)
	e := newExt()
	for i := 0; i < CacheEntries+10; i++ {
		serve(t, e, h, "/", fmt.Sprintf("person-%d", i))
	}
	if n := e.cache.Len(); n != CacheEntries {
		t.Fatalf("cache holds %d, want %d", n, CacheEntries)
	}
	reads := h.listsOf("events")
	serve(t, e, h, "/", "person-0") // evicted: read again
	if h.listsOf("events") != reads+1 {
		t.Error("the oldest entry was not evicted")
	}
	reads = h.listsOf("events")
	serve(t, e, h, "/", "person-41") // the newest: still held
	if h.listsOf("events") != reads {
		t.Error("the newest entry was evicted")
	}
}

func TestAFailedBuildIsNotHeld(t *testing.T) {
	h := newHost(t)
	h.denied["events"] = true
	e := newExt()
	if rec := serve(t, e, h, "/", "alice"); rec.Code != http.StatusForbidden {
		t.Fatalf("%d", rec.Code)
	}
	if e.cache.Len() != 0 {
		t.Error("a refusal was cached")
	}
}

// The page polls every POLL_MS; an aggregate held for that long or less is
// gone at every poll, and each poll reads the cluster again.
func TestTheCacheOutlivesThePoll(t *testing.T) {
	src, err := os.ReadFile("../../web/app/extras/events/data.ts")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`export const POLL_MS = ([0-9_]+);`).FindSubmatch(src)
	if m == nil {
		t.Fatal("POLL_MS is not in data.ts")
	}
	ms, err := strconv.Atoi(strings.ReplaceAll(string(m[1]), "_", ""))
	if err != nil {
		t.Fatal(err)
	}
	if poll := time.Duration(ms) * time.Millisecond; CacheTTL <= poll {
		t.Errorf("CacheTTL %v is not longer than the page's poll %v", CacheTTL, poll)
	}
}

// N viewers asking for one aggregate at once make one read of the cluster,
// and each of them is answered.
func TestConcurrentViewersShareOneRead(t *testing.T) {
	h := rolloutCluster(t, testNow.Add(-20*time.Minute), testNow.Add(-15*time.Minute))
	h.hold = make(chan struct{})
	e := newExt()
	const viewers = 8
	codes := make(chan int, viewers)
	var wg sync.WaitGroup
	for i := 0; i < viewers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes <- serve(t, e, h, "/?namespace=shop", "alice").Code
		}()
	}
	// Every viewer is in: the first read waits on hold, the others on it.
	deadline := time.Now().Add(5 * time.Second)
	for h.listsOf("events") == 0 && time.Now().Before(deadline) {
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
	if n := h.listsOf("events"); n != 2 { // one build: the namespace's Events and the nodes'
		t.Errorf("%d viewers made %d event reads, want one build (2 reads)", viewers, n)
	}
}

// UnsettledTTL is at most a third of the shortest poll that reads the
// cluster (the page's POLL_MS, the resource list's column every 15 s), so a
// failure held briefly is never the answer two polls in a row.
func TestABriefHoldIsWellUnderThePolls(t *testing.T) {
	polls := map[string]*regexp.Regexp{
		"../../web/app/extras/events/data.ts":                   regexp.MustCompile(`export const POLL_MS = ([0-9_]+);`),
		"../../web/ui/src/pages/resources/extensionColumns.tsx": regexp.MustCompile(`refetchInterval: ([0-9_]+),`),
	}
	for file, re := range polls {
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		m := re.FindSubmatch(src)
		if m == nil {
			t.Fatalf("no poll in %s", file)
		}
		ms, err := strconv.Atoi(strings.ReplaceAll(string(m[1]), "_", ""))
		if err != nil {
			t.Fatal(err)
		}
		if poll := time.Duration(ms) * time.Millisecond; UnsettledTTL > poll/3 {
			t.Errorf("UnsettledTTL %v is more than a third of %s's poll %v", UnsettledTTL, file, poll)
		}
	}
}
