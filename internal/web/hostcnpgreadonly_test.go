package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/thonicdev/kubetower/extras/cnpg"
	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/metrics"
)

// The Postgres page on a cluster marked read-only, through the console's own
// extension host rather than a fake of it: the page resolves CloudNativePG's
// Cluster kind and reads the Cluster through the host, then asks it for a
// tunnel, and the host's refusal is what keeps the application Secret unread.
// extras/cnpg's own test hands the page the refusal; this one would fail if
// Host.Forward stopped refusing, or if the page read the Secret first.

// pgAPIServer is an API server holding one CloudNativePG cluster, db/pg: its
// CRD, the Cluster, its instance pg-1 and its application Secret. It records
// every path it is asked.
type pgAPIServer struct {
	mu    sync.Mutex
	paths []string
}

func (s *pgAPIServer) asked() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.paths...)
}

// askedSecrets is every request this server took for a Secret.
func (s *pgAPIServer) askedSecrets() []string {
	var out []string
	for _, p := range s.asked() {
		if strings.Contains(p, "/secrets") {
			out = append(out, p)
		}
	}
	return out
}

func (s *pgAPIServer) start(t *testing.T) string {
	t.Helper()
	write := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	list := func(w http.ResponseWriter, items ...any) {
		if items == nil {
			items = []any{}
		}
		write(w, map[string]any{"apiVersion": "v1", "kind": "List", "metadata": map[string]any{"resourceVersion": "9"}, "items": items})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.paths = append(s.paths, r.Method+" "+r.URL.Path)
		s.mu.Unlock()
		switch r.URL.Path {
		case "/apis/apiextensions.k8s.io/v1/customresourcedefinitions":
			list(w, map[string]any{"apiVersion": "apiextensions.k8s.io/v1", "kind": "CustomResourceDefinition",
				"metadata": map[string]any{"name": "clusters.postgresql.cnpg.io"},
				"spec": map[string]any{"group": "postgresql.cnpg.io", "scope": "Namespaced",
					"names":    map[string]any{"kind": "Cluster", "plural": "clusters", "singular": "cluster"},
					"versions": []any{map[string]any{"name": "v1", "served": true, "storage": true}}}})
		case "/apis/postgresql.cnpg.io/v1/namespaces/db/clusters":
			list(w, map[string]any{"apiVersion": "postgresql.cnpg.io/v1", "kind": "Cluster",
				"metadata": map[string]any{"name": "pg", "namespace": "db", "resourceVersion": "5"},
				"spec":     map[string]any{"instances": int64(1)},
				"status":   map[string]any{"writeService": "pg-rw", "currentPrimary": "pg-1"}})
		case "/api/v1/namespaces/db/pods":
			list(w, map[string]any{"apiVersion": "v1", "kind": "Pod",
				"metadata": map[string]any{"name": "pg-1", "namespace": "db", "labels": map[string]any{"cnpg.io/cluster": "pg"}},
				"status":   map[string]any{"phase": "Running"}})
		case "/api/v1/namespaces/db/secrets/pg-app":
			write(w, map[string]any{"apiVersion": "v1", "kind": "Secret",
				"metadata": map[string]any{"name": "pg-app", "namespace": "db", "resourceVersion": "3"},
				// Fictive: app / not-a-password / shop.
				"data": map[string]any{"username": "YXBw", "password": "bm90LWEtcGFzc3dvcmQ=", "dbname": "c2hvcA=="}})
		default:
			http.Error(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// pgTunnels digs a tunnel that names the pod it reached, pg-1, so the page
// goes on to the Secret whenever the tunnel is opened.
type pgTunnels struct {
	mu  sync.Mutex
	dug int
	// at is where the tunnel's far end answers; "" is nowhere.
	at string
}

type pgTunnel struct{ fakeTunnel }

func (*pgTunnel) Pod() (string, bool) { return "pg-1", true }

func (f *pgTunnels) Open(context.Context, string, string, string, int) (metrics.Tunnel, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dug++
	// Unless a test says where: nothing listens there, and an unmarked
	// cluster's page stops at the dial.
	addr := f.at
	if addr == "" {
		addr = "127.0.0.1:1"
	}
	return &pgTunnel{fakeTunnel{addr: addr, done: make(chan struct{})}}, nil
}

func (f *pgTunnels) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dug
}

// pgPage is the Postgres page mounted on a console over pgAPIServer, as the
// cluster `prod`, marked read-only when marked is true.
func pgPage(t *testing.T, marked bool) (*http.ServeMux, *pgAPIServer, *pgTunnels, *accesstest.Reviews, *revealSink) {
	t.Helper()
	fake := &pgAPIServer{}
	url := fake.start(t)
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
	reviews := &accesstest.Reviews{Answer: func(accesstest.Question) (bool, error) { return true, nil }}
	sink := &revealSink{}
	gate := access.New(access.Options{Reviews: reviews.For, InCluster: true, Audit: audit.New(sink)})
	dig := &pgTunnels{}
	s, err := New(Options{Clusters: manager, Tunnels: dig, InCluster: true, Access: gate,
		ReadOnly: func(name string) bool { return marked && name == "prod" }})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	for _, route := range cnpg.New().Routes(s.hostFor(cnpg.Key)) {
		mux.Handle(route.Method+" /x/{cluster}/"+cnpg.Key+route.Pattern, route.Handler)
	}
	return mux, fake, dig, reviews, sink
}

func servePg(mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(grace())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, request)
	return rec
}

var pgReads = []struct{ method, path, body string }{
	{http.MethodGet, "/x/prod/cnpg/clusters/db/pg/stats", ""},
	{http.MethodGet, "/x/prod/cnpg/clusters/db/pg/tables", ""},
	{http.MethodPost, "/x/prod/cnpg/clusters/db/pg/tables/public/orders", "{}"},
}

func TestThePostgresPageOnAReadOnlyClusterIsRefusedByTheHostBeforeItsSecretIsRead(t *testing.T) {
	for _, read := range pgReads {
		t.Run(read.method+" "+read.path, func(t *testing.T) {
			mux, fake, dig, reviews, sink := pgPage(t, true)
			rec := servePg(mux, read.method, read.path, read.body)
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"read_only"`) {
				t.Fatalf("answered %d %s, want 403 with the read-only code", rec.Code, rec.Body.String())
			}
			if secrets := fake.askedSecrets(); len(secrets) != 0 {
				t.Errorf("the Secret was read on a read-only cluster: %v", secrets)
			}
			for _, q := range reviews.Asked() {
				if q.Attributes.Resource == "secrets" {
					t.Errorf("a Secret read was reviewed on a read-only cluster: %+v", q.Attributes)
				}
			}
			if dig.count() != 0 {
				t.Errorf("%d tunnels dug on a read-only cluster", dig.count())
			}
			got := sink.records(t)
			onlyARefusal(t, got, audit.PortForward, cnpg.Key)
			if got[0].Namespace != "db" || got[0].Name != "" || got[0].Target != "pg-rw" {
				t.Errorf("the refusal names %+v, want no pod in db, targeting pg-rw", got[0])
			}
		})
	}
}

// The control: the same page on a cluster not marked read-only digs the tunnel
// and reads the Secret, so the test above sees a refusal and not a fixture that
// never reaches either.
func TestThePostgresPageOnAnUnmarkedClusterReachesItsSecret(t *testing.T) {
	for _, read := range pgReads {
		t.Run(read.method+" "+read.path, func(t *testing.T) {
			mux, fake, dig, _, _ := pgPage(t, false)
			rec := servePg(mux, read.method, read.path, read.body)
			if rec.Code == http.StatusForbidden {
				t.Fatalf("an unmarked cluster refused: %s", rec.Body.String())
			}
			if dig.count() != 1 || len(fake.askedSecrets()) == 0 {
				t.Errorf("dug %d tunnels and read Secrets %v, want one tunnel and pg-app read (answered %d %s)",
					dig.count(), fake.askedSecrets(), rec.Code, rec.Body.String())
			}
		})
	}
}
