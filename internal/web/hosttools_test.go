package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/metrics"
	"github.com/thonicdev/kubetower/internal/terminal"
)

// Host.Tools adds an ephemeral container from a pinned image next to a pod's
// container, or reuses one: refused on a read-only cluster, reviewed twice for
// the person, the pod read, the user taken from the spec or `id`, the memory
// headroom held, then one PATCH and a wait. Driven against toolsAPI, a fake
// API server holding one pod that answers the PATCH as the API server would
// and runs the container at once (or refuses it as configured).

const toolsExt = "runtime"

var toolsImage = "ghcr.io/thonicdev/kubetower-tools@sha256:" + strings.Repeat("ab", 32)

type toolsAPI struct {
	mu      sync.Mutex
	pod     corev1.Pod
	patches []string
	// refuse answers the PATCH with this status and message instead.
	refuse      int
	refuseWords string
	// ends makes an added container end at once instead of running.
	ends bool
}

func (a *toolsAPI) patched() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.patches...)
}

func (a *toolsAPI) start(t *testing.T) string {
	t.Helper()
	write := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	podPath := "/api/v1/namespaces/shop/pods/api-1"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		switch {
		case r.URL.Path == "/api":
			write(w, map[string]any{"kind": "APIVersions", "versions": []string{"v1"}})
		case r.URL.Path == "/apis":
			write(w, map[string]any{"kind": "APIGroupList", "apiVersion": "v1", "groups": []any{}})
		case r.URL.Path == podPath && r.Method == http.MethodGet:
			write(w, a.pod)
		case r.URL.Path == podPath+"/ephemeralcontainers" && r.Method == http.MethodPatch:
			body, _ := io.ReadAll(r.Body)
			a.patches = append(a.patches, string(body))
			if a.refuse != 0 {
				reason := metav1.StatusReasonForbidden
				if a.refuse == http.StatusNotFound {
					reason = metav1.StatusReasonNotFound
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(a.refuse)
				_ = json.NewEncoder(w).Encode(metav1.Status{TypeMeta: metav1.TypeMeta{Kind: "Status", APIVersion: "v1"},
					Status: "Failure", Code: int32(a.refuse), Message: a.refuseWords, Reason: reason})
				return
			}
			var patch struct {
				Spec struct {
					EphemeralContainers []corev1.EphemeralContainer `json:"ephemeralContainers"`
				} `json:"spec"`
			}
			_ = json.Unmarshal(body, &patch)
			for _, c := range patch.Spec.EphemeralContainers {
				a.pod.Spec.EphemeralContainers = append(a.pod.Spec.EphemeralContainers, c)
				state := corev1.ContainerState{Running: &corev1.ContainerStateRunning{StartedAt: metav1.Now()}}
				if a.ends {
					state = corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 1, Reason: "Error"}}
				}
				a.pod.Status.EphemeralContainerStatuses = append(a.pod.Status.EphemeralContainerStatuses,
					corev1.ContainerStatus{Name: c.Name, State: state})
			}
			write(w, a.pod)
		default:
			http.Error(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// toolsPod is api-1 in shop, its container `app` running as 1000:3000 with a
// 512 MiB limit.
func toolsPod() corev1.Pod {
	user, group := int64(1000), int64(3000)
	return corev1.Pod{
		TypeMeta:   metav1.TypeMeta{Kind: "Pod", APIVersion: "v1"},
		ObjectMeta: metav1.ObjectMeta{Name: "api-1", Namespace: "shop", ResourceVersion: "7"},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{
			Name: "app", Image: "app:1",
			SecurityContext: &corev1.SecurityContext{RunAsUser: &user, RunAsGroup: &group},
			Resources: corev1.ResourceRequirements{Limits: corev1.ResourceList{
				corev1.ResourceMemory: resource.MustParse("512Mi")}},
		}}},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
}

// usedMemory is metrics-server answering one figure for api-1's app.
type usedMemory struct{ bytes int64 }

func (u usedMemory) PodUsage(context.Context, string, string) (map[string]metrics.Usage, error) {
	return nil, errors.New("not used")
}

func (u usedMemory) NodeUsage(context.Context, string) (map[string]metrics.Usage, error) {
	return nil, errors.New("not used")
}

func (u usedMemory) ContainerUsage(context.Context, string, string) (map[string]metrics.Usage, error) {
	return map[string]metrics.Usage{metrics.ContainerKey("shop", "api-1", "app"): {MemoryBytes: u.bytes}}, nil
}

type toolsSetup struct {
	review   func(accesstest.Question) (bool, error)
	readOnly bool
	usage    Usage
}

func toolsServer(t *testing.T, api *toolsAPI, set toolsSetup, out io.Writer) *Server {
	t.Helper()
	url := api.start(t)
	kubeconfig := filepath.Join(t.TempDir(), "kubeconfig")
	if err := os.WriteFile(kubeconfig, []byte(`apiVersion: v1
kind: Config
current-context: prod
clusters:
- name: prod
  cluster: {server: `+url+`}
contexts:
- name: prod
  context: {cluster: prod, user: sa}
users:
- name: sa
  user: {token: sa-token}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	manager, err := cluster.NewManager(kubeconfig)
	if err != nil {
		t.Fatal(err)
	}
	review := set.review
	if review == nil {
		review = func(accesstest.Question) (bool, error) { return true, nil }
	}
	reviews := &accesstest.Reviews{Answer: review}
	s, err := New(Options{Clusters: manager, InCluster: true, Metrics: set.usage,
		ReadOnly: func(name string) bool { return set.readOnly && name == "prod" },
		Access:   access.New(access.Options{Reviews: reviews.For, InCluster: true, Audit: audit.New(out)})})
	if err != nil {
		t.Fatal(err)
	}
	toolsWait, toolsPoll = 2*time.Second, 10*time.Millisecond
	t.Cleanup(func() { toolsWait, toolsPoll = 2*time.Minute, 500*time.Millisecond })
	return s
}

func toolsQuery(purpose extension.ToolPurpose) extension.ToolQuery {
	return extension.ToolQuery{Namespace: "shop", Pod: "api-1", Target: "app", Purpose: purpose, Image: toolsImage}
}

func addedContainer(t *testing.T, patch string) corev1.EphemeralContainer {
	t.Helper()
	var p struct {
		Spec struct {
			EphemeralContainers []corev1.EphemeralContainer `json:"ephemeralContainers"`
		} `json:"spec"`
	}
	if err := json.Unmarshal([]byte(patch), &p); err != nil || len(p.Spec.EphemeralContainers) != 1 {
		t.Fatalf("the patch %s does not add one container: %v", patch, err)
	}
	return p.Spec.EphemeralContainers[0]
}

func TestAToolContainerIsAddedAsTheTargetsUserWithEveryCapabilityDropped(t *testing.T) {
	api := &toolsAPI{pod: toolsPod()}
	sink := &revealSink{}
	s := toolsServer(t, api, toolsSetup{usage: usedMemory{bytes: 100 << 20}}, sink)
	got, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsJVM))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(got.Name, "kt-tools-jvm-") || got.Reused || got.Planned || !got.Stays {
		t.Errorf("answered %+v", got)
	}
	if got.User != 1000 || got.Group != 3000 || !got.HeadroomKnown || got.Headroom != 412<<20 {
		t.Errorf("user %d group %d headroom %d (known %v)", got.User, got.Group, got.Headroom, got.HeadroomKnown)
	}
	patches := api.patched()
	if len(patches) != 1 {
		t.Fatalf("patches %v", patches)
	}
	c := addedContainer(t, patches[0])
	sc := c.SecurityContext
	if c.Name != got.Name || c.Image != toolsImage || c.TargetContainerName != "app" ||
		strings.Join(c.Command, " ") != "sleep 300" || c.Stdin || c.TTY {
		t.Errorf("the container added is %+v", c)
	}
	if sc == nil || *sc.RunAsUser != 1000 || *sc.RunAsGroup != 3000 || sc.RunAsNonRoot == nil || !*sc.RunAsNonRoot ||
		*sc.AllowPrivilegeEscalation || sc.ReadOnlyRootFilesystem == nil || !*sc.ReadOnlyRootFilesystem ||
		len(sc.Capabilities.Add) != 0 ||
		len(sc.Capabilities.Drop) != 1 || sc.Capabilities.Drop[0] != "ALL" ||
		sc.SeccompProfile.Type != corev1.SeccompProfileTypeRuntimeDefault || sc.Privileged != nil {
		t.Errorf("the security context is %+v", sc)
	}
	records := sink.records(t)
	if len(records) != 2 || records[0].Act != audit.Write || records[0].Subresource != "ephemeralcontainers" ||
		records[0].Extension != toolsExt || records[0].Image != toolsImage || records[0].Target != "app" ||
		records[0].Container != got.Name || records[1].Outcome != audit.Applied {
		t.Errorf("records %+v", records)
	}
}

func TestOnlyPythonGetsAPtraceCapability(t *testing.T) {
	api := &toolsAPI{pod: toolsPod()}
	s := toolsServer(t, api, toolsSetup{}, io.Discard)
	if _, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsPython)); err != nil {
		t.Fatal(err)
	}
	sc := addedContainer(t, api.patched()[0]).SecurityContext
	if len(sc.Capabilities.Add) != 1 || sc.Capabilities.Add[0] != "SYS_PTRACE" || sc.Capabilities.Drop[0] != "ALL" {
		t.Errorf("python's capabilities %+v", sc.Capabilities)
	}
}

// A non-root process loses SYS_PTRACE at exec, so python's tools run as root
// beside a non-root target (uid 1000 in toolsPod), and the plan says so
// without asking `id` of the target.
func TestPythonsToolsRunAsRootWhateverTheTarget(t *testing.T) {
	pod := toolsPod()
	nonRoot := false
	pod.Spec.Containers[0].SecurityContext.RunAsNonRoot = &nonRoot
	api := &toolsAPI{pod: pod}
	sink := &revealSink{}
	s := toolsServer(t, api, toolsSetup{}, sink)
	q := toolsQuery(extension.ToolsPython)
	q.Plan = true
	plan, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", q)
	if err != nil {
		t.Fatal(err)
	}
	if !plan.UserKnown || plan.User != 0 || plan.Group != 0 {
		t.Errorf("the plan runs as %d:%d (known %v)", plan.User, plan.Group, plan.UserKnown)
	}
	if _, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsPython)); err != nil {
		t.Fatal(err)
	}
	sc := addedContainer(t, api.patched()[0]).SecurityContext
	if *sc.RunAsUser != 0 || *sc.RunAsGroup != 0 || sc.RunAsNonRoot == nil || *sc.RunAsNonRoot || *sc.AllowPrivilegeEscalation {
		t.Errorf("python's security context %+v", sc)
	}
	for _, r := range sink.records(t) {
		if r.Act == audit.Exec && strings.HasPrefix(r.Command, `"id"`) {
			t.Errorf("python's tools asked the target's user: %+v", r)
		}
	}
}

// A pod, or its target container, that asks for non-root containers takes
// no root tool container: refused before anything is patched; the target's
// own false wins over the pod's true, as the kubelet reads them.
func TestPythonsToolsAreRefusedWhereThePodAsksForNonRoot(t *testing.T) {
	yes, no := true, false
	for _, c := range []struct {
		name        string
		pod, target *bool
		refused     bool
	}{
		{"the pod", &yes, nil, true},
		{"the target", nil, &yes, true},
		{"the target overriding the pod", &yes, &no, false},
		{"neither", nil, nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			pod := toolsPod()
			pod.Spec.Containers[0].SecurityContext.RunAsNonRoot = c.target
			if c.pod != nil {
				pod.Spec.SecurityContext = &corev1.PodSecurityContext{RunAsNonRoot: c.pod}
			}
			api := &toolsAPI{pod: pod}
			s := toolsServer(t, api, toolsSetup{}, io.Discard)
			for _, plan := range []bool{true, false} {
				q := toolsQuery(extension.ToolsPython)
				q.Plan = plan
				_, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", q)
				if got := errors.Is(err, extension.ErrRunsAsNonRoot); got != c.refused || (c.refused && len(api.patched()) != 0) {
					t.Errorf("plan %v answered %v after %d patches", plan, err, len(api.patched()))
				}
			}
			// The other purposes run as the target, and are not refused.
			if _, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsProc)); err != nil {
				t.Errorf("proc answered %v", err)
			}
		})
	}
}

// The refusal comes before reuse: a python tool container already running,
// from before the pod asked for non-root, is not handed out again.
func TestARunningPythonToolIsNotReusedOnceThePodAsksForNonRoot(t *testing.T) {
	api := &toolsAPI{pod: toolsPod()}
	s := toolsServer(t, api, toolsSetup{}, io.Discard)
	if _, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsPython)); err != nil {
		t.Fatal(err)
	}
	yes := true
	api.mu.Lock()
	api.pod.Spec.SecurityContext = &corev1.PodSecurityContext{RunAsNonRoot: &yes}
	api.mu.Unlock()
	got, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsPython))
	if !errors.Is(err, extension.ErrRunsAsNonRoot) || got.Reused {
		t.Errorf("answered %+v, %v; want refused, the running container not reused", got, err)
	}
}

func TestARunningToolContainerIsReusedRatherThanAnotherAdded(t *testing.T) {
	api := &toolsAPI{pod: toolsPod()}
	s := toolsServer(t, api, toolsSetup{}, io.Discard)
	first, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsProc))
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsProc))
	if err != nil {
		t.Fatal(err)
	}
	if !second.Reused || second.Name != first.Name || len(api.patched()) != 1 {
		t.Errorf("second %+v after %d patches", second, len(api.patched()))
	}
	// Another purpose is another container.
	if third, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsJVM)); err != nil || third.Reused {
		t.Errorf("another purpose reused %+v, %v", third, err)
	}
}

// podWithTools is toolsPod with one proc tool container already running,
// started ago, as change leaves it from what this console would add.
func podWithTools(ago time.Duration, change func(*corev1.EphemeralContainer)) corev1.Pod {
	pod := toolsPod()
	c := terminal.ToolsContainer("kt-tools-proc-old00", toolsImage, "app", 300*time.Second,
		terminal.ToolsSecurity(1000, 3000, nil))
	if change != nil {
		change(&c)
	}
	pod.Spec.EphemeralContainers = []corev1.EphemeralContainer{c}
	pod.Status.EphemeralContainerStatuses = []corev1.ContainerStatus{{Name: c.Name,
		State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{StartedAt: metav1.NewTime(time.Now().Add(-ago))}}}}
	return pod
}

func TestAToolContainerNearItsEndIsNotReused(t *testing.T) {
	api := &toolsAPI{pod: podWithTools(270*time.Second, nil)}
	s := toolsServer(t, api, toolsSetup{}, io.Discard)
	got, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsProc))
	if err != nil || got.Reused || got.Name == "kt-tools-proc-old00" {
		t.Errorf("a container with 30 s left answered %+v, %v", got, err)
	}
}

// A query that needs more of the container's life than MinToolReuse - a
// 60 s record - gets a new container where one with 75 s left would do for
// anything shorter. 15 s from both limits, as the pod keeps no fraction of a
// second and the call reads the clock; the limits themselves are
// TestAToolContainerIsReusedUpToTheLifeAQueryNeeds's.
func TestAToolContainerWithLessLifeThanTheQueryNeedsIsNotReused(t *testing.T) {
	api := &toolsAPI{pod: podWithTools(225*time.Second, nil)}
	s := toolsServer(t, api, toolsSetup{}, io.Discard)
	q := toolsQuery(extension.ToolsProc)
	q.Plan = true
	if got, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", q); err != nil || !got.Reused {
		t.Fatalf("75 s left for no length answered %+v, %v", got, err)
	}
	q.Plan, q.Left = false, 90*time.Second
	got, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", q)
	if err != nil || got.Reused || got.Name == "kt-tools-proc-old00" || len(api.patched()) != 1 {
		t.Errorf("75 s left for a 60 s record answered %+v, %v", got, err)
	}
	q.Left = extension.MaxToolLife + time.Second
	if _, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", q); err == nil {
		t.Error("a Left past MaxToolLife was taken")
	}
	q.Left, q.Life = 3*time.Minute, 2*time.Minute
	if _, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", q); err == nil {
		t.Error("a Left past the container's own life was taken")
	}
}

// The limits, on a clock the test sets: at least MinToolReuse left, and at
// least what the query needs.
func TestAToolContainerIsReusedUpToTheLifeAQueryNeeds(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, c := range []struct {
		left, needs time.Duration
		reused      bool
	}{
		{extension.MinToolReuse, 0, true},
		{extension.MinToolReuse - time.Nanosecond, 0, false},
		{90 * time.Second, 90 * time.Second, true},
		{90*time.Second - time.Nanosecond, 90 * time.Second, false},
	} {
		pod := podWithTools(0, nil)
		stops := now.Add(c.left)
		pod.Status.EphemeralContainerStatuses[0].State.Running.StartedAt = metav1.NewTime(stops.Add(-300 * time.Second))
		q := toolsQuery(extension.ToolsProc)
		q.Left = c.needs
		name, until := reusableTools(&pod, q, terminal.ToolsSecurity(1000, 3000, nil), now)
		if (name != "") != c.reused || c.reused && !until.Equal(stops) {
			t.Errorf("%s left where %s is needed: answered %q until %s, want reused %v",
				c.left, c.needs, name, until, c.reused)
		}
	}
}

// The pod's spec as the API server hands it back, for a container this
// console added: equal to what it would add, so it is reused.
func TestTheAPIServersCopyOfAToolContainerIsReused(t *testing.T) {
	stored := `{"command":["sleep","300"],"image":"` + toolsImage + `","imagePullPolicy":"IfNotPresent",
		"name":"kt-tools-proc-old00","resources":{},"securityContext":{"allowPrivilegeEscalation":false,
		"capabilities":{"drop":["ALL"]},"runAsGroup":3000,"runAsNonRoot":true,"runAsUser":1000,
		"readOnlyRootFilesystem":true,"seccompProfile":{"type":"RuntimeDefault"}},"targetContainerName":"app",
		"terminationMessagePath":"/dev/termination-log","terminationMessagePolicy":"File"}`
	pod := podWithTools(10*time.Second, func(c *corev1.EphemeralContainer) {
		*c = corev1.EphemeralContainer{}
		if err := json.Unmarshal([]byte(stored), c); err != nil {
			t.Fatal(err)
		}
	})
	api := &toolsAPI{pod: pod}
	s := toolsServer(t, api, toolsSetup{}, io.Discard)
	got, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsProc))
	if err != nil || !got.Reused || len(api.patched()) != 0 {
		t.Errorf("answered %+v, %v after %d patches", got, err, len(api.patched()))
	}
}

func TestAToolContainerThisConsoleWouldAddIsReused(t *testing.T) {
	api := &toolsAPI{pod: podWithTools(10*time.Second, nil)}
	s := toolsServer(t, api, toolsSetup{}, io.Discard)
	got, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsProc))
	if err != nil || !got.Reused || got.Name != "kt-tools-proc-old00" || len(api.patched()) != 0 {
		t.Errorf("answered %+v, %v after %d patches", got, err, len(api.patched()))
	}
}

// A container with the tools' name that anyone else added - wider, longer,
// another image or another user - is never reused: another is added.
func TestAToolContainerOtherThanThisConsolesIsNeverReused(t *testing.T) {
	yes := true
	other := "ghcr.io/thonicdev/kubetower-tools@sha256:" + strings.Repeat("ef", 32)
	for name, change := range map[string]func(*corev1.EphemeralContainer){
		"privileged": func(c *corev1.EphemeralContainer) { c.SecurityContext.Privileged = &yes },
		"SYS_ADMIN": func(c *corev1.EphemeralContainer) {
			c.SecurityContext.Capabilities.Add = []corev1.Capability{"SYS_ADMIN"}
		},
		"nothing dropped":   func(c *corev1.EphemeralContainer) { c.SecurityContext.Capabilities.Drop = nil },
		"escalation":        func(c *corev1.EphemeralContainer) { c.SecurityContext.AllowPrivilegeEscalation = &yes },
		"unconfined":        func(c *corev1.EphemeralContainer) { c.SecurityContext.SeccompProfile = nil },
		"no context":        func(c *corev1.EphemeralContainer) { c.SecurityContext = nil },
		"another user":      func(c *corev1.EphemeralContainer) { c.SecurityContext = terminal.ToolsSecurity(1001, 3000, nil) },
		"another group":     func(c *corev1.EphemeralContainer) { c.SecurityContext = terminal.ToolsSecurity(1000, 0, nil) },
		"another image":     func(c *corev1.EphemeralContainer) { c.Image = other },
		"another target":    func(c *corev1.EphemeralContainer) { c.TargetContainerName = "sidecar" },
		"sleeps for years":  func(c *corev1.EphemeralContainer) { c.Command = []string{"sleep", "99999999"} },
		"sleeps 16 minutes": func(c *corev1.EphemeralContainer) { c.Command = []string{"sleep", "960"} },
		"runs a shell":      func(c *corev1.EphemeralContainer) { c.Command = []string{"sh", "-c", "sleep 300"} },
		"has a terminal":    func(c *corev1.EphemeralContainer) { c.Stdin, c.TTY = true, true },
		"sleeps 0300":       func(c *corev1.EphemeralContainer) { c.Command = []string{"sleep", "0300"} },
		"has args":          func(c *corev1.EphemeralContainer) { c.Args = []string{"x"} },
		"an env entry":      func(c *corev1.EphemeralContainer) { c.Env = []corev1.EnvVar{{Name: "PATH", Value: "/w"}} },
		"an LD_PRELOAD":     func(c *corev1.EphemeralContainer) { c.Env = []corev1.EnvVar{{Name: "LD_PRELOAD", Value: "/w/x.so"}} },
		"an envFrom": func(c *corev1.EphemeralContainer) {
			c.EnvFrom = []corev1.EnvFromSource{{ConfigMapRef: &corev1.ConfigMapEnvSource{
				LocalObjectReference: corev1.LocalObjectReference{Name: "w"}}}}
		},
		"a volume mount": func(c *corev1.EphemeralContainer) {
			c.VolumeMounts = []corev1.VolumeMount{{Name: "w", MountPath: "/w"}}
		},
		"a device": func(c *corev1.EphemeralContainer) {
			c.VolumeDevices = []corev1.VolumeDevice{{Name: "w", DevicePath: "/dev/w"}}
		},
		"a working directory": func(c *corev1.EphemeralContainer) { c.WorkingDir = "/w" },
		"another pull policy": func(c *corev1.EphemeralContainer) { c.ImagePullPolicy = corev1.PullAlways },
		"a lifecycle hook": func(c *corev1.EphemeralContainer) {
			c.Lifecycle = &corev1.Lifecycle{PreStop: &corev1.LifecycleHandler{Exec: &corev1.ExecAction{Command: []string{"x"}}}}
		},
		"another termination path": func(c *corev1.EphemeralContainer) { c.TerminationMessagePath = "/w/log" },
		"stdin once":               func(c *corev1.EphemeralContainer) { c.StdinOnce = true },
		"privileged false":         func(c *corev1.EphemeralContainer) { no := false; c.SecurityContext.Privileged = &no },
		"writable root": func(c *corev1.EphemeralContainer) {
			no := false
			c.SecurityContext.ReadOnlyRootFilesystem = &no
		},
		"root filesystem unset": func(c *corev1.EphemeralContainer) { c.SecurityContext.ReadOnlyRootFilesystem = nil },
		"resources": func(c *corev1.EphemeralContainer) {
			c.Resources = corev1.ResourceRequirements{Limits: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("1")}}
		},
		"a port": func(c *corev1.EphemeralContainer) {
			c.Ports = []corev1.ContainerPort{{ContainerPort: 8080}}
		},
		"a liveness probe": func(c *corev1.EphemeralContainer) {
			c.LivenessProbe = &corev1.Probe{ProbeHandler: corev1.ProbeHandler{Exec: &corev1.ExecAction{Command: []string{"x"}}}}
		},
		"a readiness probe": func(c *corev1.EphemeralContainer) {
			c.ReadinessProbe = &corev1.Probe{ProbeHandler: corev1.ProbeHandler{Exec: &corev1.ExecAction{Command: []string{"x"}}}}
		},
		"a startup probe": func(c *corev1.EphemeralContainer) {
			c.StartupProbe = &corev1.Probe{ProbeHandler: corev1.ProbeHandler{Exec: &corev1.ExecAction{Command: []string{"x"}}}}
		},
		"a name with another dash": func(c *corev1.EphemeralContainer) { c.Name = "kt-tools-proc-python-x" },
	} {
		t.Run(name, func(t *testing.T) {
			api := &toolsAPI{pod: podWithTools(10*time.Second, change)}
			s := toolsServer(t, api, toolsSetup{}, io.Discard)
			got, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsProc))
			if err != nil || got.Reused || got.Name == "kt-tools-proc-old00" || len(api.patched()) != 1 {
				t.Errorf("answered %+v, %v after %d patches", got, err, len(api.patched()))
			}
		})
	}
}

// A plan runs nothing: with no user in the spec or the status, it answers the
// user unknown rather than ask `id`.
func TestAPlanRunsNoIdAndSaysTheUserIsUnknown(t *testing.T) {
	pod := toolsPod()
	pod.Spec.Containers[0].SecurityContext = nil
	api := &toolsAPI{pod: pod}
	sink := &revealSink{}
	s := toolsServer(t, api, toolsSetup{}, sink)
	q := toolsQuery(extension.ToolsProc)
	q.Plan = true
	got, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", q)
	if err != nil || !got.Planned || got.UserKnown || got.User != 0 {
		t.Errorf("the plan reads %+v, %v", got, err)
	}
	if len(api.patched()) != 0 || len(sink.records(t)) != 0 {
		t.Errorf("a plan patched %v and wrote %v", api.patched(), sink.records(t))
	}
}

// The kubelet's report of the user the target's first process runs as comes
// before the spec, and needs no `id`.
func TestTheUserComesFirstFromThePodsStatus(t *testing.T) {
	pod := toolsPod()
	pod.Spec.Containers[0].SecurityContext = nil
	pod.Status.ContainerStatuses = []corev1.ContainerStatus{{Name: "app",
		User: &corev1.ContainerUser{Linux: &corev1.LinuxContainerUser{UID: 999, GID: 998}}}}
	api := &toolsAPI{pod: pod}
	s := toolsServer(t, api, toolsSetup{}, io.Discard)
	q := toolsQuery(extension.ToolsProc)
	q.Plan = true
	got, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", q)
	if err != nil || !got.UserKnown || got.User != 999 || got.Group != 998 {
		t.Errorf("answered %+v, %v", got, err)
	}
}

func TestAStaticPodTakesNoToolContainer(t *testing.T) {
	pod := toolsPod()
	pod.Annotations = map[string]string{corev1.MirrorPodAnnotationKey: "abc"}
	api := &toolsAPI{pod: pod}
	s := toolsServer(t, api, toolsSetup{}, io.Discard)
	_, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsProc))
	if !errors.Is(err, extension.ErrToolsNotSupported) || len(api.patched()) != 0 {
		t.Errorf("a static pod answered %v after %d patches", err, len(api.patched()))
	}
}

func TestAPlanOnAReadOnlyClusterOrRefusedWritesNoRecord(t *testing.T) {
	for name, set := range map[string]toolsSetup{
		"read-only": {readOnly: true},
		"refused":   {review: func(accesstest.Question) (bool, error) { return false, nil }},
	} {
		t.Run(name, func(t *testing.T) {
			sink := &revealSink{}
			s := toolsServer(t, &toolsAPI{pod: toolsPod()}, set, sink)
			q := toolsQuery(extension.ToolsProc)
			q.Plan = true
			if _, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", q); err == nil {
				t.Fatal("the plan was not refused")
			}
			if records := sink.records(t); len(records) != 0 {
				t.Errorf("a plan wrote %+v", records)
			}
		})
	}
}

func TestAnIDAnswerIsOneNumberNotNegativeFromACommandThatSucceeded(t *testing.T) {
	for out, want := range map[string]int64{"1000\n": 1000, " 0 ": 0, "65534": 65534} {
		if v, ok := parseID(extension.ExecResult{Stdout: []byte(out)}); !ok || v != want {
			t.Errorf("%q read %d, %v", out, v, ok)
		}
	}
	for _, res := range []extension.ExecResult{
		{Stdout: []byte("-1")}, {Stdout: []byte("1000\n1001")}, {Stdout: []byte("root")}, {Stdout: []byte("")},
		{Stdout: []byte("1000"), ExitCode: 1},
	} {
		if v, ok := parseID(res); ok {
			t.Errorf("%q (exit %d) read %d", res.Stdout, res.ExitCode, v)
		}
	}
}

// Host.Exec and ExecStream run nothing in a tool container but what Command
// wrapped.
func TestAToolContainerRunsOnlyABoundedCommand(t *testing.T) {
	c := extension.ToolContainer{Budget: extension.ToolBudgets[extension.ToolsProc]}
	wrapped := func(change func([]string)) []string {
		a := c.Command(10*time.Second, "ls", "/proc")
		change(a)
		return a
	}
	q := extension.ExecQuery{Namespace: "shop", Pod: "api-1", Container: "kt-tools-proc-abcde"}
	for _, argv := range [][]string{
		{"ls", "/proc"},
		{"sh", "-c", "ls /proc"},
		{"timeout", "10", "ls", "/proc"},
		wrapped(func(a []string) { a[7] = "ulimit -v 99 ; id" }),
		wrapped(func(a []string) { a[1] = "99999" }),
		wrapped(func(a []string) { a[4] = "0" }),
		wrapped(func(a []string) { a[8] = "id" }),
		wrapped(func(a []string) { a[7] = "ulimit -v 99999999 && exec \"$@\"" }),
	} {
		q.Command = argv
		if _, err := execQueryProblems(q, extension.MaxExecTimeout); !errors.Is(err, extension.ErrToolsCommand) {
			t.Errorf("%q answered %v", argv, err)
		}
	}
	q.Command = c.Command(10*time.Second, "ls", "/proc")
	if _, err := execQueryProblems(q, extension.MaxExecTimeout); err != nil {
		t.Errorf("a wrapped command answered %v", err)
	}
	// Another purpose's budget is not this container's.
	jvm := extension.ToolContainer{Budget: extension.ToolBudgets[extension.ToolsJVM]}
	if q.Command = jvm.Command(10*time.Second, "ls"); jvm.Budget.VirtualKiB != c.Budget.VirtualKiB {
		if _, err := execQueryProblems(q, extension.MaxExecTimeout); !errors.Is(err, extension.ErrToolsCommand) {
			t.Errorf("the jvm budget in a proc container answered %v", err)
		}
	}
	// A tool command is held to its call's own deadline, the default where it
	// names none, not to the longest one a call may ask for.
	for _, call := range []struct{ asked, deadline time.Duration }{
		{0, extension.ExecTimeout}, {10 * time.Second, 10 * time.Second},
	} {
		q.Timeout, q.Command = call.asked, c.Command(call.deadline+time.Second, "ls")
		if _, err := execQueryProblems(q, extension.MaxExecTimeout); !errors.Is(err, extension.ErrToolsCommand) {
			t.Errorf("a call of %s took a command a second longer: %v", call.deadline, err)
		}
		q.Command = c.Command(call.deadline, "ls")
		if _, err := execQueryProblems(q, extension.MaxExecTimeout); err != nil {
			t.Errorf("a call of %s refused a command of as long: %v", call.deadline, err)
		}
	}
	q.Timeout = extension.MaxExecTimeout
	q.Command = c.Command(extension.MaxExecTimeout+time.Second, "ls")
	if _, err := execQueryProblems(q, extension.MaxExecTimeout); !errors.Is(err, extension.ErrToolsCommand) {
		t.Errorf("an exec past its deadline answered %v", err)
	}
	q.Command = c.Command(extension.MaxExecTimeout, "ls")
	if _, err := execQueryProblems(q, extension.MaxExecTimeout); err != nil {
		t.Errorf("an exec at its deadline answered %v", err)
	}
	// A name the reuse would not read is not run in either.
	for _, name := range []string{"kt-tools-proc-python-x", "kt-tools-proc-", "kt-tools--abcde", "kt-tools-proc"} {
		q.Container, q.Command = name, c.Command(10*time.Second, "ls")
		if _, err := execQueryProblems(q, extension.MaxExecTimeout); !errors.Is(err, extension.ErrToolsCommand) {
			t.Errorf("%s answered %v", name, err)
		}
	}
	q.Container = "kt-tools-proc-abcde"
	// A stream may run as long as ExecStream allows.
	q.Timeout, q.Command = 10*time.Minute, c.Command(10*time.Minute, "ls")
	if _, err := execQueryProblems(q, extension.MaxExecStreamTimeout); err != nil {
		t.Errorf("a ten-minute stream answered %v", err)
	}
	q.Container = "kt-tools-nosuch-abcde"
	if _, err := execQueryProblems(q, extension.MaxExecStreamTimeout); !errors.Is(err, extension.ErrToolsCommand) {
		t.Errorf("an unknown purpose answered %v", err)
	}
	q.Timeout, q.Container, q.Command = 0, "app", []string{"ls", "/proc"}
	if _, err := execQueryProblems(q, extension.MaxExecTimeout); err != nil {
		t.Errorf("the target answered %v", err)
	}
}

func TestAPlanChangesNothing(t *testing.T) {
	api := &toolsAPI{pod: toolsPod()}
	sink := &revealSink{}
	s := toolsServer(t, api, toolsSetup{usage: usedMemory{bytes: 100 << 20}}, sink)
	q := toolsQuery(extension.ToolsJVM)
	q.Plan, q.Life = true, 10*time.Minute
	got, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", q)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Planned || got.Name != "" || !got.Stays || got.Image != toolsImage || got.User != 1000 ||
		time.Until(got.Until) < 9*time.Minute {
		t.Errorf("the plan reads %+v", got)
	}
	if len(api.patched()) != 0 || len(sink.records(t)) != 0 {
		t.Errorf("a plan patched %v and wrote %v", api.patched(), sink.records(t))
	}
}

func TestAPodNearItsMemoryLimitIsRefused(t *testing.T) {
	api := &toolsAPI{pod: toolsPod()}
	s := toolsServer(t, api, toolsSetup{usage: usedMemory{bytes: 480 << 20}}, io.Discard)
	_, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsJVM))
	if !errors.Is(err, extension.ErrLowHeadroom) || len(api.patched()) != 0 {
		t.Errorf("32 MiB left answered %v after %d patches", err, len(api.patched()))
	}
}

func TestAPodWithNoLimitHasAnUnknownHeadroomAndIsNotRefused(t *testing.T) {
	pod := toolsPod()
	pod.Spec.Containers[0].Resources = corev1.ResourceRequirements{}
	api := &toolsAPI{pod: pod}
	s := toolsServer(t, api, toolsSetup{usage: usedMemory{bytes: 480 << 20}}, io.Discard)
	got, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsJVM))
	if err != nil || got.HeadroomKnown {
		t.Errorf("no limit answered %+v, %v", got, err)
	}
}

func TestToolsOnAReadOnlyClusterAreRefusedBeforeAnythingIsAsked(t *testing.T) {
	api := &toolsAPI{pod: toolsPod()}
	asked := 0
	s := toolsServer(t, api, toolsSetup{readOnly: true, review: func(accesstest.Question) (bool, error) {
		asked++
		return true, nil
	}}, io.Discard)
	_, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsProc))
	if !errors.Is(err, extension.ErrReadOnly) || asked != 0 || len(api.patched()) != 0 {
		t.Errorf("read-only answered %v after %d reviews and %d patches", err, asked, len(api.patched()))
	}
}

func TestBothReviewsAreAskedAndEitherRefusalAddsNothing(t *testing.T) {
	for _, denied := range []string{"ephemeralcontainers", "exec"} {
		t.Run(denied, func(t *testing.T) {
			api := &toolsAPI{pod: toolsPod()}
			sink := &revealSink{}
			s := toolsServer(t, api, toolsSetup{review: func(q accesstest.Question) (bool, error) {
				return q.Attributes.Subresource != denied, nil
			}}, sink)
			_, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsProc))
			if !errors.Is(err, extension.ErrDenied) || len(api.patched()) != 0 {
				t.Errorf("denied %s answered %v after %d patches", denied, err, len(api.patched()))
			}
			records := sink.records(t)
			if len(records) != 2 || records[1].Outcome != audit.Refused || records[0].Subresource != denied {
				t.Errorf("records %+v", records)
			}
		})
	}
}

func TestAPodThePersonMayNotReadTakesNoToolContainer(t *testing.T) {
	api := &toolsAPI{pod: toolsPod()}
	s := toolsServer(t, api, toolsSetup{review: func(q accesstest.Question) (bool, error) {
		return q.Attributes.Verb != "get", nil
	}}, io.Discard)
	_, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsProc))
	if !errors.Is(err, extension.ErrDenied) || len(api.patched()) != 0 {
		t.Errorf("a pod not to be read answered %v after %d patches", err, len(api.patched()))
	}
}

func TestAnUnreviewableToolContainerIsRefusedUnderTheServerProfile(t *testing.T) {
	api := &toolsAPI{pod: toolsPod()}
	s := toolsServer(t, api, toolsSetup{review: cannotAsk}, io.Discard)
	_, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsProc))
	if !errors.Is(err, extension.ErrUnreviewable) || len(api.patched()) != 0 {
		t.Errorf("answered %v after %d patches", err, len(api.patched()))
	}
}

func TestTheClustersRefusalsAreNamed(t *testing.T) {
	for _, c := range []struct {
		name   string
		status int
		words  string
		want   error
	}{
		{"pod security", http.StatusForbidden,
			`pods "api-1" is forbidden: violates PodSecurity "restricted:latest": unrestricted capabilities`, extension.ErrPodSecurity},
		{"webhook", http.StatusForbidden,
			`admission webhook "validate.kyverno.svc" denied the request: ephemeral containers are blocked`, extension.ErrAdmissionDenied},
		{"rbac", http.StatusForbidden, `pods "api-1" is forbidden: User cannot patch resource`, extension.ErrDenied},
		{"no subresource", http.StatusNotFound, `the server could not find the requested resource`, extension.ErrToolsNotSupported},
	} {
		t.Run(c.name, func(t *testing.T) {
			api := &toolsAPI{pod: toolsPod(), refuse: c.status, refuseWords: c.words}
			s := toolsServer(t, api, toolsSetup{}, io.Discard)
			_, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsPython))
			if !errors.Is(err, c.want) {
				t.Errorf("answered %v, want %v", err, c.want)
			}
			if err != nil && strings.Contains(err.Error(), "debug container") {
				t.Errorf("a tool container's refusal speaks of a debug container: %v", err)
			}
		})
	}
}

func TestAToolContainerThatEndsAtOnceIsNamed(t *testing.T) {
	api := &toolsAPI{pod: toolsPod(), ends: true}
	s := toolsServer(t, api, toolsSetup{}, io.Discard)
	_, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsProc))
	if !errors.Is(err, extension.ErrToolsNotStarted) {
		t.Errorf("answered %v", err)
	}
}

func TestAQueryThatCannotBeOneIsRefusedBeforeAnyReview(t *testing.T) {
	for name, change := range map[string]func(*extension.ToolQuery){
		"tag only":       func(q *extension.ToolQuery) { q.Image = "ghcr.io/thonicdev/kubetower-tools:latest" },
		"no image":       func(q *extension.ToolQuery) { q.Image = "" },
		"no target":      func(q *extension.ToolQuery) { q.Target = "" },
		"purpose":        func(q *extension.ToolQuery) { q.Purpose = "root" },
		"too long":       func(q *extension.ToolQuery) { q.Life = time.Hour },
		"too short":      func(q *extension.ToolQuery) { q.Life = time.Second },
		"namespace":      func(q *extension.ToolQuery) { q.Namespace = "Shop/x" },
		"missing target": func(q *extension.ToolQuery) { q.Target = "sidecar" },
	} {
		t.Run(name, func(t *testing.T) {
			api := &toolsAPI{pod: toolsPod()}
			s := toolsServer(t, api, toolsSetup{}, io.Discard)
			q := toolsQuery(extension.ToolsProc)
			change(&q)
			if _, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", q); err == nil || len(api.patched()) != 0 {
				t.Errorf("answered %v after %d patches", err, len(api.patched()))
			}
		})
	}
	api := &toolsAPI{pod: toolsPod()}
	s := toolsServer(t, api, toolsSetup{}, io.Discard)
	q := toolsQuery(extension.ToolsProc)
	q.Image = "ghcr.io/thonicdev/kubetower-tools:latest"
	if _, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", q); !errors.Is(err, extension.ErrToolsImage) {
		t.Errorf("a tag answered %v, want ErrToolsImage", err)
	}
	q = toolsQuery(extension.ToolsProc)
	q.Target = "sidecar"
	if _, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", q); !errors.Is(err, extension.ErrNoSuchTarget) {
		t.Errorf("a missing target answered %v, want ErrNoSuchTarget", err)
	}
}

func TestAnUnknownUserIsAskedOfIdAndRefusedWhenItCannotBeRead(t *testing.T) {
	pod := toolsPod()
	pod.Spec.Containers[0].SecurityContext = nil
	api := &toolsAPI{pod: pod}
	sink := &revealSink{}
	s := toolsServer(t, api, toolsSetup{}, sink)
	// The fake does not speak exec, so `id` fails: the user is unknown.
	_, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsJVM))
	if !errors.Is(err, extension.ErrUserUnknown) || len(api.patched()) != 0 {
		t.Errorf("answered %v after %d patches", err, len(api.patched()))
	}
	ran := false
	for _, r := range sink.records(t) {
		if r.Act == audit.Exec && r.Command == `"id" "-u"` {
			ran = true
		}
	}
	if !ran {
		t.Errorf("`id -u` was not asked: %+v", sink.records(t))
	}
}

func TestTheUserComesFromThePodWhenTheContainerSaysNothing(t *testing.T) {
	pod := toolsPod()
	user, group := int64(0), int64(0)
	pod.Spec.Containers[0].SecurityContext = nil
	pod.Spec.SecurityContext = &corev1.PodSecurityContext{RunAsUser: &user, RunAsGroup: &group}
	api := &toolsAPI{pod: pod}
	s := toolsServer(t, api, toolsSetup{}, io.Discard)
	if _, err := s.hostFor(toolsExt).Tools(asGrace(), "prod", toolsQuery(extension.ToolsProc)); err != nil {
		t.Fatal(err)
	}
	sc := addedContainer(t, api.patched()[0]).SecurityContext
	if *sc.RunAsUser != 0 || sc.RunAsNonRoot == nil || *sc.RunAsNonRoot {
		t.Errorf("a root target's tools run as %d, runAsNonRoot %v", *sc.RunAsUser, sc.RunAsNonRoot)
	}
}

func TestToolsAreAnsweredOnlyToAMountedExtension(t *testing.T) {
	api := &toolsAPI{pod: toolsPod()}
	s := toolsServer(t, api, toolsSetup{}, io.Discard)
	if _, err := s.Host().Tools(asGrace(), "prod", toolsQuery(extension.ToolsProc)); err == nil {
		t.Error("the unattributed door added a tool container")
	}
}

func TestAToolCommandIsBoundedAndItsArgvIsNeverPastedIntoTheShell(t *testing.T) {
	c := extension.ToolContainer{Budget: extension.ToolBudgets[extension.ToolsJVM]}
	got := c.Command(1500*time.Millisecond, "cat", "/proc/1/status; rm -rf /")
	want := []string{"timeout", "1", "nice", "-n", "19", "sh", "-c", `ulimit -v 131072 && exec "$@"`, "sh",
		"cat", "/proc/1/status; rm -rf /"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("Command = %q", got)
	}
}
