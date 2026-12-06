package events

import "time"

// The aggregate of a (cluster, person, namespace, window) is held for 45
// seconds, 32 of them at most, through extension.ReadCache: the page, the tab
// and the panel lines open together, and the page polling every POLL_MS
// (web/app/extras/events/data.ts), read the cluster once per time to live, and
// concurrent requests for one aggregate share its read.
//
// An aggregate with a read that failed for a passing reason (a timeout, a
// 5xx), rather than a refusal, is answered and not held (aggregate.settled):
// the next request reads again instead of being served its gap.
const (
	// CacheTTL is how long an aggregate is served. Strictly longer than the
	// page's poll: its age counts from the start of the read and the poll
	// fires at POLL_MS or later, so a time to live equal to the poll misses
	// (TestTheCacheOutlivesThePoll).
	CacheTTL = 45 * time.Second
	// CacheEntries is how many aggregates are held, least recently used out.
	CacheEntries = 32
)

// scope is the part of the cache key past the cluster and the person.
func scope(namespace, window string) string { return namespace + "\x00" + window }
