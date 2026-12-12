package events

import (
	"sync"
	"time"
)

// A narrowed all-namespaces read says that it was narrowed, not where, so the
// column asks each namespace a row can be in with a one-object read
// (findGaps). Those answers are held per person, so the builds that follow
// ask only about what is not held, and each build asks ProbesPerBuild at most.
const (
	// ProbesPerBuild is the most one-object reads one build makes. A
	// namespace past it is neither readable nor refused for that build: its
	// rows read partial, never whole and never unreadable.
	ProbesPerBuild = 60
	// ProbeTTL is how long a probe's answer is held. A held answer carries
	// no row: the narrowed read is made again at every build, so a grant
	// revoked stops its rows at once. What a held answer decides, for a
	// namespace where that read returned nothing, is only whether its rows
	// read whole (0) or unreadable.
	ProbeTTL = 5 * time.Minute
	// MaxProbeAnswers is the most answers held, every person included; past
	// it, an answer is not held and is asked again at the next build.
	MaxProbeAnswers = 20000
)

// probeKey is one person's question: may they list resource in namespace.
// **The person is in the key**: an answer is about one person's grants and is
// never read for anybody else.
type probeKey struct{ cluster, person, resource, namespace string }

type probeAnswer struct {
	readable bool
	at       time.Time
}

// probeCache holds the answers of findGaps' one-object reads. Safe for
// concurrent use; a nil cache holds nothing.
type probeCache struct {
	now func() time.Time

	mu   sync.Mutex
	held map[probeKey]probeAnswer
}

func newProbeCache(now func() time.Time) *probeCache {
	return &probeCache{now: now, held: map[probeKey]probeAnswer{}}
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
	if c.now().Sub(a.at) >= ProbeTTL {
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
	if _, ok := c.held[k]; !ok && len(c.held) >= MaxProbeAnswers {
		for key, a := range c.held {
			if now.Sub(a.at) >= ProbeTTL {
				delete(c.held, key)
			}
		}
		if len(c.held) >= MaxProbeAnswers {
			return
		}
	}
	c.held[k] = probeAnswer{readable: readable, at: now}
}

// Len is how many answers are held.
func (c *probeCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.held)
}
