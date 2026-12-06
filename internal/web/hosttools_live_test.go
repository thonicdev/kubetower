package web

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/cluster"
)

// Against a real cluster, when KT_TEST_TOOLS names it: a tool container added
// to a pod of a namespace that enforces the restricted Pod Security level, a
// bounded command run in it that sees the target's processes, and the
// container stopping by itself at the end of its life. Skipped otherwise; the
// fake API server above holds the rest.
//
// KT_TEST_TOOLS is `context/namespace/pod/container`, and KT_TEST_TOOLS_IMAGE
// a busybox image pinned by digest that the cluster can pull:
//
//	KT_TEST_TOOLS=kind-kubetower/tools-demo/app-0/app \
//	KT_TEST_TOOLS_IMAGE=busybox@sha256:… go test ./internal/web/ -run Live -v
func TestLiveToolContainer(t *testing.T) {
	where, image := os.Getenv("KT_TEST_TOOLS"), os.Getenv("KT_TEST_TOOLS_IMAGE")
	if where == "" || image == "" {
		t.Skip("KT_TEST_TOOLS names no pod")
	}
	parts := strings.Split(where, "/")
	if len(parts) != 4 {
		t.Fatalf("KT_TEST_TOOLS is context/namespace/pod/container, not %q", where)
	}
	context, namespace, pod, target := parts[0], parts[1], parts[2], parts[3]
	kubeconfig := os.Getenv("KUBECONFIG")
	if kubeconfig == "" {
		home, _ := os.UserHomeDir()
		kubeconfig = filepath.Join(home, ".kube", "config")
	}
	manager, err := cluster.NewManager(kubeconfig)
	if err != nil {
		t.Fatal(err)
	}
	reviews := &accesstest.Reviews{Answer: func(accesstest.Question) (bool, error) { return true, nil }}
	s, err := New(Options{Clusters: manager,
		Access: access.New(access.Options{Reviews: reviews.For, Audit: audit.New(io.Discard)})})
	if err != nil {
		t.Fatal(err)
	}
	h := s.hostFor(toolsExt)
	q := extension.ToolQuery{Namespace: namespace, Pod: pod, Target: target, Purpose: extension.ToolsProc,
		Image: image, Life: extension.MinToolReuse}

	plan, err := h.Tools(asGrace(), context, func() extension.ToolQuery { p := q; p.Plan = true; return p }())
	if err != nil || !plan.Planned || plan.Name != "" {
		t.Fatalf("plan %+v, %v", plan, err)
	}
	got, err := h.Tools(asGrace(), context, q)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("added %s as %d:%d, headroom %d MiB (known %v), until %s",
		got.Name, got.User, got.Group, got.Headroom>>20, got.HeadroomKnown, got.Until.Format(time.RFC3339))

	res, err := h.Exec(asGrace(), context, extension.ExecQuery{Namespace: namespace, Pod: pod, Container: got.Name,
		Command: got.Command(10*time.Second, "sh", "-c", "ls /proc | grep -c '^[0-9]'; id -u; ulimit -v")})
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("exec %+v, %v", res, err)
	}
	lines := strings.Fields(string(res.Stdout))
	t.Logf("processes seen %s, uid %s, ulimit -v %s", lines[0], lines[1], lines[2])
	if len(lines) != 3 || lines[0] == "0" || lines[0] == "1" || lines[2] != "65536" {
		t.Errorf("the tool container saw %q", res.Stdout)
	}

	client, err := manager.Client(context)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(extension.MinToolReuse + 45*time.Second)
	for {
		p, err := client.Clients.CoreV1().Pods(namespace).Get(t.Context(), pod, metav1.GetOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if st := ephemeralState(p, got.Name); st != nil && st.Terminated != nil {
			t.Logf("%s ended by itself: %s, exit %d", got.Name, st.Terminated.Reason, st.Terminated.ExitCode)
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s still runs past its life", got.Name)
		}
		time.Sleep(5 * time.Second)
	}
}

func ephemeralState(p *corev1.Pod, name string) *corev1.ContainerState {
	for _, s := range p.Status.EphemeralContainerStatuses {
		if s.Name == name {
			return &s.State
		}
	}
	return nil
}
