package actions

import (
	"context"
	"fmt"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/thonicdev/kubetower/internal/edit"
)

// An application's Stop or Start, on one object.
//
// A Stop is a Scale to zero, or a Suspend, that also keeps what the object
// held in an annotation; a Start is a Scale back to the kept count, or a
// Resume, that removes it. Both are this package's own verbs, through Run
// and its one patch, so nothing about the guardrail, the review or the
// record is spelled twice.
//
// The annotation goes in **the same merge patch** as the field: a count set
// to zero with its kept value written apart could lose the value between the
// two requests, and a Start would have nothing to put back.
//
// The patch is pinned twice:
//
//   - **To what the plan read.** The object is read again just before the
//     patch, and refused as changed when its field or its annotation is not
//     what the confirmed plan saw: a Stop racing another Stop would otherwise
//     keep the zero the first one wrote.
//   - **To that read.** The patch carries the read's resourceVersion, so the
//     API server refuses it with a conflict when anything wrote the object
//     between that read and this patch - another replica of this console
//     included.

// Kept is the annotation a Stop or a Start writes with its verb, and what
// the object must hold when the patch is built.
type Kept struct {
	// Annotation is the annotation's key.
	Annotation string
	// Field is the field the verb writes and Value what it must hold now,
	// as the API server has it in effect: spec.replicas ("1" where unset),
	// spec.suspend ("false" where unset).
	Field string
	Value string
	// Was and Had are the annotation as the plan read it: its value, and
	// whether it was there.
	Was string
	Had bool
	// Set writes the annotation with this value; empty leaves it as it is.
	// Drop removes it. Never both.
	Set  string
	Drop bool
}

// KeptValue is the field Stop and Start write, as it is in effect on object:
// spec.replicas with the API server's default of 1, spec.suspend with its
// default of false. One reading for the plan and for the check just before
// the patch.
func KeptValue(field string, object *unstructured.Unstructured) (string, error) {
	switch field {
	case "spec.replicas":
		n, found, err := unstructured.NestedInt64(object.Object, "spec", "replicas")
		if err != nil {
			return "", err
		}
		if !found {
			return "1", nil
		}
		return fmt.Sprintf("%d", n), nil
	case "spec.suspend":
		b, _, err := unstructured.NestedBool(object.Object, "spec", "suspend")
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("%t", b), nil
	}
	return "", fmt.Errorf("%s is not a field a Stop or a Start writes", field)
}

// onto checks object against what the plan read and adds the annotation and
// the resourceVersion to body.
func (k *Kept) onto(body map[string]any, object *unstructured.Unstructured, where edit.Location) (map[string]any, error) {
	if k.Annotation == "" || (k.Set != "" && k.Drop) {
		return nil, edit.Refuse(edit.RefusedInput, "a kept value names no annotation, or both sets and removes it")
	}
	now, err := KeptValue(k.Field, object)
	if err != nil {
		return nil, edit.Refuse(edit.RefusedInput, "%s", err.Error())
	}
	was, had := object.GetAnnotations()[k.Annotation]
	if now != k.Value || had != k.Had || was != k.Was {
		return nil, edit.Refuse(edit.RefusedConflict,
			"this %s changed since the plan was made: its %s is %s and its %s %s, where the plan read %s and %s. "+
				"Read the fresh plan and confirm it again",
			strings.ToLower(where.Kind), k.Field, now, k.Annotation, annotationWord(was, had),
			k.Value, annotationWord(k.Was, k.Had))
	}
	metadata := map[string]any{"resourceVersion": object.GetResourceVersion()}
	switch {
	case k.Drop:
		metadata["annotations"] = map[string]any{k.Annotation: nil}
	case k.Set != "":
		metadata["annotations"] = map[string]any{k.Annotation: k.Set}
	}
	out := make(map[string]any, len(body)+1)
	for key, value := range body {
		out[key] = value
	}
	out["metadata"] = metadata
	return out, nil
}

func annotationWord(value string, had bool) string {
	if !had {
		return "is absent"
	}
	return fmt.Sprintf("is %q", value)
}

// Inspect is Preview, answering the object it read as well: what a Stop or
// a Start decides on (its field, its annotation, its owner, its marks). The
// same review as Preview's comes first, so a person who may not write the
// object is shown nothing of it, and a read-only cluster refuses it.
func (r *Runner) Inspect(ctx context.Context, req Request) (Recap, *unstructured.Unstructured, error) {
	return r.preview(ctx, req)
}
