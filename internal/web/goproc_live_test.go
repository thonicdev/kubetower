package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/extras/runtimeinspect"
	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/extras"
	"github.com/thonicdev/kubetower/internal/identity"
	"github.com/thonicdev/kubetower/internal/registry"
)

// Against a real cluster, when KT_TEST_GOPROC names it: a Go container with no
// shell and no pprof is read through the Runtime Inspector's routes as the tab
// reads it - needs_tools, the tool container's plan, the add on a confirmed
// click, then the process and its build information through the tool
// container. Skipped otherwise.
//
// KT_TEST_GOPROC is `context/namespace/pod/container`, and KT_TOOLS_IMAGE a
// busybox image pinned by digest that the cluster can pull:
//
//	KT_TEST_GOPROC=kind-kubetower/go-demo/noprof-0/app \
//	KT_TOOLS_IMAGE=busybox@sha256:… go test ./internal/web/ -run LiveGoProcess -v
func TestLiveGoProcess(t *testing.T) {
	where := os.Getenv("KT_TEST_GOPROC")
	if where == "" || os.Getenv("KT_TOOLS_IMAGE") == "" {
		t.Skip("KT_TEST_GOPROC names no pod")
	}
	parts := strings.Split(where, "/")
	if len(parts) != 4 {
		t.Fatalf("KT_TEST_GOPROC is context/namespace/pod/container, not %q", where)
	}
	context, namespace, pod, container := parts[0], parts[1], parts[2], parts[3]
	kubeconfig := os.Getenv("KUBECONFIG")
	if kubeconfig == "" {
		home, _ := os.UserHomeDir()
		kubeconfig = filepath.Join(home, ".kube", "config")
	}
	manager, err := cluster.NewManager(kubeconfig)
	if err != nil {
		t.Fatal(err)
	}
	// Process-wide, as TestMain's fixtures are; only this live run needs it.
	if err := registry.Register(runtimeinspect.New()); err != nil {
		t.Fatal(err)
	}
	t.Setenv(extras.EnvExtras, "runtime")
	reviews := &accesstest.Reviews{Answer: func(accesstest.Question) (bool, error) { return true, nil }}
	s, err := New(Options{Clusters: manager,
		Access: access.New(access.Options{Reviews: reviews.For, Audit: audit.New(io.Discard)})})
	if err != nil {
		t.Fatal(err)
	}
	s.extras = extras.New(t.TempDir(), []string{context}, nil)
	mux := http.NewServeMux()
	s.mountExtensions(mux)
	base := "/x/" + context + "/runtime/pod/" + namespace + "/" + pod + "/" + container
	post := func(path string) (int, map[string]any) {
		r := httptest.NewRequest(http.MethodPost, path, nil)
		r.Header.Set("X-KubeTower-Request", "1")
		r = r.WithContext(identity.With(r.Context(), alice))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return rec.Code, body
	}

	if code, body := post(base + "/goproc"); code != http.StatusConflict || body["code"] != "needs_tools" {
		t.Fatalf("a container with no shell answered %d %v, want 409 needs_tools", code, body)
	}
	if code, body := post(base + "/toolbox?purpose=proc"); code != http.StatusOK || body["planned"] != true {
		t.Fatalf("the plan answered %d %v", code, body)
	}
	code, body := post(base + "/toolbox?purpose=proc&confirm=confirm")
	if code != http.StatusOK {
		t.Fatalf("the add answered %d %v", code, body)
	}
	t.Logf("tool container %v, image %v, capabilities %v", body["name"], body["image"], body["capabilities"])

	code, body = post(base + "/goproc?via=tools")
	if code != http.StatusOK || body["state"] != "read" || body["via"] != "tools" {
		t.Fatalf("the read answered %d %v", code, body)
	}
	proc, _ := body["process"].(map[string]any)
	build, _ := body["build"].(map[string]any)
	if proc == nil || build == nil || build["state"] != "read" || !strings.HasPrefix(build["version"].(string), "go1.") {
		t.Fatalf("read %v, build %v", proc, build)
	}
	mem, _ := proc["memory"].(map[string]any)
	fds, _ := proc["fds"].(map[string]any)
	t.Logf("pid %v %v, threads %v, rss %v, fds %v, sockets %d, %v %v, %d modules",
		proc["pid"], proc["comm"], proc["threads"], mem["rss"], fds["total"], len(proc["sockets"].([]any)),
		build["version"], build["path"], len(build["deps"].([]any)))
}
