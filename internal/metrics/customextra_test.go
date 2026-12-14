package metrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/extras/custom"
	"github.com/thonicdev/kubetower/internal/identity"
)

// customRecords keeps a custom extra's read records.
type customRecords struct{ got []audit.Record }

func (r *customRecords) Once(_ context.Context, rec audit.Record) error {
	r.got = append(r.got, rec)
	return nil
}

// **A cluster marked read-only** draws the generated custom extra
// (internal/extras/custom/testdata) through the Prometheus panel's own
// tunnel, the one tunnel the marking allows, and what reaches Prometheus is
// a GET on its two read endpoints and nothing else.
func TestAGeneratedCustomExtraIsDrawnOnAReadOnlyClusterThroughThePanelsTunnel(t *testing.T) {
	t.Setenv("KT_READONLY_CLUSTERS", testCluster)

	var mu sync.Mutex
	var reached []string
	prometheus := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		reached = append(reached, r.Method+" "+r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case endpointHealth:
			w.Write([]byte("Prometheus is Healthy."))
		case endpointRange:
			w.Write([]byte(`{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"verb":"GET"},"values":[[1000,"1"],[1060,"2"]]}]}}`))
		default:
			w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1000,"4.67"]}]}}`))
		}
	}))
	defer prometheus.Close()
	h := newHarness(t, promService("monitoring", "prometheus", map[string]string{"app": "prometheus"}, "web", 9090))
	h.tunnels.addr = strings.TrimPrefix(prometheus.URL, "http://")

	raw, err := os.ReadFile(filepath.Join("..", "extras", "custom", "testdata", "generated-extra.json"))
	if err != nil {
		t.Fatal(err)
	}
	store := custom.Open(t.TempDir(), t.Logf)
	p, err := store.Propose(raw, custom.OriginClaude)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Accept(p.ID, p.Version, custom.Hash(raw)); err != nil {
		t.Fatal(err)
	}
	records := &customRecords{}
	engine := &custom.Engine{Store: store, Prometheus: h.metrics, Records: records}
	ctx := identity.With(context.Background(), identity.Who{Name: "anna", Method: "password"})

	views := []string{"total", "errors", "by-verb", "by-code", "top"}
	for _, view := range views {
		d, err := engine.Draw(ctx, testCluster, "apiserver-requests", view)
		if err != nil || len(d.Series) == 0 {
			t.Errorf("view %s on a read-only cluster: %+v %v", view, d, err)
		}
	}
	if len(records.got) != len(views) {
		t.Errorf("%d records for %d views", len(records.got), len(views))
	}
	mu.Lock()
	defer mu.Unlock()
	queries := 0
	for _, r := range reached {
		switch r {
		// Written out, not the package's constants: the test says which
		// endpoints are reads, whatever the code calls them.
		case "GET /api/v1/query", "GET /api/v1/query_range":
			queries++
		case "GET " + endpointHealth:
		default:
			t.Errorf("Prometheus was reached at %q", r)
		}
	}
	if queries != len(views) {
		t.Errorf("%d queries reached Prometheus for %d views: %q", queries, len(views), reached)
	}
}
