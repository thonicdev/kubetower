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

// Against a real cluster, when KT_TEST_JATTACH names it: two JVMs in images
// with no JDK, reached through the Runtime Inspector's routes as the tab
// reaches them - no_jcmd in the container, the tool container added on a
// confirmed click, then a thread dump through jattach: on the JVM whose attach
// socket is open, with no signal; on the other, refused while the cluster's
// attach signal is off, asked to confirm once it is on, and sent once
// confirmed. Skipped otherwise.
//
// The closed pod is a fresh one: a JVM keeps its socket once a signal opened
// it, so a second run needs it recreated.
//
// KT_TEST_JATTACH is `context/namespace/open-pod/closed-pod/container`, and
// KT_TOOLS_IMAGE an image with sh and jattach, pinned by digest, that the
// cluster can pull:
//
//	KT_TEST_JATTACH=kind-kubetower/jattach-demo/open-0/closed-0/app \
//	KT_TOOLS_IMAGE=…@sha256:… go test ./internal/web/ -run LiveJattach -v
func TestLiveJattach(t *testing.T) {
	where := os.Getenv("KT_TEST_JATTACH")
	if where == "" || os.Getenv("KT_TOOLS_IMAGE") == "" {
		t.Skip("KT_TEST_JATTACH names no pod")
	}
	parts := strings.Split(where, "/")
	if len(parts) != 5 {
		t.Fatalf("KT_TEST_JATTACH is context/namespace/open-pod/closed-pod/container, not %q", where)
	}
	context, namespace, open, closed, container := parts[0], parts[1], parts[2], parts[3], parts[4]
	kubeconfig := os.Getenv("KUBECONFIG")
	if kubeconfig == "" {
		home, _ := os.UserHomeDir()
		kubeconfig = filepath.Join(home, ".kube", "config")
	}
	manager, err := cluster.NewManager(kubeconfig)
	if err != nil {
		t.Fatal(err)
	}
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
	raw := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, path, nil)
		r.Header.Set("X-KubeTower-Request", "1")
		r = r.WithContext(identity.With(r.Context(), alice))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		return rec
	}
	post := func(path string) (int, map[string]any) {
		rec := raw(path)
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return rec.Code, body
	}
	base := func(pod string) string {
		return "/x/" + context + "/runtime/pod/" + namespace + "/" + pod + "/" + container
	}
	withTools := func(pod string) {
		if code, body := post(base(pod) + "/threads"); code != http.StatusUnprocessableEntity || body["code"] != "no_jcmd" {
			t.Fatalf("%s with no JDK answered %d %v, want 422 no_jcmd", pod, code, body)
		}
		code, body := post(base(pod) + "/toolbox?purpose=jvm&confirm=confirm")
		if code != http.StatusOK {
			t.Fatalf("%s: the add answered %d %v", pod, code, body)
		}
		t.Logf("%s: tool container %v, image %v", pod, body["name"], body["image"])
	}
	dumped := func(pod string, code int, body map[string]any) {
		t.Helper()
		if code != http.StatusOK || body["state"] != "dumped" {
			t.Fatalf("%s: the thread dump answered %d %v", pod, code, body)
		}
		t.Logf("%s: pid %v, %v threads, vm %v", pod, body["pid"], body["total"], body["vm"])
	}

	withTools(open)
	code, body := post(base(open) + "/threads?via=tools")
	dumped(open, code, body)
	// A heap dump writes, reads and removes its file under the JVM's root.
	rec := raw(base(open) + "/heapdump?via=tools&confirm=confirm")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), "JAVA PROFILE") {
		t.Fatalf("the heap dump answered %d %.200s", rec.Code, rec.Body.String())
	}
	t.Logf("%s: heap dump %d bytes", open, rec.Body.Len())

	withTools(closed)
	if code, body := post(base(closed) + "/threads?via=tools"); code != http.StatusUnprocessableEntity || body["code"] != "attach_needs_signal" {
		t.Fatalf("no socket, the setting off, answered %d %v", code, body)
	}
	if err := s.extras.SetText(context, runtimeinspect.Key, runtimeinspect.SettingAttachSignal, "on"); err != nil {
		t.Fatal(err)
	}
	if code, body := post(base(closed) + "/threads?via=tools"); code != http.StatusConflict || body["code"] != "confirm_signal" {
		t.Fatalf("no socket, not confirmed, answered %d %v", code, body)
	}
	code, body = post(base(closed) + "/threads?via=tools&signal=confirm")
	dumped(closed, code, body)
	// The socket is open now: the next attach needs no signal.
	if err := s.extras.SetText(context, runtimeinspect.Key, runtimeinspect.SettingAttachSignal, ""); err != nil {
		t.Fatal(err)
	}
	code, body = post(base(closed) + "/threads?via=tools")
	dumped(closed, code, body)
}
