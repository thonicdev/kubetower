package cluster

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"k8s.io/client-go/rest"
)

// search makes requests as a search does, until n are made.
func search(t *testing.T, b *bucket, n int) {
	t.Helper()
	for range n {
		if err := errors.Join(b.spare(t.Context()), b.Wait(t.Context())); err != nil {
			t.Fatal(err)
		}
	}
}

func TestASearchAloneHasAllThatIsLeftAndNoMore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBucket()
		start := time.Now()
		search(t, b, clientBurst-pagesKept+5*clientQPS)
		if took := time.Since(start); took < 4500*time.Millisecond || took > 5500*time.Millisecond {
			t.Errorf("the burst and five seconds of it took %s", took)
		}
		if left := b.tokens.Tokens(); left < pagesKept-5 {
			t.Errorf("%.0f requests left to a page, want %d", left, pagesKept)
		}
	})
}

func TestAPageFindsItsPartInTheMiddleOfASearch(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBucket()
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		var made atomic.Int64
		for range 12 {
			go func() {
				for b.spare(ctx) == nil && b.Wait(ctx) == nil {
					made.Add(1)
				}
			}()
		}
		time.Sleep(10 * time.Second)
		start := time.Now()
		for range pagesKept - 15 {
			if err := b.Wait(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if took := time.Since(start); took > 50*time.Millisecond {
			t.Errorf("the page waited %s behind the searches", took)
		}

		// Pages that ask without end leave the searches their least, and no more.
		for range 4 {
			go func() {
				for b.Wait(ctx) == nil {
					continue
				}
			}()
		}
		time.Sleep(time.Second)
		before := made.Load()
		time.Sleep(10 * time.Second)
		if had := (made.Load() - before) / 10; had < searchLeast/2 || had > searchLeast+1 {
			t.Errorf("the searches made %d requests a second beside busy pages, want up to %d", had, searchLeast)
		}
	})
}

func TestASearchThatIsDroppedStopsWaiting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := newBucket()
		b.tokens.AllowN(time.Now(), clientBurst)
		b.least.Allow()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := b.spare(ctx); !errors.Is(err, context.Canceled) {
			t.Errorf("%v, want the search's own end", err)
		}
	})
}

// The two clients of a context ask one bucket, and a search asks that one.
func TestAClientAsksTheBucketOfItsCluster(t *testing.T) {
	m := &Manager{}
	limiter, ok := m.limiterFor("one").(*allowance)
	if !ok || m.limiterFor("one") != limiter || m.limiterFor("two") == limiter {
		t.Fatal("a context has not one bucket of its own")
	}
	// A write the bucket held back is marked as not sent by access.Limiter.
	if _, bare := limiter.RateLimiter.(*bucket); bare {
		t.Error("the clients are given the bucket without the mark of access.Limiter")
	}
	for limiter.TryAccept() {
		continue
	}
	if left := limiter.bucket.tokens.Tokens(); left >= 1 {
		t.Errorf("%.0f requests left in the bucket a search looks at, and the clients have none", left)
	}

	client := &Client{Config: &rest.Config{RateLimiter: limiter}}
	limiter.bucket.least.Allow()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Millisecond)
	defer cancel()
	if err := client.Spare(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("%v: a search does not wait for the bucket of its cluster", err)
	}
}
