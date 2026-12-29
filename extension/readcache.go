package extension

import (
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"sync"
	"time"
)

// SessionCookie is the console's session cookie: internal/auth's default
// name, the only one the console sets, since nothing configures
// auth.Config.CookieName (TestTheSessionCookieIsTheConsoles in internal/auth
// fails when the two part). An extension is handed no identity, so Person
// tells people apart by the cookie their request carries.
const SessionCookie = "kubetower_session"

// Person names the person behind r for a cache, from the hash of the session
// cookie (or, for a client that signs in with a header, of the Authorization
// header): the cookie itself is never kept. A request with neither has no one
// to key on, and ok is false.
func Person(r *http.Request) (key string, ok bool) {
	var secret string
	if c, err := r.Cookie(SessionCookie); err == nil && c.Value != "" {
		secret = "cookie:" + c.Value
	} else if v := r.Header.Get("Authorization"); v != "" {
		secret = "header:" + v
	} else {
		return "", false
	}
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:16]), true
}

// ReadCache holds what an extension read for one person, for a short time,
// and shares one read between the requests that need it at once.
//
//   - Keyed by (cluster, person, scope). **The person is in the key**: what
//     was read through the Host was reviewed for that person, and is
//     never served to anybody else. A request with no one to key on (Person)
//     is read on its own and never held or shared.
//   - A whole answer is served for the cache's time to live, counted from
//     when its read started: that is how long a revoked grant goes on being
//     served from here, so it stays under a minute. A briefly held answer
//     (below) counts from its answer instead, so for it the bound is the
//     read's own duration plus the brief time.
//   - Concurrent requests for the same key share the one read in flight
//     (single flight): N viewers make one upstream read per time to live.
//   - A failed read is never held. Its error goes to the requests that waited
//     on it, except a read ended because its own request went away: a waiter
//     whose request is still there reads again.
//   - An answer the cache's keep refuses (Keeping) is held only briefly: it
//     goes to the request that read it and to those that waited on it, and
//     to whoever asks within that short time, counted from when the answer
//     came back, so a failure that lasts is
//     read once per it rather than at every request; the next poll, later,
//     reads again.
//   - At most entries answers are held, the least recently used going first.
//   - An expired answer is dropped the next time the cache is looked up,
//     whatever key is asked: an extension whose people stopped asking does not
//     keep their last readings - a Storage reading carries up to 5000 objects
//     a kind - until enough others push them out.
//
// What it serves is shared by every request that hits it: never changed after
// the read returns it. Safe for concurrent use; the zero value is not usable.
type ReadCache[V any] struct {
	entries int
	ttl     time.Duration
	now     func() time.Time
	keep    func(V) bool // nil holds every answer for ttl
	briefly time.Duration

	mu      sync.Mutex
	lru     *list.List // of *readEntry[V], most recently used first
	by      map[readKey]*list.Element
	flights map[readKey]*readFlight[V]
	// gens counts each cluster's Forget: a read that began before the last
	// one is not stored, nor joined by a request made after it.
	gens map[string]uint64
}

type readKey struct{ cluster, person, scope string }

type readEntry[V any] struct {
	key   readKey
	at    time.Time
	ttl   time.Duration
	value V
}

type readFlight[V any] struct {
	gen   uint64
	done  chan struct{}
	value V
	err   error
}

// errReadPanicked is what the requests waiting on a read that panicked get.
var errReadPanicked = errors.New("the shared read panicked")

// NewReadCache is a cache of at most entries answers, each served for ttl.
// now is its clock; nil is time.Now.
func NewReadCache[V any](entries int, ttl time.Duration, now func() time.Time) *ReadCache[V] {
	if now == nil {
		now = time.Now
	}
	return &ReadCache[V]{entries: entries, ttl: ttl, now: now, lru: list.New(),
		by: map[readKey]*list.Element{}, flights: map[readKey]*readFlight[V]{}, gens: map[string]uint64{}}
}

// Keeping makes c hold for its time to live only the answers keep accepts.
// An answer that is whole but carries a part that failed this time is held
// for briefly, well under the time between two polls: the requests made
// together share it, a failure that lasts is read at most once per briefly,
// and the next poll reads again. The brief time counts from when the answer
// came back, so a part that failed after a long timeout is held all the same;
// it is at most the time to live. Set before the cache is used; it returns c.
func (c *ReadCache[V]) Keeping(keep func(V) bool, briefly time.Duration) *ReadCache[V] {
	c.keep, c.briefly = keep, min(briefly, c.ttl)
	return c
}

// Read is the answer of read for the person behind r, in cluster and scope:
// the one held while fresh, the one in flight when another request is reading
// it, or read now.
func (c *ReadCache[V]) Read(r *http.Request, cluster, scope string, read func() (V, error)) (V, error) {
	person, ok := Person(r)
	if !ok {
		return read()
	}
	return c.ReadAs(r.Context(), cluster, person, scope, read)
}

// ReadAs is Read for a caller that has no request but knows whom it reads
// for: person names them as every read made for them is reviewed, so two
// callers with one person are served what either read. ctx ends the wait on
// a read in flight. An empty person is read on its own, never held or shared.
func (c *ReadCache[V]) ReadAs(ctx context.Context, cluster, person, scope string, read func() (V, error)) (V, error) {
	if person == "" {
		return read()
	}
	key := readKey{cluster: cluster, person: person, scope: scope}
	for {
		c.mu.Lock()
		c.sweep()
		if el, ok := c.by[key]; ok {
			c.lru.MoveToFront(el)
			c.mu.Unlock()
			return el.Value.(*readEntry[V]).value, nil
		}
		if f, ok := c.flights[key]; ok {
			c.mu.Unlock()
			select {
			case <-f.done:
			case <-ctx.Done():
				var zero V
				return zero, ctx.Err()
			}
			if f.err == nil {
				return f.value, nil
			}
			if readerGone(f.err) && ctx.Err() == nil {
				continue // the reader's request went away; this one has not
			}
			return f.value, f.err
		}
		f := &readFlight[V]{gen: c.gens[cluster], done: make(chan struct{})}
		c.flights[key] = f
		at := c.now()
		c.mu.Unlock()
		return c.lead(key, f, at, read)
	}
}

// lead makes the read of flight f and settles it, holding a success that keep
// accepts.
func (c *ReadCache[V]) lead(key readKey, f *readFlight[V], at time.Time, read func() (V, error)) (V, error) {
	settled := false
	defer func() {
		if settled {
			return
		}
		// read panicked: the waiters are released with an error, and the
		// panic goes on up this request's stack.
		c.mu.Lock()
		c.land(key, f)
		c.mu.Unlock()
		f.err = errReadPanicked
		close(f.done)
	}()
	f.value, f.err = read()
	settled = true
	c.mu.Lock()
	c.land(key, f)
	ttl := c.ttl
	if f.err == nil && c.keep != nil && !c.keep(f.value) {
		// The brief time counts from the answer, not from the read's start:
		// a part that failed after a 30 s timeout is still held (#583).
		ttl, at = c.briefly, c.now()
	}
	// An answer already expired is not stored: it would take the slot of a
	// live one. Nor one read before a Forget of its cluster: it is what the
	// write changed.
	if f.err == nil && ttl > 0 && c.now().Sub(at) < ttl && f.gen == c.gens[key.cluster] {
		if el, ok := c.by[key]; ok {
			c.lru.Remove(el)
		}
		c.by[key] = c.lru.PushFront(&readEntry[V]{key: key, at: at, ttl: ttl, value: f.value})
		for c.lru.Len() > c.entries {
			old := c.lru.Back()
			c.lru.Remove(old)
			delete(c.by, old.Value.(*readEntry[V]).key)
		}
	}
	c.mu.Unlock()
	close(f.done)
	return f.value, f.err
}

// land takes flight f off the flights, if it is still the one for key: a
// Forget may have let another start since. Called with c.mu held.
func (c *ReadCache[V]) land(key readKey, f *readFlight[V]) {
	if c.flights[key] == f {
		delete(c.flights, key)
	}
}

// sweep drops every expired answer. The list is ordered by use, not by age,
// so it is walked whole: entries is a few dozen. Called with c.mu held.
func (c *ReadCache[V]) sweep() {
	now := c.now()
	for el := c.lru.Front(); el != nil; {
		next := el.Next()
		if e := el.Value.(*readEntry[V]); now.Sub(e.at) >= e.ttl {
			c.lru.Remove(el)
			delete(c.by, e.key)
		}
		el = next
	}
}

// Forget drops every answer held for cluster, whoever it was read for: after
// a write there, the next request reads what the write left. A read in flight
// is left to finish for those already waiting on it, and is neither stored
// nor joined: a request made after Forget reads again.
func (c *ReadCache[V]) Forget(cluster string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gens[cluster]++
	for key := range c.flights {
		if key.cluster == cluster {
			delete(c.flights, key)
		}
	}
	for el := c.lru.Front(); el != nil; {
		next := el.Next()
		if e := el.Value.(*readEntry[V]); e.key.cluster == cluster {
			c.lru.Remove(el)
			delete(c.by, e.key)
		}
		el = next
	}
}

// Sweep drops every expired answer now, for a cache whose answers are too
// large to wait for the next lookup.
func (c *ReadCache[V]) Sweep() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sweep()
}

// Len is how many answers are held.
func (c *ReadCache[V]) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lru.Len()
}

func readerGone(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
