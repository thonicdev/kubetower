package web

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/extras/runtimeinspect"
	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/extras"
	"github.com/thonicdev/kubetower/internal/identity"
	"github.com/thonicdev/kubetower/internal/registry"
)

// Against a real cluster, when KT_TEST_PYSPY names it: a Python container's
// stacks and a 10-second flame graph read through the Runtime Inspector's
// routes as the tab reads them - needs_tools, the plan (root, SYS_PTRACE), the
// add on a confirmed click, the stacks, the record - and the process never
// stopped: its own heartbeat, a line every 50 ms with time.time(), has no gap
// above 100 ms over the whole run. Skipped otherwise.
//
// KT_TEST_PYSPY is `context/namespace/pod,pod…`, each pod's container `app`
// running python:3.13-slim with that heartbeat and no CPU limit (a limit's
// throttling alone makes gaps past 100 ms), one as root and one as a non-root
// user on a node with kernel.yama.ptrace_scope 1; KT_TOOLS_IMAGE is
// the kubetower-tools image pinned by digest:
//
//	KT_TEST_PYSPY=kind-kubetower/kt-pyspy/hb-root,hb-user \
//	KT_TOOLS_IMAGE=ghcr.io/thonicdev/kubetower-tools@sha256:… go test ./internal/web/ -run LivePySpy -v
func TestLivePySpy(t *testing.T) {
	where := os.Getenv("KT_TEST_PYSPY")
	if where == "" || os.Getenv("KT_TOOLS_IMAGE") == "" {
		t.Skip("KT_TEST_PYSPY names no pod")
	}
	parts := strings.Split(where, "/")
	if len(parts) != 3 {
		t.Fatalf("KT_TEST_PYSPY is context/namespace/pod,pod…, not %q", where)
	}
	context, namespace := parts[0], parts[1]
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

	for _, pod := range strings.Split(parts[2], ",") {
		t.Run(pod, func(t *testing.T) {
			base := "/x/" + context + "/runtime/pod/" + namespace + "/" + pod + "/app"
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
			start := time.Now()
			if code, body := post(base + "/python/stacks"); code != http.StatusConflict || body["code"] != "needs_tools" {
				t.Fatalf("with no tool container answered %d %v, want 409 needs_tools", code, body)
			}
			code, body := post(base + "/toolbox?purpose=python")
			if code != http.StatusOK || body["planned"] != true || body["user"] != float64(0) || body["group"] != float64(0) {
				t.Fatalf("the plan answered %d %v", code, body)
			}
			if code, body = post(base + "/toolbox?purpose=python&confirm=confirm"); code != http.StatusOK {
				t.Fatalf("the add answered %d %v", code, body)
			}
			t.Logf("tool container %v as %v:%v, capabilities %v", body["name"], body["user"], body["group"], body["capabilities"])

			code, body = post(base + "/python/stacks")
			if code != http.StatusOK || body["threads"].(float64) < 2 {
				t.Fatalf("the stacks answered %d %v", code, body)
			}
			groups := body["groups"].([]any)
			t.Logf("%v threads in %d stacks, ptrace_scope %v", body["threads"], len(groups), body["scope"])

			code, body = post(base + "/python/record?seconds=10&confirm=confirm")
			if code != http.StatusOK || body["samples"].(float64) == 0 {
				t.Fatalf("the record answered %d %v", code, body)
			}
			t.Logf("record: %v samples, %v errors, %v threads", body["samples"], body["errors"], body["threads"])
			end := time.Now()

			gap, beats := heartbeatGap(t, context, namespace, pod, start, end)
			t.Logf("%d heartbeats over %s, longest gap %s", beats, end.Sub(start).Round(time.Millisecond), gap)
			if beats < int(end.Sub(start)/(100*time.Millisecond)) || gap > 100*time.Millisecond {
				t.Errorf("the process stopped: %d heartbeats, a gap of %s", beats, gap)
			}
		})
	}
}

// heartbeatGap is the longest gap between two `hb <unix time>` lines the pod
// printed between from and to, and how many there were.
func heartbeatGap(t *testing.T, context, namespace, pod string, from, to time.Time) (time.Duration, int) {
	t.Helper()
	out, err := exec.Command("kubectl", "--context", context, "-n", namespace, "logs", pod, "-c", "app", //nolint:gosec // a test's own fixed arguments
		"--since="+strconv.Itoa(int(time.Since(from).Seconds())+5)+"s").Output()
	if err != nil {
		t.Fatal(err)
	}
	var beats []float64
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 || fields[0] != "hb" {
			continue
		}
		v, err := strconv.ParseFloat(fields[1], 64)
		if err != nil {
			continue
		}
		at := time.Unix(0, int64(v*1e9))
		if !at.Before(from) && !at.After(to) {
			beats = append(beats, v)
		}
	}
	var longest time.Duration
	for i := 1; i < len(beats); i++ {
		if d := time.Duration((beats[i] - beats[i-1]) * 1e9); d > longest {
			longest = d
		}
	}
	return longest, len(beats)
}
