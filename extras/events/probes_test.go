package events

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/extension"
)

// manyNamespaces is a cluster of n namespaces, each with a Deployment's
// ReplicaSet, its pod, a Warning on the pod, a ConfigMap and a Service, read
// by a person who may list pods and ReplicaSets everywhere and each of
// narrowed in the first `allowed` namespaces only: those all-namespaces reads
// come back narrowed.
func manyNamespaces(t *testing.T, n, allowed int, narrowed ...string) *fakeHost {
	h := newHost(t)
	at := testNow.Add(-5 * time.Minute)
	var mine []string
	for i := 0; i < n; i++ {
		ns := fmt.Sprintf("ns-%03d", i)
		if i < allowed {
			mine = append(mine, ns)
		}
		h.add("replicasets", replicaSetDoc(ns, "app-1", "app", 1, testNow.Add(-72*time.Hour), "app:1"))
		pod := fmt.Sprintf("app-1-%03d", i)
		h.add("pods", podDoc(ns, pod, "app-1", "node-a", nil))
		h.add("events", oldEvent(ns, "Pod", pod, "Unhealthy", "probe failed", "Warning", 1, at, at))
		h.add("configmaps", configMapDoc(ns, "settings", "old", testNow.Add(-48*time.Hour)))
		h.add("services", serviceDoc(ns, "app", map[string]any{"app": "app"}, testNow.Add(-48*time.Hour)))
	}
	h.allowedFor = map[string][]string{}
	for _, r := range narrowed {
		h.allowedFor[r] = mine
	}
	return h
}

// everyNarrowedKind is every namespaced read of the column but the pods and
// the ReplicaSets.
var everyNarrowedKind = []string{"events", "configmaps", "horizontalpodautoscalers", "poddisruptionbudgets",
	"networkpolicies", "ingresses", "services"}

// probes is the one-object namespaced reads h answered from the from-th
// query on, by "resource in namespace".
func (h *fakeHost) probes(from int) map[string]int {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := map[string]int{}
	for _, q := range h.queries[from:] {
		if q.Limit == 1 && q.Namespace != "" {
			out[q.GVR.Resource+" in "+q.Namespace]++
		}
	}
	return out
}

func total(probes map[string]int) int {
	n := 0
	for _, c := range probes {
		n += c
	}
	return n
}

// clocked is the extension with a clock the test moves.
func clocked() (*Events, *time.Time) {
	e := newExt()
	now := testNow
	e.now = func() time.Time { return now }
	return e, &now
}

func TestManyNarrowedNamespacesAreAskedAboutWithinTheBound(t *testing.T) {
	// 200 namespaces, Events narrowed to the first 10: 190 to ask about.
	h := manyNamespaces(t, 200, 10, "events")
	e, now := clocked()
	asked := map[string]bool{}
	for build := 1; build <= 5; build++ {
		from := len(h.queries)
		col := decode[Column](t, serve(t, e, h, "/column?kind=pods", "alice"))
		probes := h.probes(from)
		if n := total(probes); n > ProbesPerBuild {
			t.Errorf("build %d: %d one-object reads, more than %d", build, n, ProbesPerBuild)
		}
		for k := range probes {
			asked[k] = true
		}
		for i := 0; i < 10; i++ {
			// The narrowed read returned a row there: never asked about.
			if k := fmt.Sprintf("events in ns-%03d", i); probes[k] > 0 {
				t.Errorf("build %d: %s asked about, where the narrowed read returned a row", build, k)
			}
		}
		for i := 0; i < 200; i++ {
			ns := fmt.Sprintf("ns-%03d", i)
			got := col.Objects[fmt.Sprintf("%s/app-1-%03d", ns, i)]
			switch {
			case i < 10:
				if got.State != ColumnRead || got.Warnings != 1 {
					t.Errorf("build %d: %s = %+v, want read 1", build, ns, got)
				}
			case asked["events in "+ns]:
				if got.State != ColumnUnreadable {
					t.Errorf("build %d: %s, refused, = %+v, want unreadable", build, ns, got)
				}
			default:
				// Not asked yet: neither whole nor unreadable.
				if got.State != ColumnPartial || got.Warnings != 0 {
					t.Errorf("build %d: %s, not asked yet, = %+v, want partial 0", build, ns, got)
				}
			}
		}
		if build == 1 && total(probes) != ProbesPerBuild {
			t.Errorf("build 1: %d one-object reads, want the bound, %d", total(probes), ProbesPerBuild)
		}
		if build == 5 && total(probes) != 0 {
			t.Errorf("build 5: %d one-object reads, every answer being held: %v", total(probes), probes)
		}
		*now = now.Add(CacheTTL)
	}
	if len(asked) != 190 {
		t.Errorf("%d namespaces asked about in five builds, want 190", len(asked))
	}

	// Every read narrowed but the pods and the ReplicaSets: 7 × 190 to ask
	// about, more than the answers held at once; every build within the bound.
	h = manyNamespaces(t, 200, 10, everyNarrowedKind...)
	e, now = clocked()
	for build := 1; build <= 12; build++ {
		from := len(h.queries)
		serve(t, e, h, "/column?kind=pods", "alice")
		if n := total(h.probes(from)); n > ProbesPerBuild {
			t.Errorf("every kind narrowed, build %d: %d one-object reads, more than %d", build, n, ProbesPerBuild)
		}
		*now = now.Add(CacheTTL)
	}
}

// twoPeople is a cluster where alice may list Events in a and b, bob in a
// only, and b holds a pod and no Event: b is asked about for both of them.
func twoPeople(t *testing.T) *fakeHost {
	h := newHost(t)
	at := testNow.Add(-5 * time.Minute)
	h.add("pods", podDoc("a", "p", "", "node-a", nil), podDoc("b", "p", "", "node-a", nil))
	h.add("events", oldEvent("a", "Pod", "p", "Unhealthy", "probe failed", "Warning", 1, at, at))
	h.allowedTo = map[string]map[string][]string{
		"alice": {"events": {"a", "b"}},
		"bob":   {"events": {"a"}},
	}
	return h
}

func TestAPersonsProbeAnswersAreNeverAnotherPersons(t *testing.T) {
	for _, order := range [][]string{{"alice", "bob"}, {"bob", "alice"}} {
		t.Run(strings.Join(order, " then "), func(t *testing.T) {
			h := twoPeople(t)
			e := newExt()
			for _, who := range order {
				from := len(h.queries)
				got := decode[Column](t, serve(t, e, h, "/column?kind=pods", who)).Objects["b/p"]
				if n := h.probes(from)["events in b"]; n != 1 {
					t.Errorf("%s: b asked about %d times, want once: another person's answer was read", who, n)
				}
				want := ColumnRead
				if who == "bob" {
					want = ColumnUnreadable
				}
				if got.State != want || got.Warnings != 0 {
					t.Errorf("%s: b/p = %+v, want %s 0", who, got, want)
				}
			}
		})
	}
}

func TestAHeldAnswerIsAskedAgainOnceItsTimeIsUp(t *testing.T) {
	h := twoPeople(t)
	e, now := clocked()
	start := *now
	for _, c := range []struct {
		at   time.Duration
		want int
	}{{0, 1}, {2 * time.Minute, 0}, {ProbeTTL - time.Second, 0}, {ProbeTTL - time.Second + CacheTTL, 1}} {
		*now = start.Add(c.at)
		from := len(h.queries)
		got := decode[Column](t, serve(t, e, h, "/column?kind=pods", "bob")).Objects["b/p"]
		if n := h.probes(from)["events in b"]; n != c.want {
			t.Errorf("at %v: b asked about %d times, want %d", c.at, n, c.want)
		}
		if got.State != ColumnUnreadable {
			t.Errorf("at %v: b/p = %+v, want unreadable", c.at, got)
		}
	}
}

func TestOnlyAReadableOrRefusedAnswerIsHeld(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
	}{
		{"could not be reviewed", errors.Join(extension.ErrUnreviewable, errors.New("no review"))},
		{"answered 500", errors.New("the server is currently unable to handle the request (get events)")},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := twoPeople(t)
			h.probeErr = map[string]error{"events": c.err}
			e, now := clocked()
			for build := 1; build <= 2; build++ {
				from := len(h.queries)
				got := decode[Column](t, serve(t, e, h, "/column?kind=pods", "alice")).Objects["b/p"]
				if n := h.probes(from)["events in b"]; n != 1 {
					t.Errorf("build %d: b asked about %d times, want once", build, n)
				}
				if got.State != ColumnUnreadable {
					t.Errorf("build %d: b/p = %+v, want unreadable", build, got)
				}
				*now = now.Add(CacheTTL)
			}
			if n := e.probes.Len(); n != 0 {
				t.Errorf("%d answers held", n)
			}
		})
	}
}

func TestARequestWithNoOneToKeyOnHoldsNoAnswer(t *testing.T) {
	h := twoPeople(t)
	h.allowedFor = map[string][]string{"events": {"a"}}
	e := newExt()
	for i := 1; i <= 2; i++ {
		from := len(h.queries)
		got := decode[Column](t, serve(t, e, h, "/column?kind=pods", "")).Objects["b/p"]
		if n := h.probes(from)["events in b"]; n != 1 {
			t.Errorf("request %d: b asked about %d times, want once", i, n)
		}
		if got.State != ColumnUnreadable {
			t.Errorf("request %d: b/p = %+v, want unreadable", i, got)
		}
	}
	if n := e.probes.Len(); n != 0 {
		t.Errorf("%d answers held for nobody", n)
	}
}

// TestMeasureTheProbesOfANarrowedBuild prints the one-object reads and the
// time of successive builds of the column, 45 s apart, on 200 namespaces
// narrowed to 10, each one-object read taking 5 ms. Run with
// KUBETOWER_MEASURE_PROBES=1 and -v.
func TestMeasureTheProbesOfANarrowedBuild(t *testing.T) {
	if os.Getenv("KUBETOWER_MEASURE_PROBES") == "" {
		t.Skip("a measurement: KUBETOWER_MEASURE_PROBES=1")
	}
	for _, c := range []struct {
		name     string
		narrowed []string
	}{{"events narrowed", []string{"events"}}, {"every kind narrowed", everyNarrowedKind}} {
		h := manyNamespaces(t, 200, 10, c.narrowed...)
		h.probeDelay = 5 * time.Millisecond
		e, now := clocked()
		for build := 1; build <= 8; build++ {
			from := len(h.queries)
			start := time.Now()
			rec := serve(t, e, h, "/column?kind=pods", "alice")
			took := time.Since(start)
			if rec.Code != 200 {
				t.Fatalf("%d %s", rec.Code, rec.Body.String())
			}
			states := map[string]int{}
			for _, o := range decode[Column](t, rec).Objects {
				states[o.State]++
			}
			t.Logf("%s, build %d: %d one-object reads, %v, rows %v", c.name, build, total(h.probes(from)),
				took.Round(time.Millisecond), states)
			*now = now.Add(CacheTTL)
		}
	}
}
