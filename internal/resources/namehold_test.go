package resources

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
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

func (s *slowRead) read(ctx context.Context, came func(int) error) ([]Named, error) {
	s.started++
	select {
	case <-time.After(s.d):
		if err := came(s.n); err != nil {
			return nil, err
		}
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
		// Cut short by this console, it is kept as that and never as the whole kind.
		for _, bound := range []error{ErrTooManyNames, access.TooLargeToNarrow(), &TooLarge{}} {
			long := &slowRead{n: 7, err: bound}
			for range 2 {
				if names, err := h.ask(t.Context(), podsOf, long.read); !errors.Is(err, bound) || len(names) != 0 {
					t.Errorf("%d names, %v; want none and why", len(names), err)
				}
			}
			synctest.Wait()
			if long.started != 1 {
				t.Errorf("%v: %d reads, want 1", bound, long.started)
			}
			h.Forget("prod")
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

// metadataServer answers every list with one name, and counts them.
func metadataServer(t *testing.T) (kubernetes.Interface, *atomic.Int64) {
	t.Helper()
	var asked atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"kind":"PartialObjectMetadataList","apiVersion":"meta.k8s.io/v1","items":[{"metadata":{"namespace":"pay","name":"api"}}]}`)
	}))
	t.Cleanup(server.Close)
	client, err := kubernetes.NewForConfig(&rest.Config{Host: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	return client, &asked
}

// What one read answers is another's only where all of this is the same.
func TestNamesAnswerForTheirOwnReadAlone(t *testing.T) {
	client, asked := metadataServer(t)
	r, q := allowed(client), InNamespace("", "v1", "pods", "")
	r.Connection = "test\x001"
	var h NameHold
	for _, other := range []Reader{
		r,
		{Gate: r.Gate, Cluster: r.Cluster, Clients: r.Clients, Connection: "test\x002"},
		{Gate: r.Gate, Cluster: r.Cluster, Clients: r.Clients, Connection: r.Connection, Selector: "app=web"},
	} {
		before := asked.Load()
		for range 2 {
			if _, _, err := h.Names(t.Context(), other, q); err != nil {
				t.Fatal(err)
			}
		}
		if made := asked.Load() - before; made != 1 {
			t.Errorf("connection %q, selector %q: %d reads, want one of its own", other.Connection, other.Selector, made)
		}
	}
	if of := ReaderFor(nil, &cluster.Client{Context: "prod"}); of.Connection == "" {
		t.Error("the reader of a cluster does not say which connection it is")
	}
}

// A list read to be narrowed stops sooner than one read whole, and neither
// answers for the other.
func TestANarrowedReadIsNotAWholeOne(t *testing.T) {
	for _, refused := range []bool{false, true} {
		reviews := &accesstest.Reviews{Answer: func(question accesstest.Question) (bool, error) {
			return !refused || question.Attributes.Namespace != "", nil
		}}
		gate := access.New(access.Options{Reviews: reviews.For, InCluster: true})
		client, _ := metadataServer(t)
		r := Reader{Gate: gate, Cluster: "test", Clients: client}
		var h NameHold
		ctx := identity.With(t.Context(), identity.Who{Name: "alice", Method: identity.SSO, Session: "1"})
		if _, _, err := h.Names(ctx, r, InNamespace("", "v1", "pods", "")); err != nil {
			t.Fatal(err)
		}
		if len(h.reads) != 1 {
			t.Fatalf("%d reads kept, want 1", len(h.reads))
		}
		for key := range h.reads {
			if key.narrowing != refused {
				t.Errorf("refused everywhere %v: kept as narrowed %v", refused, key.narrowing)
			}
		}
	}
}

// Each search narrows and sorts its own names.
func TestASearchDoesNotChangeTheNamesOfTheNext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var h NameHold
		read := func(context.Context, func(int) error) ([]Named, error) { return []Named{{Name: "a"}, {Name: "b"}}, nil }
		first, _ := h.ask(t.Context(), podsOf, read)
		first[0].Name = "changed"
		if next, _ := h.ask(t.Context(), podsOf, read); next[0].Name != "a" {
			t.Errorf("the next search has %q", next[0].Name)
		}
	})
}

// A search that has ended starts nothing, where a kind was not begun.
func TestAnEndedSearchStartsNoRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var h NameHold
		source := &slowRead{n: 3, d: time.Second}
		dropped, drop := context.WithCancel(t.Context())
		drop()
		late, stop := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
		defer stop()
		for _, ctx := range []context.Context{dropped, late} {
			if _, err := h.ask(ctx, podsOf, source.read); !errors.Is(err, ctx.Err()) {
				t.Errorf("%v, want %v", err, ctx.Err())
			}
		}
		synctest.Wait()
		if source.started != 0 || len(h.reads) != 0 {
			t.Errorf("%d reads started and %d held by searches that had ended", source.started, len(h.reads))
		}
	})
}

// held counts the names of every read, under way or kept.
func (h *NameHold) held() (names int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, one := range h.reads {
		names += one.size
	}
	return names
}

// The names of the reads under way count: they take the place of those kept,
// and past the bound a read stops and says so.
func TestTheReadsUnderWayCountInTheBound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var h NameHold
		at := func(i int) nameKey { key := podsOf; key.cluster = fmt.Sprintf("c%02d", i); return key }
		whole := NamesHeld / NamesRead
		for i := range whole {
			if _, err := h.ask(t.Context(), at(i), (&slowRead{n: NamesRead}).read); err != nil {
				t.Fatal(err)
			}
		}
		var full, read atomic.Int64
		for i := range whole + 4 {
			go func() {
				_, err := h.ask(t.Context(), at(100+i), func(ctx context.Context, came func(int) error) ([]Named, error) {
					for range NamesRead / PageSize {
						time.Sleep(time.Second)
						if err := came(PageSize); err != nil {
							return nil, err
						}
					}
					return make([]Named, NamesRead), nil
				})
				switch {
				case err == nil:
					read.Add(1)
				case errors.Is(err, ErrNamesFull):
					full.Add(1)
				default:
					t.Error(err)
				}
			}()
		}
		for range NamesRead/PageSize + 1 {
			time.Sleep(time.Second)
			synctest.Wait()
			if held := h.held(); held > NamesHeld {
				t.Fatalf("%d names held, over %d", held, NamesHeld)
			}
		}
		if full.Load() != 4 || read.Load() != int64(whole) {
			t.Errorf("%d reads stopped and %d whole; want 4 and %d", full.Load(), read.Load(), whole)
		}
	})
}

// What is let go is let go of: no timer keeps the names until its end.
func TestNamesLetGoLeaveTheMemory(t *testing.T) {
	var h NameHold
	var gone atomic.Int64
	const reads = 3 * NamesHeld / NamesRead
	for i := range reads {
		key := podsOf
		key.cluster = fmt.Sprintf("c%02d", i)
		if _, err := h.ask(t.Context(), key, func(_ context.Context, came func(int) error) ([]Named, error) {
			names := make([]Named, NamesRead)
			runtime.AddCleanup(&names[0], func(int) { gone.Add(1) }, 0)
			return names, came(len(names))
		}); err != nil {
			t.Fatal(err)
		}
	}
	wait := func(want int64, when string) {
		t.Helper()
		for range 200 {
			if runtime.GC(); gone.Load() >= want {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Errorf("%s: %d reads left the memory, want %d", when, gone.Load(), want)
	}
	wait(reads-NamesHeld/NamesRead, "past the bound")
	for i := range reads {
		h.Forget(fmt.Sprintf("c%02d", i))
	}
	wait(reads, "forgotten")
	runtime.KeepAlive(&h)
}
