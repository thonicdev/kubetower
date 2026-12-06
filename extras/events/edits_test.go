package events

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/extension"
)

// managed is managedFields as the API server writes them: an older write, the
// edit at `at` by manager, and a write to the status alone ten minutes later
// (the autoscaler's, the disruption controller's, a load balancer's), which
// is no edit.
func managed(manager string, at time.Time) []any {
	return []any{
		map[string]any{"manager": "kubectl-create", "operation": "Update", "time": rfc(at.Add(-72 * time.Hour)),
			"fieldsV1": map[string]any{"f:spec": map[string]any{}}},
		map[string]any{"manager": manager, "operation": "Apply", "time": rfc(at),
			"fieldsV1": map[string]any{"f:spec": map[string]any{}}},
		map[string]any{"manager": "kube-controller-manager", "operation": "Update", "subresource": "status",
			"time": rfc(at.Add(10 * time.Minute)), "fieldsV1": map[string]any{"f:status": map[string]any{}}},
	}
}

func objectDoc(kind, ns, name, manager string, at time.Time, spec map[string]any) map[string]any {
	return map[string]any{"kind": kind,
		"metadata": map[string]any{"namespace": ns, "name": name, "creationTimestamp": rfc(at.Add(-72 * time.Hour)),
			"managedFields": managed(manager, at)},
		"spec": spec}
}

func hpaDoc(ns, name, targetKind, target string, at time.Time) map[string]any {
	return objectDoc("HorizontalPodAutoscaler", ns, name, "argocd-controller", at, map[string]any{
		"scaleTargetRef": map[string]any{"apiVersion": "apps/v1", "kind": targetKind, "name": target},
		"minReplicas":    int64(2), "maxReplicas": int64(10)})
}

func pdbDoc(ns, name string, selector map[string]any, at time.Time) map[string]any {
	spec := map[string]any{"maxUnavailable": int64(0)}
	if selector != nil {
		spec["selector"] = selector
	}
	return objectDoc("PodDisruptionBudget", ns, name, "kubectl-client-side-apply", at, spec)
}

func netpolDoc(ns, name string, podSelector map[string]any, at time.Time) map[string]any {
	return objectDoc("NetworkPolicy", ns, name, "kubectl-edit", at, map[string]any{
		"podSelector": podSelector, "policyTypes": []any{"Ingress"}})
}

func serviceDoc(ns, name string, selector map[string]any, at time.Time) map[string]any {
	spec := map[string]any{"ports": []any{map[string]any{"port": int64(80)}}}
	if selector != nil {
		spec["selector"] = selector
	}
	return objectDoc("Service", ns, name, "helm", at, spec)
}

func ingressDoc(ns, name string, at time.Time, services ...string) map[string]any {
	var paths []any
	for _, s := range services {
		paths = append(paths, map[string]any{"path": "/" + s, "pathType": "Prefix",
			"backend": map[string]any{"service": map[string]any{"name": s, "port": map[string]any{"number": int64(80)}}}})
	}
	return objectDoc("Ingress", ns, name, "argocd-controller", at, map[string]any{
		"rules": []any{map[string]any{"host": "shop.example.test", "http": map[string]any{"paths": paths}}}})
}

func matchLabels(kv ...string) map[string]any {
	m := map[string]any{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return map[string]any{"matchLabels": m}
}

func labelled(labels ...string) func(map[string]any) {
	return func(d map[string]any) {
		m := map[string]any{}
		for i := 0; i+1 < len(labels); i += 2 {
			m[labels[i]] = labels[i+1]
		}
		d["metadata"].(map[string]any)["labels"] = m
		crashLooping(d)
	}
}

// editCluster is a Deployment web (ReplicaSet web-5d8f, pod labelled
// app=web) whose BackOff was first seen at firstSeen, and a Deployment api
// (pod labelled app=api) with no Events.
func editCluster(t *testing.T, firstSeen time.Time) *fakeHost {
	h := newHost(t)
	h.add("replicasets",
		replicaSetDoc("shop", "web-5d8f", "web", 3, testNow.Add(-72*time.Hour), "web:1"),
		replicaSetDoc("shop", "api-7c9d", "api", 5, testNow.Add(-72*time.Hour), "api:1"))
	h.add("pods",
		podDoc("shop", "web-5d8f-x2k9p", "web-5d8f", "node-a", labelled("app", "web", "tier", "front")),
		podDoc("shop", "api-7c9d-qw4tz", "api-7c9d", "node-a", labelled("app", "api", "tier", "back")))
	h.add("events", oldEvent("shop", "Pod", "web-5d8f-x2k9p", "BackOff", "Back-off restarting failed container app in pod web-5d8f-x2k9p_shop(u)",
		"Warning", 4, firstSeen, firstSeen.Add(time.Minute)))
	return h
}

// editKind is one of the five kinds: the resource, the object to add (edited
// at `at`, concerning web), and its change's ID.
type editKind struct {
	kind, resource string
	add            func(h *fakeHost, at time.Time)
}

var editKindCases = []editKind{
	{"HorizontalPodAutoscaler", "horizontalpodautoscalers", func(h *fakeHost, at time.Time) {
		h.add("horizontalpodautoscalers", hpaDoc("shop", "web", "Deployment", "web", at))
	}},
	{"PodDisruptionBudget", "poddisruptionbudgets", func(h *fakeHost, at time.Time) {
		h.add("poddisruptionbudgets", pdbDoc("shop", "web", matchLabels("app", "web"), at))
	}},
	{"NetworkPolicy", "networkpolicies", func(h *fakeHost, at time.Time) {
		h.add("networkpolicies", netpolDoc("shop", "web", map[string]any{"matchExpressions": []any{
			map[string]any{"key": "tier", "operator": "In", "values": []any{"front", "edge"}}}}, at))
	}},
	{"Ingress", "ingresses", func(h *fakeHost, at time.Time) {
		h.add("ingresses", ingressDoc("shop", "web", at, "web"))
		// The Service is older than the window: its selector is read all the same.
		h.add("services", serviceDoc("shop", "web", map[string]any{"app": "web"}, testNow.Add(-72*time.Hour)))
	}},
	{"Service", "services", func(h *fakeHost, at time.Time) {
		h.add("services", serviceDoc("shop", "web", map[string]any{"app": "web"}, at))
	}},
}

func editID(kind string, at time.Time) string {
	return "edit/shop/" + kind + "/web/" + itoa(at.Unix())
}

func TestAnEditOfEachKindIsReadAndRelatedToTheWorkloadItConcerns(t *testing.T) {
	editAt := testNow.Add(-20 * time.Minute)
	for _, k := range editKindCases {
		for _, c := range []struct {
			name      string
			firstSeen time.Time
			related   bool
		}{
			{"five minutes after", editAt.Add(5 * time.Minute), true},
			{"after thirty minutes", editAt.Add(31 * time.Minute), false},
			{"before the edit", editAt.Add(-time.Minute), false},
		} {
			t.Run(k.kind+"/"+c.name, func(t *testing.T) {
				h := editCluster(t, c.firstSeen)
				k.add(h, editAt)
				e := newExt()
				e.now = func() time.Time { return editAt.Add(40 * time.Minute) }
				r := page(t, e, h, "/")
				id := editID(k.kind, editAt)
				ch := changeOf(r, id)
				if ch == nil {
					t.Fatalf("no %s; changes %+v", id, r.Changes)
				}
				// The status write ten minutes later is not the edit.
				if ch.Kind != ChangeEdit || ch.ObjectKind != k.kind || !ch.Time.Equal(editAt) || ch.Manager == "kube-controller-manager" || ch.Manager == "" {
					t.Errorf("change = %+v", ch)
				}
				if len(ch.Targets) != 1 || ch.Targets[0] != "Deployment/web" || ch.TargetCount != 1 || ch.TargetsPartial || !ch.Referenced {
					t.Errorf("targets = %v (%d, partial %v, referenced %v), want Deployment/web alone", ch.Targets, ch.TargetCount, ch.TargetsPartial, ch.Referenced)
				}
				bo := causeOf(r, "BackOff")
				if bo == nil {
					t.Fatalf("no BackOff cause: %+v", r.Causes)
				}
				if got := bo.Since == id; got != c.related {
					t.Errorf("since = %q, want related %v", bo.Since, c.related)
				}
				if got := sourceOf(r, k.resource); got.State != StateRead {
					t.Errorf("%s source = %+v", k.resource, got)
				}
			})
		}
	}
}

func sourceOf(r Response, resource string) Section {
	return map[string]Section{"horizontalpodautoscalers": r.Sources.HPAs, "poddisruptionbudgets": r.Sources.PDBs,
		"networkpolicies": r.Sources.NetworkPolicies, "ingresses": r.Sources.Ingresses, "services": r.Sources.Services,
		"pods": r.Sources.Pods, "events": r.Sources.Events, "replicasets": r.Sources.ReplicaSets,
		"controllerrevisions": r.Sources.ControllerRevisions, "configmaps": r.Sources.ConfigMaps, "nodes": r.Sources.Nodes}[resource]
}

func TestARefusedEditReadNarrowsTheAnswerAndIsNoEdit(t *testing.T) {
	editAt := testNow.Add(-20 * time.Minute)
	for _, k := range editKindCases {
		for _, how := range []string{"denied", "unreviewable"} {
			t.Run(k.kind+"/"+how, func(t *testing.T) {
				h := editCluster(t, editAt.Add(5*time.Minute))
				k.add(h, editAt)
				if how == "denied" {
					h.denied[k.resource] = true
				} else {
					h.unreviewable[k.resource] = true
				}
				rec := serve(t, newExt(), h, "/", "")
				if rec.Code != http.StatusOK {
					t.Fatalf("a refused %s answered %d: %s", k.resource, rec.Code, rec.Body.String())
				}
				r := decode[Response](t, rec)
				sec := sourceOf(r, k.resource)
				if sec.State != how || sec.Note == "" {
					t.Errorf("%s source = %+v, want %s with a note", k.resource, sec, how)
				}
				// Raw JSON: the source is named as the page reads it.
				if !strings.Contains(rec.Body.String(), `"`+k.resource+`":{"state":"`+how+`"`) {
					t.Errorf("the answer does not carry sources.%s: %s", k.resource, rec.Body.String())
				}
				for _, other := range editKindCases {
					if other.resource != k.resource && sourceOf(r, other.resource).State != StateRead {
						t.Errorf("%s was not refused: %+v", other.resource, sourceOf(r, other.resource))
					}
				}
				if changeOf(r, editID(k.kind, editAt)) != nil {
					t.Errorf("a refused read made a change: %+v", r.Changes)
				}
				if causeOf(r, "BackOff") == nil || r.Sources.Events.State != StateRead {
					t.Errorf("the Events must still be read: %+v", r.Causes)
				}
			})
		}
	}
}

func TestAnIngressWhoseServicesAreRefusedSaysItsWorkloadsArePartial(t *testing.T) {
	editAt := testNow.Add(-20 * time.Minute)
	h := editCluster(t, editAt.Add(5*time.Minute))
	h.add("ingresses", ingressDoc("shop", "web", editAt, "web"))
	h.add("services", serviceDoc("shop", "web", map[string]any{"app": "web"}, testNow.Add(-72*time.Hour)))
	h.denied["services"] = true
	r := page(t, newExt(), h, "/")
	ch := changeOf(r, editID("Ingress", editAt))
	if ch == nil || !ch.TargetsPartial || !ch.Referenced || len(ch.Targets) != 0 || ch.TargetCount != 0 {
		t.Fatalf("an Ingress whose Services were refused must say its workloads are partial: %+v", ch)
	}
	if r.Sources.Services.State != StateDenied {
		t.Errorf("services source = %+v", r.Sources.Services)
	}
}

func TestASelectorEditOverRefusedOrNarrowedPodsSaysItsWorkloadsArePartial(t *testing.T) {
	editAt := testNow.Add(-20 * time.Minute)
	for _, k := range editKindCases {
		if k.kind == "HorizontalPodAutoscaler" {
			continue
		}
		for _, how := range []string{"denied", "refused in shop", "narrowed elsewhere"} {
			t.Run(k.kind+"/"+how, func(t *testing.T) {
				h := editCluster(t, editAt.Add(5*time.Minute))
				k.add(h, editAt)
				switch how {
				case "denied":
					h.denied["pods"] = true
				case "refused in shop":
					h.allowedFor = map[string][]string{"pods": {"other"}}
				default:
					h.allowed = []string{"shop"}
				}
				r := page(t, newExt(), h, "/")
				ch := changeOf(r, editID(k.kind, editAt))
				if ch == nil {
					t.Fatalf("no edit: %+v", r.Changes)
				}
				if how == "narrowed elsewhere" {
					// shop's pods were read: nothing is missing there.
					if ch.TargetsPartial || len(ch.Targets) != 1 || ch.Targets[0] != "Deployment/web" {
						t.Errorf("pods narrowed to shop, which holds the edit: %+v", ch)
					}
					return
				}
				if !ch.TargetsPartial || !ch.Referenced || len(ch.Targets) != 0 {
					t.Errorf("pods %s: the edit must say its workloads are partial: %+v", how, ch)
				}
			})
		}
	}
	// An Ingress whose Services may not be listed in its namespace.
	h := editCluster(t, editAt.Add(5*time.Minute))
	editKindCases[3].add(h, editAt)
	h.allowedFor = map[string][]string{"services": {"other"}}
	r := page(t, newExt(), h, "/")
	if ch := changeOf(r, editID("Ingress", editAt)); ch == nil || !ch.TargetsPartial || len(ch.Targets) != 0 {
		t.Errorf("an Ingress whose Services are refused in its namespace: %+v", ch)
	}
	// An autoscaler names its target: the pods are not needed.
	h = editCluster(t, editAt.Add(5*time.Minute))
	h.add("horizontalpodautoscalers", hpaDoc("shop", "web", "Deployment", "web", editAt))
	h.denied["pods"] = true
	r = page(t, newExt(), h, "/")
	if ch := changeOf(r, editID("HorizontalPodAutoscaler", editAt)); ch == nil || ch.TargetsPartial || len(ch.Targets) != 1 {
		t.Errorf("an autoscaler's target does not depend on the pods: %+v", ch)
	}
}

func TestAnEditThatConcernsNoWorkloadIsKeptApart(t *testing.T) {
	editAt := testNow.Add(-20 * time.Minute)
	h := editCluster(t, editAt.Add(5*time.Minute))
	h.add("services",
		serviceDoc("shop", "orphan", map[string]any{"app": "gone"}, editAt),
		// No selector: its endpoints are written by hand, no pod is chosen.
		serviceDoc("shop", "external", nil, editAt))
	// A null selector chooses no pod.
	h.add("poddisruptionbudgets", pdbDoc("shop", "none", nil, editAt))
	r := page(t, newExt(), h, "/")
	for _, id := range []string{"edit/shop/Service/orphan/", "edit/shop/Service/external/", "edit/shop/PodDisruptionBudget/none/"} {
		ch := changeOf(r, id+itoa(editAt.Unix()))
		if ch == nil || ch.Referenced || len(ch.Targets) != 0 || ch.TargetsPartial {
			t.Errorf("%s = %+v, want unreferenced", id, ch)
		}
	}
	if bo := causeOf(r, "BackOff"); bo == nil || bo.Since != "" {
		t.Errorf("an edit concerning no workload explains nothing: %+v", bo)
	}
}

func TestAnEmptyPolicySelectorConcernsEveryWorkloadOfItsNamespace(t *testing.T) {
	editAt := testNow.Add(-20 * time.Minute)
	h := editCluster(t, editAt.Add(5*time.Minute))
	h.add("networkpolicies", netpolDoc("shop", "deny-all", map[string]any{}, editAt))
	h.add("pods", podDoc("other", "lone", "", "node-a", labelled("app", "web")))
	r := page(t, newExt(), h, "/")
	ch := changeOf(r, "edit/shop/NetworkPolicy/deny-all/"+itoa(editAt.Unix()))
	if ch == nil || len(ch.Targets) != 2 || ch.Targets[0] != "Deployment/api" || ch.Targets[1] != "Deployment/web" {
		t.Fatalf("an empty podSelector selects every pod of its namespace, and only those: %+v", ch)
	}
}

func TestAnEditIDNamesItsKind(t *testing.T) {
	editAt := testNow.Add(-20 * time.Minute)
	h := editCluster(t, editAt.Add(5*time.Minute))
	// Five objects named web, written at the same second.
	for _, k := range editKindCases {
		k.add(h, editAt)
	}
	r := page(t, newExt(), h, "/")
	seen := map[string]bool{}
	for _, c := range r.Changes {
		if c.Kind == ChangeEdit && c.Name == "web" {
			if seen[c.ID] {
				t.Errorf("two edits share the ID %s", c.ID)
			}
			seen[c.ID] = true
			if !strings.Contains(c.ID, "/"+c.ObjectKind+"/") {
				t.Errorf("the ID %s does not name %s", c.ID, c.ObjectKind)
			}
		}
	}
	if len(seen) != len(editKindCases) {
		t.Errorf("%d edits of web, want %d: %+v", len(seen), len(editKindCases), r.Changes)
	}
}

func TestAnEditIsOnTheObjectViewAndTheLineOfTheWorkloadItConcerns(t *testing.T) {
	editAt := testNow.Add(-20 * time.Minute)
	h := editCluster(t, editAt.Add(5*time.Minute))
	h.add("services", serviceDoc("shop", "web", map[string]any{"app": "web"}, editAt))
	id := editID("Service", editAt)
	r := page(t, newExt(), h, "/object/deployments/shop/web")
	if changeOf(r, id) == nil {
		t.Errorf("web's view lacks the Service edit: %+v", r.Changes)
	}
	r = page(t, newExt(), h, "/object/deployments/shop/api")
	if changeOf(r, id) != nil {
		t.Errorf("api's view holds an edit that does not concern it: %+v", r.Changes)
	}
	l := decode[Line](t, serve(t, newExt(), h, "/line/deployments/shop/web", ""))
	if l.LastChange == nil || l.LastChange.ID != id {
		t.Errorf("web's line last change = %+v", l.LastChange)
	}
	if l.Sources["services"].State != StateRead {
		t.Errorf("the line's sources lack services: %+v", l.Sources)
	}
}

func TestAnEditOlderThanTheWindowOrOnlyAStatusWriteIsNoChange(t *testing.T) {
	h := editCluster(t, testNow.Add(-5*time.Minute))
	h.add("services", serviceDoc("shop", "web", map[string]any{"app": "web"}, testNow.Add(-3*time.Hour)))
	// The status alone, written now, from an API server that does not name
	// the subresource.
	pdb := pdbDoc("shop", "web", matchLabels("app", "web"), testNow.Add(-3*time.Hour))
	meta := pdb["metadata"].(map[string]any)
	meta["managedFields"] = append(meta["managedFields"].([]any), map[string]any{"manager": "kube-controller-manager",
		"operation": "Update", "time": rfc(testNow.Add(-2 * time.Minute)), "fieldsV1": map[string]any{"f:status": map[string]any{}}})
	h.add("poddisruptionbudgets", pdb)
	r := page(t, newExt(), h, "/")
	for _, c := range r.Changes {
		if c.Kind == ChangeEdit {
			t.Errorf("no edit is in the window: %+v", c)
		}
	}
}

// cutShort is a host whose list of resource comes back cut short, whatever
// the namespace asked.
type cutShort struct {
	*fakeHost
	resource string
}

func (h cutShort) List(r *http.Request, cluster string, q extension.ListQuery) (extension.Page, error) {
	page, err := h.fakeHost.List(r, cluster, q)
	if q.GVR.Resource == h.resource && q.Limit == 0 {
		page.Complete, page.Note = false, "Cut short."
	}
	return page, err
}

func TestAnEditOverPodsCutShortInItsNamespaceSaysItsWorkloadsArePartial(t *testing.T) {
	editAt := testNow.Add(-20 * time.Minute)
	h := editCluster(t, editAt.Add(5*time.Minute))
	h.add("services", serviceDoc("shop", "web", map[string]any{"app": "web"}, editAt))
	r := page(t, newExt(), cutShort{h, "pods"}, "/?namespace=shop")
	if ch := changeOf(r, editID("Service", editAt)); ch == nil || !ch.TargetsPartial {
		t.Errorf("the pods of shop were cut short: %+v", ch)
	}
}

func TestTheColumnGivesAWorkloadTheEditThatConcernsIt(t *testing.T) {
	editAt := testNow.Add(-10 * time.Minute)
	h := editCluster(t, editAt.Add(5*time.Minute))
	h.add("horizontalpodautoscalers", hpaDoc("shop", "web", "Deployment", "web", editAt))
	col := decode[Column](t, serve(t, newExt(), h, "/column?kind=deployments", ""))
	if d := col.Objects["shop/web"]; d.LastChange == nil || d.LastChange.ID != editID("HorizontalPodAutoscaler", editAt) || d.ChangesPartial {
		t.Errorf("shop/web: %+v", d)
	}
	if d := col.Objects["shop/api"]; d.LastChange != nil {
		t.Errorf("shop/api is not the autoscaler's target: %+v", d.LastChange)
	}
	pods := decode[Column](t, serve(t, newExt(), h, "/column?kind=pods", ""))
	if d := pods.Objects["shop/web-5d8f-x2k9p"]; d.LastChange == nil || d.LastChange.Kind != ChangeEdit {
		t.Errorf("web's pod: %+v", d.LastChange)
	}
}

func TestTheColumnSaysItsChangesArePartialWhereAnEditReadLeftTheNamespaceOut(t *testing.T) {
	for _, k := range editKindCases {
		t.Run(k.kind, func(t *testing.T) {
			h := editCluster(t, testNow.Add(-5*time.Minute))
			h.add("replicasets", replicaSetDoc("other", "web-1a2b", "web", 1, testNow.Add(-72*time.Hour), "web:1"))
			h.add("pods", podDoc("other", "web-1a2b-zzzzz", "web-1a2b", "node-a", nil))
			h.allowedFor = map[string][]string{k.resource: {"other"}}
			col := decode[Column](t, serve(t, newExt(), h, "/column?kind=deployments", ""))
			if !col.Objects["shop/web"].ChangesPartial || col.Objects["other/web"].ChangesPartial {
				t.Errorf("%s refused in shop: shop/web %+v, other/web %+v", k.resource, col.Objects["shop/web"], col.Objects["other/web"])
			}
		})
	}
}

func TestAnEditInANamespaceNothingElseShowsIsAskedAbout(t *testing.T) {
	// The person may list pods in shop only: edge, where the Service was
	// edited, holds nothing else they can see.
	editAt := testNow.Add(-20 * time.Minute)
	h := editCluster(t, editAt.Add(5*time.Minute))
	h.add("services", serviceDoc("edge", "gateway", map[string]any{"app": "gateway"}, editAt))
	h.add("pods", podDoc("edge", "gateway-0", "", "node-a", labelled("app", "gateway")))
	h.allowedFor = map[string][]string{"pods": {"shop"}}
	r := page(t, newExt(), h, "/")
	if ch := changeOf(r, "edit/edge/Service/gateway/"+itoa(editAt.Unix())); ch == nil || !ch.TargetsPartial || !ch.Referenced {
		t.Errorf("edge's pods were never read: %+v", ch)
	}
}

func TestTheEditsAreCutBeforeTheirSelectorsAreHeld(t *testing.T) {
	// More Services edited in the window than MaxEdits, one second apart,
	// each with a selector of its own.
	h := newHost(t)
	for i := 0; i < MaxEdits+100; i++ {
		name := fmt.Sprintf("svc-%04d", i)
		h.add("services", serviceDoc("shop", name, map[string]any{"app": name}, testNow.Add(-time.Duration(i)*time.Second)))
	}
	a := &aggregate{}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	o, err := a.readEdits(r, h, "kind", "shop", testNow.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	held := 0
	for _, hs := range o.holders {
		held += len(hs)
	}
	if held > MaxEdits || len(o.edits) != MaxEdits || !a.truncated {
		t.Errorf("%d selectors held for %d edits kept (truncated %t), want at most %d", held, len(o.edits), a.truncated, MaxEdits)
	}
	if o.holders["shop"]["Service/svc-0000"] == nil || o.holders["shop"][fmt.Sprintf("Service/svc-%04d", MaxEdits)] != nil {
		t.Error("the newest edits' selectors must be the ones held")
	}
}

func TestAnEditKeepsOnlyTheWorkloadsItsAnswerNames(t *testing.T) {
	// A policy over every pod of shop, each pod a workload of its own.
	editAt := testNow.Add(-20 * time.Minute)
	h := newHost(t)
	for i := 0; i < MaxTargets+10; i++ {
		h.add("pods", podDoc("shop", fmt.Sprintf("job-%02d", i), "", "node-a", nil))
	}
	h.add("networkpolicies", netpolDoc("shop", "web", map[string]any{}, editAt))
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	a, err := newExt().build(r, h, "kind", "shop", DefaultWindow, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	id := editID("NetworkPolicy", editAt)
	var ch *Change
	for i := range a.changes {
		if a.changes[i].ID == id {
			ch = &a.changes[i]
		}
	}
	if ch == nil || ch.TargetCount != MaxTargets+10 || len(ch.Targets) != MaxTargets {
		t.Fatalf("change = %+v", ch)
	}
	if got := a.editTargets[id]; len(got) != MaxTargets || got[0] != "shop/Pod/job-00" {
		t.Errorf("%d workloads kept for the edit (%v), want the %d its answer names", len(got), got, MaxTargets)
	}
}

func TestAnAutoscalerOfAReplicaSetConcernsItsDeployment(t *testing.T) {
	editAt := testNow.Add(-20 * time.Minute)
	h := editCluster(t, editAt.Add(5*time.Minute))
	h.add("horizontalpodautoscalers", hpaDoc("shop", "web", "ReplicaSet", "web-5d8f", editAt))
	r := page(t, newExt(), h, "/")
	id := editID("HorizontalPodAutoscaler", editAt)
	ch := changeOf(r, id)
	if ch == nil || len(ch.Targets) != 1 || ch.Targets[0] != "Deployment/web" {
		t.Fatalf("an autoscaler of web's ReplicaSet: %+v", ch)
	}
	if bo := causeOf(r, "BackOff"); bo == nil || bo.Since != id {
		t.Errorf("web's BackOff is not related to the autoscaler of its ReplicaSet: %+v", bo)
	}
}

func TestAnIngressOutsideTheColumnsWindowAsksAboutItsServicesWhereItIs(t *testing.T) {
	editAt := testNow.Add(-20 * time.Minute)
	for _, c := range []struct {
		name    string
		allowed []string
		partial bool
	}{
		{"Services refused in shop", []string{"other"}, true},
		{"Services narrowed to shop", []string{"shop"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := editCluster(t, editAt.Add(5*time.Minute))
			editKindCases[3].add(h, editAt)
			h.allowedFor = map[string][]string{"services": c.allowed}
			r := page(t, newExt(), h, "/?window=3h")
			ch := changeOf(r, editID("Ingress", editAt))
			if ch == nil || ch.TargetsPartial != c.partial || (!c.partial && (len(ch.Targets) != 1 || ch.Targets[0] != "Deployment/web")) {
				t.Errorf("want partial %t: %+v", c.partial, ch)
			}
		})
	}
}

func TestAWorkloadAnEditNoLongerNamesReadsItsChangesPartial(t *testing.T) {
	// A policy over every pod of shop, each pod a workload of its own with a
	// Warning; the edit names the first MaxTargets by kind and name.
	editAt := testNow.Add(-20 * time.Minute)
	h := newHost(t)
	for i := 0; i < MaxTargets+10; i++ {
		name := fmt.Sprintf("job-%02d", i)
		h.add("pods", podDoc("shop", name, "", "node-a", nil))
		h.add("events", oldEvent("shop", "Pod", name, "Failed", "x", "Warning", 1, editAt.Add(5*time.Minute), editAt.Add(5*time.Minute)))
	}
	h.add("networkpolicies", netpolDoc("shop", "web", map[string]any{}, editAt))
	col := decode[Column](t, serve(t, newExt(), h, "/column?kind=pods", ""))
	id := editID("NetworkPolicy", editAt)
	if d := col.Objects["shop/job-00"]; d.LastChange == nil || d.LastChange.ID != id || d.ChangesPartial {
		t.Errorf("shop/job-00, named by the edit: %+v", d)
	}
	last := fmt.Sprintf("shop/job-%02d", MaxTargets+9)
	if d := col.Objects[last]; !d.ChangesPartial || d.State != ColumnRead || d.Warnings != 1 {
		t.Errorf("%s, past the workloads the edit names, must read its changes partial: %+v", last, d)
	}
}

func TestAnAutoscalerOfAReplicaSetTheReadLeftOutIsPartial(t *testing.T) {
	editAt := testNow.Add(-20 * time.Minute)
	h := editCluster(t, editAt.Add(5*time.Minute))
	h.add("replicasets", replicaSetDoc("other", "web-1a2b", "web", 1, testNow.Add(-72*time.Hour), "web:1"))
	h.add("horizontalpodautoscalers", hpaDoc("shop", "web", "ReplicaSet", "web-5d8f", editAt))
	h.allowedFor = map[string][]string{"replicasets": {"other"}}
	r := page(t, newExt(), h, "/")
	ch := changeOf(r, editID("HorizontalPodAutoscaler", editAt))
	if ch == nil || !ch.TargetsPartial || len(ch.Targets) != 1 || ch.Targets[0] != "ReplicaSet/web-5d8f" {
		t.Errorf("the ReplicaSets of shop were not read: %+v", ch)
	}
}

// batchCluster is shop with MaxTargets+10 bare pods labelled app=batch, each
// a workload of its own, beside a Deployment web whose pod has no such label;
// a NetworkPolicy edited at editAt selects the batch pods alone.
func batchCluster(t *testing.T, editAt time.Time) *fakeHost {
	h := newHost(t)
	h.add("replicasets", replicaSetDoc("shop", "web-5d8f", "web", 1, testNow.Add(-72*time.Hour), "web:1"))
	h.add("pods", podDoc("shop", "web-5d8f-x2k9p", "web-5d8f", "node-a", labelled("app", "web")))
	for i := 0; i < MaxTargets+10; i++ {
		h.add("pods", podDoc("shop", fmt.Sprintf("job-%02d", i), "", "node-a", labelled("app", "batch")))
	}
	h.add("networkpolicies", netpolDoc("shop", "web", matchLabels("app", "batch"), editAt))
	return h
}

func TestACutEditLeavesAWorkloadItDoesNotConcernWhole(t *testing.T) {
	editAt := testNow.Add(-20 * time.Minute)
	col := decode[Column](t, serve(t, newExt(), batchCluster(t, editAt), "/column?kind=deployments", ""))
	if d, ok := col.Objects["shop/web"]; !ok || d.ChangesPartial {
		t.Errorf("shop/web, which the policy over the batch pods does not select: %+v (present %t)", d, ok)
	}
	pods := decode[Column](t, serve(t, newExt(), batchCluster(t, editAt), "/column?kind=pods", ""))
	last := fmt.Sprintf("shop/job-%02d", MaxTargets+9)
	if d := pods.Objects[last]; !d.ChangesPartial {
		t.Errorf("%s, concerned and not named, must read its changes partial: %+v", last, d)
	}
}

func TestACutEditLeavesAWorkloadWhoseOwnChangeIsNewerWhole(t *testing.T) {
	editAt := testNow.Add(-20 * time.Minute)
	h := batchCluster(t, editAt)
	last := fmt.Sprintf("job-%02d", MaxTargets+9)
	// The last batch pod runs on a node that joined after the edit: that is
	// its last change, whatever the edit says.
	for i := range h.objects["pods"] {
		if p := &h.objects["pods"][i]; p.GetName() == last {
			p.Object["spec"] = map[string]any{"nodeName": "node-new"}
		}
	}
	h.add("nodes", nodeDoc("node-new", editAt.Add(10*time.Minute)))
	col := decode[Column](t, serve(t, newExt(), h, "/column?kind=pods", ""))
	d := col.Objects["shop/"+last]
	if d.LastChange == nil || d.LastChange.Kind != ChangeNodeAdded || d.ChangesPartial {
		t.Errorf("shop/%s, whose node joined after the edit: %+v, last change %+v", last, d, d.LastChange)
	}
}

func TestACutEditAtTheSameSecondAsAWorkloadsOwnChangeMarksItPartial(t *testing.T) {
	editAt := testNow.Add(-20 * time.Minute)
	h := batchCluster(t, editAt)
	last := fmt.Sprintf("job-%02d", MaxTargets+9)
	// The last batch pod's node joined in the edit's own second: a helm upgrade
	// that applies a policy and rolls a workload at once. Changes of one second
	// are ordered by ID, the edit first, so the edit is the row's last change.
	for i := range h.objects["pods"] {
		if p := &h.objects["pods"][i]; p.GetName() == last {
			p.Object["spec"] = map[string]any{"nodeName": "node-new"}
		}
	}
	h.add("nodes", nodeDoc("node-new", editAt))
	col := decode[Column](t, serve(t, newExt(), h, "/column?kind=pods", ""))
	if d := col.Objects["shop/"+last]; !d.ChangesPartial {
		t.Errorf("shop/%s, whose node joined in the cut edit's second: %+v, last change %+v", last, d, d.LastChange)
	}
}

func TestAnEditMaxChangesDroppedLeavesNoStaleCutAndMarksTheWorkloadsItNamed(t *testing.T) {
	editAt := testNow.Add(-20 * time.Minute)
	h := batchCluster(t, editAt)
	// A second policy, over one batch pod only: named in full, and dropped.
	h.add("networkpolicies", netpolDoc("shop", "one", matchLabels("app", "solo"), editAt.Add(-time.Minute)))
	h.add("pods", podDoc("shop", "solo-0", "", "", labelled("app", "solo")))
	// MaxChanges newer changes, so both edits are dropped.
	for i := 0; i < MaxChanges; i++ {
		h.add("nodes", nodeDoc(fmt.Sprintf("node-%03d", i), editAt.Add(5*time.Minute)))
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	a, err := newExt().build(r, h, "kind", "", DefaultWindow, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if !a.truncated || len(a.changes) != MaxChanges {
		t.Fatalf("truncated %t, %d changes: the edits were not dropped", a.truncated, len(a.changes))
	}
	if ids := a.targetsCut["shop"]; len(ids) != 0 {
		t.Errorf("targetsCut still holds %v, which the answer no longer carries", ids)
	}
	col := a.column("pods", "Pod")
	if d := col.Objects["shop/solo-0"]; !d.ChangesPartial {
		t.Errorf("shop/solo-0, named by an edit MaxChanges dropped, reads whole: %+v", d)
	}
	if d := col.Objects["shop/job-00"]; !d.ChangesPartial {
		t.Errorf("shop/job-00, named by a cut edit MaxChanges dropped, reads whole: %+v", d)
	}
	if d := col.Objects["shop/web-5d8f-x2k9p"]; d.ChangesPartial {
		t.Errorf("web's pod, which neither dropped edit concerns, reads partial: %+v", d)
	}
}

func TestAnAutoscalerOfABareReplicaSetReadInFullIsWhole(t *testing.T) {
	editAt := testNow.Add(-20 * time.Minute)
	h := editCluster(t, editAt.Add(5*time.Minute))
	h.add("replicasets", replicaSetDoc("shop", "solo-1a2b", "", 1, testNow.Add(-72*time.Hour), "solo:1"))
	h.add("horizontalpodautoscalers", hpaDoc("shop", "web", "ReplicaSet", "solo-1a2b", editAt))
	ch := changeOf(page(t, newExt(), h, "/"), editID("HorizontalPodAutoscaler", editAt))
	if ch == nil || ch.TargetsPartial || len(ch.Targets) != 1 || ch.Targets[0] != "ReplicaSet/solo-1a2b" {
		t.Errorf("the ReplicaSets of shop were read in full: %+v", ch)
	}
}
