package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/apps"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/cluster/clustertest"
	"github.com/thonicdev/kubetower/internal/identity"
)

// An application's Stop and Start, through a whole Server, against stopAPI:
// a fake API server that holds objects, lists them, and answers a JSON merge
// patch - dry run included - as the API server does, a stale
// resourceVersion with 409. The server profile, frank signed in, an audit
// log the test reads back.

// stopAPI is the cluster. Paths are the API's own, without a query.
type stopAPI struct {
	mu      sync.Mutex
	objects map[string]map[string]any
	version int
	// patches is every real (not dry-run) PATCH, in order.
	patches []string
	// onPatch, when set, answers a real PATCH of that path instead: the
	// status, after letting the hook move the store.
	onPatch func(a *stopAPI, path string) int
	// failList answers a list of that resource with that status.
	failList map[string]int
	// keda serves KEDA's ScaledObject definition, as a cluster with KEDA
	// installed does.
	keda bool
}

func newStopAPI() *stopAPI { return &stopAPI{objects: map[string]map[string]any{}, version: 100} }

// groupPaths is where each kind is served.
var stopKinds = map[string]struct{ prefix, list string }{
	"Deployment":    {"/apis/apps/v1", "deployments"},
	"StatefulSet":   {"/apis/apps/v1", "statefulsets"},
	"DaemonSet":     {"/apis/apps/v1", "daemonsets"},
	"CronJob":       {"/apis/batch/v1", "cronjobs"},
	"Application":   {"/apis/argoproj.io/v1alpha1", "applications"},
	"Kustomization": {"/apis/kustomize.toolkit.fluxcd.io/v1", "kustomizations"},
	"ScaledObject":  {"/apis/keda.sh/v1alpha1", "scaledobjects"},
}

func objectPath(kind, namespace, name string) string {
	k := stopKinds[kind]
	return k.prefix + "/namespaces/" + namespace + "/" + k.list + "/" + name
}

// put stores an object, giving it a uid and a resourceVersion.
func (a *stopAPI) put(object map[string]any) {
	a.mu.Lock()
	defer a.mu.Unlock()
	meta := object["metadata"].(map[string]any)
	a.version++
	meta["resourceVersion"] = strconv.Itoa(a.version)
	meta["uid"] = "uid-" + meta["name"].(string)
	a.objects[objectPath(object["kind"].(string), meta["namespace"].(string), meta["name"].(string))] = object
}

func (a *stopAPI) remove(kind, namespace, name string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.objects, objectPath(kind, namespace, name))
}

// get is a copy of what is stored, or nil.
func (a *stopAPI) get(kind, namespace, name string) map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	object, ok := a.objects[objectPath(kind, namespace, name)]
	if !ok {
		return nil
	}
	raw, _ := json.Marshal(object)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func (a *stopAPI) realPatches() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.patches...)
}

func stopStatus(w http.ResponseWriter, code int, reason metav1.StatusReason, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(metav1.Status{TypeMeta: metav1.TypeMeta{Kind: "Status", APIVersion: "v1"},
		Status: metav1.StatusFailure, Code: int32(code), Reason: reason, Message: message})
}

func (a *stopAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	write := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	resources := func(group string, list ...[3]string) {
		out := []any{}
		for _, l := range list {
			out = append(out, map[string]any{"name": l[0], "kind": l[1], "namespaced": l[2] == "ns",
				"singularName": strings.ToLower(l[1]),
				"verbs":        []string{"get", "list", "watch", "patch", "update", "create", "delete"}})
		}
		write(map[string]any{"kind": "APIResourceList", "apiVersion": "v1", "groupVersion": group, "resources": out})
	}
	path := r.URL.Path
	switch {
	case path == "/api":
		write(map[string]any{"kind": "APIVersions", "versions": []string{"v1"}})
		return
	case path == "/apis":
		group := func(name, version string) map[string]any {
			gv := map[string]any{"groupVersion": name + "/" + version, "version": version}
			return map[string]any{"name": name, "versions": []any{gv}, "preferredVersion": gv}
		}
		write(map[string]any{"kind": "APIGroupList", "apiVersion": "v1",
			"groups": []any{group("apps", "v1"), group("batch", "v1"), group("keda.sh", "v1alpha1")}})
		return
	case path == "/apis/keda.sh/v1alpha1":
		resources("keda.sh/v1alpha1", [3]string{"scaledobjects", "ScaledObject", "ns"})
		return
	case path == "/api/v1":
		resources("v1", [3]string{"pods", "Pod", "ns"}, [3]string{"namespaces", "Namespace", ""},
			[3]string{"services", "Service", "ns"})
		return
	case path == "/apis/apps/v1":
		resources("apps/v1", [3]string{"deployments", "Deployment", "ns"}, [3]string{"statefulsets", "StatefulSet", "ns"},
			[3]string{"daemonsets", "DaemonSet", "ns"})
		return
	case path == "/apis/batch/v1":
		resources("batch/v1", [3]string{"cronjobs", "CronJob", "ns"}, [3]string{"jobs", "Job", "ns"})
		return
	}

	if path == "/apis/apiextensions.k8s.io/v1/customresourcedefinitions" {
		items := []any{}
		if a.keda {
			items = append(items, map[string]any{"apiVersion": "apiextensions.k8s.io/v1", "kind": "CustomResourceDefinition",
				"metadata": map[string]any{"name": "scaledobjects.keda.sh"},
				"spec": map[string]any{"group": "keda.sh", "scope": "Namespaced",
					"names":    map[string]any{"plural": "scaledobjects", "singular": "scaledobject", "kind": "ScaledObject"},
					"versions": []any{map[string]any{"name": "v1alpha1", "served": true, "storage": true}}}})
		}
		write(map[string]any{"kind": "CustomResourceDefinitionList", "apiVersion": "apiextensions.k8s.io/v1",
			"metadata": map[string]any{}, "items": items})
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if object, ok := a.objects[path]; ok {
		switch r.Method {
		case http.MethodGet:
			write(object)
		case http.MethodPatch:
			a.patch(w, r, path, object)
		default:
			stopStatus(w, http.StatusMethodNotAllowed, metav1.StatusReasonMethodNotAllowed, "not here")
		}
		return
	}
	if r.Method != http.MethodGet {
		stopStatus(w, http.StatusNotFound, metav1.StatusReasonNotFound, "not found")
		return
	}
	// A list: every object under the collection, by namespace or across them.
	for kind, k := range stopKinds {
		ns, plural, found := listOf(path, k.prefix)
		if !found || plural != k.list {
			continue
		}
		if code := a.failList[plural]; code != 0 {
			stopStatus(w, code, metav1.StatusReasonInternalError, "the list failed")
			return
		}
		items := []any{}
		var keys []string
		for p := range a.objects {
			keys = append(keys, p)
		}
		sort.Strings(keys)
		name := strings.TrimPrefix(r.URL.Query().Get("fieldSelector"), "metadata.name=")
		for _, p := range keys {
			object := a.objects[p]
			meta := object["metadata"].(map[string]any)
			if object["kind"] != kind || (ns != "" && meta["namespace"] != ns) || (name != "" && meta["name"] != name) {
				continue
			}
			items = append(items, object)
		}
		write(map[string]any{"kind": kind + "List", "apiVersion": strings.TrimPrefix(strings.TrimPrefix(k.prefix, "/apis/"), "/api/"),
			"metadata": map[string]any{"resourceVersion": strconv.Itoa(a.version)}, "items": items})
		return
	}
	if strings.Contains(path, "/postgresql.cnpg.io/") {
		stopStatus(w, http.StatusNotFound, metav1.StatusReasonNotFound, "the server could not find the requested resource")
		return
	}
	write(map[string]any{"kind": "List", "apiVersion": "v1", "metadata": map[string]any{}, "items": []any{}})
}

// listOf reads a collection path under prefix: its namespace, or "" across
// them, and its resource.
func listOf(path, prefix string) (namespace, plural string, ok bool) {
	rest, found := strings.CutPrefix(path, prefix+"/")
	if !found {
		return "", "", false
	}
	parts := strings.Split(rest, "/")
	switch {
	case len(parts) == 1:
		return "", parts[0], true
	case len(parts) == 3 && parts[0] == "namespaces":
		return parts[1], parts[2], true
	}
	return "", "", false
}

func (a *stopAPI) patch(w http.ResponseWriter, r *http.Request, path string, object map[string]any) {
	body, _ := io.ReadAll(r.Body)
	var patch map[string]any
	if err := json.Unmarshal(body, &patch); err != nil {
		stopStatus(w, http.StatusBadRequest, metav1.StatusReasonBadRequest, err.Error())
		return
	}
	dry := r.URL.Query().Get("dryRun") != ""
	if !dry && a.onPatch != nil {
		if code := a.onPatch(a, path); code != 0 {
			reason := map[int]metav1.StatusReason{http.StatusNotFound: metav1.StatusReasonNotFound,
				http.StatusConflict: metav1.StatusReasonConflict}[code]
			stopStatus(w, code, reason, "the object moved")
			return
		}
		if _, still := a.objects[path]; !still {
			stopStatus(w, http.StatusNotFound, metav1.StatusReasonNotFound, "not found")
			return
		}
		object = a.objects[path]
	}
	meta := object["metadata"].(map[string]any)
	if pm, ok := patch["metadata"].(map[string]any); ok {
		if want, ok := pm["resourceVersion"].(string); ok && want != meta["resourceVersion"] {
			stopStatus(w, http.StatusConflict, metav1.StatusReasonConflict,
				"the object has been modified; please apply your changes to the latest version and try again")
			return
		}
	}
	raw, _ := json.Marshal(object)
	var merged map[string]any
	_ = json.Unmarshal(raw, &merged)
	mergeInto(merged, patch)
	if !dry {
		a.version++
		merged["metadata"].(map[string]any)["resourceVersion"] = strconv.Itoa(a.version)
		a.objects[path] = merged
		a.patches = append(a.patches, path+" "+string(body))
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(merged)
}

// mergeInto is RFC 7386.
func mergeInto(target, patch map[string]any) {
	for k, v := range patch {
		if v == nil {
			delete(target, k)
			continue
		}
		if pm, ok := v.(map[string]any); ok {
			tm, ok := target[k].(map[string]any)
			if !ok {
				tm = map[string]any{}
				target[k] = tm
			}
			mergeInto(tm, pm)
			continue
		}
		target[k] = v
	}
}

// --- the application --------------------------------------------------------

const stopNS, stopName = "games", "minecraft"

func stopMeta(name string, annotations map[string]string) map[string]any {
	meta := map[string]any{"name": name, "namespace": stopNS, "generation": 3,
		"labels": map[string]any{apps.LabelPartOf: stopName}}
	if len(annotations) > 0 {
		a := map[string]any{}
		for k, v := range annotations {
			a[k] = v
		}
		meta["annotations"] = a
	}
	return meta
}

func podTemplate() map[string]any {
	return map[string]any{"metadata": map[string]any{"labels": map[string]any{"app": "x"}},
		"spec": map[string]any{"containers": []any{map[string]any{"name": "c", "image": "busybox:1.36"}}}}
}

func stopWorkload(kind, name string, replicas int, annotations map[string]string) map[string]any {
	return map[string]any{"apiVersion": "apps/v1", "kind": kind, "metadata": stopMeta(name, annotations),
		"spec": map[string]any{"replicas": replicas, "selector": map[string]any{"matchLabels": map[string]any{"app": "x"}},
			"template": podTemplate()},
		"status": map[string]any{"replicas": replicas, "readyReplicas": replicas}}
}

func stopCronJob(name string, suspend bool, annotations map[string]string) map[string]any {
	return map[string]any{"apiVersion": "batch/v1", "kind": "CronJob", "metadata": stopMeta(name, annotations),
		"spec": map[string]any{"schedule": "0 3 * * *", "suspend": suspend,
			"jobTemplate": map[string]any{"spec": map[string]any{"template": podTemplate()}}}}
}

func stopDaemonSet(name string) map[string]any {
	return map[string]any{"apiVersion": "apps/v1", "kind": "DaemonSet", "metadata": stopMeta(name, nil),
		"spec":   map[string]any{"selector": map[string]any{"matchLabels": map[string]any{"app": "x"}}, "template": podTemplate()},
		"status": map[string]any{"desiredNumberScheduled": 2, "numberReady": 2}}
}

// theApp is two Deployments of 3 and 1, a StatefulSet of 2, an active
// CronJob and a DaemonSet.
func theApp(a *stopAPI) {
	a.put(stopWorkload("Deployment", "mc-server", 3, nil))
	a.put(stopWorkload("Deployment", "mc-map", 1, nil))
	a.put(stopWorkload("StatefulSet", "mc-db", 2, nil))
	a.put(stopCronJob("mc-restart", false, nil))
	a.put(stopDaemonSet("node-exporter"))
}

// lines is an audit log the test reads back.
type lines struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *lines) records(t *testing.T) []audit.Record {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []audit.Record
	for _, line := range strings.Split(strings.TrimSpace(l.buf.String()), "\n") {
		if line == "" {
			continue
		}
		var r audit.Record
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("an audit line does not read: %v: %s", err, line)
		}
		out = append(out, r)
	}
	return out
}

type stopRig struct {
	api      *stopAPI
	s        *Server
	reviews  *accesstest.Reviews
	log      *lines
	ctx      context.Context
	readOnly bool
}

// newStopRig is a Server under the server profile over a, frank signed in.
func newStopRig(t *testing.T, a *stopAPI, answer func(accesstest.Question) (bool, error)) *stopRig {
	t.Helper()
	return newStopRigNamed(t, "prod", a, answer)
}

// newStopRigNamed is newStopRig with its kubeconfig context named contextName.
func newStopRigNamed(t *testing.T, contextName string, a *stopAPI, answer func(accesstest.Question) (bool, error)) *stopRig {
	t.Helper()
	t.Setenv("KT_IN_CONTAINER", "0")
	manager, err := cluster.NewManager(clustertest.Serve(t, contextName, a).Kubeconfig)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	rig := &stopRig{api: a, reviews: &accesstest.Reviews{Answer: answer}, log: &lines{},
		ctx: identity.With(context.Background(), frank)}
	gate := access.New(access.Options{Reviews: rig.reviews.For, InCluster: true, Audit: audit.New(rig.log)})
	s, err := New(Options{Clusters: manager, Access: gate, InCluster: true,
		ReadOnly: func(string) bool { return rig.readOnly }})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	s.usage = podsUsing{}
	turnApps(t, s, true)
	rig.s = s
	return rig
}

var stopKey = api.AppKey{Origin: "part-of", Namespace: stopNS, Name: stopName}

func (r *stopRig) preview(verb string) (api.PlanFacts, error) {
	return apiActs{r.s}.PreviewApp(r.ctx, "prod", api.AppActRequest{Verb: verb, Key: stopKey})
}

// act previews and acts on what the preview said, as the handler does.
func (r *stopRig) act(t *testing.T, verb string) api.ActOutcome {
	t.Helper()
	facts, err := r.preview(verb)
	if err != nil {
		t.Fatalf("preview %s: %v", verb, err)
	}
	out, err := apiActs{r.s}.RunApp(r.ctx, "prod", api.AppActRequest{Verb: verb, Key: stopKey, Precondition: facts.Precondition})
	if err != nil {
		t.Fatalf("act %s: %v", verb, err)
	}
	return out
}

func replicasOf(t *testing.T, a *stopAPI, kind, name string) (int, string, bool) {
	t.Helper()
	object := a.get(kind, stopNS, name)
	if object == nil {
		t.Fatalf("%s %s is gone", kind, name)
	}
	spec := object["spec"].(map[string]any)
	annotations, _ := object["metadata"].(map[string]any)["annotations"].(map[string]any)
	kept, has := annotations[apps.StoppedAnnotation].(string)
	if kind == "CronJob" {
		if spec["suspend"] == true {
			return 1, kept, has
		}
		return 0, kept, has
	}
	n, _ := spec["replicas"].(float64)
	return int(n), kept, has
}

func targetNamed(t *testing.T, targets []api.PlanTarget, name string) api.PlanTarget {
	t.Helper()
	for _, target := range targets {
		if target.Name == name {
			return target
		}
	}
	t.Fatalf("no target %s among %+v", name, targets)
	return api.PlanTarget{}
}

// The whole round trip: Stop takes every Deployment and StatefulSet to 0 and
// suspends the CronJob, keeping what each held; Start puts exactly that back
// and takes the annotation off. The DaemonSet is listed, left running, and
// never written.
func TestStopThenStartPutsBackExactlyWhatWasThere(t *testing.T) {
	a := newStopAPI()
	theApp(a)
	rig := newStopRig(t, a, nil)

	facts, err := rig.preview("stop")
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if facts.Count != 4 || facts.Button != "Stop 4" || !facts.Destructive {
		t.Errorf("the plan says count %d, button %q, destructive %v; want 4, Stop 4, true", facts.Count, facts.Button, facts.Destructive)
	}
	for name, want := range map[string][2]string{"mc-server": {"3", "0"}, "mc-map": {"1", "0"}, "mc-db": {"2", "0"},
		"mc-restart": {"active", "suspended"}} {
		if got := targetNamed(t, facts.Targets, name); got.Before != want[0] || got.After != want[1] || got.Left {
			t.Errorf("%s reads %q -> %q (left %v), want %q -> %q", name, got.Before, got.After, got.Left, want[0], want[1])
		}
	}
	if ds := targetNamed(t, facts.Targets, "node-exporter"); !ds.Left || ds.After != apps.WordLeftRunning || ds.Note == "" {
		t.Errorf("the DaemonSet reads %+v, want left running with its reason", ds)
	}

	out := rig.act(t, "stop")
	if out.Succeeded != 4 || out.Failed != 0 {
		t.Fatalf("stop: %d succeeded, %d failed: %+v", out.Succeeded, out.Failed, out.Results)
	}
	for name, want := range map[string]string{"mc-server": "3", "mc-map": "1", "mc-db": "2"} {
		kind := "Deployment"
		if name == "mc-db" {
			kind = "StatefulSet"
		}
		if n, kept, _ := replicasOf(t, a, kind, name); n != 0 || kept != want {
			t.Errorf("after stop %s holds %d replicas, kept %q; want 0, %q", name, n, kept, want)
		}
	}
	if suspended, kept, _ := replicasOf(t, a, "CronJob", "mc-restart"); suspended != 1 || kept != "false" {
		t.Errorf("after stop the CronJob is suspended=%v, kept %q; want suspended, \"false\"", suspended == 1, kept)
	}
	for _, p := range a.realPatches() {
		if strings.Contains(p, "node-exporter") {
			t.Errorf("the DaemonSet was written: %s", p)
		}
	}

	out = rig.act(t, "start")
	if out.Succeeded != 4 || out.Failed != 0 {
		t.Fatalf("start: %d succeeded, %d failed: %+v", out.Succeeded, out.Failed, out.Results)
	}
	for name, want := range map[string]int{"mc-server": 3, "mc-map": 1, "mc-db": 2} {
		kind := "Deployment"
		if name == "mc-db" {
			kind = "StatefulSet"
		}
		if n, _, has := replicasOf(t, a, kind, name); n != want || has {
			t.Errorf("after start %s holds %d replicas, annotation present %v; want %d, absent", name, n, has, want)
		}
	}
	if suspended, _, has := replicasOf(t, a, "CronJob", "mc-restart"); suspended != 0 || has {
		t.Errorf("after start the CronJob is suspended=%v, annotation present %v", suspended == 1, has)
	}
}

// One record for the act, one per write, the writes naming the act's id,
// every one of them frank's.
func TestStopIsRecordedAsOneActAndOneRecordPerWrite(t *testing.T) {
	a := newStopAPI()
	theApp(a)
	rig := newStopRig(t, a, nil)
	rig.act(t, "stop")

	var act *audit.Record
	writes := map[string]audit.Record{}
	for _, r := range rig.log.records(t) {
		if r.Act == audit.App && r.Phase == audit.Attempt {
			r := r
			act = &r
		}
		if r.Verb == "patch" && !r.DryRun && r.Phase == audit.Attempt {
			writes[r.Name] = r
		}
	}
	if act == nil {
		t.Fatalf("no record of the stop as a whole among %+v", rig.log.records(t))
	}
	if act.Verb != "stop" || act.Resource != "applications" || act.Name != stopName || act.Who != frank.Name {
		t.Errorf("the act's record is %+v", *act)
	}
	if len(writes) != 4 {
		t.Fatalf("%d write records, want 4: %+v", len(writes), writes)
	}
	for name, r := range writes {
		if r.Operation != act.ID || r.Who != frank.Name {
			t.Errorf("%s's record has operation %q, who %q; want %q, %q", name, r.Operation, r.Who, act.ID, frank.Name)
		}
	}
	var outcome string
	for _, r := range rig.log.records(t) {
		if r.ID == act.ID && r.Phase != audit.Attempt {
			outcome = r.Outcome
		}
	}
	if outcome != audit.Applied {
		t.Errorf("the act's outcome is %q, want %q", outcome, audit.Applied)
	}
}

// A second Stop over an object Stop already took to 0 keeps the count it
// kept: writing 0 over it would lose what Start puts back.
func TestStopNeverOverwritesAKeptCount(t *testing.T) {
	a := newStopAPI()
	a.put(stopWorkload("Deployment", "mc-server", 0, map[string]string{apps.StoppedAnnotation: "3"}))
	a.put(stopWorkload("Deployment", "mc-map", 1, nil))
	rig := newStopRig(t, a, nil)

	facts, err := rig.preview("stop")
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if got := targetNamed(t, facts.Targets, "mc-server"); !got.Left {
		t.Errorf("the stopped Deployment is in the plan as %+v, want left", got)
	}
	rig.act(t, "stop")
	if n, kept, _ := replicasOf(t, a, "Deployment", "mc-server"); n != 0 || kept != "3" {
		t.Errorf("the stopped Deployment holds %d, kept %q; want 0, \"3\"", n, kept)
	}
	if n, kept, _ := replicasOf(t, a, "Deployment", "mc-map"); n != 0 || kept != "1" {
		t.Errorf("the running Deployment holds %d, kept %q; want 0, \"1\"", n, kept)
	}
	for _, p := range a.realPatches() {
		if strings.Contains(p, "/mc-server ") {
			t.Errorf("the stopped Deployment was written again: %s", p)
		}
	}
}

// Start refuses an object whose kept value is missing or does not read, says
// so, and starts the others: the outcome is partial.
func TestStartRefusesAnObjectWithoutAReadableKeptValue(t *testing.T) {
	a := newStopAPI()
	a.put(stopWorkload("Deployment", "mc-server", 0, map[string]string{apps.StoppedAnnotation: "3"}))
	a.put(stopWorkload("Deployment", "mc-map", 0, map[string]string{apps.StoppedAnnotation: "lots"}))
	a.put(stopWorkload("StatefulSet", "mc-db", 0, nil))
	rig := newStopRig(t, a, nil)

	facts, err := rig.preview("start")
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	for _, name := range []string{"mc-map", "mc-db"} {
		if got := targetNamed(t, facts.Targets, name); !got.Refused || got.Note == "" {
			t.Errorf("%s is in the plan as %+v, want refused with its reason", name, got)
		}
	}
	out := rig.act(t, "start")
	if out.Succeeded != 1 || out.Failed != 2 || !strings.Contains(out.Summary, "partial") {
		t.Errorf("start: %d succeeded, %d failed, %q; want 1, 2, partial", out.Succeeded, out.Failed, out.Summary)
	}
	if n, _, has := replicasOf(t, a, "Deployment", "mc-server"); n != 3 || has {
		t.Errorf("mc-server holds %d (annotation %v), want 3 and none", n, has)
	}
	if n, kept, _ := replicasOf(t, a, "Deployment", "mc-map"); n != 0 || kept != "lots" {
		t.Errorf("mc-map holds %d kept %q; want untouched", n, kept)
	}
	var outcome, reason string
	for _, r := range rig.log.records(t) {
		if r.Act == audit.App && r.Phase != audit.Attempt {
			outcome, reason = r.Outcome, r.Reason
		}
	}
	if outcome != audit.Failed || reason != "partial" {
		t.Errorf("the act's outcome is %q/%q, want failed/partial", outcome, reason)
	}
}

// An object deleted between the confirmation and its write is that object's
// failure; the others are still stopped.
func TestAnObjectGoneBeforeItsWriteIsItsOwnFailure(t *testing.T) {
	a := newStopAPI()
	theApp(a)
	rig := newStopRig(t, a, nil)
	a.onPatch = func(a *stopAPI, path string) int {
		if strings.HasSuffix(path, "/mc-map") {
			delete(a.objects, path)
		}
		return 0
	}
	out := rig.act(t, "stop")
	if out.Succeeded != 3 || out.Failed != 1 {
		t.Fatalf("%d succeeded, %d failed, want 3 and 1: %+v", out.Succeeded, out.Failed, out.Results)
	}
	for _, r := range out.Results {
		if r.Target.Name == "mc-map" && (r.OK || r.Reason == nil || r.Reason.Code != api.CodeNoSuchObject) {
			t.Errorf("the deleted Deployment's result is %+v, want %s", r, api.CodeNoSuchObject)
		}
	}
}

// A write that loses a race on the object - its resourceVersion moved - is
// refused by the cluster, never written over.
func TestAnObjectMovedUnderTheWriteIsNotWrittenOver(t *testing.T) {
	a := newStopAPI()
	theApp(a)
	rig := newStopRig(t, a, nil)
	a.onPatch = func(a *stopAPI, path string) int {
		if strings.HasSuffix(path, "/mc-server") {
			a.version++
			a.objects[path]["metadata"].(map[string]any)["resourceVersion"] = strconv.Itoa(a.version)
		}
		return 0
	}
	out := rig.act(t, "stop")
	for _, r := range out.Results {
		if r.Target.Name == "mc-server" && (r.OK || r.Reason == nil || r.Reason.Code != api.CodeStaleReading) {
			t.Errorf("the moved Deployment's result is %+v, want %s", r, api.CodeStaleReading)
		}
	}
	if n, _, _ := replicasOf(t, a, "Deployment", "mc-server"); n != 3 {
		t.Errorf("the moved Deployment holds %d, want its 3 untouched", n)
	}
}

// The plan changed between the preview and the act: refused, nothing written.
func TestAnActOnAPlanThatMovedWritesNothing(t *testing.T) {
	a := newStopAPI()
	theApp(a)
	rig := newStopRig(t, a, nil)
	facts, err := rig.preview("stop")
	if err != nil {
		t.Fatal(err)
	}
	a.put(stopWorkload("Deployment", "mc-map", 4, nil))
	_, err = apiActs{rig.s}.RunApp(rig.ctx, "prod", api.AppActRequest{Verb: "stop", Key: stopKey, Precondition: facts.Precondition})
	if !errors.Is(err, api.ErrConflict) {
		t.Errorf("acting on a moved plan answered %v, want ErrConflict", err)
	}
	if p := a.realPatches(); len(p) != 0 {
		t.Errorf("a moved plan wrote %v", p)
	}
}

// A second Stop or Start of one application while one runs is refused.
func TestOneStopOrStartAtATimePerApplication(t *testing.T) {
	a := newStopAPI()
	theApp(a)
	rig := newStopRig(t, a, nil)
	facts, err := rig.preview("stop")
	if err != nil {
		t.Fatal(err)
	}
	resolved, _ := rig.s.clusters.Resolve("prod")
	lock := appLock(resolved, stopKey)
	if !rig.s.appLocks.take(lock) {
		t.Fatal("the lock was already held")
	}
	_, err = apiActs{rig.s}.RunApp(rig.ctx, "prod", api.AppActRequest{Verb: "stop", Key: stopKey, Precondition: facts.Precondition})
	if !errors.Is(err, api.ErrConflict) {
		t.Errorf("a second stop answered %v, want ErrConflict", err)
	}
	rig.s.appLocks.release(lock)
	if p := a.realPatches(); len(p) != 0 {
		t.Errorf("the second stop wrote %v", p)
	}
	if out := rig.act(t, "stop"); out.Succeeded != 4 {
		t.Errorf("once released, stop did %d of 4", out.Succeeded)
	}
}

// Every refusal, refused before anything is written, the same on the page,
// on the plan and at the act.
func TestStopIsRefusedBeforeAnythingIsWritten(t *testing.T) {
	selfHeal := func(ignore bool) map[string]any {
		spec := map[string]any{"syncPolicy": map[string]any{"automated": map[string]any{"selfHeal": true}}}
		if ignore {
			spec["ignoreDifferences"] = []any{map[string]any{"group": "apps", "kind": "Deployment",
				"jsonPointers": []any{"/spec/replicas"}}}
		}
		return map[string]any{"apiVersion": "argoproj.io/v1alpha1", "kind": "Application",
			"metadata": map[string]any{"name": "minecraft", "namespace": "argocd"}, "spec": spec}
	}
	kustomization := func(suspend bool) map[string]any {
		return map[string]any{"apiVersion": "kustomize.toolkit.fluxcd.io/v1", "kind": "Kustomization",
			"metadata": map[string]any{"name": "games", "namespace": "flux-system"}, "spec": map[string]any{"suspend": suspend}}
	}
	argoTracked := func(a *stopAPI) {
		a.put(stopWorkload("Deployment", "mc-server", 3, map[string]string{
			"argocd.argoproj.io/tracking-id": "minecraft:apps/Deployment:games/mc-server"}))
	}
	fluxed := func(a *stopAPI) {
		d := stopWorkload("Deployment", "mc-server", 3, nil)
		d["metadata"].(map[string]any)["labels"].(map[string]any)["kustomize.toolkit.fluxcd.io/name"] = "games"
		d["metadata"].(map[string]any)["labels"].(map[string]any)["kustomize.toolkit.fluxcd.io/namespace"] = "flux-system"
		a.put(d)
	}
	cases := []struct {
		name     string
		seed     func(a *stopAPI)
		readOnly bool
		answer   func(accesstest.Question) (bool, error)
		want     error
		says     string
	}{
		{name: "read-only cluster", seed: theApp, readOnly: true, want: api.ErrReadOnly, says: "read-only"},
		{name: "the person may not patch", seed: theApp, want: api.ErrRefused, says: "you may not patch",
			answer: func(q accesstest.Question) (bool, error) {
				return !(q.Attributes.Verb == "patch" && !q.Self && q.Attributes.Resource == "statefulsets"), nil
			}},
		{name: "the console may not patch", seed: theApp, want: api.ErrRefused, says: "rbac.write",
			answer: func(q accesstest.Question) (bool, error) {
				return !(q.Attributes.Verb == "patch" && q.Self), nil
			}},
		{name: "Argo CD with selfHeal", seed: func(a *stopAPI) { argoTracked(a); a.put(selfHeal(false)) },
			want: api.ErrConflict, says: "selfHeal"},
		{name: "Flux not suspended", seed: func(a *stopAPI) { fluxed(a); a.put(kustomization(false)) },
			want: api.ErrConflict, says: "not suspended"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := newStopAPI()
			c.seed(a)
			rig := newStopRig(t, a, c.answer)
			rig.readOnly = c.readOnly

			_, err := rig.preview("stop")
			if !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.says) {
				t.Errorf("the plan answered %v, want %v saying %q", err, c.want, c.says)
			}
			_, err = apiActs{rig.s}.RunApp(rig.ctx, "prod", api.AppActRequest{Verb: "stop", Key: stopKey, Precondition: "any"})
			if !errors.Is(err, c.want) {
				t.Errorf("the act answered %v, want %v", err, c.want)
			}
			if p := a.realPatches(); len(p) != 0 {
				t.Errorf("a refused stop wrote %v", p)
			}
			detail, failure := apiReads{rig.s}.Application(rig.ctx, api.AppQuery{Cluster: "prod", Key: stopKey})
			if failure != nil {
				t.Fatalf("the page: %+v", failure)
			}
			stop := actionOf(detail.Actions, "stop")
			if stop == nil || stop.Permitted || stop.Reason == nil || !strings.Contains(stop.Reason.Message, c.says) {
				t.Errorf("the page's Stop is %+v, want disabled saying %q", stop, c.says)
			}
			var recorded bool
			for _, r := range rig.log.records(t) {
				if r.Act == audit.App && r.Outcome == audit.Refused {
					recorded = true
				}
			}
			if !recorded {
				t.Error("the refused act left no record")
			}
		})
	}
}

// What a delivery tool leaves alone does not refuse: an Argo CD Application
// that ignores /spec/replicas, a suspended Flux Kustomization.
func TestADeliveryToolThatLeavesTheFieldAloneDoesNotRefuse(t *testing.T) {
	for name, seed := range map[string]func(a *stopAPI){
		"argo ignoreDifferences": func(a *stopAPI) {
			a.put(stopWorkload("Deployment", "mc-server", 3, map[string]string{
				"argocd.argoproj.io/tracking-id": "minecraft:apps/Deployment:games/mc-server"}))
			a.put(map[string]any{"apiVersion": "argoproj.io/v1alpha1", "kind": "Application",
				"metadata": map[string]any{"name": "minecraft", "namespace": "argocd"},
				"spec": map[string]any{"syncPolicy": map[string]any{"automated": map[string]any{"selfHeal": true},
					"syncOptions": []any{"RespectIgnoreDifferences=true"}},
					"ignoreDifferences": []any{map[string]any{"group": "apps", "kind": "Deployment",
						"jsonPointers": []any{"/spec/replicas"}}}}})
		},
		"flux suspended": func(a *stopAPI) {
			d := stopWorkload("Deployment", "mc-server", 3, nil)
			d["metadata"].(map[string]any)["labels"].(map[string]any)["kustomize.toolkit.fluxcd.io/name"] = "games"
			d["metadata"].(map[string]any)["labels"].(map[string]any)["kustomize.toolkit.fluxcd.io/namespace"] = "flux-system"
			a.put(d)
			a.put(map[string]any{"apiVersion": "kustomize.toolkit.fluxcd.io/v1", "kind": "Kustomization",
				"metadata": map[string]any{"name": "games", "namespace": "flux-system"}, "spec": map[string]any{"suspend": true}})
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := newStopAPI()
			seed(a)
			rig := newStopRig(t, a, nil)
			if out := rig.act(t, "stop"); out.Succeeded != 1 {
				t.Errorf("stop did %d of 1: %+v", out.Succeeded, out.Results)
			}
		})
	}
}

// The page offers Stop on a running application and Start on a stopped one.
func TestThePageOffersWhatHasSomethingToDo(t *testing.T) {
	a := newStopAPI()
	theApp(a)
	rig := newStopRig(t, a, nil)
	detail, failure := apiReads{rig.s}.Application(rig.ctx, api.AppQuery{Cluster: "prod", Key: stopKey})
	if failure != nil {
		t.Fatalf("the page: %+v", failure)
	}
	if stop := actionOf(detail.Actions, "stop"); stop == nil || !stop.Permitted {
		t.Errorf("a running application's Stop is %+v, want offered", stop)
	}
	if start := actionOf(detail.Actions, "start"); start != nil {
		t.Errorf("a running application offers Start %+v", start)
	}
	rig.act(t, "stop")
	detail, _ = apiReads{rig.s}.Application(rig.ctx, api.AppQuery{Cluster: "prod", Key: stopKey})
	if start := actionOf(detail.Actions, "start"); start == nil || !start.Permitted {
		t.Errorf("a stopped application's Start is %+v, want offered", start)
	}
	if stop := actionOf(detail.Actions, "stop"); stop != nil {
		t.Errorf("a stopped application offers Stop %+v", stop)
	}
}

func actionOf(actions []api.DetailAction, verb string) *api.DetailAction {
	for i := range actions {
		if actions[i].Verb == verb {
			return &actions[i]
		}
	}
	return nil
}

// What a delivery tool holds that cannot be read refuses, as one that would
// undo the act does: a list the person may not make, a list that fails, and
// a read narrowed to some namespaces that does not know which one holds the
// Application.
func TestAnUnreadableDeliveryToolRefusesStop(t *testing.T) {
	labelled := func(labels map[string]any) func(a *stopAPI) {
		return func(a *stopAPI) {
			d := stopWorkload("Deployment", "mc-server", 3, nil)
			for k, v := range labels {
				d["metadata"].(map[string]any)["labels"].(map[string]any)[k] = v
			}
			a.put(d)
		}
	}
	argoApp := func(namespace string, selfHeal bool) map[string]any {
		spec := map[string]any{}
		if selfHeal {
			spec["syncPolicy"] = map[string]any{"automated": map[string]any{"selfHeal": true}}
		}
		return map[string]any{"apiVersion": "argoproj.io/v1alpha1", "kind": "Application",
			"metadata": map[string]any{"name": "minecraft", "namespace": namespace}, "spec": spec}
	}
	flux := map[string]any{"kustomize.toolkit.fluxcd.io/name": "games", "kustomize.toolkit.fluxcd.io/namespace": "flux-system"}
	cases := []struct {
		name   string
		seed   func(a *stopAPI)
		answer func(accesstest.Question) (bool, error)
	}{
		{name: "the person may not list Kustomizations", seed: labelled(flux),
			answer: func(q accesstest.Question) (bool, error) {
				return !(q.Attributes.Resource == "kustomizations" && q.Attributes.Verb == "list"), nil
			}},
		{name: "the Kustomizations list fails", seed: func(a *stopAPI) {
			labelled(flux)(a)
			a.failList = map[string]int{"kustomizations": 500}
		}},
		{name: "the Applications read is narrowed and the namespace is not known",
			seed: func(a *stopAPI) {
				labelled(map[string]any{"argocd.argoproj.io/instance": "minecraft"})(a)
				a.put(argoApp("argocd", true))
				a.put(argoApp("games", false))
			},
			answer: func(q accesstest.Question) (bool, error) {
				if q.Attributes.Resource == "applications" && q.Attributes.Verb == "list" {
					return q.Attributes.Namespace == "games", nil
				}
				return true, nil
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := newStopAPI()
			c.seed(a)
			rig := newStopRig(t, a, c.answer)
			_, err := rig.preview("stop")
			if !errors.Is(err, api.ErrConflict) || !strings.Contains(err.Error(), "could not be read") {
				t.Errorf("the plan answered %v, want a conflict saying it could not be read", err)
			}
			if p := a.realPatches(); len(p) != 0 {
				t.Errorf("wrote %v", p)
			}
		})
	}
}

// Start puts back the kept count over one set by hand since the Stop, as
// its plan shows, past the scale verb's typo guard too: 1500, kept by 0.8.0,
// is put back as it is. A Deployment at 1500 stopped now starts at 1500.
func TestStartPutsBackTheKeptCountWhateverHoldsNow(t *testing.T) {
	a := newStopAPI()
	a.put(stopWorkload("Deployment", "mc-server", 2, map[string]string{apps.StoppedAnnotation: "3"}))
	a.put(stopWorkload("Deployment", "mc-map", 0, map[string]string{apps.StoppedAnnotation: "1500"}))
	rig := newStopRig(t, a, nil)
	facts, err := rig.preview("start")
	if err != nil {
		t.Fatal(err)
	}
	if got := targetNamed(t, facts.Targets, "mc-server"); got.Before != "2" || got.After != "3" {
		t.Errorf("the plan shows %s -> %s, want 2 -> 3", got.Before, got.After)
	}
	if got := targetNamed(t, facts.Targets, "mc-map"); got.After != "1500" {
		t.Errorf("the plan shows mc-map -> %s, want 1500", got.After)
	}
	out := rig.act(t, "start")
	if out.Failed != 0 || out.Succeeded != 2 {
		t.Fatalf("start: %+v", out.Results)
	}
	if n, _, has := replicasOf(t, a, "Deployment", "mc-server"); n != 3 || has {
		t.Errorf("mc-server holds %d (annotation %v), want 3 and none", n, has)
	}
	if n, _, has := replicasOf(t, a, "Deployment", "mc-map"); n != 1500 || has {
		t.Errorf("mc-map holds %d (annotation %v), want its kept 1500 and none", n, has)
	}

	// Stopped now at 1500, then started: 1500 again.
	b := newStopAPI()
	b.put(stopWorkload("Deployment", "big", 1500, nil))
	rig = newStopRig(t, b, nil)
	if out := rig.act(t, "stop"); out.Failed != 0 {
		t.Fatalf("stop: %+v", out.Results)
	}
	if n, kept, has := replicasOf(t, b, "Deployment", "big"); n != 0 || !has || kept != "1500" {
		t.Fatalf("after Stop big holds %d (annotation %q, %v), want 0 keeping 1500", n, kept, has)
	}
	if out := rig.act(t, "start"); out.Failed != 0 || out.Succeeded != 1 {
		t.Fatalf("start: %+v", out.Results)
	}
	if n, _, has := replicasOf(t, b, "Deployment", "big"); n != 1500 || has {
		t.Errorf("after Start big holds %d (annotation %v), want 1500 and none", n, has)
	}
}

// Through the route: a plan agreed to, then refused at the act because an
// Argo CD Application with selfHeal took the object over. The answer is the
// refusal, nothing is written, and the act's record says refused.
func TestARefusedActThroughTheRouteIsRecorded(t *testing.T) {
	a := newStopAPI()
	theApp(a)
	rig := newStopRig(t, a, nil)
	mux := http.NewServeMux()
	rig.s.Mount(mux)
	post := func(path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-KubeTower-Request", "1")
		mux.ServeHTTP(rec, r.WithContext(identity.With(r.Context(), frank)))
		return rec
	}
	base := "/api/c/prod/apps/part-of/" + stopNS + "/" + stopName
	rec := post(base+"/preview", `{"verb":"stop"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("preview answered %d: %s", rec.Code, rec.Body.String())
	}
	var plan struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &plan)

	a.put(stopWorkload("Deployment", "mc-server", 3, map[string]string{
		"argocd.argoproj.io/tracking-id": "minecraft:apps/Deployment:games/mc-server"}))
	a.put(map[string]any{"apiVersion": "argoproj.io/v1alpha1", "kind": "Application",
		"metadata": map[string]any{"name": "minecraft", "namespace": "argocd"},
		"spec":     map[string]any{"syncPolicy": map[string]any{"automated": map[string]any{"selfHeal": true}}}})

	rec = post(base+"/act", `{"token":`+strconv.Quote(plan.Token)+`}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "selfHeal") {
		t.Errorf("the act answered %d: %s; want 409 naming selfHeal", rec.Code, rec.Body.String())
	}
	if p := a.realPatches(); len(p) != 0 {
		t.Errorf("a refused act wrote %v", p)
	}
	var recorded bool
	for _, r := range rig.log.records(t) {
		if r.Act == audit.App && r.Verb == "stop" && r.Outcome == audit.Refused && r.Who == frank.Name {
			recorded = true
		}
	}
	if !recorded {
		t.Errorf("no refused app record among %+v", rig.log.records(t))
	}
}

// Two names of one cluster are one lock: an act through the DNS-friendly
// alias of a context, while one through the context's own name holds the
// application's lock, is refused as already running, and writes nothing.
// Keyed on the name in the route, the two would run at once.
func TestTwoNamesOfOneClusterShareTheApplicationsLock(t *testing.T) {
	a := newStopAPI()
	theApp(a)
	rig := newStopRigNamed(t, "games/prod", a, nil)
	const alias = "games--prod"
	if resolved, ok := rig.s.clusters.Resolve(alias); !ok || resolved != "games/prod" {
		t.Fatalf("%s resolves to %q, %v: the test needs it to name games/prod", alias, resolved, ok)
	}
	facts, err := apiActs{rig.s}.PreviewApp(rig.ctx, "games/prod", api.AppActRequest{Verb: "stop", Key: stopKey})
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	held := appLock("games/prod", stopKey)
	if !rig.s.appLocks.take(held) {
		t.Fatal("the lock was already held")
	}
	defer rig.s.appLocks.release(held)

	_, err = apiActs{rig.s}.RunApp(rig.ctx, alias, api.AppActRequest{Verb: "stop", Key: stopKey, Precondition: facts.Precondition})
	if !errors.Is(err, api.ErrConflict) || !strings.Contains(err.Error(), "already running") {
		t.Errorf("an act through the alias while the context's own name holds the lock answered %v; want a conflict", err)
	}
	if p := a.realPatches(); len(p) != 0 {
		t.Errorf("the refused act wrote %d patches", len(p))
	}
}

// labelled is mc-server marked only by labels, as Argo CD's label tracking
// and Helm both mark what they render, and annotations beside them.
func labelled(labels, annotations map[string]string) func(a *stopAPI) {
	return func(a *stopAPI) {
		d := stopWorkload("Deployment", "mc-server", 3, annotations)
		for k, v := range labels {
			d["metadata"].(map[string]any)["labels"].(map[string]any)[k] = v
		}
		a.put(d)
	}
}

// selfHealing is a self-healing Application named minecraft whose
// status.resources lists Deployments of the stop namespace by name.
func selfHealing(names ...string) map[string]any {
	listed := []any{}
	for _, n := range names {
		listed = append(listed, map[string]any{"group": "apps", "version": "v1", "kind": "Deployment",
			"namespace": stopNS, "name": n})
	}
	return map[string]any{"apiVersion": "argoproj.io/v1alpha1", "kind": "Application",
		"metadata": map[string]any{"name": "minecraft", "namespace": "argocd"},
		"spec":     map[string]any{"syncPolicy": map[string]any{"automated": map[string]any{"selfHeal": true}}},
		"status":   map[string]any{"resources": listed}}
}

func scaledObjectFor(target string, annotations map[string]any) map[string]any {
	meta := map[string]any{"name": target, "namespace": stopNS}
	if annotations != nil {
		meta["annotations"] = annotations
	}
	return map[string]any{"apiVersion": "keda.sh/v1alpha1", "kind": "ScaledObject", "metadata": meta,
		"spec": map[string]any{"scaleTargetRef": map[string]any{"name": target}, "minReplicaCount": 1}}
}

// Argo CD's label tracking marks mc-server with app.kubernetes.io/instance
// alone: Stop is refused once the self-healing Application of that name lists
// it, and goes ahead for a release no Application lists, or one Helm
// installed. A KEDA ScaledObject scaling it refuses too, unless paused.
func TestLabelTrackingAndKedaRefuseStopOnlyWhereTheyHold(t *testing.T) {
	instance := map[string]string{apps.LabelInstance: "minecraft"}
	cases := []struct {
		name    string
		seed    func(a *stopAPI)
		refused string
	}{
		{"listed by a self-healing Application", func(a *stopAPI) {
			labelled(instance, nil)(a)
			a.put(selfHealing("mc-server"))
		}, "Argo CD Application argocd/minecraft has selfHeal"},
		{"a release no Application has", labelled(instance, nil), ""},
		{"KEDA not installed", func(a *stopAPI) {
			labelled(nil, nil)(a)
			a.put(scaledObjectFor("mc-server", nil))
		}, ""},
		{"an Application that lists other objects", func(a *stopAPI) {
			labelled(instance, nil)(a)
			a.put(selfHealing("mc-map"))
		}, ""},
		{"installed by Helm", func(a *stopAPI) {
			labelled(instance, map[string]string{apps.AnnotationRelease: "minecraft"})(a)
			a.put(selfHealing("mc-server"))
		}, ""},
		{"scaled by KEDA", func(a *stopAPI) {
			a.keda = true
			labelled(nil, nil)(a)
			a.put(scaledObjectFor("mc-server", nil))
		}, "KEDA ScaledObject " + stopNS + "/mc-server scales Deployment mc-server"},
		{"KEDA paused", func(a *stopAPI) {
			a.keda = true
			labelled(nil, nil)(a)
			a.put(scaledObjectFor("mc-server", map[string]any{apps.AnnotationKedaPaused: "true"}))
		}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a := newStopAPI()
			c.seed(a)
			rig := newStopRig(t, a, nil)
			if c.refused != "" {
				_, err := rig.preview("stop")
				if !errors.Is(err, api.ErrConflict) || !strings.Contains(err.Error(), c.refused) {
					t.Errorf("the plan answered %v, want a conflict saying %q", err, c.refused)
				}
				if p := a.realPatches(); len(p) != 0 {
					t.Errorf("a refused stop wrote %v", p)
				}
				return
			}
			if out := rig.act(t, "stop"); out.Succeeded != 1 {
				t.Errorf("stop did %d of 1: %+v", out.Succeeded, out.Results)
			}
		})
	}
}

// The instance label alone is not enough (#710): most kustomize- and
// operator-made objects carry it with no Argo CD behind them. A person who
// may list Applications only in their own namespace, or nowhere, stops and
// starts such a Deployment; one an Application they can see lists and heals
// is still refused.
func TestALabelAloneRefusesNoOneWhoseApplicationsReadIsNarrowed(t *testing.T) {
	instance := map[string]string{apps.LabelInstance: "minecraft"}
	inGames := func(q accesstest.Question) (bool, error) {
		if q.Attributes.Resource == "applications" && q.Attributes.Verb == "list" {
			return q.Attributes.Namespace == stopNS, nil
		}
		return true, nil
	}
	nowhere := func(q accesstest.Question) (bool, error) {
		return !(q.Attributes.Resource == "applications" && q.Attributes.Verb == "list"), nil
	}
	// A label value written namespace_name names where the Application
	// would be: a person who may not list there is not refused either.
	inArgo := map[string]string{apps.LabelInstance: "argocd_minecraft"}
	for _, c := range []struct {
		name   string
		label  map[string]string
		answer func(accesstest.Question) (bool, error)
	}{
		{"Applications listed in their namespace only", instance, inGames},
		{"Applications not listed at all", instance, nowhere},
		{"the label names a namespace they may not list", inArgo, inGames},
	} {
		t.Run(c.name, func(t *testing.T) {
			a := newStopAPI()
			labelled(c.label, nil)(a)
			rig := newStopRig(t, a, c.answer)
			if _, err := rig.preview("stop"); err != nil {
				t.Fatalf("the Stop plan answered %v", err)
			}
			if out := rig.act(t, "stop"); out.Failed != 0 || out.Succeeded != 1 {
				t.Fatalf("stop: %+v", out.Results)
			}
			if _, err := rig.preview("start"); err != nil {
				t.Fatalf("the Start plan answered %v", err)
			}
			if out := rig.act(t, "start"); out.Failed != 0 || out.Succeeded != 1 {
				t.Fatalf("start: %+v", out.Results)
			}
			if n, _, has := replicasOf(t, a, "Deployment", "mc-server"); n != 3 || has {
				t.Errorf("mc-server holds %d (annotation %v), want 3 and none", n, has)
			}
		})
	}

	t.Run("a self-healing Application in their namespace lists it", func(t *testing.T) {
		a := newStopAPI()
		labelled(instance, nil)(a)
		app := selfHealing("mc-server")
		app["metadata"].(map[string]any)["namespace"] = stopNS
		a.put(app)
		rig := newStopRig(t, a, inGames)
		if _, err := rig.preview("stop"); !errors.Is(err, api.ErrConflict) || !strings.Contains(err.Error(), "has selfHeal") {
			t.Errorf("the plan answered %v, want a conflict naming selfHeal", err)
		}
		if p := a.realPatches(); len(p) != 0 {
			t.Errorf("a refused stop wrote %v", p)
		}
	})
}

// ScaledObjects the person may not list refuse, as a delivery tool that
// cannot be read does.
func TestUnreadableScaledObjectsRefuseStop(t *testing.T) {
	a := newStopAPI()
	a.keda = true
	labelled(nil, nil)(a)
	rig := newStopRig(t, a, func(q accesstest.Question) (bool, error) {
		return !(q.Attributes.Resource == "scaledobjects" && q.Attributes.Verb == "list"), nil
	})
	if _, err := rig.preview("stop"); !errors.Is(err, api.ErrConflict) || !strings.Contains(err.Error(), "KEDA ScaledObjects in "+stopNS+" could not be read") {
		t.Errorf("the plan answered %v", err)
	}
	if p := a.realPatches(); len(p) != 0 {
		t.Errorf("wrote %v", p)
	}
}
