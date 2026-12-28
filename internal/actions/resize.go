package actions

import (
	"context"

	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/thonicdev/kubetower/internal/edit"
)

// Resize is a request and a limit of one resource, on one container of one
// workload: what `kubectl set resources` would be asked for.
//
// Narrow by construction, as RefreshApplication is: the kinds, the resources
// and the two fields are named here, so the door an extension is handed cannot
// be turned into a general patch.
type Resize struct {
	Target
	Container string
	// Resource is "cpu", "memory" or "ephemeral-storage".
	Resource string
	// Request and Limit are quantities ("250m", "1536Mi"); an empty one is
	// left as it is. At least one is set.
	Request string
	Limit   string
	// Preview sends the dry run and stops there.
	Preview bool
	// Precondition and PreconditionUID are the pin the preview answered
	// (PinOf). Required to write, so nothing is applied that was not shown.
	Precondition    string
	PreconditionUID string
}

// The ways a workload takes a new template.
const (
	// RestartRolling replaces the pods a few at a time.
	RestartRolling = "rolling"
	// RestartRecreate stops every pod, then starts the new ones.
	RestartRecreate = "recreate"
	// RestartOnDelete replaces a pod only once somebody deletes it.
	RestartOnDelete = "on-delete"
	// RestartNextRun touches no pod: a CronJob's next run takes the template.
	RestartNextRun = "next-run"
	// RestartPaused is a paused Deployment, which rolls out once resumed.
	RestartPaused = "paused"
	// RestartNone is a ReplicaSet of its own: its template is for the pods it makes next.
	RestartNone = "none"
)

// Resized is what a Resize found and did.
type Resized struct {
	// Kind is the object's own.
	Kind string
	// Request and Limit are what the container asked for before, "" where it
	// asked for nothing.
	Request string
	Limit   string
	// Restart is one of the constants above, and Pods how many of the
	// workload's pods it replaces, from its spec.
	Restart string
	Pods    int64
	// Manager is Argo CD's application or Helm's release, which may put the
	// old value back; Controller the object that owns the workload, which will.
	Manager    Manager
	Controller Owner
	Pin        Pin
}

// resizable are the kinds with a pod template that can be edited in place,
// each with where its pod spec is. A Job's template is immutable.
var resizable = map[string][]string{
	"Deployment":  {"spec", "template", "spec"},
	"StatefulSet": {"spec", "template", "spec"},
	"DaemonSet":   {"spec", "template", "spec"},
	"ReplicaSet":  {"spec", "template", "spec"},
	"CronJob":     {"spec", "jobTemplate", "spec", "template", "spec"},
}

// Resize sets the request, the limit, or both, of one resource of one container.
//
// Reviewed for the person before anything of the object is read, as `patch` and
// `get` on it, because the answer carries what the container asks for now. Then
// the guarded path every verb takes: the read-only guardrail (Locate), a dry
// run, the write, each recorded.
//
// The object's uid and resourceVersion ride in the patch, so a change made
// after the read is refused as a conflict. The patch carries the pod template's
// whole list the container is in, because a JSON merge patch replaces a list; it is
// the one just read, with these fields changed.
func (r *Runner) Resize(ctx context.Context, req Resize) (Resized, error) {
	if err := req.check(); err != nil {
		return Resized{}, err
	}
	if r.writer == nil {
		return Resized{}, edit.Refuse(edit.RefusedInput, "this build has no write path, so nothing can be changed")
	}
	where, err := r.writer.Locate(ctx, req.Target)
	if err != nil {
		return Resized{}, err
	}
	path, ok := resizable[where.Kind]
	if !ok {
		return Resized{}, edit.Refuse(edit.RefusedInput, "the resources of a %s cannot be changed in place", where.Kind)
	}
	for _, verb := range []string{"patch", "get"} {
		question := edit.Attributes(where, req.Target, verb, "")
		if err := edit.CheckRecorded(ctx, where, question, req.Preview); err != nil {
			return Resized{}, previewRefused(err)
		}
	}
	object, err := edit.Live(ctx, where, req.Target)
	if err != nil {
		return Resized{}, edit.WrapGet(err, where.Kind)
	}
	if !req.Preview {
		if err := stale(Request{Target: req.Target, Precondition: req.Precondition,
			PreconditionUID: req.PreconditionUID}, object, where); err != nil {
			return Resized{}, err
		}
	}

	subject := SubjectOf(object)
	// Whoever made a ReplicaSet makes it again from its own template, and
	// replaces every pod on the way back to the old value.
	if where.Kind == "ReplicaSet" && subject.Controller.Known() {
		return Resized{}, edit.Refuse(edit.RefusedInput, "%s %s runs this ReplicaSet: change that one instead",
			subject.Controller.Kind, subject.Controller.Name)
	}
	list, containers, was, err := resizeContainers(object, path, req)
	if err != nil {
		return Resized{}, err
	}
	was.Kind, was.Pin = where.Kind, PinOf(where.Kind, object)
	was.Manager, was.Controller = subject.Manager, subject.Controller
	was.Restart, was.Pods = restartOf(where.Kind, object)

	body := map[string]any{list: containers}
	for i := len(path) - 1; i >= 0; i-- {
		body = map[string]any{path[i]: body}
	}
	body["metadata"] = map[string]any{
		"uid": string(object.GetUID()), "resourceVersion": object.GetResourceVersion(),
	}
	raw, err := marshal(body)
	if err != nil {
		return Resized{}, err
	}
	if _, _, err := edit.Send(ctx, where, req.Target, raw, true); err != nil {
		return was, err
	}
	if req.Preview {
		return was, nil
	}
	_, decision, err := edit.Send(ctx, where, req.Target, raw, false)
	if err != nil {
		return was, err
	}
	r.writer.Logf(ctx, "write: cluster=%q kind=%s namespace=%s name=%s action=resize container=%s resource=%s request=%s limit=%s decision=%s outcome=applied",
		where.Cluster, where.Resource.Resource, req.Namespace, req.Name, req.Container, req.Resource,
		orDash(req.Request), orDash(req.Limit), decision)
	return was, nil
}

func orDash(text string) string {
	if text == "" {
		return "-"
	}
	return text
}

// check refuses a request that is not one of the few this door makes, before
// any cluster is asked.
func (req Resize) check() error {
	switch req.Resource {
	case "cpu", "memory", "ephemeral-storage":
	default:
		return edit.Refuse(edit.RefusedInput, "%q is not a resource that can be changed here", req.Resource)
	}
	if req.Container == "" {
		return edit.Refuse(edit.RefusedInput, "no container was named")
	}
	if req.Request == "" && req.Limit == "" {
		return edit.Refuse(edit.RefusedInput, "neither a request nor a limit was given")
	}
	for _, text := range []string{req.Request, req.Limit} {
		if text == "" {
			continue
		}
		if q, err := resource.ParseQuantity(text); err != nil || q.Sign() <= 0 {
			return edit.Refuse(edit.RefusedInput, "%q is not a quantity above zero", text)
		}
	}
	if !req.Preview && (req.Precondition == "" || req.PreconditionUID == "") {
		return edit.Refuse(edit.RefusedInput, "a change is applied only from the preview it was confirmed on")
	}
	return nil
}

// resizeContainers is the template's list the container is in, that list with
// the change made, and what the container asked for before it. An init
// container is one of the few only as a sidecar, `restartPolicy: Always`: it
// runs as long as the pod does.
func resizeContainers(object *unstructured.Unstructured, path []string, req Resize) (string, []any, Resized, error) {
	for _, list := range []string{"containers", "initContainers"} {
		// NestedSlice copies, so the object read is left as it was.
		containers, _, err := unstructured.NestedSlice(object.Object, append(append([]string{}, path...), list)...)
		if err != nil {
			return "", nil, Resized{}, edit.Refuse(edit.RefusedInput, "the containers of this template could not be read")
		}
		for _, item := range containers {
			container, ok := item.(map[string]any)
			if !ok || container["name"] != req.Container || (list == "initContainers" && container["restartPolicy"] != "Always") {
				continue
			}
			was, err := resizeContainer(container, req)
			return list, containers, was, err
		}
	}
	return "", nil, Resized{}, edit.Refuse(edit.RefusedInput,
		"the template of this %s has no container %q", object.GetKind(), req.Container)
}

// resizeContainer makes the change in container, and says what it asked for.
func resizeContainer(container map[string]any, req Resize) (Resized, error) {
	var was Resized
	changed := false
	for _, side := range []struct {
		field, to string
		was       *string
	}{{"requests", req.Request, &was.Request}, {"limits", req.Limit, &was.Limit}} {
		*side.was = quantityText(container, side.field, req.Resource)
		if side.to == "" || sameQuantity(*side.was, side.to) {
			continue
		}
		if err := unstructured.SetNestedField(container, side.to, "resources", side.field, req.Resource); err != nil {
			return Resized{}, edit.Refuse(edit.RefusedInput, "the resources of container %q could not be read", req.Container)
		}
		changed = true
	}
	if !changed {
		return Resized{}, edit.Refuse(edit.RefusedNoChange, "container %q already asks for this", req.Container)
	}
	return was, nil
}

// quantityText is a request or a limit as the manifest writes it, "" where it
// has none. A manifest may write one as a bare number.
func quantityText(container map[string]any, field, name string) string {
	value, found, err := unstructured.NestedFieldNoCopy(container, "resources", field, name)
	if err != nil || !found || value == nil {
		return ""
	}
	switch v := value.(type) {
	case string:
		return v
	case int64:
		return resource.NewQuantity(v, resource.DecimalSI).String()
	case float64:
		return resource.NewMilliQuantity(int64(v*1000), resource.DecimalSI).String()
	}
	return ""
}

func sameQuantity(a, b string) bool {
	if a == "" || b == "" {
		return a == b
	}
	left, errLeft := resource.ParseQuantity(a)
	right, errRight := resource.ParseQuantity(b)
	return errLeft == nil && errRight == nil && left.Cmp(right) == 0
}

// restartOf is how this workload takes a new template, and how many pods that
// replaces.
func restartOf(kind string, object *unstructured.Unstructured) (string, int64) {
	text := func(path ...string) string {
		v, _, _ := unstructured.NestedString(object.Object, path...)
		return v
	}
	replicas, stated, _ := unstructured.NestedInt64(object.Object, "spec", "replicas")
	if !stated {
		replicas = 1
	}
	switch kind {
	case "Deployment":
		if paused, _, _ := unstructured.NestedBool(object.Object, "spec", "paused"); paused {
			return RestartPaused, 0
		}
		if text("spec", "strategy", "type") == "Recreate" {
			return RestartRecreate, replicas
		}
		return RestartRolling, replicas
	case "StatefulSet":
		if text("spec", "updateStrategy", "type") == "OnDelete" {
			return RestartOnDelete, 0
		}
		// Only the ordinals at or above the partition take the new template.
		partition, _, _ := unstructured.NestedInt64(object.Object, "spec", "updateStrategy", "rollingUpdate", "partition")
		return RestartRolling, max(replicas-partition, 0)
	case "DaemonSet":
		if text("spec", "updateStrategy", "type") == "OnDelete" {
			return RestartOnDelete, 0
		}
		desired, _, _ := unstructured.NestedInt64(object.Object, "status", "desiredNumberScheduled")
		return RestartRolling, desired
	case "CronJob":
		return RestartNextRun, 0
	}
	return RestartNone, 0
}
