package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// The desktop draws no window beside the console's any more (#460): a flow UI
// opens in the browser, and a CNPG table's ⧉ is not offered in the native
// window. Neither route that asked for one is registered, on any profile.
func TestNoRouteOpensAWindowBesideTheConsoles(t *testing.T) {
	for _, c := range []struct {
		name                  string
		inCluster, replicated bool
	}{
		{"desktop", false, false},
		{"server profile", true, false},
		{"several replicas", false, true},
	} {
		a := New(Deps{
			Sessions: fakeSessions{}, Profile: fakeProfile{}, Clusters: fakeClusters{},
			Settings: fakeSettings{}, Prefs: fakePrefs{}, Reads: fakeReads{},
			Acts: fakeActs{}, Dock: fakeDock{}, Probe: fakeProbe{},
			InCluster: c.inCluster, Replicated: c.replicated,
		})
		for _, path := range []string{"/api/window", "/api/forwards/fwd-1/window"} {
			_, pattern := a.mux.Handler(httptest.NewRequest(http.MethodPost, path, nil))
			if pattern == "POST /api/window" || pattern == "POST /api/forwards/{id}/window" {
				t.Errorf("%s: %s is registered as %q", c.name, path, pattern)
			}
		}
	}
}
