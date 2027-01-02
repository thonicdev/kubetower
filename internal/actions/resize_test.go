package actions

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"

	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/edit"
)

// Resize is the second narrow write door an extension is handed: a request and
// a limit of one resource of one container, through the same guarded path.

func resizeObject(kind, version, name string, spec map[string]any) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": version, "kind": kind,
		"metadata": map[string]any{"name": name, "namespace": "shop", "uid": "uid-" + name,
			"resourceVersion": "31", "generation": int64(4)},
		"spec": spec,
	}}
}

// podSpec has a sidecar and fields this console knows nothing of, all of which
// have to survive a merge patch that replaces the whole list.
func podSpec() map[string]any {
	return map[string]any{"containers": []any{
		map[string]any{"name": "proxy", "image": "proxy:1", "resources": map[string]any{
			"requests": map[string]any{"memory": "64Mi"}}},
		map[string]any{"name": "app", "image": "app:1", "aNewField": map[string]any{"kept": true},
			"resources": map[string]any{
				"requests": map[string]any{"cpu": "250m", "memory": "2Gi"},
				"limits":   map[string]any{"memory": "4Gi"}}},
	}}
}

func shopDeployment(extra map[string]any) *unstructured.Unstructured {
	spec := map[string]any{"replicas": int64(3), "template": map[string]any{"spec": podSpec()}}
	for k, v := range extra {
		spec[k] = v
	}
	return resizeObject("Deployment", "apps/v1", "api", spec)
}

func lowerMemory(kind, name string) Resize {
	return Resize{Target: Target{Cluster: "prod", Kind: kind, Namespace: "shop", Name: name},
		Container: "app", Resource: "memory", Request: "1536Mi"}
}

func TestAPreviewedResizeIsADryRunAndSaysWhatItWouldDo(t *testing.T) {
	object := shopDeployment(nil)
	object.SetAnnotations(map[string]string{"argocd.argoproj.io/tracking-id": "shop-app:apps/Deployment:shop/api"})
	h := newHarness(t, nil, object)
	req := lowerMemory("deployments", "api")
	req.Preview = true

	seen, err := h.runner.Resize(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if seen.Request != "2Gi" || seen.Limit != "4Gi" || seen.Restart != RestartRolling || seen.Pods != 3 {
		t.Errorf("the preview says %+v", seen)
	}
	if seen.Manager.Name != "shop-app" || seen.Pin.UID != "uid-api" || seen.Pin.Value != "4" {
		t.Errorf("manager or pin: %+v", seen)
	}
	if writes := h.writes(); len(writes) != 1 || !writes[0].DryRun {
		t.Fatalf("a preview sent %+v", writes)
	}
	for _, line := range h.logged {
		if strings.Contains(line, "outcome=applied") {
			t.Errorf("a preview logged a write: %s", line)
		}
	}
}

func TestAResizeChangesThatFieldAndKeepsEveryOther(t *testing.T) {
	h := newHarness(t, nil, shopDeployment(nil))
	req := lowerMemory("deployments", "api")
	req.Precondition, req.PreconditionUID = "4", "uid-api"
	if _, err := h.runner.Resize(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	writes := h.writes()
	if len(writes) != 2 || !writes[0].DryRun || writes[1].DryRun {
		t.Fatalf("expected a dry run and the write, got %+v", writes)
	}
	last := writes[1]
	if last.Verb != "patch" || last.Resource != "deployments" || last.Namespace != "shop" || last.Name != "api" {
		t.Errorf("unexpected request %+v", last)
	}
	want := podSpec()
	app := want["containers"].([]any)[1].(map[string]any)
	app["resources"].(map[string]any)["requests"].(map[string]any)["memory"] = "1536Mi"
	body, _ := json.Marshal(map[string]any{
		"metadata": map[string]any{"uid": "uid-api", "resourceVersion": "31"},
		"spec":     map[string]any{"template": map[string]any{"spec": want}},
	})
	if last.Body != string(body) {
		t.Errorf("the patch is\n %s\nwant\n %s", last.Body, body)
	}
	var line string
	for _, l := range h.logged {
		if strings.Contains(l, "action=resize") {
			line = l
		}
	}
	for _, part := range []string{"write:", "name=api", "container=app", "resource=memory", "request=1536Mi", "limit=-", "outcome=applied"} {
		if !strings.Contains(line, part) {
			t.Errorf("the `write:` line %q has no %q", line, part)
		}
	}
	if len(h.records.all(t)) == 0 {
		t.Error("the gate wrote no audit record")
	}
}

func TestACronJobIsResizedInItsJobTemplate(t *testing.T) {
	object := resizeObject("CronJob", "batch/v1", "import", map[string]any{
		"jobTemplate": map[string]any{"spec": map[string]any{"template": map[string]any{"spec": podSpec()}}}})
	h := newHarness(t, nil, object)
	req := lowerMemory("cronjobs", "import")
	req.Preview = true
	seen, err := h.runner.Resize(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if seen.Restart != RestartNextRun || seen.Pods != 0 {
		t.Errorf("a CronJob's pods are not restarted: %+v", seen)
	}
	if body := h.writes()[0].Body; !strings.Contains(body, `"jobTemplate":{"spec":{"template":{"spec":{"containers"`) {
		t.Errorf("the patch is %s", body)
	}
}

func TestHowAWorkloadRestartsIsReadFromItsStrategy(t *testing.T) {
	for _, c := range []struct {
		name, kind string
		object     map[string]any
		restart    string
		pods       int64
	}{
		{"no count is one", "Deployment", map[string]any{"spec": map[string]any{}}, RestartRolling, 1},
		{"recreate", "Deployment", map[string]any{"spec": map[string]any{"replicas": int64(2), "strategy": map[string]any{"type": "Recreate"}}}, RestartRecreate, 2},
		{"paused", "Deployment", map[string]any{"spec": map[string]any{"replicas": int64(2), "paused": true}}, RestartPaused, 0},
		{"partition", "StatefulSet", map[string]any{"spec": map[string]any{"replicas": int64(5), "updateStrategy": map[string]any{"rollingUpdate": map[string]any{"partition": int64(3)}}}}, RestartRolling, 2},
		{"partition past the count", "StatefulSet", map[string]any{"spec": map[string]any{"replicas": int64(2), "updateStrategy": map[string]any{"rollingUpdate": map[string]any{"partition": int64(3)}}}}, RestartRolling, 0},
		{"on delete", "StatefulSet", map[string]any{"spec": map[string]any{"replicas": int64(5), "updateStrategy": map[string]any{"type": "OnDelete"}}}, RestartOnDelete, 0},
		{"every node", "DaemonSet", map[string]any{"status": map[string]any{"desiredNumberScheduled": int64(7)}}, RestartRolling, 7},
		{"on delete", "DaemonSet", map[string]any{"spec": map[string]any{"updateStrategy": map[string]any{"type": "OnDelete"}}, "status": map[string]any{"desiredNumberScheduled": int64(7)}}, RestartOnDelete, 0},
		{"none", "ReplicaSet", map[string]any{"spec": map[string]any{"replicas": int64(5)}}, RestartNone, 0},
	} {
		restart, pods := restartOf(c.kind, &unstructured.Unstructured{Object: c.object})
		if restart != c.restart || pods != c.pods {
			t.Errorf("%s, %s: %s of %d pods, want %s of %d", c.kind, c.name, restart, pods, c.restart, c.pods)
		}
	}
}

func TestAResizeThePersonMayNotMakeReadsAndWritesNothing(t *testing.T) {
	for _, verb := range []string{"patch", "get"} {
		h := newHarness(t, nil, shopDeployment(nil))
		h.reviews.Answer = func(q accesstest.Question) (bool, error) { return q.Attributes.Verb != verb, nil }
		req := lowerMemory("deployments", "api")
		req.Preview = true
		seen, err := h.runner.Resize(context.Background(), req)
		if out := refusal(t, err); out.Kind != edit.RefusedByAccess {
			t.Fatalf("%s refused: got %v: %s", verb, out.Kind, out.Reason)
		}
		if seen != (Resized{}) {
			t.Errorf("%s refused, and the answer still says %+v", verb, seen)
		}
		if actions := h.dyn.Actions(); len(actions) != 0 {
			t.Errorf("%s refused, and the cluster was still asked: %v", verb, actions)
		}
		var recorded bool
		for _, r := range h.records.all(t) {
			recorded = recorded || (r.Verb == verb && r.Name == "api" && r.Outcome == audit.Refused && r.DryRun)
		}
		if !recorded {
			t.Errorf("%s refused, and no record says so: %+v", verb, h.records.all(t))
		}
	}
}

func TestAResizeOnAReadOnlyClusterWritesNothing(t *testing.T) {
	h := newHarness(t, func(string) bool { return true }, shopDeployment(nil))
	req := lowerMemory("deployments", "api")
	req.Preview = true
	_, err := h.runner.Resize(context.Background(), req)
	if out := refusal(t, err); out.Kind != edit.RefusedReadOnly {
		t.Fatalf("got %v: %s", out.Kind, out.Reason)
	}
	h.noWrites()
}

func TestAResizeOfAnObjectThatMovedSinceItsPreviewIsRefused(t *testing.T) {
	for name, moved := range map[string]func(*Resize){
		"changed":   func(r *Resize) { r.Precondition = "3" },
		"recreated": func(r *Resize) { r.PreconditionUID = "uid-before" },
	} {
		h := newHarness(t, nil, shopDeployment(nil))
		req := lowerMemory("deployments", "api")
		req.Precondition, req.PreconditionUID = "4", "uid-api"
		moved(&req)
		_, err := h.runner.Resize(context.Background(), req)
		if out := refusal(t, err); out.Kind != edit.RefusedConflict {
			t.Errorf("%s: got %v: %s", name, out.Kind, out.Reason)
		}
		h.noWrites()
	}
}

func TestAResizeTheClusterRefusesInItsDryRunIsNotSent(t *testing.T) {
	h := newHarness(t, nil, shopDeployment(nil))
	h.dyn.PrependReactor("patch", "deployments", func(k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, apierrors.NewForbidden(deploymentGVR.GroupResource(), "api", errors.New("minimum memory usage per Container is 2Gi"))
	})
	req := lowerMemory("deployments", "api")
	req.Precondition, req.PreconditionUID = "4", "uid-api"
	_, err := h.runner.Resize(context.Background(), req)
	if out := refusal(t, err); out.Kind != edit.RefusedByPolicy || !strings.Contains(out.Reason, "minimum memory") {
		t.Fatalf("got %v: %s", out.Kind, out.Reason)
	}
	for _, w := range h.writes() {
		if !w.DryRun {
			t.Errorf("the write was sent after its dry run was refused: %+v", w)
		}
	}
}

func TestAResizeThatIsNotOneOfTheFewIsRefusedBeforeAnyRequest(t *testing.T) {
	for name, change := range map[string]func(*Resize){
		"another resource":   func(r *Resize) { r.Resource = "nvidia.com/gpu" },
		"no container":       func(r *Resize) { r.Container = "" },
		"no value":           func(r *Resize) { r.Request = "" },
		"zero":               func(r *Resize) { r.Request = "0" },
		"negative":           func(r *Resize) { r.Limit = "-1Gi" },
		"not a quantity":     func(r *Resize) { r.Request = "lots" },
		"a write, no pin":    func(r *Resize) { r.Preview = false },
		"a write, no uid":    func(r *Resize) { r.Preview, r.Precondition = false, "4" },
		"a kind of its own":  func(r *Resize) { r.Kind = "pods" },
		"another kind again": func(r *Resize) { r.Kind = "jobs" },
	} {
		h := newHarness(t, nil, shopDeployment(nil))
		req := lowerMemory("deployments", "api")
		req.Preview = true
		change(&req)
		_, err := h.runner.Resize(context.Background(), req)
		if out := refusal(t, err); out.Kind != edit.RefusedInput {
			t.Errorf("%s: got %v: %s", name, out.Kind, out.Reason)
		}
		if actions := h.dyn.Actions(); len(actions) != 0 {
			t.Errorf("%s: the cluster was asked: %v", name, actions)
		}
	}
}

func TestAResizeToTheSameValueOrOfAMissingContainerWritesNothing(t *testing.T) {
	for name, c := range map[string]struct {
		change func(*Resize)
		kind   edit.RefusalKind
	}{
		// 2048Mi is 2Gi written another way.
		"the same value":    {func(r *Resize) { r.Request = "2048Mi" }, edit.RefusedNoChange},
		"another container": {func(r *Resize) { r.Container = "gone" }, edit.RefusedInput},
	} {
		h := newHarness(t, nil, shopDeployment(nil))
		req := lowerMemory("deployments", "api")
		req.Preview = true
		c.change(&req)
		_, err := h.runner.Resize(context.Background(), req)
		if out := refusal(t, err); out.Kind != c.kind {
			t.Errorf("%s: got %v: %s", name, out.Kind, out.Reason)
		}
		h.noWrites()
	}
}

func TestAContainerWithNoResourcesGetsThem(t *testing.T) {
	object := resizeObject("Deployment", "apps/v1", "api", map[string]any{"template": map[string]any{
		"spec": map[string]any{"containers": []any{map[string]any{"name": "app"}}}}})
	h := newHarness(t, nil, object)
	req := lowerMemory("deployments", "api")
	req.Preview = true
	seen, err := h.runner.Resize(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if seen.Request != "" || seen.Limit != "" {
		t.Errorf("a container that asked for nothing answers %+v", seen)
	}
	if body := h.writes()[0].Body; !strings.Contains(body, `{"name":"app","resources":{"requests":{"memory":"1536Mi"}}}`) {
		t.Errorf("the patch is %s", body)
	}
}

// The Deployment would put the old value back, and restart every pod for it.
func TestAReplicaSetThatSomethingRunsIsNotResized(t *testing.T) {
	spec := map[string]any{"replicas": int64(3), "template": map[string]any{"spec": podSpec()}}
	object := resizeObject("ReplicaSet", "apps/v1", "api-7d9f", spec)
	req := lowerMemory("replicasets", "api-7d9f")
	req.Preview = true
	h := newHarness(t, nil, object)
	if seen, err := h.runner.Resize(context.Background(), req); err != nil || seen.Restart != RestartNone {
		t.Fatalf("a ReplicaSet of its own: %+v, %v", seen, err)
	}
	yes := true
	object.SetOwnerReferences([]metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "Deployment", Name: "api", UID: "uid-api", Controller: &yes}})
	h = newHarness(t, nil, object)
	_, err := h.runner.Resize(context.Background(), req)
	if out := refusal(t, err); out.Kind != edit.RefusedInput || !strings.Contains(out.Reason, "Deployment api") {
		t.Errorf("got %v: %s", out.Kind, out.Reason)
	}
	h.noWrites()
}

// A sidecar is an init container that keeps running. One that ends before the
// others start is not sized by its use.
func TestASidecarIsResizedWhereItIsDeclared(t *testing.T) {
	for policy, sized := range map[string]bool{"Always": true, "": false} {
		spec := podSpec()
		mesh := map[string]any{"name": "mesh", "image": "mesh:1"}
		if policy != "" {
			mesh["restartPolicy"] = policy
		}
		spec["initContainers"] = []any{map[string]any{"name": "setup", "image": "setup:1"}, mesh}
		h := newHarness(t, nil, shopDeployment(map[string]any{"template": map[string]any{"spec": spec}}))
		req := lowerMemory("deployments", "api")
		req.Container, req.Preview = "mesh", true
		_, err := h.runner.Resize(context.Background(), req)
		if !sized {
			if out := refusal(t, err); out.Kind != edit.RefusedInput {
				t.Errorf("an init container that ends: got %v: %s", out.Kind, out.Reason)
			}
			h.noWrites()
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		body := h.writes()[0].Body
		if !strings.Contains(body, `{"initContainers":[{"image":"setup:1","name":"setup"},{"image":"mesh:1","name":"mesh","resources":{"requests":{"memory":"1536Mi"}},"restartPolicy":"Always"}]}`) ||
			strings.Contains(body, `"containers"`) {
			t.Errorf("the patch is %s", body)
		}
	}
}
