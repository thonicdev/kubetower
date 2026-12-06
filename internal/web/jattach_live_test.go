package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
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
// confirmed - after which the JVM's log holds no thread dump, the signal
// having been absorbed by the attach. A third JVM, started with -Xrs, is
// dumped on the socket HotSpot opens at its start; with that socket removed it
// is refused before any signal, setting on and word given, and still answers.
// Each thread dump says its pause, read from the performance file. Skipped
// otherwise.
//
// The closed pod is a fresh one: a JVM keeps its socket once a signal opened
// it, so a second run needs it recreated.
//
// KT_TEST_JATTACH is `context/namespace/open-pod/closed-pod/xrs-pod/container`,
// and KT_TOOLS_IMAGE an image with sh and jattach, pinned by digest, that the
// cluster can pull; kubectl reads the closed pod's log:
//
//	KT_TEST_JATTACH=kind-kubetower/jattach-demo/open-0/closed-0/xrs-0/app \
//	KT_TOOLS_IMAGE=…@sha256:… go test ./internal/web/ -run LiveJattach -v
func TestLiveJattach(t *testing.T) {
	where := os.Getenv("KT_TEST_JATTACH")
	if where == "" || os.Getenv("KT_TOOLS_IMAGE") == "" {
		t.Skip("KT_TEST_JATTACH names no pod")
	}
	parts := strings.Split(where, "/")
	if len(parts) != 6 {
		t.Fatalf("KT_TEST_JATTACH is context/namespace/open-pod/closed-pod/xrs-pod/container, not %q", where)
	}
	context, namespace, open, closed, xrs, container := parts[0], parts[1], parts[2], parts[3], parts[4], parts[5]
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
		pause, ok := body["pauseSeconds"].(float64)
		if !ok {
			t.Fatalf("%s: the thread dump said no pause: %v", pod, body["pauseSeconds"])
		}
		t.Logf("%s: pid %v, %v threads, vm %v, paused %.6f s", pod, body["pid"], body["total"], body["vm"], pause)
	}

	withTools(open)
	code, body := post(base(open) + "/threads?via=tools")
	dumped(open, code, body)
	// A heap dump writes, reads and removes its file under the JVM's root.
	rec := raw(base(open) + "/heapdump?via=tools&confirm=confirm")
	if rec.Code != http.StatusOK || !strings.HasPrefix(rec.Body.String(), "JAVA PROFILE") {
		t.Fatalf("the heap dump answered %d %.200s", rec.Code, rec.Body.String())
	}
	t.Logf("%s: heap dump %d bytes, paused %s s", open, rec.Body.Len(), rec.Header().Get(runtimeinspect.HeaderPauseSeconds))
	if rec.Header().Get(runtimeinspect.HeaderPauseSeconds) == "" {
		t.Fatal("the heap dump said no pause")
	}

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
	// The signal was the attach's: the JVM absorbed it, and printed no
	// thread dump of its own.
	logs, err := exec.Command("kubectl", "--context", context, "-n", namespace, "logs", closed, "-c", container).CombinedOutput()
	if err != nil {
		t.Fatalf("the log of %s: %v %s", closed, err, logs)
	}
	if strings.Contains(string(logs), "Full thread dump") {
		t.Fatalf("%s printed a thread dump on its stdout", closed)
	}
	t.Logf("%s: log %d bytes, no thread dump", closed, len(logs))

	// -Xrs: HotSpot opens the socket at start-up when it reduces its signals,
	// so the attach takes it and sends nothing. With that socket gone (a
	// cleaned /tmp), SIGQUIT would end it, so it is refused before anything is
	// sent, setting on and word given; the JVM still answers after.
	withTools(xrs)
	if code, body := post(base(xrs) + "/threads?via=tools"); code != http.StatusOK {
		t.Fatalf("-Xrs with its start-up socket answered %d %v", code, body)
	}
	if out, err := exec.Command("kubectl", "--context", context, "-n", namespace, "exec", xrs, "-c", container, "--",
		"sh", "-c", "rm /tmp/.java_pid1 && ! [ -e /tmp/.java_pid1 ]").CombinedOutput(); err != nil {
		t.Fatalf("removing %s's socket: %v %s", xrs, err, out)
	}
	if code, body := post(base(xrs) + "/threads?via=tools&signal=confirm"); code != http.StatusUnprocessableEntity || body["code"] != "reduced_signals" {
		t.Fatalf("-Xrs answered %d %v", code, body)
	}
	if code, body := post(base(xrs) + "/perfdata?via=tools"); code != http.StatusOK {
		t.Fatalf("-Xrs: the JVM no longer answers its performance file: %d %v", code, body)
	}
	restarts, err := exec.Command("kubectl", "--context", context, "-n", namespace, "get", "pod", xrs,
		"-o", "jsonpath={.status.containerStatuses[0].restartCount}").CombinedOutput()
	if err != nil || string(restarts) != "0" {
		t.Fatalf("%s restarts: %q %v", xrs, restarts, err)
	}
	t.Logf("%s: dumped on its start-up socket; without it refused reduced_signals, 0 restarts", xrs)
	// The socket is open now: the next attach needs no signal.
	if err := s.extras.SetText(context, runtimeinspect.Key, runtimeinspect.SettingAttachSignal, ""); err != nil {
		t.Fatal(err)
	}
	code, body = post(base(closed) + "/threads?via=tools")
	dumped(closed, code, body)
}
