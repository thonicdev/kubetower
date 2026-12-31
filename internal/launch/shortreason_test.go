package launch

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/auth"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/health"
)

// A kubeconfig broken while the console runs gives the probes the short reason
// a start without a cluster gives: the file, then its line or a few set words.
func TestTheProbesGiveOneShortReasonForABrokenKubeconfig(t *testing.T) {
	const body = "apiVersion: v1\nkind: Config\nusers:\n- name: u\n  user:\n    "
	for name, c := range map[string]struct{ broken, why string }{
		"an unknown alias": {body + "token: *other\n", "not a kubeconfig"},
		"another kind":     {"apiVersion: v1\nkind: Other\n", "not a kubeconfig"},
		"another version":  {"apiVersion: other\nkind: Config\n", "not a kubeconfig"},
		"two values":       {body + "token: a: b\n", "line 6: mapping values are not allowed in this context"},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config")
			good, err := os.ReadFile(twoContexts(t))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, good, 0o600); err != nil {
				t.Fatal(err)
			}
			clusters, err := cluster.NewManager(path)
			if err != nil {
				t.Fatal(err)
			}
			probe := health.New(health.Options{Clusters: clusters, Kubeconfig: cluster.Kubeconfig{path}, StartsEmpty: true})
			handler, _ := probedConsole(t, probe, "127.0.0.1:5823", false)
			if err := os.WriteFile(path, []byte(c.broken), 0o600); err != nil {
				t.Fatal(err)
			}

			// The whole answer: the file and the reason.
			want := "the kubeconfig no longer reads: " + path + ": " + c.why
			ready := ask(handler, http.MethodGet, api.ReadinessPath, "localhost:5823")
			var problem struct{ Detail string }
			if err := json.Unmarshal(ready.Body.Bytes(), &problem); err != nil {
				t.Fatal(err)
			}
			if ready.Code != http.StatusServiceUnavailable || problem.Detail != want {
				t.Errorf("%s answered %d %q, want 503 %q", api.ReadinessPath, ready.Code, problem.Detail, want)
			}
			plain := ask(handler, http.MethodGet, auth.HealthPath, "localhost:5823")
			if got := plain.Body.String(); plain.Code != http.StatusServiceUnavailable || got != "degraded: "+want+"\n" {
				t.Errorf("%s answered %d %q, want 503 and the same reason", auth.HealthPath, plain.Code, got)
			}
		})
	}
}

// The same where another file reads, from the start on.
func TestTheProbesGiveTheShortReasonBesideAFileThatReads(t *testing.T) {
	for name, content := range map[string]string{
		"an unknown alias": "apiVersion: v1\nkind: Config\nusers:\n- name: u\n  user:\n    token: *other\n",
		"another kind":     "apiVersion: v1\nkind: Other\n",
		"another version":  "apiVersion: other\nkind: Config\n",
	} {
		t.Run(name, func(t *testing.T) {
			good, broken := twoContexts(t), filepath.Join(t.TempDir(), "broken")
			if err := os.WriteFile(broken, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			clusters := cluster.NewWaitingManager(good, broken)
			if len(clusters.Contexts()) != 2 {
				t.Fatalf("contexts %v, want those of the file that reads", clusters.Contexts())
			}
			probe := health.New(health.Options{Clusters: clusters, Kubeconfig: cluster.Kubeconfig{good, broken}, StartsEmpty: true})
			handler, _ := probedConsole(t, probe, "127.0.0.1:5823", false)
			want := "the kubeconfig does not read: " + broken + ": not a kubeconfig"
			var problem struct{ Detail string }
			if err := json.Unmarshal(ask(handler, http.MethodGet, api.ReadinessPath, "localhost:5823").Body.Bytes(), &problem); err != nil || problem.Detail != want {
				t.Errorf("%s answered %q (%v), want %q", api.ReadinessPath, problem.Detail, err, want)
			}
			if got := ask(handler, http.MethodGet, auth.HealthPath, "localhost:5823").Body.String(); got != "degraded: "+want+"\n" {
				t.Errorf("%s answered %q, want the same reason", auth.HealthPath, got)
			}
		})
	}
}
