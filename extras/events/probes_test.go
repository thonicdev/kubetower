package events

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/extension"
)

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
	h := withinTheNarrowingLimits(t, "events")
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

	// Six reads narrowed: 6 × 190 to ask about, more than the answers held at
	// once; every build within the bound.
	h = withinTheNarrowingLimits(t, narrowedWithinTheLimits...)
	e, now = clocked()
	for build := 1; build <= 12; build++ {
		from := len(h.queries)
		serve(t, e, h, "/column?kind=pods", "alice")
		if n := total(h.probes(from)); n > ProbesPerBuild {
			t.Errorf("six reads narrowed, build %d: %d one-object reads, more than %d", build, n, ProbesPerBuild)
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
	// alice may list Events in b: readable, held ReadableTTL, the core's
	// revocation delay. bob may not: refused, held RefusedTTL.
	for _, c := range []struct {
		who   string
		state string
		steps []struct {
			at   time.Duration
			want int
		}
	}{
		{"alice", ColumnRead, []struct {
			at   time.Duration
			want int
		}{{0, 1}, {CacheTTL, 0}, {2 * CacheTTL, 1}}},
		{"bob", ColumnUnreadable, []struct {
			at   time.Duration
			want int
		}{{0, 1}, {2 * time.Minute, 0}, {RefusedTTL - time.Second, 0}, {RefusedTTL - time.Second + CacheTTL, 1}}},
	} {
		t.Run(c.who, func(t *testing.T) {
			h := twoPeople(t)
			e, now := clocked()
			start := *now
			for _, step := range c.steps {
				*now = start.Add(step.at)
				from := len(h.queries)
				got := decode[Column](t, serve(t, e, h, "/column?kind=pods", c.who)).Objects["b/p"]
				if n := h.probes(from)["events in b"]; n != step.want {
					t.Errorf("at %v: b asked about %d times, want %d", step.at, n, step.want)
				}
				if got.State != c.state {
					t.Errorf("at %v: b/p = %+v, want %s", step.at, got, c.state)
				}
			}
		})
	}
	if ReadableTTL > time.Minute {
		t.Errorf("a readable answer is held %v, longer than the core holds a review's answer", ReadableTTL)
	}
}

// A probe that could not be reviewed reads unreadable, as a refusal does; one
// that answered 500 or timed out says nothing about the person's grants, so
// the namespace is unknown for the build and its rows read partial. None of
// them is held.
func TestOnlyAReadableOrRefusedAnswerIsHeld(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		want string
	}{
		{"could not be reviewed", errors.Join(extension.ErrUnreviewable, errors.New("no review")), ColumnUnreadable},
		{"answered 500", errors.New("the server is currently unable to handle the request (get events)"), ColumnPartial},
		{"timed out", context.DeadlineExceeded, ColumnPartial},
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
				if got.State != c.want || got.Warnings != 0 {
					t.Errorf("build %d: b/p = %+v, want %s", build, got, c.want)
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

// withinTheNarrowingLimits is a cluster of 200 namespaces that the core's
// narrowing accepts: each has a Deployment's ReplicaSet, its pod and a
// ConfigMap, which the person may list everywhere; Warnings and Services are
// in the first 80, autoscalers, budgets, policies and Ingresses in the first
// 40, and each of narrowed the person may list in the first 10 only. A
// narrowed read then spans at most 100 namespaces holding rows and reads at
// most 20 (internal/access: NarrowedNamespaces, NarrowedReads), so the real
// host narrows it rather than refusing it, as the fake host always would.
func withinTheNarrowingLimits(t *testing.T, narrowed ...string) *fakeHost {
	h := newHost(t)
	at, old := testNow.Add(-5*time.Minute), testNow.Add(-48*time.Hour)
	var mine []string
	for i := 0; i < 200; i++ {
		ns := fmt.Sprintf("ns-%03d", i)
		pod := fmt.Sprintf("app-1-%03d", i)
		if i < 10 {
			mine = append(mine, ns)
		}
		h.add("replicasets", replicaSetDoc(ns, "app-1", "app", 1, testNow.Add(-72*time.Hour), "app:1"))
		h.add("pods", podDoc(ns, pod, "app-1", "node-a", nil))
		h.add("configmaps", configMapDoc(ns, "settings", "old", old))
		if i < 80 {
			h.add("events", oldEvent(ns, "Pod", pod, "Unhealthy", "probe failed", "Warning", 1, at, at))
			h.add("services", serviceDoc(ns, "app", map[string]any{"app": "app"}, old))
		}
		if i < 40 {
			h.add("horizontalpodautoscalers", hpaDoc(ns, "app", "Deployment", "app", old))
			h.add("poddisruptionbudgets", pdbDoc(ns, "app", map[string]any{"matchLabels": map[string]any{"app": "app"}}, old))
			h.add("networkpolicies", netpolDoc(ns, "app", map[string]any{}, old))
			h.add("ingresses", ingressDoc(ns, "app", old, "app"))
		}
	}
	h.allowedFor = map[string][]string{}
	for _, r := range narrowed {
		h.allowedFor[r] = mine
		holding := map[string]bool{}
		for _, u := range h.objects[r] {
			holding[u.GetNamespace()] = true
		}
		if len(holding) > 100 || len(mine) > 20 {
			t.Fatalf("%s: rows in %d namespaces, %d listable: past what the core narrows", r, len(holding), len(mine))
		}
	}
	return h
}

// narrowedWithinTheLimits is every read the column narrows in
// withinTheNarrowingLimits: all but the pods, the ReplicaSets and the
// ConfigMaps, which hold rows in every namespace.
var narrowedWithinTheLimits = []string{"events", "horizontalpodautoscalers", "poddisruptionbudgets",
	"networkpolicies", "ingresses", "services"}

func TestEveryNamespaceIsAskedAboutWithinItsTurnPastTheBound(t *testing.T) {
	// 6 reads × 190 namespaces with no row: 1140 questions, more than the
	// answers held at once (60 a build, refusals held 5 min).
	h := withinTheNarrowingLimits(t, narrowedWithinTheLimits...)
	e, now := clocked()
	const questions = 6 * 190
	builds := (questions + ProbesPerBuild - 1) / ProbesPerBuild
	asked := map[string]bool{}
	for build := 1; build <= builds; build++ {
		from := len(h.queries)
		serve(t, e, h, "/column?kind=pods", "alice")
		probes := h.probes(from)
		if n := total(probes); n > ProbesPerBuild {
			t.Errorf("build %d: %d one-object reads, more than %d", build, n, ProbesPerBuild)
		}
		for k := range probes {
			asked[k] = true
		}
		*now = now.Add(CacheTTL)
	}
	for _, r := range narrowedWithinTheLimits {
		for i := 10; i < 200; i++ {
			if k := fmt.Sprintf("%s in ns-%03d", r, i); !asked[k] {
				t.Errorf("%s never asked about in %d builds", k, builds)
			}
		}
	}
	if len(asked) != questions {
		t.Errorf("%d questions asked in %d builds, want %d", len(asked), builds, questions)
	}
}

func TestTheAnswersAndCursorsHeldAreCapped(t *testing.T) {
	now := testNow
	c := newProbeCache(func() time.Time { return now })
	c.max = 3
	key := func(i int) probeKey { return probeKey{"kind", "alice", "events", fmt.Sprintf("ns-%d", i)} }
	for i := 0; i < 5; i++ {
		c.hold(key(i), false)
	}
	if c.Len() != 3 {
		t.Errorf("%d answers held, past the cap of 3", c.Len())
	}
	if _, ok := c.answer(key(4)); ok {
		t.Error("an answer past the cap was held")
	}
	// Once the held ones have expired, a new one takes their place.
	now = now.Add(RefusedTTL)
	c.hold(key(4), false)
	if _, ok := c.answer(key(4)); !ok || c.Len() != 1 {
		t.Errorf("expired answers not swept for a new one: %d held", c.Len())
	}
	for i := 0; i < 5; i++ {
		c.resume(probeOwner{"kind", fmt.Sprintf("person-%d", i)}, "x")
	}
	if n := len(c.cursors); n != 3 {
		t.Errorf("%d cursors held, past the cap of 3", n)
	}
}

// TestMeasureTheProbesOfANarrowedBuild prints the one-object reads and the
// time of successive builds of the column, 45 s apart, on the 200 namespaces
// of withinTheNarrowingLimits, each one-object read taking 5 ms. Run with
// KUBETOWER_MEASURE_PROBES=1 and -v.
func TestMeasureTheProbesOfANarrowedBuild(t *testing.T) {
	if os.Getenv("KUBETOWER_MEASURE_PROBES") == "" {
		t.Skip("a measurement: KUBETOWER_MEASURE_PROBES=1")
	}
	for _, c := range []struct {
		name     string
		narrowed []string
	}{{"events narrowed", []string{"events"}}, {"six reads narrowed", narrowedWithinTheLimits}} {
		h := withinTheNarrowingLimits(t, c.narrowed...)
		h.probeDelay = 5 * time.Millisecond
		e, now := clocked()
		for build := 1; build <= 24; build++ {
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

// A refused probe reads unreadable, and is held: the person's grants.
func TestARefusedProbeReadsUnreadable(t *testing.T) {
	h := twoPeople(t)
	h.probeErr = map[string]error{"events": fmt.Errorf("%w: you may not list events in b", extension.ErrDenied)}
	e := newExt()
	got := decode[Column](t, serve(t, e, h, "/column?kind=pods", "alice")).Objects["b/p"]
	if got.State != ColumnUnreadable {
		t.Errorf("b/p = %+v, want unreadable", got)
	}
	if n := e.probes.Len(); n != 1 {
		t.Errorf("%d answers held, want the refusal", n)
	}
}

// Every probe runs to its 30 s deadline, so a build of ProbesPerBuild of them,
// ProbeWorkers at a time, takes the 5 min a cursor is held: the next build
// still resumes where it stopped, and four builds ask all 199 questions, the
// last one going round to the first of them again.
func TestARotationOutlivesABuildWhoseProbesAllTimeOut(t *testing.T) {
	h := newHost(t)
	at := testNow.Add(-5 * time.Minute)
	var all []string
	for i := 0; i < 200; i++ {
		ns := fmt.Sprintf("ns-%03d", i)
		all = append(all, ns)
		h.add("pods", podDoc(ns, "p", "", "node-a", nil))
	}
	h.add("events", oldEvent("ns-000", "Pod", "p", "Unhealthy", "probe failed", "Warning", 1, at, at))
	h.allowedTo = map[string]map[string][]string{"alice": {"events": all}}
	h.probeErr = map[string]error{"events": context.DeadlineExceeded}
	// The probes run at once, so the clock is moved by each one's share.
	var passed atomic.Int64
	h.onProbe = func() { passed.Add(int64(30 * time.Second / ProbeWorkers)) }
	e := newExt()
	e.now = func() time.Time { return testNow.Add(time.Duration(passed.Load())) }
	const questions = 199
	asked := map[string]int{}
	for build := 1; build <= (questions+ProbesPerBuild-1)/ProbesPerBuild; build++ {
		from, before := len(h.queries), passed.Load()
		serve(t, e, h, "/column?kind=pods", "alice")
		for k, n := range h.probes(from) {
			asked[k] += n
		}
		if took := time.Duration(passed.Load() - before); build == 1 && took < RefusedTTL {
			t.Fatalf("the first build took %v, less than the %v a cursor is held", took, RefusedTTL)
		}
		passed.Add(int64(CacheTTL))
	}
	if len(asked) != questions {
		t.Errorf("%d different questions asked in four builds, want %d", len(asked), questions)
	}
}

// touch renews a cursor where it is: it never moves one another build took
// further, nor makes one.
func TestTouchKeepsACursorWhereItIs(t *testing.T) {
	now := testNow
	c := newProbeCache(func() time.Time { return now })
	alice := probeOwner{"kind", "alice"}
	c.touch(alice)
	if len(c.cursors) != 0 {
		t.Error("touch made a cursor")
	}
	c.resume(alice, "x")
	now = now.Add(RefusedTTL - time.Second)
	c.touch(alice)
	now = now.Add(RefusedTTL - time.Second)
	if got := c.cursor(alice); got != "x" {
		t.Errorf("cursor %q after a touch, want x", got)
	}
	now = now.Add(time.Second)
	if got := c.cursor(alice); got != "" {
		t.Errorf("cursor %q, held past %v from the last touch", got, RefusedTTL)
	}
}

// Two people building in turn, each narrowed to the same 200 namespaces and
// each with Events in none of them but the first: every namespace is asked
// about, the answer readable and held a minute, so the questions come back
// while the rotation goes round. Each person's rotation reaches every
// question within that person's own bound, however the other's builds
// interleave: the cursor is the person's, never the cluster's.
func TestEachPersonsRotationReachesEveryQuestionWithinItsBound(t *testing.T) {
	h := newHost(t)
	at := testNow.Add(-5 * time.Minute)
	var all []string
	for i := 0; i < 200; i++ {
		ns := fmt.Sprintf("ns-%03d", i)
		all = append(all, ns)
		h.add("pods", podDoc(ns, "p", "", "node-a", nil))
	}
	h.add("events", oldEvent("ns-000", "Pod", "p", "Unhealthy", "probe failed", "Warning", 1, at, at))
	h.allowedTo = map[string]map[string][]string{"alice": {"events": all}, "bob": {"events": all}}
	e, now := clocked()
	const questions = 199
	bound := (questions + ProbesPerBuild - 1) / ProbesPerBuild
	asked := map[string]map[string]bool{"alice": {}, "bob": {}}
	for build := 1; build <= bound; build++ {
		for _, who := range []string{"alice", "bob"} {
			from := len(h.queries)
			serve(t, e, h, "/column?kind=pods", who)
			for k := range h.probes(from) {
				asked[who][k] = true
			}
		}
		*now = now.Add(CacheTTL)
	}
	for who, got := range asked {
		if len(got) != questions {
			var missing []string
			for _, ns := range all[1:] {
				if !got["events in "+ns] {
					missing = append(missing, ns)
				}
			}
			t.Errorf("%s: %d of %d questions asked in %d builds; never asked: %v",
				who, len(got), questions, bound, missing)
		}
	}
}
