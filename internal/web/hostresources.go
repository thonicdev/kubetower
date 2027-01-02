package web

import (
	"errors"
	"fmt"
	"net/http"

	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/internal/actions"
	"github.com/thonicdev/kubetower/internal/edit"
)

// SetResources is the console's second write door handed to an extension: the
// request and the limit of one resource of one container, set through
// actions.Runner, so it is reviewed for the person, dry-run, recorded and
// logged like every other write. Answered only to a mounted extension.
func (h host) SetResources(r *http.Request, name string, change extension.ResourceChange) (extension.ResourceOutcome, error) {
	if h.ext == "" || h.s == nil || h.s.act == nil {
		return extension.ResourceOutcome{}, errors.New("SetResources is answered only to a mounted extension")
	}
	if change.Namespace == "" || change.Name == "" {
		return extension.ResourceOutcome{}, errors.New("a change of resources names one workload in one namespace")
	}
	kind, ok := resourceKinds[change.Kind]
	if !ok {
		return extension.ResourceOutcome{}, fmt.Errorf("the resources of a %q cannot be changed here", change.Kind)
	}
	if h.s.clusters != nil {
		if _, ok := h.s.clusters.Resolve(name); !ok {
			return extension.ResourceOutcome{}, fmt.Errorf("%w: %q is not a context in the kubeconfig", extension.ErrUnknownCluster, name)
		}
	}
	done, err := h.s.act.Resize(r.Context(), actions.Resize{
		Target:    actions.Target{Cluster: name, Kind: kind, Namespace: change.Namespace, Name: change.Name},
		Container: change.Container, Resource: change.Resource, Request: change.Request, Limit: change.Limit,
		Preview: change.Preview, Precondition: change.Pin.Value, PreconditionUID: change.Pin.UID,
	})
	out := extension.ResourceOutcome{
		Request: done.Request, Limit: done.Limit, Restart: done.Restart, Pods: done.Pods,
		ManagedBy: done.Manager.By, ManagerName: done.Manager.Name,
		Pin: extension.ResourcePin{UID: done.Pin.UID, Value: done.Pin.Value},
	}
	// The owner first: a controller puts the old value back at once.
	if done.Controller.Known() {
		out.ManagedBy, out.ManagerName = done.Controller.Kind, done.Controller.Name
	}
	return out, resourceRefusal(err)
}

// resourceKinds are the kinds SetResources takes, and each as the console's
// catalogue spells it.
var resourceKinds = map[string]string{
	"Deployment": "deployments", "StatefulSet": "statefulsets", "DaemonSet": "daemonsets",
	"ReplicaSet": "replicasets", "CronJob": "cronjobs",
}

// resourceError is a refusal under the name an extension classifies it by,
// whose text is the console's sentence alone: a page shows it as it is.
type resourceError struct {
	as   error
	text string
}

func (e *resourceError) Error() string { return e.text }
func (e *resourceError) Unwrap() error { return e.as }

// resourceRefusal names each refusal of a change for the extension.
func resourceRefusal(err error) error {
	refusal, ok := edit.AsRefusal(err)
	if !ok {
		return err
	}
	as := map[edit.RefusalKind]error{
		edit.RefusedReadOnly:     extension.ErrReadOnly,
		edit.RefusedByAccess:     extension.ErrDenied,
		edit.RefusedNotInProfile: extension.ErrDenied,
		edit.RefusedUnreviewable: extension.ErrUnreviewable,
		edit.RefusedConflict:     extension.ErrChanged,
		edit.RefusedInput:        extension.ErrUnmade,
		edit.RefusedImmutable:    extension.ErrUnmade,
		edit.RefusedNoChange:     extension.ErrNoChange,
		edit.RefusedUnanswered:   extension.ErrUnanswered,
	}[refusal.Kind]
	if refusal.Kind.ByCluster() {
		as = extension.ErrRefused
	}
	if as == nil {
		return err
	}
	// The API server's 400 is the cluster's word, not the console's.
	if apierrors.IsBadRequest(err) {
		as = extension.ErrRefused
	}
	return &resourceError{as: as, text: refusal.Reason}
}
