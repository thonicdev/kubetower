package events

import (
	"sync"
	"time"
)

// A narrowed all-namespaces read says that it was narrowed, not where, so the
// column asks each namespace a row can be in with a one-object read
// (findGaps). Those answers are held per person, so the builds that follow
// ask only about what is not held, and each build asks ProbesPerBuild at most,
// resuming where the person's previous build stopped.
const (
	// ProbesPerBuild is the most one-object reads one build makes. A
	// namespace past it is neither readable nor refused for that build: its
	// rows read partial, never whole and never unreadable.
	ProbesPerBuild = 60
	// ReadableTTL is how long a readable answer is held: a minute, as long
	// as the core holds an access review's answer (its revocation delay). A
	// grant revoked can read 0 here for about 2 min 45 s: the core's
	// minute (access.TTL), in which the probe may still be answered
	// readable, plus this minute, plus the 45 s an aggregate built on it
	// lives (CacheTTL), plus the time the probe itself took, since its
	// answer is stamped when it returns (one API call is bounded at 30 s,
	// internal/cluster/limits.go). That is 1 min 45 s more than the core
	// alone, plus that call. A held
	// answer carries no row: the narrowed read is made again at every
	// build, so a revoked grant stops its rows once the aggregate is
	// rebuilt, and the answer only decides whether a namespace that read
	// returned nothing from reads 0 or unreadable.
	ReadableTTL = time.Minute
	// RefusedTTL is how long a refusal is held. Longer, because a stale one
	// is safe: it reads unreadable, never a count, and a grant added since
	// shows at once wherever the narrowed read returns a row. Held a
	// minute, a person with more namespaces to ask about than two builds ask
	// would never see them all answered at once.
	RefusedTTL = 5 * time.Minute
	// MaxProbeAnswers is the most answers held, every person included, and
	// the most cursors; past it, an answer is not held and is asked again at
	// a later build.
	MaxProbeAnswers = 20000
)

// probeKey is one person's question: may they list resource in namespace.
// **The person is in the key**: an answer is about one person's grants and is
// never read for anybody else.
type probeKey struct{ cluster, person, resource, namespace string }

// probeOwner is whose builds a cursor resumes.
type probeOwner struct{ cluster, person string }

type probeAnswer struct {
	readable bool
	at       time.Time
}

// fresh is whether an answer is still served at now.
func (a probeAnswer) fresh(now time.Time) bool {
	ttl := RefusedTTL
	if a.readable {
		ttl = ReadableTTL
	}
	return now.Sub(a.at) < ttl
}

type probeCursor struct {
	// after is the order key (findGaps) of the last question asked.
	after string
	// at is when it was set, or when a probe of its builds last returned
	// (touch): it is dropped RefusedTTL later.
	at time.Time
}

// probeCache holds the answers of findGaps' one-object reads, and where each
// person's last build stopped asking. Safe for concurrent use; a nil cache
// holds nothing.
type probeCache struct {
	now func() time.Time
	// max is the most answers held, and the most cursors.
	max int

	mu      sync.Mutex
	held    map[probeKey]probeAnswer
	cursors map[probeOwner]probeCursor
}

func newProbeCache(now func() time.Time) *probeCache {
	return &probeCache{now: now, max: MaxProbeAnswers,
		held: map[probeKey]probeAnswer{}, cursors: map[probeOwner]probeCursor{}}
}

// answer is the held answer for k while fresh.
func (c *probeCache) answer(k probeKey) (readable, ok bool) {
	if c == nil {
		return false, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	a, ok := c.held[k]
	if !ok {
		return false, false
	}
	if !a.fresh(c.now()) {
		delete(c.held, k)
		return false, false
	}
	return a.readable, true
}

// hold keeps an answer: readable, or refused (extension.ErrDenied). Nothing
// else is held, a review that could not be made or a read that failed being
// likely gone at the next build.
func (c *probeCache) hold(k probeKey, readable bool) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if _, ok := c.held[k]; !ok && len(c.held) >= c.max {
		for key, a := range c.held {
			if !a.fresh(now) {
				delete(c.held, key)
			}
		}
		if len(c.held) >= c.max {
			return
		}
	}
	c.held[k] = probeAnswer{readable: readable, at: now}
}

// cursor is the order key after which o's next build starts asking, "" for
// the start.
func (c *probeCache) cursor(o probeOwner) string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cur, ok := c.cursors[o]
	if !ok || c.now().Sub(cur.at) >= RefusedTTL {
		delete(c.cursors, o)
		return ""
	}
	return cur.after
}

// resume records that o's build stopped asking after the order key after.
func (c *probeCache) resume(o probeOwner, after string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if _, ok := c.cursors[o]; !ok && len(c.cursors) >= c.max {
		for owner, cur := range c.cursors {
			if now.Sub(cur.at) >= RefusedTTL {
				delete(c.cursors, owner)
			}
		}
		if len(c.cursors) >= c.max {
			return
		}
	}
	c.cursors[o] = probeCursor{after: after, at: now}
}

// touch keeps o's cursor from now on, where it is: a build whose probes each
// run to their deadline can take as long as a cursor is held, and the next
// build would otherwise ask the same questions again. It never moves the
// cursor, which another of o's builds may have taken further.
func (c *probeCache) touch(o probeOwner) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if cur, ok := c.cursors[o]; ok {
		cur.at = c.now()
		c.cursors[o] = cur
	}
}

// Len is how many answers are held.
func (c *probeCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.held)
}
