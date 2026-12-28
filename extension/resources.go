package extension

import "errors"

// ErrRefused: the cluster would not take a change - a LimitRange, a quota, an
// admission webhook, or a value it does not accept. The error's text is the
// cluster's own sentence. Nothing changed.
var ErrRefused = errors.New("the cluster refused the change")

// ErrUnmade: the console did not ask for a change it cannot make - a
// ReplicaSet its Deployment runs, a container the template does not have, a
// workload that is gone. The error's text says which. Nothing changed.
var ErrUnmade = errors.New("the change was not made")

// ErrNoChange: the container already asks for these values. Also what a change
// sent and not answered turns out to be, once it was made.
var ErrNoChange = errors.New("nothing to change")

// ErrUnanswered: a change was sent and no answer came back, so whether it
// happened is not known. Never to be sent again without reading the object.
var ErrUnanswered = errors.New("the change was sent and not answered")

// ResourceChange is what SetResources is asked: one resource of one container
// of one workload.
type ResourceChange struct {
	// Kind is Deployment, StatefulSet, DaemonSet, ReplicaSet or CronJob.
	Kind      string
	Namespace string
	Name      string
	Container string
	// Resource is "cpu", "memory" or "ephemeral-storage".
	Resource string
	// Request and Limit are quantities ("250m", "1536Mi"). An empty one is
	// left as it is; at least one is set.
	Request string
	Limit   string
	// Preview makes the dry run and nothing else.
	Preview bool
	// Pin is what the preview answered. Required without Preview.
	Pin ResourcePin
}

// ResourcePin is the object a preview was made on.
type ResourcePin struct {
	UID   string `json:"uid"`
	Value string `json:"value"`
}

// The ways a workload takes the new values, for ResourceOutcome.Restart.
const (
	RestartRolling  = "rolling"
	RestartRecreate = "recreate"
	RestartOnDelete = "on-delete"
	RestartNextRun  = "next-run"
	RestartPaused   = "paused"
	RestartNone     = "none"
)

// ResourceOutcome is what SetResources found, and did unless it previewed.
type ResourceOutcome struct {
	// Request and Limit are what the container asked for before, "" where it
	// had none.
	Request string
	Limit   string
	// Restart is one of the constants above, and Pods how many pods it
	// replaces.
	Restart string
	Pods    int64
	// ManagedBy is what may put the old value back, by kind and name: an Argo
	// CD application, a Helm release, or the object that owns the workload.
	// Both empty when nothing says so.
	ManagedBy   string
	ManagerName string
	Pin         ResourcePin
}
