package cluster

import (
	"context"
	"time"

	"golang.org/x/time/rate"
	"k8s.io/client-go/util/flowcontrol"
)

// What a search by name may ask of a cluster, out of the one bucket its clients
// share (limits.go): all that the pages leave, and searchLeast where they leave
// nothing. The ceiling stays clientQPS.
const (
	// pagesKept is the part of the burst a search does not touch: what a page
	// opened in the middle of one finds there.
	pagesKept = 60
	// searchLeast is what the searches of a cluster have a second, however busy
	// its pages are.
	searchLeast = 25
	// spareAgain is how often a search that waits looks again.
	spareAgain = 20 * time.Millisecond
)

// bucket is a cluster's allowance. tokens is the whole of it; least only counts
// what the searches were let through below pagesKept.
type bucket struct {
	tokens, least *rate.Limiter
}

func newBucket() *bucket {
	return &bucket{tokens: rate.NewLimiter(clientQPS, clientBurst), least: rate.NewLimiter(searchLeast, 1)}
}

func (b *bucket) TryAccept() bool                { return b.tokens.Allow() }
func (b *bucket) Accept()                        { _ = b.tokens.Wait(context.Background()) }
func (b *bucket) Wait(ctx context.Context) error { return b.tokens.Wait(ctx) }
func (b *bucket) Stop()                          {}
func (b *bucket) QPS() float32                   { return clientQPS }

// spare returns once a request that can wait may be made. It takes no token:
// the request does, as any other.
func (b *bucket) spare(ctx context.Context) error {
	for b.tokens.Tokens() <= pagesKept && !b.least.Allow() {
		select {
		case <-time.After(spareAgain):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return ctx.Err()
}

// allowance is the limiter a context's clients are given, and its bucket.
type allowance struct {
	flowcontrol.RateLimiter
	bucket *bucket
}

// Spare returns once the pages of this cluster leave room for a request that
// can wait, which a search by name asks before each of its own.
func (c *Client) Spare(ctx context.Context) error {
	if c.Config != nil {
		if a, ok := c.Config.RateLimiter.(*allowance); ok {
			return a.bucket.spare(ctx)
		}
	}
	return ctx.Err()
}
