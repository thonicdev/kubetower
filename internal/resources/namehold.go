package resources

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"k8s.io/client-go/util/flowcontrol"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/identity"
	"github.com/thonicdev/kubetower/safego"
)

const (
	// NamesKept is how long a search is answered from the names already read.
	NamesKept = 30 * time.Second
	// NamesHeld is the most names kept at once, for everybody. Past it the
	// oldest reads go first.
	NamesHeld = 200_000

	// namesLeft is how long a read goes on with nobody waiting for it: between
	// two letters a search is dropped and the next one joins its reads.
	namesLeft = 3 * time.Second
	// namesWait bounds one read of a kind.
	namesWait = 30 * time.Second

	// What the searches of one cluster may ask of it, out of the 50 requests a
	// second and the burst of 300 every page shares (internal/cluster): half, so
	// a page is never behind them. The burst is one first search of a large
	// cluster, a dozen kinds of a dozen pages.
	searchQPS   = 25
	searchBurst = 150
)

// NameHold keeps the names a search has read, so the next letter reads nothing
// again, and holds the searches of a cluster to their share of its requests.
//
// What one person's search read answers that person alone, in the session that
// read it, and their rights are reviewed again each time (access.List). A read
// that failed is not kept. One that stopped at NamesRead is kept as that, never
// as the whole kind.
//
// The zero value is ready to use.
type NameHold struct {
	mu      sync.Mutex
	reads   map[nameKey]*nameRead
	buckets map[string]flowcontrol.RateLimiter
}

type nameKey struct {
	cluster, selector string
	person            [sha256.Size]byte
	attrs             access.Attributes
	narrowing         bool
}

// nameRead is one read, under way until done is closed. names and err are
// written before that; the rest is under the mutex of NameHold. left is when
// the last one who waited went.
type nameRead struct {
	done    chan struct{}
	names   []Named
	err     error
	over    bool
	ended   time.Time
	cancel  context.CancelFunc
	waiting int
	left    time.Time
}

// Names is Names, answered from what this person's last search read.
func (h *NameHold) Names(ctx context.Context, r Reader, q Question) ([]Named, access.Visible, error) {
	return namesFrom(ctx, r, q, func(ctx context.Context) ([]Named, error) {
		key := nameKey{cluster: r.Cluster, selector: r.Selector, person: personOf(ctx), attrs: q.Attrs, narrowing: access.Narrowing(ctx)}
		return h.ask(ctx, key, func(ctx context.Context) ([]Named, error) {
			return readNames(ctx, r, q, h.bucket(r.Cluster).Wait)
		})
	})
}

// ask waits for the names of key, which read reads when nobody has.
func (h *NameHold) ask(ctx context.Context, key nameKey, read func(context.Context) ([]Named, error)) ([]Named, error) {
	one := h.join(ctx, key, read)
	defer h.leave(key, one)
	select {
	case <-one.done:
		return slices.Clone(one.names), one.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Forget drops what was read of a cluster, and stops what is being read.
func (h *NameHold) Forget(cluster string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for key, one := range h.reads {
		if key.cluster == cluster {
			h.drop(key, one)
		}
	}
}

// personOf tells one person's session from another, with the groups their
// rights are reviewed with. Length-prefixed, so no name spells another's.
func personOf(ctx context.Context) [sha256.Size]byte {
	who, _ := identity.From(ctx)
	groups := slices.Clone(who.Groups)
	slices.Sort(groups)
	h := sha256.New()
	for _, part := range append([]string{who.Key(), who.Session}, groups...) {
		fmt.Fprintf(h, ":%d:%s", len(part), part)
	}
	return [sha256.Size]byte(h.Sum(nil))
}

// bucket is the share of one cluster's requests its searches have.
func (h *NameHold) bucket(cluster string) flowcontrol.RateLimiter {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.buckets == nil {
		h.buckets = map[string]flowcontrol.RateLimiter{}
	}
	if h.buckets[cluster] == nil {
		h.buckets[cluster] = flowcontrol.NewTokenBucketRateLimiter(searchQPS, searchBurst)
	}
	return h.buckets[cluster]
}

// join waits for the read of key: the one kept, the one under way, or a new one.
func (h *NameHold) join(ctx context.Context, key nameKey, read func(context.Context) ([]Named, error)) *nameRead {
	h.mu.Lock()
	defer h.mu.Unlock()
	one := h.reads[key]
	if one == nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), namesWait)
		one = &nameRead{done: make(chan struct{}), cancel: cancel}
		if h.reads == nil {
			h.reads = map[nameKey]*nameRead{}
		}
		h.reads[key] = one
		var names []Named
		safego.Go("search: reading names", func() (err error) {
			names, err = read(ctx)
			return err
		}, func(err error) { h.ended(key, one, names, err) })
	}
	one.waiting++
	return one
}

// leave stops a read nobody comes back to.
func (h *NameHold) leave(key nameKey, one *nameRead) {
	h.mu.Lock()
	defer h.mu.Unlock()
	one.waiting--
	if one.waiting > 0 || one.over {
		return
	}
	one.left = time.Now()
	safego.AfterFunc("search: a read nobody waits for", namesLeft, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if one.waiting == 0 && !one.over && time.Since(one.left) >= namesLeft {
			h.drop(key, one)
		}
	})
}

// ended keeps what a read answered, for NamesKept.
func (h *NameHold) ended(key nameKey, one *nameRead, names []Named, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	one.cancel()
	one.over, one.ended, one.err = true, time.Now(), err
	if err == nil {
		one.names = names
	}
	close(one.done)
	if h.reads[key] != one {
		return // forgotten while it ran
	}
	if err != nil && !errors.Is(err, ErrTooManyNames) {
		delete(h.reads, key)
		return
	}
	h.fit()
	safego.AfterFunc("search: letting names go", NamesKept, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.drop(key, one)
	})
}

// fit drops the oldest reads until NamesHeld names are left, under h.mu.
func (h *NameHold) fit() {
	total := 0
	for _, one := range h.reads {
		total += len(one.names)
	}
	for total > NamesHeld {
		var oldest nameKey
		var found *nameRead
		for key, one := range h.reads {
			if len(one.names) > 0 && (found == nil || one.ended.Before(found.ended)) {
				oldest, found = key, one
			}
		}
		total -= len(found.names)
		h.drop(oldest, found)
	}
}

// drop forgets one read, and stops it if it runs, under h.mu.
func (h *NameHold) drop(key nameKey, one *nameRead) {
	one.cancel()
	if h.reads[key] == one {
		delete(h.reads, key)
	}
}
