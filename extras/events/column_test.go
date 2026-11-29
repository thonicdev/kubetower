package events

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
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
