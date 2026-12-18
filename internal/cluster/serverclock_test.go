package cluster

import (
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/cluster/clustertest"
)

// A client's ServerNow follows the Date its API server answers with: this
// process's time until an answer, then the server's, an hour ahead here.
func TestServerNowFollowsTheAPIServersDate(t *testing.T) {
	t.Setenv("KT_IN_CONTAINER", "0")
	ahead := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Date", time.Now().Add(time.Hour).UTC().Format(http.TimeFormat))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"major":"1","minor":"34","gitVersion":"v1.34.0"}`))
	})
	manager, err := NewManager(clustertest.Serve(t, "skewed", ahead).Kubeconfig)
	if err != nil {
		t.Fatal(err)
	}
	client, err := manager.Client("skewed")
	if err != nil {
		t.Fatal(err)
	}
	if d := client.ServerNow().Sub(time.Now()); d < -time.Second || d > time.Second {
		t.Fatalf("before any answer ServerNow is %v from this process's clock, want none", d)
	}
	if _, err := client.Clients.Discovery().ServerVersion(); err != nil {
		t.Fatal(err)
	}
	if d := client.ServerNow().Sub(time.Now()); d < time.Hour-2*time.Second || d > time.Hour+time.Second {
		t.Errorf("after an answer dated an hour ahead, ServerNow is %v ahead, want an hour", d)
	}
}

// A cluster served under a base path, as behind a proxy serving several:
// the client the manager builds reads its answers below that path into the
// clock, so the manager hands the transport the path.
func TestTheManagersClientReadsTheClockUnderTheServersBasePath(t *testing.T) {
	t.Setenv("KT_IN_CONTAINER", "0")
	const root = "/k8s/clusters/c-1"
	ahead := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, root+"/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Date", time.Now().Add(time.Hour).UTC().Format(http.TimeFormat))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"major":"1","minor":"34","gitVersion":"v1.34.0"}`))
	})
	served := clustertest.Serve(t, "proxied", ahead)
	doc, err := os.ReadFile(served.Kubeconfig)
	if err != nil {
		t.Fatal(err)
	}
	url := served.Server.URL
	if err := os.WriteFile(served.Kubeconfig, []byte(strings.Replace(string(doc), url, url+root, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	manager, err := NewManager(served.Kubeconfig)
	if err != nil {
		t.Fatal(err)
	}
	client, err := manager.Client("proxied")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Clients.Discovery().ServerVersion(); err != nil {
		t.Fatal(err)
	}
	if d := client.ServerNow().Sub(time.Now()); d < time.Hour-2*time.Second || d > time.Hour+time.Second {
		t.Errorf("after an answer under %s dated an hour ahead, ServerNow is %v ahead, want an hour", root, d)
	}
}

// A proxied answer, or an aggregated API's, keeps its backend's Date, on
// another machine's clock: it does not move ServerNow. The clock transport
// also lets client-go reach the transport beneath it.
func TestAProxiedAnswerDoesNotMoveTheServerClock(t *testing.T) {
	behind := roundTripFunc(func(*http.Request) (*http.Response, error) {
		h := http.Header{}
		h.Set("Date", time.Now().Add(-time.Hour).UTC().Format(http.TimeFormat))
		return &http.Response{StatusCode: http.StatusOK, Header: h, Body: http.NoBody}, nil
	})
	clock := &serverClock{}
	tr := &clockTransport{base: behind, clock: clock}
	for _, path := range []string{"/api/v1/nodes/n1/proxy/stats/summary",
		"/api/v1/namespaces/mon/services/prometheus:9090/proxy/api/v1/query", "/api/v1/namespaces/a/pods/p/proxy/",
		"/apis/metrics.k8s.io/v1beta1/nodes", "/apis/custom.metrics.k8s.io/v1beta1", "/apis", "/healthz"} {
		req, _ := http.NewRequest(http.MethodGet, "https://k"+path, nil)
		if _, err := tr.RoundTrip(req); err != nil {
			t.Fatal(err)
		}
		if clock.known.Load() {
			t.Fatalf("%s moved the server clock", path)
		}
	}
	for _, path := range []string{"/api/v1/namespaces/a/pods/proxy", "/api/v1/namespaces/proxy/pods",
		"/version", "/apis/apps/v1/deployments"} {
		clock.known.Store(false)
		req, _ := http.NewRequest(http.MethodGet, "https://k"+path, nil)
		if _, err := tr.RoundTrip(req); err != nil {
			t.Fatal(err)
		}
		if !clock.known.Load() {
			t.Errorf("%s, the API server's own answer, did not set the clock", path)
		}
	}
	if tr.WrappedRoundTripper() == nil {
		t.Error("no transport beneath")
	}
}

// A server under a base path, as behind a proxy serving several clusters:
// its own answers below that path set the clock, and the same paths at the
// host's root, outside it, do not.
func TestTheServerClockReadsAnswersBelowTheServersBasePath(t *testing.T) {
	ahead := roundTripFunc(func(*http.Request) (*http.Response, error) {
		h := http.Header{}
		h.Set("Date", time.Now().Add(time.Hour).UTC().Format(http.TimeFormat))
		return &http.Response{StatusCode: http.StatusOK, Header: h, Body: http.NoBody}, nil
	})
	clock := &serverClock{}
	tr := &clockTransport{base: ahead, clock: clock, root: "/k8s/clusters/c-1"}
	for path, want := range map[string]bool{
		"/k8s/clusters/c-1/api/v1/pods":                      true,
		"/k8s/clusters/c-1/version":                          true,
		"/k8s/clusters/c-1/apis/apps/v1/deployments":         true,
		"/k8s/clusters/c-1/api/v1/nodes/n1/proxy/stats":      false,
		"/k8s/clusters/c-1/apis/metrics.k8s.io/v1beta1/pods": false,
		"/api/v1/pods":                   false,
		"/k8s/clusters/c-10/api/v1/pods": false,
	} {
		clock.known.Store(false)
		req, _ := http.NewRequest(http.MethodGet, "https://k"+path, nil)
		if _, err := tr.RoundTrip(req); err != nil {
			t.Fatal(err)
		}
		if clock.known.Load() != want {
			t.Errorf("%s set the clock: %v, want %v", path, clock.known.Load(), want)
		}
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
