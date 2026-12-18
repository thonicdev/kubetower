package storage

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/thonicdev/kubetower/extension"
)

const page = "/x/kind/" + Key + "/"

// One read per person, cluster and namespace while it is fresh: the
// Overview's tile, the page and the tabs, asked again, read the cluster once;
// another person, or another namespace, is another read.
func TestAReadIsHeldPerPersonForAMinute(t *testing.T) {
	at(t)
	h := shop(t)
	s := New()
	serveAs(t, s, h, page, "alice")
	serveAs(t, s, h, page, "alice")
	if n := h.listsOf("persistentvolumeclaims"); n != 1 {
		t.Errorf("alice asked twice: %d claim reads", n)
	}
	serveAs(t, s, h, page+"claim/shop/cache", "alice")
	serveAs(t, s, h, page+"pod/shop/db-0", "alice")
	if n := h.listsOf("persistentvolumeclaims"); n != 2 { // the namespace's, once for both tabs
		t.Errorf("the two tabs of shop: %d claim reads, want 2", n)
	}
	serveAs(t, s, h, page, "bob")
	if n := h.listsOf("persistentvolumeclaims"); n != 3 {
		t.Errorf("bob was served alice's read: %d claim reads", n)
	}

	was := now
	now = func() time.Time { return testNow.Add(59 * time.Second) }
	serveAs(t, s, h, page, "alice")
	if n := h.listsOf("persistentvolumeclaims"); n != 3 {
		t.Errorf("at 59 s: %d claim reads", n)
	}
	now = func() time.Time { return testNow.Add(61 * time.Second) }
	serveAs(t, s, h, page, "alice")
	if n := h.listsOf("persistentvolumeclaims"); n != 4 {
		t.Errorf("at 61 s: %d claim reads, want a fresh one", n)
	}
	now = was
}

// A request with nobody behind it is read every time and never held.
func TestARequestWithNoSessionIsReadEachTime(t *testing.T) {
	at(t)
	h := shop(t)
	s := New()
	serveAs(t, s, h, page, "")
	serveAs(t, s, h, page, "")
	if n := h.listsOf("persistentvolumeclaims"); n != 2 || s.cache.Len() != 0 {
		t.Errorf("%d claim reads, %d held", n, s.cache.Len())
	}
}

// N viewers opening the Overview together make one read of the cluster.
func TestConcurrentViewersShareOneRead(t *testing.T) {
	at(t)
	h := shop(t)
	h.hold = make(chan struct{})
	s := New()
	const viewers = 8
	codes := make(chan int, viewers)
	var wg sync.WaitGroup
	for i := 0; i < viewers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes <- serveAs(t, s, h, page, "alice").Code
		}()
	}
	deadline := time.Now().Add(5 * time.Second)
	for h.listsOf("persistentvolumeclaims") == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	close(h.hold)
	wg.Wait()
	close(codes)
	for code := range codes {
		if code != http.StatusOK {
			t.Errorf("a viewer was answered %d", code)
		}
	}
	if n := h.listsOf("persistentvolumeclaims"); n != 1 {
		t.Errorf("%d viewers made %d claim reads, want 1", viewers, n)
	}
}

// The pods and the StatefulSets are read at most listLimit each, like the
// claims, the volumes and the classes.
func TestEveryListIsCapped(t *testing.T) {
	at(t)
	h := shop(t)
	serve(t, h, page)
	for _, resource := range []string{"pods", "statefulsets", "persistentvolumeclaims", "persistentvolumes", "storageclasses"} {
		found := false
		for _, q := range h.listed {
			if q.GVR.Resource != resource {
				continue
			}
			found = true
			if q.Limit != listLimit {
				t.Errorf("%s read with limit %d, want %d", resource, q.Limit, listLimit)
			}
		}
		if !found {
			t.Errorf("%s not read", resource)
		}
	}
}

// leaving is a cluster whose first reader leaves once the claims are read:
// every read after its claims list answers the request's own cancellation, as
// the console's Host does once a request is gone. Its first claims list waits
// for gate, so that another request can join the read in flight.
type leaving struct {
	*fakeHost
	cancel  context.CancelFunc
	first   atomic.Bool
	entered chan struct{}
	gate    chan struct{}
}

func (l *leaving) List(r *http.Request, cluster string, q extension.ListQuery) (extension.Page, error) {
	if err := r.Context().Err(); err != nil {
		return extension.Page{}, err
	}
	claims := q.GVR.Resource == "persistentvolumeclaims"
	if claims && l.first.CompareAndSwap(false, true) {
		close(l.entered)
		<-l.gate
		page, err := l.fakeHost.List(r, cluster, q)
		l.cancel()
		return page, err
	}
	return l.fakeHost.List(r, cluster, q)
}

func (l *leaving) Definitions(r *http.Request, cluster string) (extension.CRDRegistry, error) {
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	return l.fakeHost.Definitions(r, cluster)
}

// A read its own request left mid-way is not held, and is no answer for a
// request that waited on it: that one, still there, gets a whole read rather
// than the parts the leaving broke.
func TestAReadItsRequestLeftIsNotHeld(t *testing.T) {
	at(t)
	ctx, cancel := context.WithCancel(context.Background())
	h := &leaving{fakeHost: shop(t), cancel: cancel, entered: make(chan struct{}), gate: make(chan struct{})}
	s := New()
	mux := http.NewServeMux()
	for _, route := range s.Routes(h) {
		mux.Handle(route.Method+" /x/{cluster}/"+Key+route.Pattern, route.Handler)
	}
	ask := func(ctx context.Context) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, page, nil).WithContext(ctx)
		req.AddCookie(&http.Cookie{Name: extension.SessionCookie, Value: "alice"})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	left := make(chan struct{})
	go func() { defer close(left); ask(ctx) }()
	<-h.entered
	next := make(chan *httptest.ResponseRecorder)
	go func() { next <- ask(context.Background()) }()
	time.Sleep(50 * time.Millisecond) // the second request waits on the read in flight
	close(h.gate)
	<-left
	a := decode[Answer](t, <-next)

	if n := h.listsOf("persistentvolumeclaims"); n != 2 {
		t.Errorf("%d claim reads, want the live request to read again", n)
	}
	for name, sec := range map[string]Section{"volumes": a.VolumesRead, "classes": a.ClassesRead, "mounts": a.MountsRead} {
		if sec.State != StateRead {
			t.Errorf("%s: %+v, want read", name, sec)
		}
	}
	if a.Snapshots.State != StateRead || !a.Complete {
		t.Errorf("snapshots %+v, complete %v: want a whole read", a.Snapshots, a.Complete)
	}
	if n := s.cache.Len(); n != 1 {
		t.Errorf("%d entries held, want the whole read only", n)
	}
}

// A part that failed this time is served to the request that read it, and
// held only for UnsettledTTL: the next request past it reads again. A refused
// part is held: asking again would be refused again.
func TestAReadWithAFailedPartIsHeldOnlyBriefly(t *testing.T) {
	at(t)
	h := shop(t)
	s := New()
	h.listErr["persistentvolumes"] = errors.New("etcdserver: request timed out")
	a := decode[Answer](t, serveAs(t, s, h, page, "alice"))
	if a.VolumesRead.State != StateFailed {
		t.Fatalf("volumes %+v, want failed", a.VolumesRead)
	}
	delete(h.listErr, "persistentvolumes")
	now = func() time.Time { return testNow.Add(UnsettledTTL) }
	a = decode[Answer](t, serveAs(t, s, h, page, "alice"))
	if n := h.listsOf("persistentvolumeclaims"); n != 2 || a.VolumesRead.State != StateRead {
		t.Errorf("%d claim reads, volumes %+v: want a fresh read", n, a.VolumesRead)
	}

	for _, resource := range []string{"storageclasses", "pods", "statefulsets"} {
		now = func() time.Time { return testNow }
		h := shop(t)
		s := New()
		h.listErr[resource] = errors.New("connection reset by peer")
		serveAs(t, s, h, page, "alice")
		now = func() time.Time { return testNow.Add(UnsettledTTL) }
		serveAs(t, s, h, page, "alice")
		if n := h.listsOf("persistentvolumeclaims"); n != 2 {
			t.Errorf("%s failed and the read was held past UnsettledTTL (%d claim reads)", resource, n)
		}
	}

	now = func() time.Time { return testNow }
	h = shop(t)
	s = New()
	h.listErr["persistentvolumes"] = fmt.Errorf("%w: list persistentvolumes", extension.ErrDenied)
	serveAs(t, s, h, page, "alice")
	serveAs(t, s, h, page, "alice")
	if n := h.listsOf("persistentvolumeclaims"); n != 1 {
		t.Errorf("a refused part: %d claim reads, want it held", n)
	}
}

// A kubelet that did not answer, and a snapshot list that failed, are parts
// that failed this time too: the read is served and held only for
// UnsettledTTL, so a request made with it shares it and one past it reads
// again. Refused, they are held for CacheTTL, as a refused section is.
func TestAReadWithATransientFillOrSnapshotFailureIsHeldOnlyBriefly(t *testing.T) {
	timeout := errors.New("dial tcp 10.0.0.1:10250: i/o timeout")
	for _, c := range []struct {
		name string
		set  func(*fakeHost)
		held bool
	}{
		{"one kubelet timed out", func(h *fakeHost) { h.silent["node-a"] = timeout }, false},
		{"every kubelet timed out", func(h *fakeHost) { h.silent["node-a"], h.silent["node-b"] = timeout, timeout }, false},
		{"the Usage read timed out", func(h *fakeHost) { h.usageErr = errors.New("context deadline exceeded") }, false},
		{"the snapshot classes list failed", func(h *fakeHost) {
			h.listErr["volumesnapshotclasses"] = errors.New("the server is currently unable to handle the request")
		}, false},
		{"the snapshot contents list failed", func(h *fakeHost) {
			h.listErr["volumesnapshotcontents"] = errors.New("connection reset by peer")
		}, false},
		{"the snapshot classes kind lookup failed", func(h *fakeHost) {
			h.registry.failed = map[string]error{ClassesKind: errors.New("the server is currently unable to handle the request")}
		}, false},
		{"the snapshot contents kind lookup failed", func(h *fakeHost) {
			h.registry.failed = map[string]error{ContentsKind: errors.New("connection reset by peer")}
		}, false},
		{"the nodes refused", func(h *fakeHost) { h.usageErr = fmt.Errorf("%w: list nodes", extension.ErrDenied) }, true},
		{"every kubelet's proxy refused", func(h *fakeHost) {
			forbidden := apierrors.NewForbidden(schema.GroupResource{Resource: "nodes/proxy"}, "node-a", errors.New("no"))
			h.silent["node-a"], h.silent["node-b"] = forbidden, forbidden
		}, true},
		{"the snapshot classes refused", func(h *fakeHost) {
			h.listErr["volumesnapshotclasses"] = fmt.Errorf("%w: list volumesnapshotclasses", extension.ErrDenied)
		}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			at(t)
			h := shop(t)
			c.set(h)
			s := New()
			serveAs(t, s, h, page, "alice")
			serveAs(t, s, h, page, "alice")
			if n := h.listsOf("persistentvolumeclaims"); n != 1 {
				t.Errorf("two requests together: %d claim reads, want 1", n)
			}
			now = func() time.Time { return testNow.Add(UnsettledTTL) }
			serveAs(t, s, h, page, "alice")
			want := 2
			if c.held {
				want = 1
			}
			if n := h.listsOf("persistentvolumeclaims"); n != want {
				t.Errorf("past UnsettledTTL: %d claim reads, want %d (held %v)", n, want, c.held)
			}
		})
	}
}

// UnsettledTTL is at most a third of the time the page keeps an answer fresh
// before reading again (STALE_MS), so a failure held briefly is never what
// two of its reads in a row get.
func TestABriefHoldIsWellUnderThePagesFreshness(t *testing.T) {
	src, err := os.ReadFile("../../web/app/extras/storage/data.ts")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`export const STALE_MS = ([0-9_]+);`).FindSubmatch(src)
	if m == nil {
		t.Fatal("STALE_MS is not in data.ts")
	}
	ms, err := strconv.Atoi(strings.ReplaceAll(string(m[1]), "_", ""))
	if err != nil {
		t.Fatal(err)
	}
	if stale := time.Duration(ms) * time.Millisecond; UnsettledTTL > stale/3 {
		t.Errorf("UnsettledTTL %v is more than a third of the page's %v", UnsettledTTL, stale)
	}
}
