package extension

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"
)

// ToolPurpose says what a tool container is added for, and so what it may do:
// the capabilities it is given and the memory it may take. The purposes are a
// closed list, on purpose: a page asks for one of them, never for a
// capability by name.
type ToolPurpose string

const (
	// ToolsProc reads /proc of the target's processes: no capability, the
	// target's own user.
	ToolsProc ToolPurpose = "proc"
	// ToolsJVM reads a JVM through its own files and its attach socket: no
	// capability, the target's own user and group, which HotSpot's attach
	// requires.
	ToolsJVM ToolPurpose = "jvm"
	// ToolsPython reads a Python interpreter's memory from outside, with
	// py-spy: CAP_SYS_PTRACE, the only purpose given a capability, as root
	// (uid and gid 0) whatever the target runs as, since a non-root process
	// loses the capability at exec. Pod Security's baseline and restricted
	// levels refuse it.
	ToolsPython ToolPurpose = "python"
)

// ToolBudget is what one purpose may take of the pod it is added to.
//
// **An ephemeral container cannot carry resources**, and it runs in the pod's
// cgroup, so what it takes is taken from the workload's own limit. So the
// budget is held twice: Memory is the headroom the pod must have left before a
// container is added (with ToolMargin on top), and VirtualKiB is the `ulimit -v`
// every command run in it is held to (ToolContainer.Command).
type ToolBudget struct {
	// Memory is the resident memory the purpose's tools are expected to need,
	// in bytes.
	Memory int64
	// VirtualKiB is the address space each command may map, in KiB.
	VirtualKiB int64
	// Capabilities are the Linux capabilities added, every other one dropped.
	Capabilities []string
}

// ToolBudgets is each purpose's budget.
var ToolBudgets = map[ToolPurpose]ToolBudget{
	ToolsProc:   {Memory: 16 << 20, VirtualKiB: 64 << 10},
	ToolsJVM:    {Memory: 32 << 20, VirtualKiB: 128 << 10},
	ToolsPython: {Memory: 64 << 20, VirtualKiB: 512 << 10, Capabilities: []string{"SYS_PTRACE"}},
}

// ToolMargin is the headroom kept on top of a purpose's budget, so the tools
// never take a pod to its limit.
const ToolMargin = 32 << 20

const (
	// MaxToolLife is the longest a tool container lives: it runs `sleep`, and
	// stops by itself when that ends.
	MaxToolLife = 15 * time.Minute
	// DefaultToolLife is a tool container's life when ToolQuery.Life is zero.
	DefaultToolLife = 5 * time.Minute
	// MinToolReuse is the life a running tool container must still have to be
	// reused rather than a new one added.
	MinToolReuse = time.Minute
)

// ToolQuery asks for a tool container next to one container of one pod.
type ToolQuery struct {
	Namespace string
	Pod       string
	// Target is the container whose processes the tool container sees.
	// Required: a tool container that sees nothing reads nothing.
	Target  string
	Purpose ToolPurpose
	// Image is the tools image, **pinned by digest** (`name@sha256:<64 hex>`):
	// anything else is refused, so what runs next to a workload is exactly
	// the image that was checked.
	Image string
	// Life bounds the container: zero is DefaultToolLife, above MaxToolLife is
	// refused.
	Life time.Duration
	// Left is the life a running tool container must still have to be
	// reused for this query: a command that runs for a minute needs more than
	// MinToolReuse. Zero, or less than MinToolReuse, is MinToolReuse; more
	// than MaxToolLife is refused.
	Left time.Duration
	// Plan asks what would be done, and does nothing: no change to the pod,
	// no command run, no record. The answer's Planned is true; a user that
	// neither the pod's status nor its spec gives is answered unknown
	// (UserKnown false), where adding the container would ask `id`.
	Plan bool
}

// ToolContainer is a tool container that runs, or the plan of one.
type ToolContainer struct {
	// Name is the container's name, for ExecQuery.Container. Empty in a plan
	// that would add one.
	Name   string
	Image  string
	Target string
	// Reused is a container already running in the pod, with the same
	// purpose, image, target, user and security context, a life within
	// MaxToolLife, and enough of it left.
	Reused bool
	// Planned is an answer to ToolQuery.Plan: nothing was changed.
	Planned bool
	// User and Group are what it runs as: the target's own. UserKnown is
	// false only in a plan, when they are not known without running `id`;
	// such a plan does not look for a container to reuse, and announces a
	// new one where the change might reuse one.
	User      int64
	Group     int64
	UserKnown bool
	// Capabilities are the ones added; every other one is dropped.
	Capabilities []string
	// Until is when it stops by itself.
	Until time.Time
	// Headroom is the pod's memory limit less what it uses now, in bytes, and
	// HeadroomKnown false when the pod has no limit or its use could not be
	// read: then nothing was refused on it.
	Headroom      int64
	HeadroomKnown bool
	// Budget is the purpose's.
	Budget ToolBudget
	// Stays is always true and is said so a plan cannot leave it out: an
	// ephemeral container is never removed from a pod, only stopped, and the
	// pod's spec carries it until the pod is recreated.
	Stays bool
}

// Command wraps argv for ExecQuery.Command so it runs bounded: stopped after
// timeout, at the lowest priority, and held to the purpose's address space.
// The argv is passed as arguments, never pasted into the shell's text.
func (c ToolContainer) Command(timeout time.Duration, argv ...string) []string {
	seconds := int64(timeout / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	out := []string{
		"timeout", strconv.FormatInt(seconds, 10),
		"nice", "-n", "19",
		"sh", "-c", fmt.Sprintf(toolScriptFormat, c.Budget.VirtualKiB), "sh",
	}
	return append(out, argv...)
}

// toolScriptFormat is the shell text Command passes, the only one Host.Exec
// runs in a tool container.
const toolScriptFormat = `ulimit -v %d && exec "$@"`

// IsToolCommand is whether argv is one Command made for a container of that
// purpose, its address space held to the purpose's budget: Host.Exec and
// Host.ExecStream run nothing else in a tool container, so a command there is
// always bounded. It binds the doors an extension is handed, not the
// console's own terminal, where a person with pods/exec opens what their
// role lets them.
func IsToolCommand(purpose ToolPurpose, argv []string) bool {
	budget, ok := ToolBudgets[purpose]
	if !ok || len(argv) < 10 {
		return false
	}
	seconds, err := strconv.ParseInt(argv[1], 10, 64)
	return argv[0] == "timeout" && err == nil && seconds >= 1 && seconds <= int64(MaxExecStreamTimeout/time.Second) &&
		argv[2] == "nice" && argv[3] == "-n" && argv[4] == "19" && argv[5] == "sh" && argv[6] == "-c" &&
		argv[7] == fmt.Sprintf(toolScriptFormat, budget.VirtualKiB) && argv[8] == "sh"
}

var digestPinned = regexp.MustCompile(`^[a-z0-9][a-z0-9._/:-]*@sha256:[0-9a-f]{64}$`)

// PinnedImage is whether ref names an image by its digest.
func PinnedImage(ref string) bool { return digestPinned.MatchString(ref) }

var (
	// ErrToolsImage is a tools image that is not set, or not pinned by digest.
	ErrToolsImage = errors.New("the tools image is not set, or not pinned by digest")
	// ErrPodSecurity is a tool container the namespace's Pod Security level
	// refuses.
	ErrPodSecurity = errors.New("the namespace's Pod Security level refuses the tool container")
	// ErrAdmissionDenied is a tool container an admission webhook refuses.
	ErrAdmissionDenied = errors.New("an admission webhook refuses the tool container")
	// ErrToolsNotSupported is a pod that cannot take one: a cluster that
	// serves no ephemeral containers, or a static pod.
	ErrToolsNotSupported = errors.New("this pod cannot take an ephemeral container")
	// ErrUserUnknown is a target whose user could not be read, so the tool
	// container cannot run as it.
	ErrUserUnknown = errors.New("the target's user could not be read")
	// ErrRunsAsNonRoot is a root tool container (ToolsPython) refused on a pod,
	// or a target container, whose spec asks for non-root containers: the
	// console does not override what the workload declares.
	ErrRunsAsNonRoot = errors.New("the pod asks to run as non-root, and this tool runs as root")
	// ErrLowHeadroom is a pod too close to its memory limit to take the tools.
	ErrLowHeadroom = errors.New("the pod is too close to its memory limit")
	// ErrToolsNotStarted is a tool container that was added and did not run:
	// its image could not be pulled, or it ended at once.
	ErrToolsNotStarted = errors.New("the tool container did not start")
	// ErrNoSuchTarget is a pod with no container by the target's name.
	ErrNoSuchTarget = errors.New("the pod has no such container")
	// ErrToolsCommand is a command for a tool container that Command did not
	// make: Host.Exec refuses it, so nothing runs there unbounded.
	ErrToolsCommand = errors.New("a command in a tool container runs only as ToolContainer.Command wraps it")
)
