package events

import (
	"fmt"
	"net/http"
	"testing"
	"time"
)

// revisionDoc is a ControllerRevision as the StatefulSet and DaemonSet
// controllers write it: the pod template as a replace patch under
// data.spec.template, the number in `revision`, the controller's last write in
// managedFields.
func revisionDoc(ns, kind, owner string, number int, created, written time.Time, image string, configs ...string) map[string]any {
	var vols []any
	for _, c := range configs {
		vols = append(vols, map[string]any{"name": c, "configMap": map[string]any{"name": c}})
	}
	name := fmt.Sprintf("%s-%dabc", owner, number)
	return map[string]any{"apiVersion": "apps/v1", "kind": "ControllerRevision",
		"metadata": map[string]any{"namespace": ns, "name": name, "uid": "uid-" + name, "creationTimestamp": rfc(created),
			"ownerReferences": []any{map[string]any{"apiVersion": "apps/v1", "kind": kind, "name": owner,
				"uid": "uid-" + owner, "controller": true}},
			"managedFields": []any{map[string]any{"manager": "kube-controller-manager", "operation": "Update",
				"time": rfc(written), "fieldsV1": map[string]any{"f:data": map[string]any{}, "f:revision": map[string]any{}}}}},
		"revision": int64(number),
		"data": map[string]any{"spec": map[string]any{"template": map[string]any{"$patch": "replace",
			"spec": map[string]any{"containers": []any{map[string]any{"name": "app", "image": image}}, "volumes": vols}}}}}
}

// ownedPod is a pod a StatefulSet or DaemonSet owns, made from revision.
func ownedPod(ns, name, kind, owner, hash, node string) map[string]any {
	return podDoc(ns, name, "", node, func(d map[string]any) {
		meta := d["metadata"].(map[string]any)
		meta["ownerReferences"] = []any{map[string]any{"kind": kind, "name": owner, "controller": true}}
		meta["labels"] = map[string]any{revisionHashLabel: hash}
		crashLooping(d)
	})
}

// revisionCluster is a workload db of kind with two revisions (1 two days
// before rolloutAt, 2 at rolloutAt) and a pod on the new one whose BackOff
// was first seen at firstSeen.
func revisionCluster(t *testing.T, kind, pod string, rolloutAt, firstSeen time.Time) *fakeHost {
	h := newHost(t)
	h.add("controllerrevisions",
		revisionDoc("shop", kind, "db", 1, rolloutAt.Add(-48*time.Hour), rolloutAt.Add(-48*time.Hour), "db:15.4"),
		revisionDoc("shop", kind, "db", 2, rolloutAt, rolloutAt, "db:16.1"))
	h.add("pods", ownedPod("shop", pod, kind, "db", "2abc", "node-a"))
	h.add("events", oldEvent("shop", "Pod", pod, "BackOff", "Back-off restarting failed container app in pod "+pod+"_shop(u)",
		"Warning", 4, firstSeen, firstSeen.Add(time.Minute)))
	return h
}

var revisionKinds = []struct{ kind, plural, pod string }{
	{"StatefulSet", "statefulsets", "db-0"},
	{"DaemonSet", "daemonsets", "db-x7k2p"},
}

func TestAStatefulSetOrDaemonSetRolloutIsReadFromTwoRevisions(t *testing.T) {
	rolloutAt := testNow.Add(-20 * time.Minute)
	for _, k := range revisionKinds {
		for _, c := range []struct {
			name      string
			firstSeen time.Time
			related   bool
		}{
			{"five minutes after", rolloutAt.Add(5 * time.Minute), true},
			{"after thirty minutes", rolloutAt.Add(31 * time.Minute), false},
			{"before the change", rolloutAt.Add(-time.Minute), false},
		} {
			t.Run(k.kind+"/"+c.name, func(t *testing.T) {
				h := revisionCluster(t, k.kind, k.pod, rolloutAt, c.firstSeen)
				e := newExt()
				e.now = func() time.Time { return rolloutAt.Add(40 * time.Minute) }
				r := page(t, e, h, "/")
				ch := changeOf(r, "rollout/shop/"+k.kind+"/db/2")
				if ch == nil || ch.ObjectKind != k.kind || ch.Revision != 2 || !ch.Time.Equal(rolloutAt) ||
					len(ch.ImagesBefore) != 1 || ch.ImagesBefore[0] != "db:15.4" || len(ch.ImagesAfter) != 1 || ch.ImagesAfter[0] != "db:16.1" {
					t.Fatalf("rollout change = %+v; changes %+v", ch, r.Changes)
				}
				if changeOf(r, "rollout/shop/"+k.kind+"/db/1") != nil {
					t.Error("a revision older than the window is not a change")
				}
				bo := causeOf(r, "BackOff")
				if bo == nil {
					t.Fatalf("no BackOff cause: %+v", r.Causes)
				}
				if got := bo.Since == "rollout/shop/"+k.kind+"/db/2"; got != c.related {
					t.Errorf("since = %q, want related %v", bo.Since, c.related)
				}
				if g := bo.Groups[0]; g.WorkloadKind != k.kind || g.WorkloadName != "db" {
					t.Errorf("group workload = %s/%s", g.WorkloadKind, g.WorkloadName)
				}
				if r.Sources.ControllerRevisions.State != StateRead {
					t.Errorf("controllerrevisions source = %+v", r.Sources.ControllerRevisions)
				}
			})
		}
	}
}

func TestARevisionRolledBackToIsDatedByItsLastWrite(t *testing.T) {
	for _, k := range revisionKinds {
		t.Run(k.kind, func(t *testing.T) {
			h := newHost(t)
			// db-1 was created long ago and took revision 3 when it was rolled
			// back to, twelve minutes ago; db-2 is the newer template.
			h.add("controllerrevisions",
				revisionDoc("shop", k.kind, "db", 3, testNow.Add(-72*time.Hour), testNow.Add(-12*time.Minute), "db:1"),
				revisionDoc("shop", k.kind, "db", 2, testNow.Add(-2*time.Hour), testNow.Add(-2*time.Hour), "db:2"))
			r := page(t, newExt(), h, "/")
			ch := changeOf(r, "rollback/shop/"+k.kind+"/db/3")
			if ch == nil || ch.ObjectKind != k.kind || !ch.Time.Equal(testNow.Add(-12*time.Minute)) ||
				ch.ImagesBefore[0] != "db:2" || ch.ImagesAfter[0] != "db:1" {
				t.Fatalf("rollback change = %+v; changes %+v", ch, r.Changes)
			}
			if changeOf(r, "rollout/shop/"+k.kind+"/db/3") != nil {
				t.Error("a rollback read as a rollout dated by its creation")
			}
		})
	}
}

func TestARevisionNoStatefulSetOrDaemonSetControlsIsNoRollout(t *testing.T) {
	h := newHost(t)
	doc := revisionDoc("shop", "StatefulSet", "db", 2, testNow.Add(-10*time.Minute), testNow.Add(-10*time.Minute), "db:2")
	doc["metadata"].(map[string]any)["ownerReferences"] = []any{map[string]any{"kind": "Something", "name": "db", "controller": true}}
	h.add("controllerrevisions", doc)
	if r := page(t, newExt(), h, "/"); len(r.Changes) != 0 {
		t.Errorf("changes = %+v", r.Changes)
	}
}

func TestARefusedControllerRevisionsReadNarrowsTheAnswer(t *testing.T) {
	rolloutAt := testNow.Add(-20 * time.Minute)
	h := rolloutCluster(t, rolloutAt, rolloutAt.Add(5*time.Minute))
	h.add("controllerrevisions", revisionDoc("shop", "StatefulSet", "db", 2, rolloutAt, rolloutAt, "db:2"))
	h.denied["controllerrevisions"] = true
	rec := serve(t, newExt(), h, "/", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("a refused controllerrevisions read answered %d: %s", rec.Code, rec.Body.String())
	}
	r := decode[Response](t, rec)
	if s := r.Sources.ControllerRevisions; s.State != StateDenied || s.Note == "" {
		t.Errorf("controllerrevisions source = %+v, want denied with a note", s)
	}
	if changeOf(r, "rollout/shop/web/7") == nil || causeOf(r, "BackOff") == nil {
		t.Errorf("the rest of the answer must stand: changes %+v", r.Changes)
	}
	if changeOf(r, "rollout/shop/StatefulSet/db/2") != nil {
		t.Error("a refused read produced a change")
	}

	l := decode[Line](t, serve(t, newExt(), h, "/line/deployments/shop/web", ""))
	if l.Sources["controllerrevisions"].State != StateDenied {
		t.Errorf("line sources = %+v", l.Sources)
	}
}

func TestAGonePodIsPlacedOnItsStatefulSetOrDaemonSet(t *testing.T) {
	rolloutAt := testNow.Add(-20 * time.Minute)
	for _, k := range revisionKinds {
		t.Run(k.kind, func(t *testing.T) {
			h := revisionCluster(t, k.kind, k.pod, rolloutAt, rolloutAt.Add(5*time.Minute))
			delete(h.objects, "pods")
			r := page(t, newExt(), h, "/")
			bo := causeOf(r, "BackOff")
			if bo == nil || bo.Groups[0].WorkloadKind != k.kind || bo.Groups[0].WorkloadName != "db" || bo.Since != "rollout/shop/"+k.kind+"/db/2" {
				t.Errorf("cause = %+v", bo)
			}
		})
	}
}

func TestAConfigMapAStatefulSetOrDaemonSetMountsIsReferenced(t *testing.T) {
	rolloutAt := testNow.Add(-25 * time.Minute)
	for _, k := range revisionKinds {
		t.Run(k.kind, func(t *testing.T) {
			h := revisionCluster(t, k.kind, k.pod, rolloutAt, testNow.Add(-5*time.Minute))
			h.objects["controllerrevisions"] = nil
			h.add("controllerrevisions",
				revisionDoc("shop", k.kind, "db", 1, rolloutAt.Add(-48*time.Hour), rolloutAt.Add(-48*time.Hour), "db:15.4"),
				revisionDoc("shop", k.kind, "db", 2, rolloutAt, rolloutAt, "db:16.1", "db-config"))
			h.add("configmaps", configMapDoc("shop", "db-config", "kubectl-client-side-apply", testNow.Add(-10*time.Minute)))
			r := page(t, newExt(), h, "/")
			id := changeID(ChangeConfig, "shop", "db-config", testNow.Add(-10*time.Minute).Unix())
			cm := changeOf(r, id)
			if cm == nil || !cm.Referenced {
				t.Fatalf("config change = %+v", cm)
			}
			if bo := causeOf(r, "BackOff"); bo == nil || bo.Since != id {
				t.Errorf("the ConfigMap edit, more recent than the rollout, must win: %+v", bo)
			}
			o := page(t, newExt(), h, "/object/"+k.plural+"/shop/db")
			if changeOf(o, id) == nil || changeOf(o, "rollout/shop/"+k.kind+"/db/2") == nil {
				t.Errorf("object changes = %+v", o.Changes)
			}
		})
	}
}

func TestTheLineOfAStatefulSetOrDaemonSetAndOfItsPod(t *testing.T) {
	rolloutAt := testNow.Add(-20 * time.Minute)
	for _, k := range revisionKinds {
		t.Run(k.kind, func(t *testing.T) {
			h := revisionCluster(t, k.kind, k.pod, rolloutAt, rolloutAt.Add(5*time.Minute))
			if k.kind == "StatefulSet" {
				// A StatefulSet's pod names the whole revision; a DaemonSet's only its hash.
				h.objects["pods"] = nil
				h.add("pods", ownedPod("shop", k.pod, k.kind, "db", "db-2abc", "node-a"))
			}
			e := newExt()
			l := decode[Line](t, serve(t, e, h, "/line/"+k.plural+"/shop/db", ""))
			if l.Warnings != 4 || l.LastChange == nil || l.LastChange.ID != "rollout/shop/"+k.kind+"/db/2" {
				t.Errorf("workload line = %+v", l)
			}
			rec := serve(t, e, h, "/line/pods/shop/"+k.pod, "")
			l = decode[Line](t, rec)
			if rec.Code != 200 || l.LastChange == nil || l.LastChange.ID != "rollout/shop/"+k.kind+"/db/2" || l.LastChange.ObjectKind != k.kind ||
				l.LastChange.ImagesAfter[0] != "db:16.1" || l.Sources["controllerrevisions"].State != StateRead {
				t.Errorf("pod line = %+v (%s)", l, rec.Body.String())
			}
			var sel string
			for _, q := range h.queries {
				if q.GVR.Resource == "controllerrevisions" && q.FieldSelector != "" {
					sel = q.FieldSelector
				}
			}
			if sel != "metadata.name=db-2abc" {
				t.Errorf("the pod's revision was read with %q", sel)
			}
		})
	}
}

func TestRevisionName(t *testing.T) {
	for _, c := range []struct{ owner, hash, want string }{
		{"db", "db-7d9c8b", "db-7d9c8b"},
		{"agent", "5d8f7b9c6", "agent-5d8f7b9c6"},
		{"db", "", ""},
	} {
		if got := revisionName(c.owner, c.hash); got != c.want {
			t.Errorf("revisionName(%q, %q) = %q, want %q", c.owner, c.hash, got, c.want)
		}
	}
}

func TestADeploymentAndAStatefulSetOrDaemonSetOfOneNameKeepTheirRollouts(t *testing.T) {
	rolloutAt := testNow.Add(-20 * time.Minute)
	for _, k := range revisionKinds {
		t.Run(k.kind, func(t *testing.T) {
			h := revisionCluster(t, k.kind, k.pod, rolloutAt, rolloutAt.Add(5*time.Minute))
			h.add("replicasets",
				replicaSetDoc("shop", "db-old", "db", 1, rolloutAt.Add(-48*time.Hour), "api:1"),
				replicaSetDoc("shop", "db-new", "db", 2, rolloutAt.Add(-time.Minute), "api:2"))
			r := page(t, newExt(), h, "/")
			d, w := changeOf(r, "rollout/shop/db/2"), changeOf(r, "rollout/shop/"+k.kind+"/db/2")
			if d == nil || d.ObjectKind != "Deployment" || w == nil || w.ObjectKind != k.kind {
				t.Fatalf("Deployment %+v, %s %+v; changes %+v", d, k.kind, w, r.Changes)
			}
			// The pod is the other kind's: its cause names that rollout, not the Deployment's.
			if bo := causeOf(r, "BackOff"); bo == nil || bo.Since != w.ID {
				t.Errorf("cause = %+v", bo)
			}
		})
	}
}

func TestAGonePodOfAStatefulSetAndADaemonSetOfOneName(t *testing.T) {
	at := testNow.Add(-20 * time.Minute)
	for i := 0; i < 20; i++ { // map order must not decide it
		h := newHost(t)
		h.add("controllerrevisions",
			revisionDoc("shop", "StatefulSet", "agent", 1, at, at, "agent:1"),
			revisionDoc("shop", "DaemonSet", "agent", 1, at, at, "agent:1"))
		for _, pod := range []string{"agent-0", "agent-12", "agent-x7k2p", "agent-01"} {
			h.add("events", oldEvent("shop", "Pod", pod, "BackOff", "back-off "+pod, "Warning", 1, at.Add(time.Minute), at.Add(time.Minute)))
		}
		r := page(t, newExt(), h, "/")
		got := map[string]string{}
		for _, c := range r.Causes {
			for _, g := range c.Groups {
				got[g.Name] = g.WorkloadKind + "/" + g.WorkloadName
			}
		}
		want := map[string]string{"agent-0": "StatefulSet/agent", "agent-12": "StatefulSet/agent",
			"agent-x7k2p": "DaemonSet/agent", "agent-01": "DaemonSet/agent"}
		for pod, w := range want {
			if got[pod] != w {
				t.Fatalf("run %d: %s placed on %q, want %q", i, pod, got[pod], w)
			}
		}
	}
}

func TestAGonePodWhoseSuffixNoOwnerExplainsStaysAPod(t *testing.T) {
	at := testNow.Add(-20 * time.Minute)
	h := newHost(t)
	h.add("controllerrevisions", revisionDoc("shop", "StatefulSet", "db", 1, at, at, "db:1"))
	h.add("events", oldEvent("shop", "Pod", "db-x7k2p", "BackOff", "back-off", "Warning", 1, at.Add(time.Minute), at.Add(time.Minute)))
	r := page(t, newExt(), h, "/")
	if g := causeOf(r, "BackOff").Groups[0]; g.WorkloadKind != "Pod" {
		t.Errorf("a StatefulSet never names a pod db-x7k2p: placed on %s/%s", g.WorkloadKind, g.WorkloadName)
	}
}

// ownedBy rewrites a revision's owner reference.
func ownedBy(doc map[string]any, apiVersion, uid string) map[string]any {
	ref := doc["metadata"].(map[string]any)["ownerReferences"].([]any)[0].(map[string]any)
	ref["apiVersion"], ref["uid"] = apiVersion, uid
	return doc
}

// A template the workload comes back to is renumbered, not created: the
// rollout onto it is dated when the controller renumbered it, rollback or not,
// and also when the revision before it was not read.
func TestARenumberedRevisionIsDatedWhenItBecameCurrent(t *testing.T) {
	renumberedAt := testNow.Add(-12 * time.Minute)
	for _, k := range revisionKinds {
		t.Run(k.kind+"/back to revision 1 after revision 2", func(t *testing.T) {
			h := newHost(t)
			h.add("controllerrevisions",
				revisionDoc("shop", k.kind, "db", 3, testNow.Add(-72*time.Hour), renumberedAt, "db:1"),
				revisionDoc("shop", k.kind, "db", 2, testNow.Add(-2*time.Hour), testNow.Add(-2*time.Hour), "db:2"))
			r := page(t, newExt(), h, "/")
			ch := changeOf(r, "rollback/shop/"+k.kind+"/db/3")
			if ch == nil || !ch.Time.Equal(renumberedAt) {
				t.Fatalf("rollback = %+v; changes %+v", ch, r.Changes)
			}
		})
		t.Run(k.kind+"/no predecessor read", func(t *testing.T) {
			h := newHost(t)
			h.add("controllerrevisions",
				revisionDoc("shop", k.kind, "db", 3, testNow.Add(-72*time.Hour), renumberedAt, "db:1"))
			r := page(t, newExt(), h, "/")
			ch := changeOf(r, "rollout/shop/"+k.kind+"/db/3")
			if ch == nil || !ch.Time.Equal(renumberedAt) {
				t.Fatalf("rollout onto the renumbered revision = %+v; changes %+v", ch, r.Changes)
			}
		})
		t.Run(k.kind+"/forward again onto a template it had left", func(t *testing.T) {
			// 1 (db:1) became 3 on a rollback two hours ago; 2 (db:2) became 4
			// when it rolled forward again, twelve minutes ago.
			h := newHost(t)
			h.add("controllerrevisions",
				revisionDoc("shop", k.kind, "db", 3, testNow.Add(-72*time.Hour), testNow.Add(-2*time.Hour), "db:1"),
				revisionDoc("shop", k.kind, "db", 4, testNow.Add(-5*time.Hour), renumberedAt, "db:2"))
			r := page(t, newExt(), h, "/")
			ch := changeOf(r, "rollout/shop/"+k.kind+"/db/4")
			if ch == nil || !ch.Time.Equal(renumberedAt) || ch.ImagesBefore[0] != "db:1" {
				t.Fatalf("roll forward = %+v; changes %+v", ch, r.Changes)
			}
		})
	}
}

// OpenKruise's Advanced StatefulSet has the same kind name in another group:
// its revisions are not an apps/v1 StatefulSet's.
func TestARevisionOfAnotherAPIGroupIsNoRollout(t *testing.T) {
	at := testNow.Add(-10 * time.Minute)
	h := newHost(t)
	h.add("controllerrevisions",
		ownedBy(revisionDoc("shop", "StatefulSet", "db", 2, at, at, "db:2"), "apps.kruise.io/v1beta1", "uid-kruise"),
		ownedBy(revisionDoc("shop", "StatefulSet", "web", 2, at, at, "web:2"), "apps/v1", "uid-web"))
	r := page(t, newExt(), h, "/")
	if ch := changeOf(r, "rollout/shop/StatefulSet/db/2"); ch != nil {
		t.Errorf("an apps.kruise.io StatefulSet read as an apps one: %+v", ch)
	}
	if changeOf(r, "rollout/shop/StatefulSet/web/2") == nil {
		t.Errorf("the apps/v1 one is missing: %+v", r.Changes)
	}
}

// A StatefulSet deleted and recreated under its name: the old owner's
// revisions are not walked with the new one's.
func TestARecreatedOwnersRevisionsAreKeptApart(t *testing.T) {
	h := newHost(t)
	oldAt, newAt := testNow.Add(-50*time.Minute), testNow.Add(-15*time.Minute)
	h.add("controllerrevisions",
		ownedBy(revisionDoc("shop", "StatefulSet", "db", 1, oldAt.Add(-time.Hour), oldAt.Add(-time.Hour), "db:old-1"), "apps/v1", "uid-old"),
		ownedBy(revisionDoc("shop", "StatefulSet", "db", 2, oldAt, oldAt, "db:old-2"), "apps/v1", "uid-old"),
		ownedBy(revisionDoc("shop", "StatefulSet", "db", 1, newAt, newAt, "db:new-1"), "apps/v1", "uid-new"))
	r := page(t, newExt(), h, "/?window=3h")
	if ch := changeOf(r, "rollout/shop/StatefulSet/db/2"); ch != nil {
		t.Errorf("the deleted owner's revision 2 is a change of the new one: %+v", ch)
	}
	ch := changeOf(r, "rollout/shop/StatefulSet/db/1")
	if ch == nil || !ch.Time.Equal(newAt) || ch.ImagesAfter[0] != "db:new-1" || len(ch.ImagesBefore) != 0 {
		t.Errorf("the new owner's first rollout = %+v; changes %+v", ch, r.Changes)
	}
}

// writtenBy adds a managedFields entry of another manager, which owns fields
// but not the revision number: a kubectl label, an annotation.
func writtenBy(doc map[string]any, manager string, at time.Time) map[string]any {
	meta := doc["metadata"].(map[string]any)
	meta["managedFields"] = append(meta["managedFields"].([]any), map[string]any{"manager": manager,
		"operation": "Update", "time": rfc(at),
		"fieldsV1": map[string]any{"f:metadata": map[string]any{"f:labels": map[string]any{"f:team": map[string]any{}}}}})
	return doc
}

// A StatefulSet deleted with --cascade=orphan and recreated adopts its
// revisions: the controller rewrites every owner reference, moving the time
// of its own entry on each. None of them is a rollout then.
func TestAnAdoptionOfTheRevisionsIsNoRollout(t *testing.T) {
	adopted := testNow.Add(-5 * time.Minute)
	for _, k := range revisionKinds {
		t.Run(k.kind, func(t *testing.T) {
			h := newHost(t)
			h.add("controllerrevisions",
				revisionDoc("shop", k.kind, "db", 1, testNow.Add(-72*time.Hour), adopted, "db:1"),
				revisionDoc("shop", k.kind, "db", 2, testNow.Add(-48*time.Hour), adopted.Add(time.Second), "db:2"),
				revisionDoc("shop", k.kind, "db", 3, testNow.Add(-24*time.Hour), adopted.Add(2*time.Second), "db:3"))
			r := page(t, newExt(), h, "/")
			for _, ch := range r.Changes {
				if ch.ObjectKind == k.kind && ch.Name == "db" {
					t.Errorf("an adoption read as a change: %+v", ch)
				}
			}
		})
	}
}

// A label written on a revision by hand is another manager's write: the
// revision keeps its own date.
func TestALabelOnARevisionIsNoRollout(t *testing.T) {
	labelled := testNow.Add(-5 * time.Minute)
	h := newHost(t)
	h.add("controllerrevisions",
		revisionDoc("shop", "StatefulSet", "db", 1, testNow.Add(-72*time.Hour), testNow.Add(-72*time.Hour), "db:1"),
		writtenBy(revisionDoc("shop", "StatefulSet", "db", 2, testNow.Add(-48*time.Hour), testNow.Add(-48*time.Hour), "db:2"),
			"kubectl-label", labelled))
	r := page(t, newExt(), h, "/")
	for _, ch := range r.Changes {
		if ch.Name == "db" {
			t.Errorf("a label read as a change: %+v", ch)
		}
	}
}

// An owner reference that kept an older apps version since a cluster upgrade
// is still the apps workload's.
func TestAnOlderAppsVersionStillOwnsARevision(t *testing.T) {
	at := testNow.Add(-10 * time.Minute)
	h := newHost(t)
	h.add("controllerrevisions",
		ownedBy(revisionDoc("shop", "StatefulSet", "db", 2, at, at, "db:2"), "apps/v1beta2", "uid-db"))
	r := page(t, newExt(), h, "/")
	if changeOf(r, "rollout/shop/StatefulSet/db/2") == nil {
		t.Errorf("an apps/v1beta2 owner was dropped: %+v", r.Changes)
	}
}
