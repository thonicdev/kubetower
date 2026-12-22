package extension

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func as(person string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if person != "" {
		r.AddCookie(&http.Cookie{Name: SessionCookie, Value: person})
	}
	return r
}

// counter is a read that counts how often it ran.
type counter struct{ n atomic.Int32 }

func (c *counter) read(v string) func() (string, error) {
	return func() (string, error) { c.n.Add(1); return v, nil }
}

func TestThePersonIsAHashNeverTheCookie(t *testing.T) {
	k, ok := Person(as("s3cret-session"))
	if !ok || k == "" || k == "s3cret-session" || len(k) != 32 {
		t.Errorf("key %q ok %v", k, ok)
	}
	if _, ok := Person(as("")); ok {
		t.Error("a request with no session got a key")
	}
	r := as("")
	r.Header.Set("Authorization", "Bearer t")
	if h, ok := Person(r); !ok || h == k {
		t.Errorf("a header sign-in: %q %v", h, ok)
	}
}

// The person is in the key: what was read for alice is never bob's, and
// another cluster or scope is another read.
func TestAReadIsHeldForItsPersonClusterAndScope(t *testing.T) {
	c := NewReadCache[string](8, time.Minute, nil)
	var reads counter
	for i := 0; i < 3; i++ {
		if v, _ := c.Read(as("alice"), "kind", "shop", reads.read("alice's")); v != "alice's" {
			t.Fatalf("alice got %q", v)
		}
	}
	if n := reads.n.Load(); n != 1 {
		t.Errorf("alice asked three times: %d reads", n)
	}
	if v, _ := c.Read(as("bob"), "kind", "shop", reads.read("bob's")); v != "bob's" {
		t.Errorf("bob was served %q", v)
	}
	c.Read(as("alice"), "prod", "shop", reads.read("x"))
	c.Read(as("alice"), "kind", "web", reads.read("x"))
	if n := reads.n.Load(); n != 4 || c.Len() != 4 {
		t.Errorf("%d reads, %d held, want 4 and 4", n, c.Len())
	}
}

func TestARequestWithNobodyIsNeverHeldNorShared(t *testing.T) {
	c := NewReadCache[string](8, time.Minute, nil)
	var reads counter
	c.Read(as(""), "kind", "", reads.read("x"))
	c.Read(as(""), "kind", "", reads.read("x"))
	if n := reads.n.Load(); n != 2 || c.Len() != 0 {
		t.Errorf("%d reads, %d held", n, c.Len())
	}
}

func TestAReadIsServedForItsTimeToLive(t *testing.T) {
	now := time.Unix(1000, 0)
	c := NewReadCache[string](8, time.Minute, func() time.Time { return now })
	var reads counter
	c.Read(as("alice"), "kind", "", reads.read("x"))
	now = now.Add(59 * time.Second)
	c.Read(as("alice"), "kind", "", reads.read("x"))
	if n := reads.n.Load(); n != 1 {
		t.Errorf("at 59 s: %d reads", n)
	}
	now = now.Add(2 * time.Second)
	c.Read(as("alice"), "kind", "", reads.read("x"))
	if n := reads.n.Load(); n != 2 {
		t.Errorf("at 61 s: %d reads, want a fresh one", n)
	}
}

// An expired answer goes the next time the cache is looked up, for any key:
// with room for eight, nothing is evicted, and still alice's expired reading
// is not kept once bob reads.
func TestAnExpiredAnswerIsDroppedAtTheNextLookup(t *testing.T) {
	now := time.Unix(1000, 0)
	c := NewReadCache[string](8, time.Minute, func() time.Time { return now })
	var reads counter
	c.Read(as("alice"), "kind", "", reads.read("x"))
	c.Read(as("alice"), "kind", "ns", reads.read("y"))
	now = now.Add(30 * time.Second)
	c.Read(as("bob"), "kind", "", reads.read("z"))
	if n := c.Len(); n != 3 {
		t.Fatalf("at 30 s: %d held, want 3", n)
	}
	now = now.Add(31 * time.Second)
	c.Read(as("carol"), "kind", "", reads.read("w"))
	if n := c.Len(); n != 2 {
		t.Errorf("at 61 s, after another key's read: %d held, want bob's and carol's", n)
	}
}

func TestAFailedReadIsNeverHeld(t *testing.T) {
	c := NewReadCache[string](8, time.Minute, nil)
	if _, err := c.Read(as("alice"), "kind", "", func() (string, error) { return "", errors.New("refused") }); err == nil {
		t.Fatal("the error was lost")
	}
	if c.Len() != 0 {
		t.Error("a failure was held")
	}
}

// An answer keep refuses goes to the request that read it, and is held only
// briefly: read once within that time, again past it. With no brief time it
// is not held at all.
func TestAnAnswerKeepRefusesIsHeldOnlyBriefly(t *testing.T) {
	now := time.Unix(0, 0)
	c := NewReadCache[string](8, time.Minute, func() time.Time { return now }).
		Keeping(func(v string) bool { return v != "partial" }, 5*time.Second)
	var reads counter
	if v, err := c.Read(as("alice"), "kind", "", reads.read("partial")); v != "partial" || err != nil {
		t.Fatalf("got %q, %v", v, err)
	}
	now = now.Add(4 * time.Second)
	if v, _ := c.Read(as("alice"), "kind", "", reads.read("whole")); v != "partial" || reads.n.Load() != 1 {
		t.Fatalf("within the brief time: %q after %d reads, want the refused one served", v, reads.n.Load())
	}
	now = now.Add(time.Second)
	c.Read(as("alice"), "kind", "", reads.read("whole"))
	now = now.Add(30 * time.Second)
	c.Read(as("alice"), "kind", "", reads.read("whole"))
	if n := reads.n.Load(); n != 2 || c.Len() != 1 {
		t.Errorf("%d reads, %d held: want the refused one read again past its time and the kept one held", n, c.Len())
	}

	never := NewReadCache[string](8, time.Minute, nil).Keeping(func(v string) bool { return v != "partial" }, 0)
	never.Read(as("alice"), "kind", "", reads.read("partial"))
	if never.Len() != 0 {
		t.Error("with no brief time, a refused answer was held")
	}
}

func TestTheLeastRecentlyUsedGoesFirst(t *testing.T) {
	c := NewReadCache[string](2, time.Minute, nil)
	var reads counter
	c.Read(as("a"), "kind", "", reads.read("x"))
	c.Read(as("b"), "kind", "", reads.read("x"))
	c.Read(as("a"), "kind", "", reads.read("x")) // a is the most recent
	c.Read(as("c"), "kind", "", reads.read("x")) // b goes
	if c.Len() != 2 {
		t.Fatalf("%d held", c.Len())
	}
	before := reads.n.Load()
	c.Read(as("a"), "kind", "", reads.read("x"))
	if reads.n.Load() != before {
		t.Error("the most recently used was evicted")
	}
	c.Read(as("b"), "kind", "", reads.read("x"))
	if reads.n.Load() != before+1 {
		t.Error("the least recently used was kept")
	}
}

// inFlight starts n requests for one key whose read waits on release, and
// returns once the read has started and the others had time to queue.
func inFlight(t *testing.T, c *ReadCache[string], n int, person func(int) *http.Request,
	read func() (string, error)) (results chan error, wait func()) {
	t.Helper()
	results = make(chan error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := c.Read(person(i), "kind", "", read)
			results <- err
		}()
	}
	return results, func() { wg.Wait(); close(results) }
}

// N concurrent viewers make one read, and every one gets its answer.
func TestConcurrentRequestsShareOneRead(t *testing.T) {
	c := NewReadCache[string](8, time.Minute, nil)
	var reads atomic.Int32
	started, release := make(chan struct{}), make(chan struct{})
	read := func() (string, error) {
		if reads.Add(1) == 1 {
			close(started)
		}
		<-release
		return "x", nil
	}
	results, wait := inFlight(t, c, 16, func(int) *http.Request { return as("alice") }, read)
	<-started
	time.Sleep(50 * time.Millisecond)
	close(release)
	wait()
	for err := range results {
		if err != nil {
			t.Error(err)
		}
	}
	if n := reads.Load(); n != 1 {
		t.Errorf("16 concurrent requests made %d reads", n)
	}
}

// A read in flight for alice is never bob's to share.
func TestAReadInFlightIsNotSharedAcrossPeople(t *testing.T) {
	c := NewReadCache[string](8, time.Minute, nil)
	var reads atomic.Int32
	release := make(chan struct{})
	read := func() (string, error) { reads.Add(1); <-release; return "x", nil }
	results, wait := inFlight(t, c, 4, func(i int) *http.Request { return as(fmt.Sprint("person-", i)) }, read)
	deadline := time.Now().Add(5 * time.Second)
	for reads.Load() < 4 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	close(release)
	wait()
	if n := reads.Load(); n != 4 {
		t.Errorf("4 people made %d reads", n)
	}
	_ = results
}

// The read ended because its own request went away: a waiter whose request
// is still there reads again rather than being answered "canceled".
func TestAWaiterReadsAgainWhenTheReaderLeft(t *testing.T) {
	c := NewReadCache[string](8, time.Minute, nil)
	ctx, cancel := context.WithCancel(context.Background())
	leader := as("alice").WithContext(ctx)
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := c.Read(leader, "kind", "", func() (string, error) {
			close(started)
			<-ctx.Done()
			return "", ctx.Err()
		})
		done <- err
	}()
	<-started
	got := make(chan string, 1)
	go func() {
		v, _ := c.Read(as("alice"), "kind", "", func() (string, error) { return "again", nil })
		got <- v
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("the reader: %v", err)
	}
	if v := <-got; v != "again" {
		t.Errorf("the waiter was answered %q", v)
	}
}

// A read that panics releases the requests waiting on it, with an error.
func TestAPanickingReadReleasesItsWaiters(t *testing.T) {
	c := NewReadCache[string](8, time.Minute, nil)
	started, release := make(chan struct{}), make(chan struct{})
	go func() {
		defer func() { _ = recover() }()
		c.Read(as("alice"), "kind", "", func() (string, error) { close(started); <-release; panic("boom") })
	}()
	<-started
	waited := make(chan error, 1)
	go func() {
		_, err := c.Read(as("alice"), "kind", "", func() (string, error) { return "x", nil })
		waited <- err
	}()
	time.Sleep(50 * time.Millisecond)
	close(release)
	select {
	case err := <-waited:
		if !errors.Is(err, errReadPanicked) {
			t.Errorf("the waiter: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the waiter was never released")
	}
}

// The brief time counts from when the answer came back: a part that failed
// after a 30 s timeout is held all the same, and a whole answer whose read
// took longer than the time to live is not stored, so it takes no live
// answer's slot (#583).
func TestTheBriefTimeCountsFromTheAnswer(t *testing.T) {
	now := time.Unix(0, 0)
	c := NewReadCache[string](1, time.Minute, func() time.Time { return now }).
		Keeping(func(v string) bool { return v != "partial" }, 5*time.Second)
	var reads counter
	slow := func(v string, took time.Duration) func() (string, error) {
		return func() (string, error) { now = now.Add(took); return reads.read(v)() }
	}
	for _, took := range []time.Duration{0, 5 * time.Second, 10 * time.Second, 30 * time.Second} {
		reads.n.Store(0)
		c.Read(as("alice"), "kind", "", slow("partial", took))
		now = now.Add(4 * time.Second)
		c.Read(as("alice"), "kind", "", slow("partial", took))
		if n := reads.n.Load(); n != 1 {
			t.Errorf("a part that failed after %v: %d reads within the brief time, want 1", took, n)
		}
		now = now.Add(time.Hour)
	}

	// Carol's read takes over a minute; bob's, made meanwhile, is live when
	// hers comes back.
	reads.n.Store(0)
	c.Read(as("carol"), "kind", "", func() (string, error) {
		now = now.Add(61 * time.Second)
		c.Read(as("bob"), "kind", "", slow("whole", 0))
		return reads.read("whole")()
	})
	c.Read(as("bob"), "kind", "", slow("whole", 0))
	if n := reads.n.Load(); n != 2 {
		t.Errorf("%d reads: an answer stored already expired evicted a live one", n)
	}
}

// A whole answer's age is its read's, from the start: a read of 30 s is served
// for 30 s more and no longer, which is how long a revoked grant can still be
// served from here.
func TestAWholeAnswersAgeCountsFromTheStartOfItsRead(t *testing.T) {
	now := time.Unix(1000, 0)
	c := NewReadCache[string](8, time.Minute, func() time.Time { return now })
	var reads counter
	slow := func() (string, error) { now = now.Add(30 * time.Second); return reads.read("whole")() }
	c.Read(as("alice"), "kind", "", slow)
	now = now.Add(29 * time.Second)
	c.Read(as("alice"), "kind", "", slow)
	if n := reads.n.Load(); n != 1 {
		t.Fatalf("59 s after the read began: %d reads, want the one held", n)
	}
	now = now.Add(time.Second)
	c.Read(as("alice"), "kind", "", slow)
	if n := reads.n.Load(); n != 2 {
		t.Errorf("a minute after the read began: %d reads, want a fresh one", n)
	}
}

// The brief time is at most the time to live.
func TestTheBriefTimeIsAtMostTheTimeToLive(t *testing.T) {
	c := NewReadCache[string](1, time.Minute, nil).Keeping(func(string) bool { return false }, time.Hour)
	if c.briefly != time.Minute {
		t.Errorf("brief time %v with a time to live of a minute", c.briefly)
	}
}

// ReadAs keys on the person it is given, as Read keys on the request's: an
// empty person is read on its own, never held.
func TestReadAsHoldsForTheNamedPersonOnly(t *testing.T) {
	c := NewReadCache[string](8, time.Minute, nil)
	var reads counter
	ctx := context.Background()
	c.ReadAs(ctx, "kind", "alice", "shop", reads.read("alice's"))
	if v, _ := c.ReadAs(ctx, "kind", "alice", "shop", reads.read("x")); v != "alice's" {
		t.Errorf("alice again got %q", v)
	}
	if v, _ := c.ReadAs(ctx, "kind", "bob", "shop", reads.read("bob's")); v != "bob's" {
		t.Errorf("bob was served %q", v)
	}
	c.ReadAs(ctx, "kind", "", "shop", reads.read("x"))
	c.ReadAs(ctx, "kind", "", "shop", reads.read("x"))
	if n := reads.n.Load(); n != 4 || c.Len() != 2 {
		t.Errorf("%d reads, %d held, want 4 and 2", n, c.Len())
	}
}

// Forget drops one cluster's answers, whoever they were read for, and only
// that cluster's.
func TestForgetDropsOneClustersAnswers(t *testing.T) {
	c := NewReadCache[string](8, time.Minute, nil)
	var reads counter
	ctx := context.Background()
	for _, k := range []struct{ cluster, person string }{{"kind", "alice"}, {"kind", "bob"}, {"prod", "alice"}} {
		c.ReadAs(ctx, k.cluster, k.person, "shop", reads.read(k.cluster))
	}
	c.Forget("kind")
	if c.Len() != 1 {
		t.Fatalf("%d held after forgetting kind, want prod's alone", c.Len())
	}
	if v, _ := c.ReadAs(ctx, "prod", "alice", "shop", reads.read("x")); v != "prod" {
		t.Errorf("prod's answer = %q, want it still held", v)
	}
	c.ReadAs(ctx, "kind", "alice", "shop", reads.read("x"))
	if n := reads.n.Load(); n != 4 {
		t.Errorf("%d reads, want kind's read again", n)
	}
}

// A read that began before a Forget of its cluster - a poll in flight while a
// Stop ran - is handed to whoever waited on it, and is neither stored nor
// joined: the next request reads what the write left.
func TestAReadInFlightAcrossAForgetIsNotHeld(t *testing.T) {
	c := NewReadCache[string](8, time.Minute, nil)
	ctx := context.Background()
	started, release := make(chan struct{}), make(chan struct{})
	got := make(chan string, 1)
	go func() {
		v, _ := c.ReadAs(ctx, "kind", "alice", "shop", func() (string, error) {
			close(started)
			<-release
			return "before the write", nil
		})
		got <- v
	}()
	<-started
	c.Forget("kind")
	// A request after the Forget does not join the read in flight.
	if v, _ := c.ReadAs(ctx, "kind", "alice", "shop", func() (string, error) { return "after the write", nil }); v != "after the write" {
		t.Errorf("a request after Forget was served %q", v)
	}
	close(release)
	if v := <-got; v != "before the write" {
		t.Errorf("the reader was handed %q", v)
	}
	if v, _ := c.ReadAs(ctx, "kind", "alice", "shop", func() (string, error) { return "read again", nil }); v != "after the write" {
		t.Errorf("held %q, want the answer read after the write, never the one from before", v)
	}
	// Another cluster's flight is untouched by kind's Forget.
	c.ReadAs(ctx, "prod", "alice", "shop", func() (string, error) { return "prod", nil })
	c.Forget("kind")
	if v, _ := c.ReadAs(ctx, "prod", "alice", "shop", func() (string, error) { return "x", nil }); v != "prod" {
		t.Errorf("prod's answer = %q after kind's Forget", v)
	}
}
