package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/metrics"
	"github.com/thonicdev/kubetower/internal/terminal"
)

// toolsWait bounds the wait for a tool container to run: usually an image
// pull on a node that has not seen the tools image yet. toolsPoll is how often
// the pod is read meanwhile. Variables so a test need not wait.
var (
	toolsWait = 2 * time.Minute
	toolsPoll = 500 * time.Millisecond
)

// toolsUserTimeout bounds the `id` run in the target when its spec does not
// say which user it runs as.
const toolsUserTimeout = 10 * time.Second

// Tools adds a tool container, or reuses one, in the order the debug shell
// adds its container: checked, refused on a read-only cluster, both reviews
// asked, the pod read, then the change made through Gate.Perform and the
// container waited for. A plan stops before the change.
func (h host) Tools(r *http.Request, name string, q extension.ToolQuery) (extension.ToolContainer, error) {
	if h.ext == "" {
		return extension.ToolContainer{}, errors.New("Tools is answered only to a mounted extension, so the record can " +
			"name who asked; this door was handed to none")
	}
	if mcpSession(r.Context()) {
		return extension.ToolContainer{}, errMCPExec
	}
	life, budget, err := toolsQueryProblems(q)
	if err != nil {
		return extension.ToolContainer{}, err
	}
	client, err := h.client(r, name)
	if err != nil {
		return extension.ToolContainer{}, err
	}
	patch := terminal.EphemeralAttributes(q.Namespace, q.Pod)
	ctx := access.WithNote(r.Context(), access.Note{Extension: h.ext, Image: q.Image, Target: q.Target})
	// A plan writes no record: it is refused as the act would be, silently.
	if q.Plan && h.s.readOnly != nil && h.s.readOnly(client.Context) {
		return extension.ToolContainer{}, fmt.Errorf("%w: %s is marked read-only in KT_READONLY_CLUSTERS; adding a tool "+
			"container to a pod is refused there", extension.ErrReadOnly, client.Context)
	}
	if err := h.refuseReadOnly(ctx, client.Context, audit.Write, patch, "adding a tool container to a pod"); err != nil {
		return extension.ToolContainer{}, err
	}

	// Both questions before anything is read or changed, refused at the first
	// no with its record, as the debug shell asks them: the change, and the
	// exec every use of the container is.
	for _, step := range []struct {
		act   string
		attrs access.Attributes
	}{
		{audit.Write, patch},
		{audit.Exec, terminal.ExecAttributes(q.Namespace, q.Pod)},
	} {
		answer := h.s.gate.Review(ctx, client.Context, step.attrs)
		if answer.Allowed() || h.s.gate.LetsThrough(answer) {
			continue
		}
		if !q.Plan {
			pending, _ := h.s.gate.Begin(ctx, h.s.gate.Record(ctx, step.act, client.Context, step.attrs, answer.Decision))
			h.s.gate.End(ctx, pending, audit.Refused, "")
		}
		return extension.ToolContainer{}, &access.Refused{Cluster: client.Context, Attributes: step.attrs, Answer: answer}
	}

	// The pod is read as the person may read it: the reviews above are of a
	// change and an exec, and neither one lets the pod's spec be shown.
	var pod *corev1.Pod
	_, err = h.s.gate.Read(ctx, client.Context, access.Attributes{Verb: "get", Version: "v1", Resource: "pods",
		Namespace: q.Namespace, Name: q.Pod}, func(ctx context.Context) error {
		var err error
		pod, err = client.Clients.CoreV1().Pods(q.Namespace).Get(ctx, q.Pod, metav1.GetOptions{})
		return err
	})
	var refused *access.Refused
	switch {
	case errors.As(err, &refused):
		return extension.ToolContainer{}, err
	case apierrors.IsNotFound(err):
		return extension.ToolContainer{}, fmt.Errorf("there is no pod %s in namespace %s", q.Pod, q.Namespace)
	case err != nil:
		return extension.ToolContainer{}, fmt.Errorf("the pod %s/%s could not be read: %w", q.Namespace, q.Pod, err)
	}
	target := specContainer(pod, q.Target)
	if target == nil {
		return extension.ToolContainer{}, fmt.Errorf("%w: pod %s has no container named %s", extension.ErrNoSuchTarget, q.Pod, q.Target)
	}

	// A static pod's mirror cannot take an ephemeral container: the API
	// server refuses the patch, and the kubelet would never run it.
	if _, mirror := pod.Annotations[corev1.MirrorPodAnnotationKey]; mirror {
		return extension.ToolContainer{}, fmt.Errorf("%w: %s is a static pod", extension.ErrToolsNotSupported, q.Pod)
	}

	user, group, known, err := toolsRoot(q.Purpose)
	if known && user == 0 && asksNonRoot(pod, target) {
		return extension.ToolContainer{}, fmt.Errorf("%w: %s/%s sets runAsNonRoot", extension.ErrRunsAsNonRoot, q.Pod, q.Target)
	}
	if !known {
		user, group, known, err = h.toolsUser(r, name, q, pod, target)
	}
	if err != nil {
		return extension.ToolContainer{}, err
	}
	out := extension.ToolContainer{
		Image: q.Image, Target: q.Target, User: user, Group: group, UserKnown: known,
		Capabilities: budget.Capabilities, Budget: budget, Stays: true,
	}
	if known {
		if reused, until := reusableTools(pod, q, terminal.ToolsSecurity(user, group, budget.Capabilities), time.Now()); reused != "" {
			out.Name, out.Reused, out.Until, out.Planned = reused, true, until, q.Plan
			return out, nil
		}
	}

	out.Headroom, out.HeadroomKnown = h.podHeadroom(ctx, client.Context, pod)
	if out.HeadroomKnown && out.Headroom < budget.Memory+extension.ToolMargin {
		return out, fmt.Errorf("%w: %d MiB left under its limit, the tools need %d MiB and keep %d MiB spare",
			extension.ErrLowHeadroom, out.Headroom>>20, budget.Memory>>20, extension.ToolMargin>>20)
	}
	out.Until = time.Now().Add(life)
	if q.Plan {
		out.Planned = true
		return out, nil
	}

	container := terminal.ToolsName(q.Purpose)
	body, err := terminal.ToolsPatch(container, q.Image, q.Target, life,
		terminal.ToolsSecurity(user, group, budget.Capabilities))
	if err != nil {
		return extension.ToolContainer{}, err
	}
	noted := access.WithNote(ctx, access.Note{Extension: h.ext, Image: q.Image, Target: q.Target, Container: container})
	_, err = h.s.gate.Perform(noted, client.Context, patch, func(ctx context.Context) error {
		return terminal.PatchEphemeral(ctx, client.Clients, q.Namespace, q.Pod, body)
	})
	if err != nil {
		return extension.ToolContainer{}, terminal.ToolsRefusal(err)
	}
	if err := terminal.WaitTools(ctx, client.Clients.CoreV1().Pods(q.Namespace), q.Pod, container, toolsWait, toolsPoll); err != nil {
		return extension.ToolContainer{}, err
	}
	out.Name = container
	return out, nil
}

// toolsQueryProblems refuses a query before anything is reviewed, and answers
// its life and its purpose's budget.
func toolsQueryProblems(q extension.ToolQuery) (time.Duration, extension.ToolBudget, error) {
	for _, part := range []struct{ what, value string }{
		{"namespace", q.Namespace}, {"pod", q.Pod}, {"target container", q.Target},
	} {
		if part.value == "" {
			return 0, extension.ToolBudget{}, fmt.Errorf("a tool container is added next to one container of one pod; the %s is missing", part.what)
		}
	}
	if problems := validation.IsDNS1123Label(q.Namespace); len(problems) > 0 {
		return 0, extension.ToolBudget{}, fmt.Errorf("the namespace %q is not one: %s", q.Namespace, strings.Join(problems, "; "))
	}
	if problems := validation.IsDNS1123Subdomain(q.Pod); len(problems) > 0 {
		return 0, extension.ToolBudget{}, fmt.Errorf("the pod name %q is not one: %s", q.Pod, strings.Join(problems, "; "))
	}
	if problems := validation.IsDNS1123Label(q.Target); len(problems) > 0 {
		return 0, extension.ToolBudget{}, fmt.Errorf("the container name %q is not one: %s", q.Target, strings.Join(problems, "; "))
	}
	budget, ok := extension.ToolBudgets[q.Purpose]
	if !ok {
		return 0, extension.ToolBudget{}, fmt.Errorf("%q is not a tool container's purpose", q.Purpose)
	}
	if !extension.PinnedImage(q.Image) {
		return 0, extension.ToolBudget{}, fmt.Errorf("%w: %q", extension.ErrToolsImage, q.Image)
	}
	life := q.Life
	switch {
	case q.Left < 0 || q.Left > extension.MaxToolLife:
		return 0, extension.ToolBudget{}, fmt.Errorf("a tool container is reused with 0 to %s left; asked for %s",
			extension.MaxToolLife, q.Left)
	case q.Life < 0:
		return 0, extension.ToolBudget{}, fmt.Errorf("a tool container's life is not negative; asked for %s", q.Life)
	case q.Life == 0:
		life = extension.DefaultToolLife
	case q.Life > extension.MaxToolLife:
		return 0, extension.ToolBudget{}, fmt.Errorf("a tool container lives at most %s; asked for %s", extension.MaxToolLife, q.Life)
	case q.Life < extension.MinToolReuse:
		return 0, extension.ToolBudget{}, fmt.Errorf("a tool container lives at least %s; asked for %s", extension.MinToolReuse, q.Life)
	}
	life = life.Truncate(time.Second)
	if q.Left > life {
		return 0, extension.ToolBudget{}, fmt.Errorf("a tool container living %s never has %s left", life, q.Left)
	}
	return life, budget, nil
}

// specContainer is the pod's container by that name, or nil. Containers only:
// an init container has ended by the time anything reads it.
func specContainer(pod *corev1.Pod, name string) *corev1.Container {
	for i := range pod.Spec.Containers {
		if pod.Spec.Containers[i].Name == name {
			return &pod.Spec.Containers[i]
		}
	}
	return nil
}

// toolsUser is the user and group the target runs as: what the kubelet
// reports its first process runs as (status.containerStatuses[].user, from
// Kubernetes 1.33), then its own security context, then the pod's, then what
// `id` says in the target (an exec, reviewed and recorded as any) - never in
// a plan, which answers known false instead. The group is never guessed:
// HotSpot's attach compares it, and a container run as another group than
// the target's reads less of /proc than it should. One that cannot be read is
// ErrUserUnknown.
func (h host) toolsUser(r *http.Request, name string, q extension.ToolQuery, pod *corev1.Pod, c *corev1.Container) (int64, int64, bool, error) {
	for _, st := range pod.Status.ContainerStatuses {
		if st.Name == c.Name && st.User != nil && st.User.Linux != nil {
			return st.User.Linux.UID, st.User.Linux.GID, true, nil
		}
	}
	var user, group *int64
	if sc := pod.Spec.SecurityContext; sc != nil {
		user, group = sc.RunAsUser, sc.RunAsGroup
	}
	if sc := c.SecurityContext; sc != nil {
		if sc.RunAsUser != nil {
			user = sc.RunAsUser
		}
		if sc.RunAsGroup != nil {
			group = sc.RunAsGroup
		}
	}
	ask := func(flag string) (*int64, error) {
		res, err := h.Exec(r, name, extension.ExecQuery{
			Namespace: q.Namespace, Pod: q.Pod, Container: q.Target,
			Command: []string{"id", flag}, Timeout: toolsUserTimeout,
		})
		if err != nil {
			if errors.Is(err, extension.ErrDenied) || errors.Is(err, extension.ErrUnreviewable) {
				return nil, err
			}
			return nil, fmt.Errorf("%w: `id %s` in %s: %w", extension.ErrUserUnknown, flag, q.Target, err)
		}
		v, ok := parseID(res)
		if !ok {
			return nil, fmt.Errorf("%w: `id %s` in %s answered %q", extension.ErrUserUnknown, flag, q.Target,
				strings.TrimSpace(string(res.Stdout)))
		}
		return &v, nil
	}
	if (user == nil || group == nil) && q.Plan {
		return 0, 0, false, nil
	}
	var err error
	if user == nil {
		if user, err = ask("-u"); err != nil {
			return 0, 0, false, err
		}
	}
	if group == nil {
		if group, err = ask("-g"); err != nil {
			return 0, 0, false, err
		}
	}
	return *user, *group, true, nil
}

// toolsRoot is the user a purpose runs as whatever the target's: ToolsPython
// runs as root. Kubernetes gives a container no ambient capabilities, and
// file capabilities do nothing under no_new_privs, so a non-root process
// loses SYS_PTRACE at exec; with the node's kernel.yama.ptrace_scope at 1,
// the default on most distributions, py-spy is then refused even on a target
// of its own uid. Root keeps the one capability it is given and nothing
// else. Known false for every other purpose, which runs as the target.
func toolsRoot(purpose extension.ToolPurpose) (int64, int64, bool, error) {
	return 0, 0, purpose == extension.ToolsPython, nil
}

// asksNonRoot is whether the pod's or the target container's spec sets
// runAsNonRoot: true. The container's own value decides where it has one, as
// the kubelet reads them.
func asksNonRoot(pod *corev1.Pod, c *corev1.Container) bool {
	if c.SecurityContext != nil && c.SecurityContext.RunAsNonRoot != nil {
		return *c.SecurityContext.RunAsNonRoot
	}
	return pod.Spec.SecurityContext != nil && pod.Spec.SecurityContext.RunAsNonRoot != nil &&
		*pod.Spec.SecurityContext.RunAsNonRoot
}

// parseID reads what `id -u` or `id -g` printed: one number, not negative,
// from a command that exited 0.
func parseID(res extension.ExecResult) (int64, bool) {
	v, err := strconv.ParseInt(strings.TrimSpace(string(res.Stdout)), 10, 64)
	return v, res.ExitCode == 0 && err == nil && v >= 0
}

// reusableTools is a tool container already running in the pod that is, to
// the last field, the one this console would add for the query (its name and
// its life aside), with a life within MaxToolLife and at least MinToolReuse
// of it left, and when it stops; "" when there is none. Any difference - an
// environment variable, a mount, a working directory, a context a webhook
// changed - and it is not reused: another is added, under another name.
func reusableTools(pod *corev1.Pod, q extension.ToolQuery, want *corev1.SecurityContext, now time.Time) (string, time.Time) {
	for _, c := range pod.Spec.EphemeralContainers {
		if purpose, ok := terminal.ToolsPurposeOf(c.Name); !ok || purpose != q.Purpose || len(c.Command) != 2 {
			continue
		}
		seconds, err := strconv.ParseInt(c.Command[1], 10, 64)
		if err != nil || seconds < 1 || seconds > int64(extension.MaxToolLife/time.Second) {
			continue
		}
		own := terminal.ToolsContainer(c.Name, q.Image, q.Target, time.Duration(seconds)*time.Second, want)
		if !apiequality.Semantic.DeepEqual(c, own) {
			continue
		}
		status := terminal.EphemeralStatus(pod, c.Name)
		if status == nil || status.State.Running == nil {
			continue
		}
		until := status.State.Running.StartedAt.Add(time.Duration(seconds) * time.Second)
		if until.Sub(now) >= max(q.Left, extension.MinToolReuse) {
			return c.Name, until
		}
	}
	return "", time.Time{}
}

// podHeadroom is the pod's memory limit less what its containers use now, from
// metrics-server. Unknown when a container has no memory limit (the pod then
// has none), when there is no metrics layer, or when its answer has no figure
// for one of the pod's containers.
func (h host) podHeadroom(ctx context.Context, cluster string, pod *corev1.Pod) (int64, bool) {
	var limit int64
	for _, c := range pod.Spec.Containers {
		q, ok := c.Resources.Limits[corev1.ResourceMemory]
		if !ok {
			return 0, false
		}
		limit += q.Value()
	}
	if h.s.usage == nil {
		return 0, false
	}
	figures, err := h.s.usage.ContainerUsage(ctx, cluster, pod.Namespace)
	if err != nil {
		return 0, false
	}
	var used int64
	for _, c := range pod.Spec.Containers {
		u, ok := figures[metrics.ContainerKey(pod.Namespace, pod.Name, c.Name)]
		if !ok {
			return 0, false
		}
		used += u.MemoryBytes
	}
	return limit - used, true
}
