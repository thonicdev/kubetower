package resources

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/identity"
)

// slowRead answers n names after d, unless it is stopped, and counts.
type slowRead struct {
	n                int
	d                time.Duration
	err              error
	started, stopped int
}

func (s *slowRead) read(ctx context.Context) ([]Named, error) {
	s.started++
	select {
	case <-time.After(s.d):
		return make([]Named, s.n), s.err
	case <-ctx.Done():
		s.stopped++
		return nil, ctx.Err()
	}
}

var podsOf = nameKey{cluster: "prod", attrs: access.Attributes{Verb: "list", Resource: "pods"}}

func TestNamesAreReadOnceForHalfAMinute(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var h NameHold
		source := &slowRead{n: 3, d: time.Second}
		var wg sync.WaitGroup
		for range 5 {
			wg.Go(func() {
				if names, err := h.ask(t.Context(), podsOf, source.read); err != nil || len(names) != 3 {
					t.Errorf("%d names, %v", len(names), err)
				}
			})
		}
		wg.Wait()
		time.Sleep(NamesKept - time.Second)
		if _, err := h.ask(t.Context(), podsOf, source.read); err != nil || source.started != 1 {
			t.Errorf("%d reads, %v; want 1", source.started, err)
		}
		time.Sleep(2 * time.Second)
		if _, err := h.ask(t.Context(), podsOf, source.read); err != nil || source.started != 2 {
			t.Errorf("%d reads past %s, %v; want 2", source.started, NamesKept, err)
		}
		time.Sleep(NamesKept + time.Second)
		synctest.Wait()
		if len(h.reads) != 0 {
			t.Errorf("%d reads kept with nobody searching", len(h.reads))
		}
	})
}

// Each letter drops the search before it: the read goes on, and stops once
// nobody comes back.
func TestAReadGoesOnWhileAPersonTypes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var h NameHold
		source := &slowRead{n: 3, d: 5 * time.Second}
		letter := func(wait time.Duration) ([]Named, error) {
			ctx, drop := context.WithCancel(t.Context())
			defer drop()
			time.AfterFunc(wait, drop)
			return h.ask(ctx, podsOf, source.read)
		}
		for range 4 {
			if _, err := letter(time.Second); !errors.Is(err, context.Canceled) {
				t.Fatalf("%v, want the letter's own end", err)
			}
			time.Sleep(200 * time.Millisecond)
		}
		if names, err := letter(time.Second); err != nil || len(names) != 3 || source.started != 1 {
			t.Errorf("%d names after %d reads, %v; want 3 of 1", len(names), source.started, err)
		}

		h.Forget("prod")
		_, _ = letter(time.Second)
		time.Sleep(namesLeft + time.Second)
		synctest.Wait()
		if source.started != 2 || source.stopped != 1 || len(h.reads) != 0 {
			t.Errorf("%d reads, %d stopped, %d kept; want the second one stopped", source.started, source.stopped, len(h.reads))
		}
	})
}

// A search that ran out of time says so, and its reads go on: asked again, it
// has them, however long after.
func TestAReadOutlastsASearchOutOfTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var h NameHold
		source := &slowRead{n: 3, d: 12 * time.Second}
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		if names, err := h.ask(ctx, podsOf, source.read); !errors.Is(err, context.DeadlineExceeded) || len(names) != 0 {
			t.Fatalf("%d names, %v; want none and the time it ran out of", len(names), err)
		}
		time.Sleep(15 * time.Second)
		if names, err := h.ask(t.Context(), podsOf, source.read); err != nil || len(names) != 3 || source.started != 1 || source.stopped != 0 {
			t.Errorf("%d names after %d reads, %d stopped, %v; want 3 of the one read", len(names), source.started, source.stopped, err)
		}
	})
}

func TestAFailedReadIsNotKept(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var h NameHold
		refused := &slowRead{err: errors.New("refused")}
		for range 2 {
			if _, err := h.ask(t.Context(), podsOf, refused.read); !errors.Is(err, refused.err) {
				t.Errorf("%v, want the refusal", err)
			}
		}
		synctest.Wait()
		if refused.started != 2 {
			t.Errorf("%d reads, want 2: a failure says nothing of the next", refused.started)
		}
		// Cut short, it is kept as that and never as the whole kind.
		long := &slowRead{n: 7, err: ErrTooManyNames}
		for range 2 {
			if names, err := h.ask(t.Context(), podsOf, long.read); !errors.Is(err, ErrTooManyNames) || len(names) != 0 {
				t.Errorf("%d names, %v; want none and why", len(names), err)
			}
		}
		synctest.Wait()
		if long.started != 1 {
			t.Errorf("%d reads, want 1", long.started)
		}
	})
}

func TestTheOldestNamesGoPastTheBound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var h NameHold
		source := &slowRead{n: NamesRead}
		whole := NamesHeld / NamesRead
		at := func(i int) nameKey { key := podsOf; key.cluster = fmt.Sprintf("c%02d", i); return key }
		for i := range whole + 3 {
			if _, err := h.ask(t.Context(), at(i), source.read); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Millisecond)
		}
		synctest.Wait()
		if len(h.reads) != whole {
			t.Errorf("%d reads of %d names kept, want %d", len(h.reads), NamesRead, whole)
		}
		for i := range 3 {
			synctest.Wait()
			if h.reads[at(i)] != nil {
				t.Errorf("c%02d is kept and is among the oldest", i)
			}
		}
	})
}

// A cluster disconnected while it is read: the read stops, and its answer is
// not kept.
func TestAForgottenClusterKeepsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var h NameHold
		source := &slowRead{n: 3, d: time.Second}
		other := podsOf
		other.cluster = "staging"
		if _, err := h.ask(t.Context(), other, source.read); err != nil {
			t.Fatal(err)
		}
		go func() { time.Sleep(500 * time.Millisecond); h.Forget("prod") }()
		if _, err := h.ask(t.Context(), podsOf, source.read); !errors.Is(err, context.Canceled) {
			t.Errorf("%v, want the read stopped", err)
		}
		synctest.Wait()
		if h.reads[podsOf] != nil || h.reads[other] == nil {
			t.Error("prod is kept, or staging was forgotten with it")
		}
	})
}

func TestAPersonIsNobodyElse(t *testing.T) {
	alice := identity.Who{Name: "alice", Method: identity.SSO, Groups: []string{"a", "b"}, Session: "1"}
	of := func(change func(*identity.Who)) [32]byte {
		who := alice
		change(&who)
		return personOf(identity.With(context.Background(), who))
	}
	same := of(func(*identity.Who) {})
	if same != of(func(w *identity.Who) { w.Groups = []string{"b", "a"} }) {
		t.Error("the order of the groups makes another person")
	}
	for name, change := range map[string]func(*identity.Who){
		"name":       func(w *identity.Who) { w.Name = "bob" },
		"method":     func(w *identity.Who) { w.Method = identity.Password },
		"session":    func(w *identity.Who) { w.Session = "2" },
		"groups":     func(w *identity.Who) { w.Groups = []string{"a"} },
		"one joined": func(w *identity.Who) { w.Groups = []string{"ab"} },
	} {
		if same == of(change) {
			t.Errorf("another %s is the same person", name)
		}
	}
}

// A search asks for room before each of its requests, and makes none without.
func TestASearchAsksForRoomBeforeEachRequest(t *testing.T) {
	server := &listServer{pages: []string{"page-2", ""}}
	asked, full := 0, errors.New("no room")
	r := allowed(server.start(t))
	r.Spare = func(context.Context) error {
		if asked++; asked > 1 {
			return full
		}
		return nil
	}
	var h NameHold
	_, _, err := h.Names(t.Context(), r, InNamespace("", "v1", "pods", ""))
	if asked == 0 || len(server.queries()) > 1 || err == nil {
		t.Errorf("asked for room %d times and made %d requests, %v", asked, len(server.queries()), err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	of := ReaderFor(nil, &cluster.Client{Context: "prod"})
	if of.Spare == nil || !errors.Is(of.Spare(ctx), context.Canceled) {
		t.Error("the reader of a cluster does not ask that cluster for room")
	}
}
