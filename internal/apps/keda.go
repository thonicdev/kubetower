package apps

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/resources"
	"github.com/thonicdev/kubetower/textutil"
)

// An autoscaler that scales a workload from zero undoes a Stop as a
// delivery tool does: a KEDA ScaledObject sets the replicas of the
// Deployment or StatefulSet its scaleTargetRef names, back above zero as soon
// as a trigger fires, or at once with a minReplicaCount above zero. So Stop
// and Start are refused on a workload a ScaledObject scales, unless KEDA is
// paused on it (`autoscaling.keda.sh/paused: "true"` and no paused replica
// count, which KEDA would hold). Nothing marks the workload: the ScaledObjects
// of its namespace are read, for the person. A cluster that does not serve
// them has none; one whose ScaledObjects cannot be read refuses, as a mark
// whose object cannot be read does (gitops.go).

// KedaScaledObjects is KEDA's kind.
var KedaScaledObjects = schema.GroupVersionResource{Group: "keda.sh", Version: "v1alpha1", Resource: "scaledobjects"}

// The annotations that pause KEDA on a ScaledObject.
const (
	AnnotationKedaPaused         = "autoscaling.keda.sh/paused"
	AnnotationKedaPausedReplicas = "autoscaling.keda.sh/paused-replicas"
)

// ScaledNamespaces is the namespaces holding a step that writes replicas,
// sorted: where a ScaledObject could scale what Stop or Start writes.
func ScaledNamespaces(steps []Step) []string {
	seen := map[string]bool{}
	var out []string
	for _, step := range steps {
		if step.Act && step.Field == FieldReplicas && !seen[step.Namespace] {
			seen[step.Namespace] = true
			out = append(out, step.Namespace)
		}
	}
	sort.Strings(out)
	return out
}

// Scales is why the ScaledObjects found would undo the steps, or "" when
// none would.
func Scales(steps []Step, found []unstructured.Unstructured) string {
	var whys []string
	for i := range found {
		obj := &found[i]
		if pausedKeda(obj) {
			continue
		}
		kind, name := scaleTarget(obj)
		for _, step := range steps {
			if step.Act && step.Field == FieldReplicas && step.Kind == kind && step.Name == name &&
				step.Namespace == obj.GetNamespace() {
				whys = append(whys, "KEDA ScaledObject "+obj.GetNamespace()+"/"+obj.GetName()+" scales "+
					step.Kind+" "+step.Name+": it would put its replicas back")
			}
		}
	}
	return strings.Join(whys, "; ")
}

// scaleTarget is the kind and name a ScaledObject scales; a Deployment where
// its kind is left out, as KEDA defaults it. A target of another group is no
// kind Stop writes.
func scaleTarget(obj *unstructured.Unstructured) (string, string) {
	ref, _, _ := unstructured.NestedStringMap(obj.Object, "spec", "scaleTargetRef")
	kind := ref["kind"]
	if kind == "" {
		kind = KindDeployment
	}
	if v := ref["apiVersion"]; v != "" && !strings.HasPrefix(v, "apps/") {
		return "", ""
	}
	return kind, ref["name"]
}

// pausedKeda is whether KEDA leaves the target's replicas alone: paused
// written exactly "true", with no paused-replicas. Any paused-replicas, "0"
// included (KEDA would then hold 0), and paused written "True" or "1" are
// read as not paused: a refused Stop is the cautious mistake.
func pausedKeda(obj *unstructured.Unstructured) bool {
	a := obj.GetAnnotations()
	_, holds := a[AnnotationKedaPausedReplicas]
	return strings.TrimSpace(a[AnnotationKedaPaused]) == "true" && !holds
}

// ReadScalers reads the ScaledObjects of every namespace a step that writes
// replicas is in, for the person behind ctx, and answers why they would undo
// the act, or "" when they would not. An error is a read that did not say.
func ReadScalers(ctx context.Context, gate *access.Gate, client *cluster.Client, steps []Step) (string, error) {
	namespaces := ScaledNamespaces(steps)
	if len(namespaces) == 0 {
		return "", nil
	}
	if client.Dynamic == nil {
		return "", errors.New("this cluster has no client for custom resources")
	}
	gvr := KedaScaledObjects
	var found []unstructured.Unstructured
	for _, ns := range namespaces {
		q := resources.InNamespace(gvr.Group, gvr.Version, gvr.Resource, ns)
		items, _, err := access.List(ctx, gate, client.Context, q.Attrs,
			func(item *unstructured.Unstructured) string { return item.GetNamespace() },
			func(ctx context.Context) ([]unstructured.Unstructured, error) {
				list, err := client.Dynamic.Resource(gvr).Namespace(ns).List(ctx, metav1.ListOptions{})
				if err != nil {
					return nil, err
				}
				return list.Items, nil
			})
		if apierrors.IsNotFound(err) {
			// KEDA is not installed: nothing scales the workloads.
			return "", nil
		}
		if err != nil {
			return "", fmt.Errorf("KEDA ScaledObjects in %s could not be read: %s", ns,
				textutil.FirstLineN(err.Error(), noteLength))
		}
		found = append(found, items...)
	}
	return Scales(steps, found), nil
}
