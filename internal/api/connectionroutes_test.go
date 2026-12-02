package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

var connectionAddresses = []string{
	"/api/c/prod/disconnect",
	"/api/c/prod/connect",
	"/api/c/prod/reconnect",
}

// The rail's connection menu is the local profile's: under the server profile
// a disconnect would cut every person's connection, so the routes do not
// exist there, and the local profile has all three.
func TestTheConnectionRoutesAreTheLocalProfiles(t *testing.T) {
	for _, inCluster := range []bool{false, true} {
		a := New(Deps{Clusters: fakeClusters{}, InCluster: inCluster})
		for _, path := range connectionAddresses {
			req := httptest.NewRequest(http.MethodPost, path, nil)
			_, pattern := a.mux.Handler(req)
			if inCluster && pattern != "" {
				t.Errorf("POST %s is registered under the server profile as %q", path, pattern)
			}
			if !inCluster && pattern == "" {
				t.Errorf("POST %s is not registered on the local profile", path)
			}
		}
	}
}
