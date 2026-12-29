package kubeadjust

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/extras/kubeadjust/rightsizing"
)

// Apply: make the change one suggestion's command would make, through
// Host.SetResources, the console's reviewed write door. Nothing here writes.
//
// The browser never says a value. It names a suggestion by the command it was
// shown, and this reads the namespace again, as the page does, and looks for a
// suggestion of that workload with that very command: what is applied is what
// the engine recommends now, or nothing. A figure that moved, a VPA that took
// the workload over, a week still being read: none has that command any more,
// and the answer is CodeSuggestionGone - or CodeApplyNoChange, when the workload
// is read again and asks for just that (inPlace).
//
// Two steps, two routes. `resources/preview` makes the dry run and says what
// would restart; `resources` writes, and is held to the confirmation word
// (Host.ConfirmToken) and to the object the preview was made on.

const (
	// CodeNotConfirmed is a change asked for without the confirmation word.
	CodeNotConfirmed = "not_confirmed"
	// CodeBadChange is a body that names no suggestion.
	CodeBadChange = "bad_change"
	// CodeSuggestionGone is a suggestion the page no longer makes.
	CodeSuggestionGone = "suggestion_gone"
	// CodeApplyDenied is a change the cluster does not allow this person,
	// CodeApplyReadOnly one on a cluster marked read-only, and
	// CodeApplyUnreviewed one the console could not ask about.
	CodeApplyDenied     = "apply_denied"
	CodeApplyReadOnly   = "apply_read_only"
	CodeApplyUnreviewed = "apply_unreviewed"
	// CodeApplyChanged is a workload that changed since the preview.
	CodeApplyChanged = "apply_changed"
	// CodeApplyRefused is a change the cluster would not take, in its words.
	CodeApplyRefused = "apply_refused"
	// CodeApplyUnmade is one the console did not ask for, in its words, and
	// CodeApplyNoChange one that is already in place.
	CodeApplyUnmade   = "apply_unmade"
	CodeApplyNoChange = "apply_no_change"
	// CodeApplyUnanswered is a change sent with no answer back.
	CodeApplyUnanswered = "apply_unanswered"
	// CodeApplyFailed is anything else.
	CodeApplyFailed = "apply_failed"
)

// maxApplyBody bounds a body that holds one command and one pin.
const maxApplyBody = 16 << 10

// applyRequest is what the page sends to either route.
type applyRequest struct {
	// Command is the suggestion's kubectl line, as the page drew it.
	Command string `json:"command"`
	// Pin is the preview's, for the write. Sent with another preview after a
	// write, it says which object that write was for.
	Pin extension.ResourcePin `json:"pin"`
}

// moved is one field before and after, formatted.
type moved struct {
	Field string `json:"field"`
	From  string `json:"from"`
	To    string `json:"to"`
}

// applyAnswer is what either route answers.
type applyAnswer struct {
	// Changes are the request, the limit, or both, in that order.
	Changes []moved `json:"changes"`
	// Restart is extension.Restart*, and Pods how many pods it replaces.
	Restart string `json:"restart"`
	Pods    int64  `json:"pods"`
	// ManagedBy and ManagerName are what may put the old value back.
	ManagedBy   string                `json:"managedBy"`
	ManagerName string                `json:"managerName"`
	Pin         extension.ResourcePin `json:"pin"`
	Applied     bool                  `json:"applied"`
	// Limits is what the namespace's LimitRanges say of the new pods.
	Limits limitCheck `json:"limits"`
}

// applyKinds are the kinds a suggestion can be applied to, as the console's
// address spells them.
var applyKinds = map[string]string{
	"deployments": "Deployment", "statefulsets": "StatefulSet", "daemonsets": "DaemonSet",
	"cronjobs": "CronJob", "replicasets": "ReplicaSet",
}

func (k KubeAdjust) apply(h extension.Host, preview bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !preview && r.URL.Query().Get("confirm") != h.ConfirmToken(r) {
			writeProblem(w, http.StatusBadRequest, CodeNotConfirmed, "A change is applied only once it is confirmed.", nil)
			return
		}
		cluster, namespace, name := r.PathValue("cluster"), r.PathValue("namespace"), r.PathValue("name")
		kind, known := applyKinds[r.PathValue("kind")]
		if !known {
			writeProblem(w, http.StatusNotFound, CodeUnknownWorkload,
				"KubeAdjust changes no \""+r.PathValue("kind")+"\".", nil)
			return
		}
		if len(validation.IsDNS1123Label(namespace)) > 0 {
			writeProblem(w, http.StatusBadRequest, CodeBadNamespace, "\""+namespace+"\" is not a namespace name.", nil)
			return
		}
		if len(validation.IsDNS1123Subdomain(name)) > 0 {
			writeProblem(w, http.StatusBadRequest, CodeUnknownWorkload, "\""+name+"\" is not a "+kind+" name.", nil)
			return
		}
		var asked applyRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxApplyBody)).Decode(&asked); err != nil || asked.Command == "" {
			writeProblem(w, http.StatusBadRequest, CodeBadChange, "No suggestion was named.", err)
			return
		}

		read, err := k.read(r, h, cluster, namespace, "")
		if err != nil {
			writeReadFailure(w, cluster, err)
			return
		}
		change, found := suggested(read.report, kind, namespace, name, asked.Command)
		if !found {
			if preview && k.inPlace(r, h, cluster, kind, namespace, name, asked) {
				writeApplyFailure(w, cluster, extension.ErrNoChange)
				return
			}
			writeProblem(w, http.StatusConflict, CodeSuggestionGone, "This suggestion is no longer made.", nil)
			return
		}
		done, err := h.SetResources(r, cluster, extension.ResourceChange{
			Kind: change.Kind, Namespace: change.Namespace, Name: change.Name, Container: change.Container,
			Resource: change.Resource, Request: change.Request, Limit: change.Limit,
			Preview: preview, Pin: asked.Pin,
		})
		if preview && errors.Is(err, extension.ErrNoChange) && asked.Pin.UID != "" && !k.inPlace(r, h, cluster, kind, namespace, name, asked) {
			// Another object of that name: what was sent is not in it.
			writeProblem(w, http.StatusConflict, CodeSuggestionGone, "This suggestion is no longer made.", nil)
			return
		}
		if err != nil {
			writeApplyFailure(w, cluster, err)
			return
		}
		writeJSON(w, http.StatusOK, applyAnswer{
			Changes: changes(change, done), Restart: done.Restart, Pods: done.Pods,
			ManagedBy: done.ManagedBy, ManagerName: done.ManagerName, Pin: done.Pin, Applied: !preview,
			Limits: k.checkLimits(r, h, cluster, done.Pin.UID, change),
		})
	})
}

// suggested is the change of the one suggestion of this workload drawn with
// this command. It asks toRow for the command, so what the page withholds - a
// figure whose week is still being read - is withheld here too.
func suggested(report rightsizing.Report, kind, namespace, name, command string) (rightsizing.Change, bool) {
	pending := report.Window == WindowPending
	for _, reading := range report.Readings {
		if reading.Kind != kind || reading.Namespace != namespace || reading.Name != name {
			continue
		}
		for _, s := range reading.Suggestions {
			if toRow(s, pending).Kubectl == command {
				return rightsizing.ToChange(s)
			}
		}
	}
	return rightsizing.Change{}, false
}

// applyTemplates are where each kind is listed and where its pod spec is.
var applyTemplates = map[string]struct {
	gvr  schema.GroupVersionResource
	path []string
}{
	"Deployment":  {workloadKinds["deployments"].gvr, []string{"spec", "template", "spec"}},
	"StatefulSet": {workloadKinds["statefulsets"].gvr, []string{"spec", "template", "spec"}},
	"DaemonSet":   {workloadKinds["daemonsets"].gvr, []string{"spec", "template", "spec"}},
	"ReplicaSet":  {replicaSetsGVR, []string{"spec", "template", "spec"}},
	"CronJob":     {workloadKinds["cronjobs"].gvr, []string{"spec", "jobTemplate", "spec", "template", "spec"}},
}

// inPlace reports whether the object a write was sent for asks, now, for what
// that write asked: the same uid, the same container, the same values, read
// from the object itself. That the suggestion is gone proves nothing, and a
// workload that could not be read is not in place.
func (k KubeAdjust) inPlace(r *http.Request, h extension.Host, cluster, kind, namespace, name string, asked applyRequest) bool {
	if asked.Pin.UID == "" {
		return false
	}
	at := applyTemplates[kind]
	// With a limit, so it is not read from the API server's watch cache: a
	// change just made may not be there yet.
	page, err := h.List(r, cluster, extension.ListQuery{GVR: at.gvr, Namespace: namespace,
		FieldSelector: "metadata.name=" + name, Limit: 1})
	if err != nil {
		return false
	}
	for i := range page.Items {
		item := &page.Items[i]
		if item.GetName() != name || item.GetNamespace() != namespace || string(item.GetUID()) != asked.Pin.UID {
			continue
		}
		raw, _, _ := unstructured.NestedMap(item.Object, at.path...)
		var spec corev1.PodSpec
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(raw, &spec); err != nil {
			return false
		}
		for _, c := range spec.InitContainers {
			// The sidecars alone, as the write takes them.
			if c.RestartPolicy != nil && *c.RestartPolicy == corev1.ContainerRestartPolicyAlways {
				spec.Containers = append(spec.Containers, c)
			}
		}
		return slices.ContainsFunc(spec.Containers, func(c corev1.Container) bool {
			return rightsizing.Made(kind, namespace, name, c, asked.Command)
		})
	}
	return false
}

// changes are the fields a change moves, formatted as the page formats them.
func changes(c rightsizing.Change, was extension.ResourceOutcome) []moved {
	format := func(quantity string) string {
		if quantity == "" {
			return "none"
		}
		q, err := resource.ParseQuantity(quantity)
		if err != nil {
			return quantity
		}
		if c.Resource == "cpu" {
			return rightsizing.FormatCPU(q.MilliValue())
		}
		return rightsizing.FormatMemory(q.Value())
	}
	out := []moved{}
	if c.Request != "" {
		out = append(out, moved{Field: "request", From: format(was.Request), To: format(c.Request)})
	}
	if c.Limit != "" {
		out = append(out, moved{Field: "limit", From: format(was.Limit), To: format(c.Limit)})
	}
	return out
}

// because is one sentence out of what happened and its cause.
func because(what string, err error) string {
	return what + ": " + rightsizing.ShortError(err)
}

// writeApplyFailure answers a change that was not made, or that may not have
// been. In one sentence each: the dialog's title already says which it is.
func writeApplyFailure(w http.ResponseWriter, cluster string, err error) {
	switch {
	case ends(err):
		writeReadFailure(w, cluster, err)
	case errors.Is(err, extension.ErrReadOnly):
		writeProblem(w, http.StatusForbidden, CodeApplyReadOnly, "This cluster is marked read-only.", nil)
	case errors.Is(err, extension.ErrDenied):
		writeProblem(w, http.StatusForbidden, CodeApplyDenied, because("The cluster does not allow you to change this workload", err), nil)
	case errors.Is(err, extension.ErrUnreviewable):
		writeProblem(w, http.StatusServiceUnavailable, CodeApplyUnreviewed, because("The console could not check whether you may change this workload", err), nil)
	case errors.Is(err, extension.ErrChanged):
		writeProblem(w, http.StatusConflict, CodeApplyChanged, "The workload changed in the meantime.", nil)
	case errors.Is(err, extension.ErrRefused):
		writeProblem(w, http.StatusUnprocessableEntity, CodeApplyRefused, err.Error(), nil)
	case errors.Is(err, extension.ErrUnmade):
		writeProblem(w, http.StatusUnprocessableEntity, CodeApplyUnmade, err.Error(), nil)
	case errors.Is(err, extension.ErrNoChange):
		writeProblem(w, http.StatusConflict, CodeApplyNoChange, "Nothing to change", nil)
	case errors.Is(err, extension.ErrUnanswered):
		writeProblem(w, http.StatusBadGateway, CodeApplyUnanswered, "No answer came back: the change may have been made.", nil)
	default:
		writeProblem(w, http.StatusBadGateway, CodeApplyFailed, because("The change could not be made", err), nil)
	}
}
