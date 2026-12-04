package metrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The Prometheus panel's tunnels are the one tunnel a cluster marked read-only
// (KT_READONLY_CLUSTERS) still opens: they only read metrics, from the
// monitoring backend the console found, so nothing sent through them can
// change the cluster. Every other door refuses a tunnel there (internal/web's
// refuseReadOnly, internal/forward). This package is handed no marking and
// reads none; the test marks the cluster as a running console would, and the
// probe and the chart session still open their tunnel.
func TestAClusterMarkedReadOnlyStillOpensThePrometheusPanelsTunnels(t *testing.T) {
	t.Setenv("KT_READONLY_CLUSTERS", testCluster)

	prometheus := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case endpointHealth:
			w.Write([]byte("Prometheus is Healthy."))
		default:
			w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[]}}`))
		}
	}))
	defer prometheus.Close()

	// The API server's proxy answers nothing, so only a port-forward reaches
	// Prometheus.
	h := newHarness(t, promService("monitoring", "prometheus", map[string]string{"app": "prometheus"}, "web", 9090))
	h.tunnels.addr = strings.TrimPrefix(prometheus.URL, "http://")
	ctx := context.Background()

	found := h.metrics.Discover(ctx, testCluster, false)
	if found.Kind != KindPrometheus || found.Transport != TransportForward {
		t.Fatalf("on a read-only cluster the probe found kind %q transport %q (%s), want Prometheus through a port-forward",
			found.Kind, found.Transport, found.Detail)
	}
	probed, _ := h.tunnels.counts()
	if probed != 1 {
		t.Fatalf("the probe opened %d tunnels on a read-only cluster, want 1", probed)
	}

	session, err := h.metrics.OpenSession(ctx, testCluster)
	if err != nil {
		t.Fatalf("the chart session on a read-only cluster: %v", err)
	}
	defer session.Close()
	if _, err := session.Query(ctx, "up"); err != nil {
		t.Fatalf("a chart query on a read-only cluster: %v", err)
	}
	if opened, _ := h.tunnels.counts(); opened-probed != 1 {
		t.Fatalf("the chart session opened %d tunnels on a read-only cluster, want 1", opened-probed)
	}
}
