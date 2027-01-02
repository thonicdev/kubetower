package resources

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/identity"
	"github.com/thonicdev/kubetower/safego"
)

const (
	// NamesKept is how long a search is answered from the names already read.
	NamesKept = 30 * time.Second
	// NamesHeld is the most names held at once, for everybody: those kept and
	// those of the reads under way. Past it the oldest kept go first, and a read
	// that finds none left to let go stops there (ErrNamesFull).
	NamesHeld = 200_000

	// namesLeft is how long a read goes on once the search that asked for it was
	// dropped: the next letter joins it. One whose search ran out of time goes on
	// to its end, so the same search asked again has it.
	namesLeft = 3 * time.Second
	// namesWait bounds one read of a kind.
	namesWait = 30 * time.Second
)

// ErrNamesFull is a read stopped because the searches under way hold
// NamesHeld names between them.
var ErrNamesFull = errors.New("too many searches are reading at once")

// NameHold keeps the names a search has read, so the next letter reads nothing
// again, and asks only what the pages of the cluster leave (Reader.Spare).
//
// What one person's search read answers that person alone, in the session that
// read it, and their rights are reviewed again each time (access.List). It
// answers for the connection it was read through alone: a context pointed at
// another server, or connected again, is read again. A read that failed is not
// kept. One that stopped at a bound of this console is kept as that, never as
// the whole kind.
//
// The zero value is ready to use.
type NameHold struct {
	mu    sync.Mutex
	reads map[nameKey]*nameRead
	// last numbers the reads. A timer holds that number and not the read, whose
	// names would stay for as long as the timer.
	last uint64
}

type nameKey struct {
	cluster, connection, selector string
	person                        [sha256.Size]byte
	attrs                         access.Attributes
	narrowing                     bool
}

// nameRead is one read, under way until done is closed. names and err are
// written before that; the rest is under the mutex of NameHold. size is the
// names it holds, as they come, and none once it stops for want of room.
type nameRead struct {
	id      uint64
	done    chan struct{}
	names   []Named
	err     error
	over    bool
	ended   time.Time
	cancel  context.CancelFunc
	waiting int
	size    int
	// left is when the last one who waited went.
	left time.Time
}

// readOf reads names, and says how many came with each page: an error there
// ends the read.
type readOf func(ctx context.Context, came func(int) error) ([]Named, error)

// Names is Names, answered from what this person's last search read.
func (h *NameHold) Names(ctx context.Context, r Reader, q Question) ([]Named, access.Visible, error) {
	return namesFrom(ctx, r, q, func(ctx context.Context) ([]Named, error) {
		key := nameKey{cluster: r.Cluster, connection: r.Connection, selector: r.Selector,
			person: personOf(ctx), attrs: q.Attrs, narrowing: access.Narrowing(ctx)}
		return h.ask(ctx, key, func(ctx context.Context, came func(int) error) ([]Named, error) {
			return readNames(ctx, r, q, r.Spare, came)
		})
	})
}

// ask waits for the names of key, which read reads when nobody has. A search
// that has ended starts no read.
func (h *NameHold) ask(ctx context.Context, key nameKey, read readOf) ([]Named, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	one := h.join(ctx, key, read)
	select {
	case <-one.done:
		h.leave(key, one, false)
		return slices.Clone(one.names), one.err
	case <-ctx.Done():
		h.leave(key, one, errors.Is(ctx.Err(), context.Canceled))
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

// join waits for the read of key: the one kept, the one under way, or a new one.
func (h *NameHold) join(ctx context.Context, key nameKey, read readOf) *nameRead {
	h.mu.Lock()
	defer h.mu.Unlock()
	one := h.reads[key]
	if one == nil {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), namesWait)
		h.last++
		one = &nameRead{id: h.last, done: make(chan struct{}), cancel: cancel}
		if h.reads == nil {
			h.reads = map[nameKey]*nameRead{}
		}
		h.reads[key] = one
		var names []Named
		safego.Go("search: reading names", func() (err error) {
			names, err = read(ctx, func(n int) error { return h.came(ctx, one, n) })
			return err
		}, func(err error) { h.ended(key, one, names, err) })
	}
	one.waiting++
	return one
}

// leave stops a read nobody comes back to, where the search was dropped.
func (h *NameHold) leave(key nameKey, one *nameRead, dropped bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	one.waiting--
	if one.waiting > 0 || one.over || !dropped {
		return
	}
	id, left := one.id, time.Now()
	one.left = left
	safego.AfterFunc("search: a read nobody waits for", namesLeft, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if one := h.reads[key]; one != nil && one.id == id && one.waiting == 0 && !one.over && one.left.Equal(left) {
			h.drop(key, one)
		}
	})
}

// came counts the names a read was just given.
func (h *NameHold) came(ctx context.Context, one *nameRead, n int) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	one.size += n
	if h.fit() > NamesHeld {
		one.size = 0
		return ErrNamesFull
	}
	return nil
}

// ended keeps what a read answered, for NamesKept.
func (h *NameHold) ended(key nameKey, one *nameRead, names []Named, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	one.cancel()
	one.over, one.ended, one.err, one.size = true, time.Now(), err, 0
	if err == nil {
		one.names, one.size = names, len(names)
	}
	close(one.done)
	if h.reads[key] != one {
		return // forgotten while it ran
	}
	if err != nil && !bounded(err) {
		delete(h.reads, key)
		return
	}
	id := one.id
	safego.AfterFunc("search: letting names go", NamesKept, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if one := h.reads[key]; one != nil && one.id == id {
			h.drop(key, one)
		}
	})
}

// bounded is a read this console stopped at a bound of its own, where the next
// one would stop too.
func bounded(err error) bool {
	var notNarrowed *access.NotNarrowed
	var tooLarge *TooLarge
	return errors.Is(err, ErrTooManyNames) || errors.As(err, &notNarrowed) || errors.As(err, &tooLarge)
}

// fit drops the oldest names kept until NamesHeld are held, those of the reads
// under way included, and answers how many are. Under h.mu.
func (h *NameHold) fit() int {
	total := 0
	for _, one := range h.reads {
		total += one.size
	}
	for total > NamesHeld {
		var oldest nameKey
		var found *nameRead
		for key, one := range h.reads {
			if len(one.names) > 0 && (found == nil || one.ended.Before(found.ended)) {
				oldest, found = key, one
			}
		}
		if found == nil {
			break
		}
		total -= found.size
		h.drop(oldest, found)
	}
	return total
}

// drop forgets one read, and stops it if it runs, under h.mu.
func (h *NameHold) drop(key nameKey, one *nameRead) {
	one.cancel()
	if h.reads[key] == one {
		delete(h.reads, key)
	}
}
