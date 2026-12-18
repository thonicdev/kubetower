package terminal

// Tool containers: the ephemeral containers extension.Host.Tools adds for an
// extension, beside a debug shell's. The PATCH, its refusals and the wait for
// the container to run are the debug container's own (debug.go), so the two
// say the same thing about the same failure; what differs is the container:
// a fixed image pinned by digest, a security context cut to the purpose, and
// `sleep` as its process, so it stops by itself.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/internal/access"
)

// ToolsContainerPrefix starts every tool container's name, then the purpose:
// `kt-tools-jvm-x7k2p`. The reuse reads both back.
const ToolsContainerPrefix = "kt-tools-"

// EphemeralAttributes is the review adding an ephemeral container needs.
func EphemeralAttributes(namespace, pod string) access.Attributes {
	return debugAttributes(namespace, pod)
}

// ExecAttributes is the review running a command in a pod needs.
func ExecAttributes(namespace, pod string) access.Attributes {
	return execAttributes(namespace, pod)
}

// ToolsPurposeOf reads a tool container's name back, `kt-tools-<purpose>-<suffix>`,
// neither part holding a `-`: the reuse and the exec guard parse it the same
// way, so a name either one would not read is neither reused nor run in.
func ToolsPurposeOf(name string) (extension.ToolPurpose, bool) {
	rest, ok := strings.CutPrefix(name, ToolsContainerPrefix)
	if !ok {
		return "", false
	}
	purpose, suffix, ok := strings.Cut(rest, "-")
	if !ok || purpose == "" || suffix == "" || strings.Contains(suffix, "-") {
		return "", false
	}
	return extension.ToolPurpose(purpose), true
}

// ToolsName is a new tool container's name for purpose.
func ToolsName(purpose extension.ToolPurpose) string {
	// debugContainerName's random suffix, under this prefix.
	suffix := debugContainerName()[len(debugContainerPrefix):]
	return ToolsContainerPrefix + string(purpose) + "-" + suffix
}

// ToolsSecurity is the security context of a tool container: user and group
// (the target's, or root for ToolsPython), every capability dropped but caps,
// no privilege escalation, the runtime's default seccomp profile, and
// runAsNonRoot true for a user that is not root, false for root - what the
// restricted Pod Security level asks of a container, as far as the purpose
// allows. Its root filesystem is read-only, so nobody who may exec into the
// pod can replace timeout, nice or sh under a running tool container: no tool
// writes there (jattach, py-spy and the scripts write only in the target's
// own /tmp, reached through /proc/<pid>/root).
func ToolsSecurity(user, group int64, caps []string) *corev1.SecurityContext {
	no, yes := false, true
	sc := &corev1.SecurityContext{
		RunAsUser:                &user,
		RunAsGroup:               &group,
		AllowPrivilegeEscalation: &no,
		ReadOnlyRootFilesystem:   &yes,
		Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}},
		SeccompProfile:           &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
	}
	for _, c := range caps {
		sc.Capabilities.Add = append(sc.Capabilities.Add, corev1.Capability(c))
	}
	// Written either way, so a pod-level runAsNonRoot does not decide it:
	// true keeps a non-root container from ever running as root, false lets
	// a root one start in a pod that asks for non-root containers.
	nonRoot := user != 0
	sc.RunAsNonRoot = &nonRoot
	return sc
}

// ToolsPatch is the strategic-merge patch adding one tool container, merged by
// name so the pod's other ephemeral containers stay. Its process is `sleep`
// for life, so it stops by itself; no stdin, no terminal.
func ToolsPatch(name, image, target string, life time.Duration, sc *corev1.SecurityContext) ([]byte, error) {
	return json.Marshal(map[string]any{
		"spec": map[string]any{"ephemeralContainers": []corev1.EphemeralContainer{ToolsContainer(name, image, target, life, sc)}},
	})
}

// ToolsContainer is the tool container ToolsPatch adds, every field the API
// server would otherwise default written out, so the pod's spec carries it
// back exactly: a running one is reused only when it is equal to this.
func ToolsContainer(name, image, target string, life time.Duration, sc *corev1.SecurityContext) corev1.EphemeralContainer {
	return corev1.EphemeralContainer{
		EphemeralContainerCommon: corev1.EphemeralContainerCommon{
			Name:                     name,
			Image:                    image,
			Command:                  []string{"sleep", strconv.FormatInt(int64(life/time.Second), 10)},
			ImagePullPolicy:          corev1.PullIfNotPresent,
			TerminationMessagePath:   corev1.TerminationMessagePathDefault,
			TerminationMessagePolicy: corev1.TerminationMessageReadFile,
			SecurityContext:          sc,
		},
		TargetContainerName: target,
	}
}

// PatchEphemeral sends the patch on the pod's `ephemeralcontainers`
// subresource. The caller holds it inside Gate.Perform.
func PatchEphemeral(ctx context.Context, clients kubernetes.Interface, namespace, pod string, body []byte) error {
	return clients.CoreV1().RESTClient().Patch(types.StrategicMergePatchType).
		Namespace(namespace).
		Resource("pods").
		Name(pod).
		SubResource("ephemeralcontainers").
		Body(body).
		Do(ctx).
		Error()
}

// ToolsRefusal classifies a PATCH that did not add the container, as the
// debug container's patchRefusal does, into the contract's sentinels. A
// refusal by the console's own review stays the *access.Refused it is (it
// answers errors.Is for extension.ErrDenied and ErrUnreviewable).
func ToolsRefusal(err error) error {
	var refused *access.Refused
	if errors.As(err, &refused) {
		return err
	}
	r := patchRefusal(err)
	r.message = toolsWords(r.message)
	switch r.code {
	case codePodSecurity:
		return fmt.Errorf("%w: %s", extension.ErrPodSecurity, r.message)
	case codeAdmissionDenied:
		return fmt.Errorf("%w: %s", extension.ErrAdmissionDenied, r.message)
	case codeNotSupportedHere:
		return fmt.Errorf("%w: %s", extension.ErrToolsNotSupported, r.message)
	case codeVerbDenied:
		return fmt.Errorf("%w: %s", extension.ErrDenied, r.message)
	}
	return errors.New(r.message)
}

// WaitTools blocks until the tool container runs, or answers why it will not,
// as the debug container's wait does.
func WaitTools(ctx context.Context, pods interface {
	Get(ctx context.Context, name string, opts metav1.GetOptions) (*corev1.Pod, error)
}, pod, container string, limit, poll time.Duration) error {
	r := waitForDebug(ctx, func(string) {}, pods, pod, container, limit, poll)
	if r != nil {
		r.message = toolsWords(r.message)
	}
	switch {
	case r == nil:
		return nil
	case r.code == codeContainerNotStarted || r.code == codeTimeout:
		return fmt.Errorf("%w: %s", extension.ErrToolsNotStarted, r.message)
	}
	return errors.New(r.message)
}

// toolsWords is a debug container's sentence, said of a tool container.
func toolsWords(message string) string {
	return strings.ReplaceAll(message, "debug container", "tool container")
}

// EphemeralStatus is the kubelet's report on one ephemeral container, or nil.
func EphemeralStatus(pod *corev1.Pod, container string) *corev1.ContainerStatus {
	return ephemeralStatus(pod, container)
}
