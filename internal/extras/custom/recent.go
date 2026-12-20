package custom

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/thonicdev/kubetower/internal/audit"
)

// A view left open is drawn again every 30 s. Each of its reads would be one
// audit record, and a page of views would push the person's own acts out of
// the trail within the hour. So a view's read is recorded once per
// RecordEvery for the same person, extra, version, source, decision and
// opening (extras.WithOpening, a page's own id for one opening of the view): the
// first read of an opening, and again only once that much time has passed;
// a view opened again is recorded again, up to maxOpenings openings held
// apart per person. A draft's query and every read through the assistant's
// gate (Record.MCP) are recorded every time.
const (
	// RecordEvery is how long a view's read, once recorded, is not
	// recorded again.
	RecordEvery = 10 * time.Minute
	// maxRecent is the most reads remembered; past it the oldest are
	// forgotten first, and a read forgotten is recorded again.
	maxRecent = 4096
	// maxOpenings is the most openings one person holds apart within
	// RecordEvery. An opening is the page's own id, so a person could send a
	// new one with every read and write a record each time, pushing their own
	// older records out of the trail. Past it, a read of a new opening is
	// recorded as one with no opening: one record more at most, then folded.
	maxOpenings = 32
)

// Recent remembers which view reads were recorded, and when. The zero value
// is not usable; a nil *Recent records every read. Safe for concurrent use.
type Recent struct {
	mu   sync.Mutex
	seen map[string]time.Time
	// openings are each person's openings held apart, and when each was
	// last read; at most maxOpenings - 1 per person, the last slot being
	// the fold.
	openings map[string]map[string]time.Time
}

// draftKey marks a context reading a draft's query (Preview): recorded every
// time, never folded into a view's record.
type draftKey struct{}

// NewRecent is an empty memory of recorded reads.
func NewRecent() *Recent {
	return &Recent{seen: map[string]time.Time{}, openings: map[string]map[string]time.Time{}}
}

// due says whether r, read in opening, is to be recorded at now, and
// remembers it when it is; failed gives it back when its record could not
// be written.
func (m *Recent) due(r audit.Record, opening string, now time.Time) (ok bool, failed func()) {
	if m == nil {
		return true, func() {}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	opening = m.held(r.Who, opening, now)
	key := strings.Join([]string{r.Who, string(r.Via), strconv.FormatBool(r.MCP), r.Cluster, r.Extension,
		r.ExtraVersion, r.Verb, r.Group, r.Version, r.Resource, r.Namespace, r.Name, r.Decision, opening}, "\x00")
	if at, held := m.seen[key]; held && now.Sub(at) < RecordEvery && !now.Before(at) {
		return false, nil
	}
	if len(m.seen) >= maxRecent {
		m.forget(now)
	}
	m.seen[key] = now
	return true, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.seen[key].Equal(now) {
			delete(m.seen, key)
		}
	}
}

// held is the opening a read of who's is kept apart under: opening itself
// while who holds fewer than maxOpenings - 1 others within RecordEvery, and
// "" (no opening) past that. Called with m.mu held.
func (m *Recent) held(who, opening string, now time.Time) string {
	if opening == "" {
		return ""
	}
	mine := m.openings[who]
	if mine == nil {
		// One map per person who read in a window: the people gone quiet
		// are dropped once there are as many as reads remembered.
		if len(m.openings) >= maxRecent {
			for each, theirs := range m.openings {
				if stale(theirs, now) {
					delete(m.openings, each)
				}
			}
		}
		mine = map[string]time.Time{}
		m.openings[who] = mine
	}
	for each, at := range mine {
		if now.Sub(at) >= RecordEvery || now.Before(at) {
			delete(mine, each)
		}
	}
	if _, ok := mine[opening]; !ok && len(mine) >= maxOpenings-1 {
		return ""
	}
	mine[opening] = now
	return opening
}

// stale says whether every opening in openings is past RecordEvery.
func stale(openings map[string]time.Time, now time.Time) bool {
	for _, at := range openings {
		if now.Sub(at) < RecordEvery && !now.Before(at) {
			return false
		}
	}
	return true
}

// forget drops what is no longer recent, and, when everything still is, the
// oldest. Called with m.mu held.
func (m *Recent) forget(now time.Time) {
	var oldest string
	var at time.Time
	for key, when := range m.seen {
		if now.Sub(when) >= RecordEvery {
			delete(m.seen, key)
			continue
		}
		if oldest == "" || when.Before(at) {
			oldest, at = key, when
		}
	}
	if len(m.seen) >= maxRecent && oldest != "" {
		delete(m.seen, oldest)
	}
}
