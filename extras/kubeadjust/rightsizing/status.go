package rightsizing

import (
	"fmt"
	"strings"

	corev1 "k8s.io/api/core/v1"
	apiresource "k8s.io/apimachinery/pkg/api/resource"
)

// Status is how a single resource bar should read: the same four words a
// Suggestion uses, plus one for "nothing measured this".
//
// StatusNone is not a shade of healthy: what nothing measured is not zero.
type Status string

const (
	StatusDanger   Status = "danger"
	StatusWarning  Status = "warning"
	StatusOverkill Status = "overkill"
	StatusHealthy  Status = "healthy"
	StatusNone     Status = "none"
)

// ResourceStatus colors one container's CPU or memory bar with the same
// functions the findings use (targets.go), so the bar and its row cannot
// disagree: the P95 against the limit (CPU never past a warning, it is a
// throttle), the P95 against the request both ways, and the request's own
// target for over-provisioned.
//
// It does not see refusals: a container whose reduction was withheld keeps the
// color its numbers have, and the card says why there is no row.
func ResourceStatus(r ResourceReading, isCPU bool) Status {
	if !r.Measured {
		return StatusNone
	}
	st := usage{hasHistory: r.Windowed, p95: float64(r.P95), max: float64(r.Peak), mean: float64(r.Mean)}
	if kind, ok := limitPressure(st.p95, r.Limit, isCPU); ok {
		return Status(kind)
	}
	if kind, ok := requestPressure(st.p95, r.Request, isCPU); ok {
		return Status(kind)
	}
	// A measured zero is not an absence: using nothing of a request is
	// over-provisioning, even with no number to suggest.
	if r.Request > 0 && (st.p95 == 0 || requestOversized(st, r.Request, isCPU)) {
		return StatusOverkill
	}
	if r.Mean == 0 && r.Peak == 0 {
		// Measured at zero with nothing to judge it against: none, not
		// healthy.
		return StatusNone
	}
	return StatusHealthy
}

// StorageStatus colors a volume bar.
//
// A volume with no limit is a warning once it holds a gigabyte, the findings'
// line (ephemeralWorthALimit): with no ceiling it can fill the node's disk and
// evict every pod on it. Below that it is healthy.
func StorageStatus(usage, capacity int64, hasUsage, hasLimit bool) Status {
	if !hasUsage || usage == 0 {
		return StatusNone
	}
	if !hasLimit {
		if usage >= ephemeralWorthALimit {
			return StatusWarning
		}
		return StatusHealthy
	}
	if capacity == 0 {
		return StatusNone
	}
	pct := float64(usage) / float64(capacity)
	switch {
	case pct >= 0.90:
		return StatusDanger
	case pct >= 0.75:
		return StatusWarning
	default:
		return StatusHealthy
	}
}

// kubectlTarget maps a workload kind onto what `kubectl set resources` can
// address, and refuses the ones it cannot.
//
// A CronJob is addressed: `set resources` reaches spec.jobTemplate's pod
// template. A Job is refused, its pod template being immutable, and a bare Pod
// has no template.
func kubectlTarget(kind, name string) (string, bool) {
	switch kind {
	case "Deployment":
		return "deployment/" + name, true
	case "StatefulSet":
		return "statefulset/" + name, true
	case "DaemonSet":
		return "daemonset/" + name, true
	case "CronJob":
		return "cronjob/" + name, true
	case "ReplicaSet":
		return "replicaset/" + name, true
	default:
		return "", false
	}
}

// Change is a suggestion as the one edit it is: a request, a limit, or both, of
// one resource of one container. Both the command a person copies and the
// change the page applies are made from it, so they cannot differ.
type Change struct {
	Kind      string
	Namespace string
	Name      string
	Container string
	// Resource is Kubernetes' name: "cpu", "memory" or "ephemeral-storage".
	Resource string
	// Request and Limit are quantities as kubectl takes them, "" where the
	// change leaves one alone.
	Request string
	Limit   string
}

// ToChange is the edit that would apply a suggestion, or reports that there is
// none.
//
// There is none for "Migrate to larger node", a PVC or an emptyDir, or a Job's
// or bare Pod's template (see kubectlTarget).
func ToChange(s Suggestion) (Change, bool) {
	if s.Action == "Migrate to larger node" {
		return Change{}, false
	}
	// No value, no change: a suggestion withheld for insufficient data names
	// none, and `cpu=0m` is a patch, not advice.
	if s.SuggestedRaw <= 0 {
		return Change{}, false
	}

	var resource string
	switch {
	case strings.HasPrefix(s.Resource, "CPU"):
		resource = "cpu"
	case strings.HasPrefix(s.Resource, "Memory"):
		resource = "memory"
	case strings.HasPrefix(s.Resource, "Ephemeral"):
		resource = "ephemeral-storage"
	default:
		return Change{}, false
	}
	if _, ok := kubectlTarget(s.WorkloadKind, s.Workload); !ok {
		return Change{}, false
	}

	isCPU := resource == "cpu"
	value := fmtKubectl(s.SuggestedRaw, isCPU)
	out := Change{Kind: s.WorkloadKind, Namespace: s.Namespace, Name: s.Workload,
		Container: s.Container, Resource: resource}

	switch {
	case s.AppliesToBoth:
		// A Guaranteed pod must keep request equal to limit, so both are
		// written together — the same pairing the suggestion itself carries.
		out.Request, out.Limit = value, value
	case s.PairedRequestRaw > 0:
		// A limit that carries a request moved in the same change: a
		// reduction folded into a new or reduced limit set under the current
		// request (foldRequest), or an increase riding on an OOM row.
		out.Request, out.Limit = fmtKubectl(s.PairedRequestRaw, isCPU), value
	case s.PairedLimitRaw > 0:
		// A request raised past the limit carries the limit in the same
		// change, or the API server refuses the request.
		out.Request, out.Limit = value, fmtKubectl(s.PairedLimitRaw, isCPU)
	case strings.Contains(strings.ToLower(s.Action), "request"):
		out.Request = value
	default:
		out.Limit = value
	}
	return out, true
}

// ToKubectlCmd renders a suggestion's change (ToChange) as the command that
// would apply it, or reports that there is none.
func ToKubectlCmd(s Suggestion) (string, bool) {
	change, ok := ToChange(s)
	if !ok {
		return "", false
	}
	return change.Command(), true
}

// Command is the kubectl line that makes this change.
func (c Change) Command() string {
	target, _ := kubectlTarget(c.Kind, c.Name)
	flags := ""
	if c.Request != "" {
		flags += " --requests=" + c.Resource + "=" + c.Request
	}
	if c.Limit != "" {
		flags += " --limits=" + c.Resource + "=" + c.Limit
	}
	return fmt.Sprintf("kubectl set resources %s -c %s%s -n %s", target, c.Container, flags, c.Namespace)
}

// Made reports whether command is a change of this container that is already
// made: the line that would ask for exactly the request, the limit, or both, it
// has. The command is compared whole, never read for a value.
func Made(kind, namespace, name string, container corev1.Container, command string) bool {
	for _, resource := range []string{"cpu", "memory", "ephemeral-storage"} {
		have := func(list corev1.ResourceList) string {
			q, stated := list[corev1.ResourceName(resource)]
			if !stated || q.Sign() <= 0 {
				return ""
			}
			raw := q.Value()
			if resource == "cpu" {
				raw = q.MilliValue()
			}
			// Value and MilliValue round up: a value they moved is another one.
			text := fmtKubectl(raw, resource == "cpu")
			if parsed, err := apiresource.ParseQuantity(text); err != nil || parsed.Cmp(q) != 0 {
				return ""
			}
			return text
		}
		request, limit := have(container.Resources.Requests), have(container.Resources.Limits)
		for _, pair := range [][2]string{{request, ""}, {"", limit}, {request, limit}} {
			c := Change{Kind: kind, Namespace: namespace, Name: name, Container: container.Name,
				Resource: resource, Request: pair[0], Limit: pair[1]}
			if (c.Request != "" || c.Limit != "") && c.Command() == command {
				return true
			}
		}
	}
	return false
}
