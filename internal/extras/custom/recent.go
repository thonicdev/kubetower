package custom

import (
	"strings"
	"sync"
	"time"

	"github.com/thonicdev/kubetower/internal/audit"
)

// A view left open is drawn again every 30 s. Each of its reads would be one
// audit record, and a page of views would push the person's own acts out of
// the trail within the hour. So a view's read is recorded once per
// RecordEvery for the same person, extra, version, source and decision: the
// first read of an opening, and again only once that much time has passed.
// A draft's query, an assistant's act, is recorded every time (Preview).
const (
	// RecordEvery is how long a view's read, once recorded, is not
	// recorded again.
	RecordEvery = 10 * time.Minute
	// maxRecent is the most reads remembered; past it the oldest are
	// forgotten first, and a read forgotten is recorded again.
	maxRecent = 4096
)

// Recent remembers which view reads were recorded, and when. The zero value
// is not usable; a nil *Recent records every read. Safe for concurrent use.
type Recent struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

// NewRecent is an empty memory of recorded reads.
func NewRecent() *Recent { return &Recent{seen: map[string]time.Time{}} }

// due says whether r is to be recorded at now, and remembers it when it is,
// under key; failed gives it back when its record could not be written.
func (m *Recent) due(r audit.Record, now time.Time) (ok bool, failed func()) {
	if m == nil {
		return true, func() {}
	}
	key := strings.Join([]string{r.Who, string(r.Via), r.Cluster, r.Extension, r.ExtraVersion, r.Verb,
		r.Group, r.Version, r.Resource, r.Namespace, r.Name, r.Decision}, "\x00")
	m.mu.Lock()
	defer m.mu.Unlock()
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
