package actions

import (
	"strconv"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// StoppedAnnotation is what a console from 0.8.0 to 0.10.2 left on an object
// when it stopped its application: a Deployment's or a StatefulSet's
// spec.replicas ("3"), a CronJob's spec.suspend ("false"). Nothing writes it
// any more. It is read so that a workload stopped then can be put back to its
// own count, and removed by the act that puts it back.
const StoppedAnnotation = "kubetower.dev/stopped-replicas"

// StoppedCount is the count object ran before it was stopped, or nil: only on
// an object at zero, and only a count a Scale would take. "0" is an object
// that was at zero already, which has nothing to put back.
//
// Only on the two kinds that were stopped. Kubernetes copies a Deployment's
// annotations to its ReplicaSets and leaves them there, so an old revision at
// zero still carries the count its Deployment was put back to long ago.
func StoppedCount(object *unstructured.Unstructured) *int64 {
	if kind := object.GetKind(); kind != "Deployment" && kind != "StatefulSet" {
		return nil
	}
	if now, found, err := unstructured.NestedInt64(object.Object, "spec", "replicas"); err != nil || !found || now != 0 {
		return nil
	}
	kept, err := strconv.ParseInt(object.GetAnnotations()[StoppedAnnotation], 10, 64)
	if err != nil || kept < 1 || kept > MaxReplicas {
		return nil
	}
	return &kept
}

// withoutStopped is body, removing StoppedAnnotation too where req starts the
// object again: a Scale above zero, or a Resume. Left there, the count would be
// offered at a later scale to zero, long after it meant anything. In the same
// patch as the field, so the two never part.
func withoutStopped(body map[string]any, req Request, object *unstructured.Unstructured) map[string]any {
	starts := req.Verb == Resume || (req.Verb == Scale && req.Replicas != nil && *req.Replicas > 0)
	if !starts || !keepsStopped(object) {
		return body
	}
	out := make(map[string]any, len(body)+1)
	for key, value := range body {
		out[key] = value
	}
	out["metadata"] = map[string]any{"annotations": map[string]any{StoppedAnnotation: nil}}
	return out
}

// stoppedNote is what the plan of a Scale or a Resume says of the annotation
// the act removes with the field, or nothing where it removes none. A Scale is
// planned before its count is typed, and a zero keeps the annotation, so the
// plan then says when it goes rather than that it does.
func stoppedNote(req Request, object *unstructured.Unstructured) string {
	if !keepsStopped(object) {
		return ""
	}
	switch {
	case req.Verb == Scale && req.Replicas == nil:
		return "Above 0, also removes the annotation " + StoppedAnnotation + "."
	case req.Verb == Resume, req.Verb == Scale && *req.Replicas > 0:
		return "Also removes the annotation " + StoppedAnnotation + "."
	}
	return ""
}

func keepsStopped(object *unstructured.Unstructured) bool {
	_, kept := object.GetAnnotations()[StoppedAnnotation]
	return kept
}
