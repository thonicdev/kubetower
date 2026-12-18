package events

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/safego"
)

// columnCluster is the rollout cluster with more around it: a ReplicaSet's own
// Warning, a Deployment's own, a Normal Event, a StatefulSet's pod on a node
// that just joined, a quiet pod, and a namespace with a Deployment of the same
// name.
func columnCluster(t *testing.T) *fakeHost {
	rolloutAt := testNow.Add(-20 * time.Minute)
	h := rolloutCluster(t, rolloutAt, rolloutAt.Add(5*time.Minute))
	h.add("replicasets", replicaSetDoc("other", "web-new", "web", 1, testNow.Add(-72*time.Hour), "app:1.0.0"))
	h.add("pods",
		podDoc("other", "web-new-zzzzz", "web-new", "node-a", nil),
		podDoc("shop", "db-0", "", "node-b", func(d map[string]any) {
			d["metadata"].(map[string]any)["ownerReferences"] = []any{map[string]any{"kind": "StatefulSet", "name": "db", "controller": true}}
		}),
		podDoc("shop", "quiet-1", "", "node-a", nil),
		// No Event at all, on the node that just joined.
		podDoc("shop", "idle-0", "", "node-b", nil))
	h.add("nodes", nodeDoc("node-b", testNow.Add(-10*time.Minute)))
	at := testNow.Add(-5 * time.Minute)
	h.add("events",
		oldEvent("shop", "ReplicaSet", "web-new", "FailedCreate", "quota exceeded", "Warning", 2, at, at),
		oldEvent("shop", "Deployment", "web", "ProgressDeadlineExceeded", "web has timed out progressing", "Warning", 1, at, at),
		oldEvent("shop", "Pod", "web-new-abcde", "Pulled", "image pulled", "Normal", 5, at, at),
		oldEvent("other", "Pod", "web-new-zzzzz", "Unhealthy", "Readiness probe failed", "Warning", 1, at, at),
		oldEvent("shop", "Pod", "db-0", "Unhealthy", "Liveness probe failed", "Warning", 3, at, at),
		// Older than the hour: not counted.
		oldEvent("shop", "Pod", "quiet-1", "Unhealthy", "Liveness probe failed", "Warning", 9, testNow.Add(-3*time.Hour), testNow.Add(-2*time.Hour)))
	return h
}

func TestTheColumnCountsEachRowsWarningsAndWhatItOwns(t *testing.T) {
	h := columnCluster(t)
	e := newExt()
	for _, c := range []struct {
		kind string
		want map[string]int
	}{
		{"pods", map[string]int{"shop/web-new-abcde": 4, "shop/db-0": 3, "shop/quiet-1": 0, "shop/idle-0": 0, "other/web-new-zzzzz": 1}},
		{"replicasets", map[string]int{"shop/web-new": 6, "shop/web-old": 0, "other/web-new": 1}},
		{"deployments", map[string]int{"shop/web": 7, "other/web": 1}},
		{"statefulsets", map[string]int{"shop/db": 3}},
		{"daemonsets", map[string]int{}},
		{"jobs", map[string]int{}},
	} {
		rec := serve(t, e, h, "/column?kind="+c.kind, "")
		col := decode[Column](t, rec)
		if rec.Code != http.StatusOK || col.Kind != c.kind {
			t.Fatalf("%s answered %d: %s", c.kind, rec.Code, rec.Body.String())
		}
		got := map[string]int{}
		for k, v := range col.Objects {
			got[k] = v.Warnings
		}
		if len(got) != len(c.want) {
			t.Errorf("%s: objects %v, want %v", c.kind, got, c.want)
		}
		for k, n := range c.want {
			if v, ok := got[k]; !ok || v != n {
				t.Errorf("%s: %s = %d (present %t), want %d", c.kind, k, v, ok, n)
			}
		}
	}
}

func TestTheColumnGivesEachRowItsLatestChange(t *testing.T) {
	h := columnCluster(t)
	e := newExt()
	pods := decode[Column](t, serve(t, e, h, "/column?kind=pods", ""))
	web := pods.Objects["shop/web-new-abcde"]
	if web.LastChange == nil || web.LastChange.ID != "rollout/shop/web/7" || web.LastChangeAgeSeconds == nil || *web.LastChangeAgeSeconds != 1200 {
		t.Errorf("the rolled-out pod: %+v", web)
	}
	// The pod on the node that joined ten minutes ago.
	db := pods.Objects["shop/db-0"]
	if db.LastChange == nil || db.LastChange.Kind != ChangeNodeAdded || db.LastChange.Name != "node-b" || *db.LastChangeAgeSeconds != 600 {
		t.Errorf("the pod on a new node: %+v", db)
	}
	// A pod with no Event is still placed on its node.
	if idle := pods.Objects["shop/idle-0"]; idle.LastChange == nil || idle.LastChange.Name != "node-b" {
		t.Errorf("the quiet pod on a new node: %+v", idle)
	}
	// A Deployment of the same name in another namespace has no rollout of the hour.
	if q, o := pods.Objects["shop/quiet-1"], pods.Objects["other/web-new-zzzzz"]; q.LastChange != nil || o.LastChange != nil || q.LastChangeAgeSeconds != nil {
		t.Errorf("no change: %+v, %+v", q, o)
	}

	deploys := decode[Column](t, serve(t, e, h, "/column?kind=deployments", ""))
	if d := deploys.Objects["shop/web"]; d.LastChange == nil || d.LastChange.ID != "rollout/shop/web/7" {
		t.Errorf("shop/web: %+v", d)
	}
	if d := deploys.Objects["other/web"]; d.LastChange != nil {
		t.Errorf("other/web took shop/web's rollout: %+v", d.LastChange)
	}
	sts := decode[Column](t, serve(t, e, h, "/column?kind=statefulsets", ""))
	if d := sts.Objects["shop/db"]; d.LastChange == nil || d.LastChange.Kind != ChangeNodeAdded {
		t.Errorf("shop/db: %+v", d)
	}
}

func TestEveryListAndThePageShareOneRead(t *testing.T) {
	h := columnCluster(t)
	e := newExt()
	for _, p := range []string{"/column?kind=pods", "/column?kind=deployments", "/column?kind=replicasets", "/"} {
		if rec := serve(t, e, h, p, "alice"); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d", p, rec.Code)
		}
	}
	if n := h.listsOf("events"); n != 1 {
		t.Errorf("three lists and the page made %d reads of the events, want 1", n)
	}
	// Another person reads for themselves.
	serve(t, e, h, "/column?kind=pods", "bob")
	if n := h.listsOf("events"); n != 2 {
		t.Errorf("a second person made %d reads in all, want 2", n)
	}
}

func TestTheColumnRefusesWhatItCannotAnswer(t *testing.T) {
	h := columnCluster(t)
	e := newExt()
	for _, p := range []string{"/column", "/column?kind=nodes", "/column?kind=Pods"} {
		if rec := serve(t, e, h, p, ""); rec.Code != http.StatusBadRequest {
			t.Errorf("%s answered %d, want 400", p, rec.Code)
		}
	}
	h.denied["events"] = true
	if rec := serve(t, e, h, "/column?kind=pods", ""); rec.Code == http.StatusOK {
		t.Errorf("a refused read answered 200: %s", rec.Body.String())
	}
}

func TestAReferencedConfigMapEditedAfterTheRolloutIsTheLatestChange(t *testing.T) {
	rolloutAt := testNow.Add(-25 * time.Minute)
	h := rolloutCluster(t, rolloutAt, testNow.Add(-5*time.Minute))
	h.objects["replicasets"][1] = unstructured.Unstructured{Object: replicaSetDoc("shop", "web-new", "web", 7, rolloutAt, "app:2.14.0", "web-config")}
	h.add("configmaps", configMapDoc("shop", "web-config", "kubectl-edit", testNow.Add(-10*time.Minute)))
	col := decode[Column](t, serve(t, newExt(), h, "/column?kind=deployments", ""))
	if d := col.Objects["shop/web"]; d.LastChange == nil || d.LastChange.Kind != ChangeConfig || d.LastChange.Name != "web-config" {
		t.Errorf("shop/web: %+v", d.LastChange)
	}
}

func TestAConfigMapAStatefulSetOrDaemonSetReferencesCountsInItsColumn(t *testing.T) {
	rolloutAt := testNow.Add(-25 * time.Minute)
	for _, k := range revisionKinds {
		t.Run(k.kind, func(t *testing.T) {
			h := newHost(t)
			h.add("controllerrevisions",
				revisionDoc("shop", k.kind, "db", 1, rolloutAt.Add(-48*time.Hour), rolloutAt.Add(-48*time.Hour), "db:15.4", "db-config"),
				revisionDoc("shop", k.kind, "db", 2, rolloutAt, rolloutAt, "db:16.1", "db-config"))
			h.add("pods", ownedPod("shop", k.pod, k.kind, "db", "2abc", "node-a"))
			h.add("configmaps", configMapDoc("shop", "db-config", "kubectl-edit", testNow.Add(-10*time.Minute)))
			col := decode[Column](t, serve(t, newExt(), h, "/column?kind="+k.plural, ""))
			if d := col.Objects["shop/db"]; d.LastChange == nil || d.LastChange.Kind != ChangeConfig || d.LastChange.Name != "db-config" {
				t.Errorf("shop/db: %+v", d.LastChange)
			}
		})
	}
}

func TestANamespaceWhoseEventsThePersonMayNotListReadsUnreadableNeverZero(t *testing.T) {
	h := columnCluster(t)
	// Pods everywhere, Events only in "other".
	h.allowedFor = map[string][]string{"events": {"other"}}
	col := decode[Column](t, serve(t, newExt(), h, "/column?kind=pods", ""))
	if col.Complete {
		t.Error("a narrowed read answered complete")
	}
	for _, k := range []string{"shop/web-new-abcde", "shop/db-0", "shop/quiet-1", "shop/idle-0"} {
		if e := col.Objects[k]; e.State != ColumnUnreadable || e.Warnings != 0 {
			t.Errorf("%s: %+v, want unreadable", k, e)
		}
	}
	if e := col.Objects["other/web-new-zzzzz"]; e.State != ColumnRead || e.Warnings != 1 {
		t.Errorf("other/web-new-zzzzz: %+v, want read with 1 Warning", e)
	}
	deploys := decode[Column](t, serve(t, newExt(), h, "/column?kind=deployments", ""))
	if e := deploys.Objects["shop/web"]; e.State != ColumnUnreadable {
		t.Errorf("shop/web: %+v, want unreadable", e)
	}
}

func TestAWholeReadSaysEveryRowRead(t *testing.T) {
	col := decode[Column](t, serve(t, newExt(), columnCluster(t), "/column?kind=replicasets", ""))
	for k, e := range col.Objects {
		if e.State != ColumnRead {
			t.Errorf("%s: %+v, want read", k, e)
		}
	}
	if len(col.Objects) == 0 {
		t.Fatal("no objects")
	}
}

func TestARowWhoseWarningsWereCutReadsPartial(t *testing.T) {
	h := newHost(t)
	h.add("replicasets", replicaSetDoc("shop", "web-new", "web", 7, testNow.Add(-3*time.Hour), "app:1"))
	at := testNow.Add(-5 * time.Minute)
	// MaxGroups Warning groups on "busy", then one more on "late" that is cut.
	for i := 0; i < MaxGroups; i++ {
		h.add("events", oldEvent("shop", "Pod", "busy", "Failed", fmt.Sprintf("reason %c%c", 'a'+i%26, 'a'+i/26), "Warning", 1, at, at))
	}
	h.add("pods", podDoc("shop", "busy", "", "node-a", nil), podDoc("shop", "web-new-late1", "web-new", "node-a", nil),
		podDoc("shop", "calm", "", "node-a", nil))
	h.add("events", oldEvent("shop", "Pod", "web-new-late1", "BackOff", "late", "Warning", 3, at, at))
	e := newExt()
	col := decode[Column](t, serve(t, e, h, "/column?kind=pods", ""))
	if !col.Truncated {
		t.Fatal("the aggregate was not truncated")
	}
	if l := col.Objects["shop/web-new-late1"]; l.State != ColumnPartial {
		t.Errorf("the cut pod: %+v, want partial", l)
	}
	if c := col.Objects["shop/calm"]; c.State != ColumnRead || c.Warnings != 0 {
		t.Errorf("a pod nothing was cut from: %+v, want read 0", c)
	}
	deploys := decode[Column](t, serve(t, e, h, "/column?kind=deployments", ""))
	if d := deploys.Objects["shop/web"]; d.State != ColumnPartial {
		t.Errorf("the cut pod's Deployment: %+v, want partial", d)
	}
}

// states is each row's state and count, for a compact comparison.
func states(col Column) map[string]string {
	out := map[string]string{}
	for k, e := range col.Objects {
		out[k] = fmt.Sprintf("%s %d", e.State, e.Warnings)
	}
	return out
}

func TestRowsAReadOfReplicaSetsOrPodsLeftOutAreNeverWhole(t *testing.T) {
	for _, c := range []struct {
		name  string
		setup func(h *fakeHost)
		kind  string
		want  map[string]string
	}{
		{"ReplicaSets narrowed away from shop", func(h *fakeHost) { h.allowedFor = map[string][]string{"replicasets": {"other"}} },
			"deployments", map[string]string{"shop/web": "partial", "other/web": "read 1"}},
		{"ReplicaSets refused", func(h *fakeHost) { h.denied["replicasets"] = true },
			"deployments", map[string]string{"shop/web": "partial"}},
		{"pods narrowed away from shop", func(h *fakeHost) { h.allowedFor = map[string][]string{"pods": {"other"}} },
			"statefulsets", map[string]string{"shop/db": "partial"}},
		{"pods narrowed away from shop, deployments", func(h *fakeHost) { h.allowedFor = map[string][]string{"pods": {"other"}} },
			"deployments", map[string]string{"shop/web": "partial", "other/web": "read 1"}},
		{"pods narrowed away from shop, replicasets", func(h *fakeHost) { h.allowedFor = map[string][]string{"pods": {"other"}} },
			"replicasets", map[string]string{"shop/web-new": "partial", "other/web-new": "read 1"}},
		{"pods refused, a pod's count never whole: an earlier pod's may be in it", func(h *fakeHost) { h.denied["pods"] = true },
			"pods", map[string]string{"shop/web-new-abcde": "partial", "shop/db-0": "partial"}},
		{"pods narrowed away from shop, pods", func(h *fakeHost) { h.allowedFor = map[string][]string{"pods": {"other"}} },
			"pods", map[string]string{"shop/db-0": "partial", "other/web-new-zzzzz": "read 1"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := columnCluster(t)
			// A Normal Event on the StatefulSet itself, so its row exists whatever
			// the pods read says.
			at := testNow.Add(-5 * time.Minute)
			h.add("events", oldEvent("shop", "StatefulSet", "db", "SuccessfulCreate", "create Pod db-0", "Normal", 1, at, at))
			c.setup(h)
			got := states(decode[Column](t, serve(t, newExt(), h, "/column?kind="+c.kind, "")))
			if h.denied["replicasets"] || h.denied["pods"] {
				for _, q := range h.queries {
					if q.Limit == 1 && q.Namespace != "" && h.denied[q.GVR.Resource] {
						t.Errorf("a refused read was asked again in %s", q.Namespace)
					}
				}
			}
			for k, want := range c.want {
				g, ok := got[k]
				if !ok || (want == "partial" && !strings.HasPrefix(g, "partial")) || (want != "partial" && g != want) {
					t.Errorf("%s = %q (present %t), want %q", k, g, ok, want)
				}
			}
		})
	}
}

func TestTheChangesSayWhenAReadTheyComeFromLeftTheNamespaceOut(t *testing.T) {
	h := columnCluster(t)
	h.allowedFor = map[string][]string{"configmaps": {"other"}}
	col := decode[Column](t, serve(t, newExt(), h, "/column?kind=deployments", ""))
	if !col.Objects["shop/web"].ChangesPartial || col.Objects["other/web"].ChangesPartial {
		t.Errorf("shop/web %+v, other/web %+v", col.Objects["shop/web"], col.Objects["other/web"])
	}
	noNodes := columnCluster(t)
	noNodes.denied["nodes"] = true
	if col := decode[Column](t, serve(t, newExt(), noNodes, "/column?kind=pods", "")); !col.Objects["other/web-new-zzzzz"].ChangesPartial {
		t.Error("nodes refused, and the changes still say whole")
	}
	whole := decode[Column](t, serve(t, newExt(), columnCluster(t), "/column?kind=deployments", ""))
	if whole.Objects["shop/web"].ChangesPartial {
		t.Error("a whole read says its changes are partial")
	}
}

func TestTheNamespacesAreAskedAboutSeveralAtATimeAndNoMore(t *testing.T) {
	h := newHost(t)
	at := testNow.Add(-5 * time.Minute)
	for i := 0; i < 4*ProbeWorkers; i++ {
		ns := fmt.Sprintf("team-%02d", i)
		h.add("pods", podDoc(ns, "p", "", "node-a", nil))
		h.add("events", oldEvent(ns, "Pod", "p", "Failed", "x", "Warning", 1, at, at))
	}
	h.allowedFor = map[string][]string{"events": {"team-00"}}
	h.probeDelay = 20 * time.Millisecond
	col := decode[Column](t, serve(t, newExt(), h, "/column?kind=pods", ""))
	if h.maxInFlight < 2 || h.maxInFlight > ProbeWorkers {
		t.Errorf("%d namespaces asked about at once, want 2 to %d", h.maxInFlight, ProbeWorkers)
	}
	if got := col.Objects["team-00/p"]; got.State != ColumnRead || got.Warnings != 1 {
		t.Errorf("team-00/p = %+v", got)
	}
	for i := 1; i < 4*ProbeWorkers; i++ {
		if got := col.Objects[fmt.Sprintf("team-%02d/p", i)]; got.State != ColumnUnreadable {
			t.Errorf("team-%02d/p = %+v, want unreadable", i, got)
		}
	}
}

func TestARequestThatGoesAwayStopsAskingAboutNamespaces(t *testing.T) {
	h := newHost(t)
	for i := 0; i < 8*ProbeWorkers; i++ {
		h.add("pods", podDoc(fmt.Sprintf("team-%02d", i), "p", "", "node-a", nil))
	}
	h.allowedFor = map[string][]string{"events": {"team-00"}}
	h.probeDelay = 20 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	r := httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)
	safego.AfterFunc("test: cancel", 30*time.Millisecond, cancel)
	e := newExt()
	if _, err := e.build(r, h, "kind", "", DefaultWindow, lineWindow); err == nil {
		t.Fatal("a request that went away built an aggregate")
	}
	probes := 0
	for _, q := range h.queries {
		if q.Limit == 1 && q.Namespace != "" {
			probes++
		}
	}
	if probes >= 8*ProbeWorkers {
		t.Errorf("%d namespaces asked about after the request went away, of %d", probes, 8*ProbeWorkers)
	}
}

func TestAReadCutByItsCapLeavesEveryNamespaceOut(t *testing.T) {
	whole := Section{State: StateRead, Complete: true}
	a := &aggregate{podsCut: true, rsCut: true,
		sources: Sources{Events: whole, ReplicaSets: whole, Pods: whole, ConfigMaps: whole, Nodes: whole}}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if err := a.findGaps(r, newHost(t), "kind", "", nil, nil); err != nil {
		t.Fatal(err)
	}
	if !a.gaps["pods"].all || !a.gaps["replicasets"].all || a.gaps["events"].has("shop") {
		t.Errorf("gaps = %+v", a.gaps)
	}
	// A pod past the cap has no UID kept, so an earlier pod's Warnings may be
	// on its row: the pod rows are partial too.
	if !a.ownersMissing("StatefulSet", "shop") || !a.ownersMissing("Pod", "shop") {
		t.Error("a capped pods read must make every workload row and every pod row partial")
	}
}

func TestTheEditKindsAreAskedAboutOncePerNamespace(t *testing.T) {
	// A person who may list in six namespaces only: every all-namespaces
	// read comes back narrowed, and the page is read at each window as well
	// as the column.
	h := newHost(t)
	at := testNow.Add(-5 * time.Minute)
	for i := 0; i < 6; i++ {
		ns := fmt.Sprintf("team-%02d", i)
		h.allowed = append(h.allowed, ns)
		h.add("pods", podDoc(ns, "p", "", "node-a", nil))
		h.add("events", oldEvent(ns, "Pod", "p", "Failed", "x", "Warning", 1, at, at))
	}
	e := newExt()
	for _, path := range []string{"/column?kind=pods", "/", "/?window=15m", "/?window=3h", "/column?kind=deployments"} {
		if rec := serve(t, e, h, path, "alice"); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	asked := map[string]int{}
	for _, q := range h.queries {
		if q.Limit == 1 && q.Namespace != "" && isEditKind(q.GVR) {
			asked[q.GVR.Resource+" in "+q.Namespace]++
		}
	}
	if len(asked) != 5*6 {
		t.Errorf("%d of the five kinds' namespaces asked about, want %d: %v", len(asked), 5*6, asked)
	}
	for k, n := range asked {
		if n > 1 {
			t.Errorf("%s asked about %d times", k, n)
		}
	}
}

func TestANamespaceAnEditKindWasNotAskedAboutInIsNeverWhole(t *testing.T) {
	h := editCluster(t, testNow.Add(-5*time.Minute))
	h.allowed = []string{"shop"}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	for _, c := range []struct {
		window string
		d      time.Duration
		whole  bool
	}{{DefaultWindow, time.Hour, true}, {"3h", 3 * time.Hour, false}} {
		a, err := newExt().build(r, h, "kind", "", c.window, c.d)
		if err != nil {
			t.Fatal(err)
		}
		if got := !a.gaps["horizontalpodautoscalers"].has("shop"); got != c.whole {
			t.Errorf("window %s: the autoscalers of shop read whole %t, want %t", c.window, got, c.whole)
		}
	}
}

// jobPod is a pod a Job named batch owns, in shop.
func jobPod(d map[string]any) {
	d["metadata"].(map[string]any)["ownerReferences"] = []any{map[string]any{"kind": "Job", "name": "batch", "controller": true}}
}

func TestAChangesGapCountsOnlyOnTheRowsThatDrawFromThatRead(t *testing.T) {
	for _, c := range []struct {
		name   string
		narrow string
		kind   string
		want   map[string]bool
	}{
		// A StatefulSet's or DaemonSet's rollouts are its revisions, never ReplicaSets.
		{"ReplicaSets narrowed away from shop", "replicasets", "deployments", map[string]bool{"shop/web": true, "other/web": false}},
		{"ReplicaSets narrowed away from shop, statefulsets", "replicasets", "statefulsets", map[string]bool{"shop/db": false}},
		{"ReplicaSets narrowed away from shop, daemonsets", "replicasets", "daemonsets", map[string]bool{"shop/agent": false}},
		{"ReplicaSets narrowed away from shop, jobs", "replicasets", "jobs", map[string]bool{"shop/batch": false}},
		// A Job's template is read from no revision, so no ConfigMap joins it.
		{"ConfigMaps narrowed away from shop", "configmaps", "deployments", map[string]bool{"shop/web": true}},
		{"ConfigMaps narrowed away from shop, statefulsets", "configmaps", "statefulsets", map[string]bool{"shop/db": true}},
		{"ConfigMaps narrowed away from shop, jobs", "configmaps", "jobs", map[string]bool{"shop/batch": false}},
		// The pods reach every row.
		{"pods narrowed away from shop, jobs", "pods", "jobs", map[string]bool{"shop/batch": true}},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := columnCluster(t)
			h.add("pods", podDoc("shop", "batch-x7k2q", "", "node-a", jobPod))
			at := testNow.Add(-5 * time.Minute)
			// Events on the StatefulSet, the DaemonSet and the Job themselves, so their rows
			// exist whatever the pods read says.
			h.add("events",
				oldEvent("shop", "StatefulSet", "db", "SuccessfulCreate", "create Pod db-0", "Normal", 1, at, at),
				oldEvent("shop", "DaemonSet", "agent", "SuccessfulCreate", "create Pod agent-q2x8w", "Normal", 1, at, at),
				oldEvent("shop", "Job", "batch", "SuccessfulCreate", "create Pod batch-x7k2q", "Normal", 1, at, at))
			h.allowedFor = map[string][]string{c.narrow: {"other"}}
			col := decode[Column](t, serve(t, newExt(), h, "/column?kind="+c.kind, ""))
			for k, want := range c.want {
				got, ok := col.Objects[k]
				if !ok {
					t.Fatalf("no row %s in %v", k, states(col))
				}
				if got.ChangesPartial != want {
					t.Errorf("%s changesPartial = %t, want %t", k, got.ChangesPartial, want)
				}
			}
		})
	}
}

func TestAProbeThatFailsWithoutARefusalMarksTheGapAndIsHeldBriefly(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		held bool
	}{
		{"timed out", context.DeadlineExceeded, false},
		{"answered 500", errors.New("the server is currently unable to handle the request (get replicasets.apps)"), false},
		{"refused", fmt.Errorf("%w: you may not list replicasets in shop", extension.ErrDenied), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := columnCluster(t)
			// Narrowed away from shop, which holds ReplicaSets the read did
			// not return, so shop is probed; the probe fails.
			h.allowedFor = map[string][]string{"replicasets": {"other"}}
			h.probeErr = map[string]error{"replicasets": c.err}
			e, now := clocked()
			col := decode[Column](t, serve(t, e, h, "/column?kind=deployments", "alice"))
			if !col.Objects["shop/web"].ChangesPartial {
				t.Errorf("shop/web %+v: a probe that %s marked no gap", col.Objects["shop/web"], c.name)
			}
			before := h.listsOf("events")
			serve(t, e, h, "/column?kind=deployments", "alice")
			if h.listsOf("events") != before {
				t.Errorf("a request made with the first, after a probe that %s, read again", c.name)
			}
			*now = now.Add(UnsettledTTL)
			serve(t, e, h, "/column?kind=deployments", "alice")
			read := h.listsOf("events") != before
			if c.held && read {
				t.Errorf("a refused probe was read again: a refusal lasts, and is held")
			}
			if !c.held && !read {
				t.Errorf("a probe that %s was held past UnsettledTTL: its gap is served for the cache's lifetime", c.name)
			}
		})
	}
}

// A build whose section failed is held only for UnsettledTTL: a request past
// it builds again, and a whole build is then held.
func TestAFailedSectionIsHeldOnlyBriefly(t *testing.T) {
	h := columnCluster(t)
	e, now := clocked()
	failing := &failingHost{fakeHost: h, resource: "configmaps", err: errors.New("etcdserver: request timed out")}
	serve(t, e, failing, "/column?kind=deployments", "alice")
	before := h.listsOf("events")
	*now = now.Add(UnsettledTTL)
	serve(t, e, h, "/column?kind=deployments", "alice")
	if h.listsOf("events") == before {
		t.Errorf("a build whose ConfigMaps read failed was served past UnsettledTTL")
	}
	before = h.listsOf("events")
	*now = now.Add(CacheTTL - time.Second)
	serve(t, e, h, "/column?kind=deployments", "alice")
	if h.listsOf("events") != before {
		t.Errorf("a whole build was not held")
	}
}

// A section that fails only after a 30 s timeout, the issue's case (#583): a
// request a second after the answer is served it, and one past UnsettledTTL
// from the answer builds again.
func TestASectionThatTimesOutLateIsHeldFromItsAnswer(t *testing.T) {
	h := columnCluster(t)
	e, now := clocked()
	failing := &failingHost{fakeHost: h, resource: "configmaps", err: context.DeadlineExceeded, took: 30 * time.Second, now: now}
	serve(t, e, failing, "/column?kind=deployments", "alice")
	before := h.listsOf("events")
	*now = now.Add(time.Second)
	serve(t, e, failing, "/column?kind=deployments", "alice")
	if h.listsOf("events") != before {
		t.Errorf("a request a second after a section timed out at 30 s built again")
	}
	*now = now.Add(UnsettledTTL)
	serve(t, e, h, "/column?kind=deployments", "alice")
	if h.listsOf("events") == before {
		t.Errorf("the late failure was served past UnsettledTTL from its answer")
	}
}

// failingHost fails every read of one resource.
type failingHost struct {
	*fakeHost
	resource string
	err      error
	// took, when set, is how long the failing read takes on now.
	took time.Duration
	now  *time.Time
}

func (f *failingHost) List(r *http.Request, cluster string, q extension.ListQuery) (extension.Page, error) {
	if q.GVR.Resource == f.resource {
		if f.now != nil {
			*f.now = f.now.Add(f.took)
		}
		return extension.Page{}, f.err
	}
	return f.fakeHost.List(r, cluster, q)
}

// A pod deleted and recreated under the same name within the hour (a
// StatefulSet's db-0): its row and its page (the Activity tab) count only the
// current pod's Warnings, as its panel line does, an Event naming no UID among
// them; the StatefulSet's row still counts both, as its own line.
func TestARecreatedPodCountsOnlyItsOwnWarnings(t *testing.T) {
	h := columnCluster(t)
	at := testNow.Add(-40 * time.Minute)
	former := oldEvent("shop", "Pod", "db-0", "BackOff", "Back-off restarting failed container", "Warning", 5, at, at)
	former["involvedObject"].(map[string]any)["uid"] = "uid-db-0-former"
	// An Event that names no UID counts on the current pod.
	noUID := oldEvent("shop", "Pod", "db-0", "FailedMount", "MountVolume.SetUp failed", "Warning", 2, at, at)
	delete(noUID["involvedObject"].(map[string]any), "uid")
	h.add("events", former, noUID)
	e := newExt()

	pods := decode[Column](t, serve(t, e, h, "/column?kind=pods", ""))
	podLine := decode[Line](t, serve(t, e, h, "/line/pods/shop/db-0", ""))
	if got := pods.Objects["shop/db-0"].Warnings; got != 5 || got != podLine.Warnings {
		t.Errorf("db-0: column %d, line %d, want 5 both", got, podLine.Warnings)
	}

	sets := decode[Column](t, serve(t, e, h, "/column?kind=statefulsets", ""))
	setLine := decode[Line](t, serve(t, e, h, "/line/statefulsets/shop/db", ""))
	if got := sets.Objects["shop/db"].Warnings; got != 10 || got != setLine.Warnings {
		t.Errorf("db: column %d, line %d, want 10 both", got, setLine.Warnings)
	}
	// The pod's page (its Activity tab) holds only the current pod's groups,
	// and its tile agrees with the column.
	page := decode[Response](t, serve(t, e, h, "/object/pods/shop/db-0", ""))
	var groups []string
	for _, c := range page.Causes {
		for _, g := range c.Groups {
			groups = append(groups, fmt.Sprintf("%s %s ×%d", c.Reason, g.Name, g.Count))
		}
	}
	sort.Strings(groups)
	if want := []string{"FailedMount db-0 ×2", "Unhealthy db-0 ×3"}; page.Tiles.Warnings.Count != 5 || fmt.Sprint(groups) != fmt.Sprint(want) {
		t.Errorf("db-0 page: tile %d, groups %v, want 5 and %v", page.Tiles.Warnings.Count, groups, want)
	}
}

// A Warning that began repeating before the hour is counted whole (series.count
// else count), and the column, the line and the object's page say since when:
// the age of its first occurrence. A row whose Warnings all began inside the
// hour says nothing of it.
func TestAWarningFirstSeenBeforeTheHourSaysSinceWhen(t *testing.T) {
	h := columnCluster(t)
	h.add("events", oldEvent("shop", "Pod", "db-0", "BackOff", "Back-off restarting failed container", "Warning", 40,
		testNow.Add(-90*time.Minute), testNow.Add(-10*time.Minute)))
	// An earlier pod of the name, first seen earlier still: not db-0's.
	former := oldEvent("shop", "Pod", "db-0", "Killing", "Stopping container", "Warning", 1,
		testNow.Add(-150*time.Minute), testNow.Add(-30*time.Minute))
	former["involvedObject"].(map[string]any)["uid"] = "uid-db-0-former"
	h.add("events", former)
	e := newExt()
	age := func(p *int64) int64 {
		if p == nil {
			return -1
		}
		return *p
	}

	pods := decode[Column](t, serve(t, e, h, "/column?kind=pods", ""))
	podLine := decode[Line](t, serve(t, e, h, "/line/pods/shop/db-0", ""))
	if c := pods.Objects["shop/db-0"]; c.Warnings != 43 || age(c.FirstSeenAgeSeconds) != 5400 {
		t.Errorf("db-0 column: %d Warnings since %ds, want 43 since 5400s", c.Warnings, age(c.FirstSeenAgeSeconds))
	}
	if podLine.Warnings != 43 || age(podLine.FirstSeenAgeSeconds) != 5400 {
		t.Errorf("db-0 line: %d Warnings since %ds, want 43 since 5400s", podLine.Warnings, age(podLine.FirstSeenAgeSeconds))
	}
	if c := pods.Objects["shop/web-new-abcde"]; c.FirstSeenAgeSeconds != nil {
		t.Errorf("web-new-abcde: first seen %ds ago, want none: its Warnings began inside the hour", *c.FirstSeenAgeSeconds)
	}

	sets := decode[Column](t, serve(t, e, h, "/column?kind=statefulsets", ""))
	setLine := decode[Line](t, serve(t, e, h, "/line/statefulsets/shop/db", ""))
	if c := sets.Objects["shop/db"]; age(c.FirstSeenAgeSeconds) != 9000 || age(setLine.FirstSeenAgeSeconds) != 9000 {
		t.Errorf("db: column since %ds, line since %ds, want 9000s both", age(c.FirstSeenAgeSeconds), age(setLine.FirstSeenAgeSeconds))
	}

	page := decode[Response](t, serve(t, e, h, "/object/pods/shop/db-0", ""))
	var first time.Time
	for _, c := range page.Causes {
		for _, g := range c.Groups {
			if c.Reason == "BackOff" && g.Name == "db-0" {
				first = g.FirstSeen
			}
		}
	}
	if !first.Equal(testNow.Add(-90*time.Minute)) || !first.Before(page.Since) {
		t.Errorf("page: BackOff first seen %v, window since %v, want first seen before the window", first, page.Since)
	}
}
