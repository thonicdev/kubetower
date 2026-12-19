package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/cluster/clustertest"
)

// countedCluster is appsCluster counting every list it answers, by path,
// the namespaces list aside. wideDeployments answers the Deployments across
// every namespace as more than the console reads at once (a continue token
// with every page).
type countedCluster struct {
	appsCluster
	wideDeployments bool

	mu    sync.Mutex
	lists []string
}

func (c *countedCluster) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && !strings.HasSuffix(r.URL.Path, "/namespaces") {
		c.mu.Lock()
		c.lists = append(c.lists, r.URL.Path)
		c.mu.Unlock()
	}
	if c.wideDeployments && r.URL.Path == "/apis/apps/v1/deployments" {
		items := make([]map[string]any, 1000)
		for i := range items {
			items[i] = map[string]any{"metadata": map[string]any{"name": fmt.Sprintf("d-%d", i), "namespace": "far"}}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"kind": "DeploymentList", "apiVersion": "apps/v1",
			"metadata": map[string]any{"continue": "more"}, "items": items})
		return
	}
	c.appsCluster.ServeHTTP(w, r)
}

func (c *countedCluster) take() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.lists
	c.lists = nil
	return out
}

func countedServer(t *testing.T, c *countedCluster) *Server {
	t.Helper()
	t.Setenv("KT_IN_CONTAINER", "0")
	return serverOver(t, clustertest.Serve(t, "prod", c).Kubeconfig)
}

func namespacesNamed(n int) []string {
	out := []string{"shop"}
	for i := 1; i < n; i++ {
		out = append(out, fmt.Sprintf("ns-%d", i))
	}
	return out
}

// Forty namespaces selected: one read of each kind across the cluster, kept
// to them, and nothing read again on the next poll while it is held.
func TestManyNamespacesAreReadOnceAndHeld(t *testing.T) {
	c := &countedCluster{}
	server := countedServer(t, c)
	selection := namespacesNamed(40)
	for poll := 1; poll <= 2; poll++ {
		got, fail := apiReads{server}.Applications(context.Background(), "prod", selection)
		if fail != nil || len(got.Apps) != 1 || got.Apps[0].Name != "shop" {
			t.Fatalf("poll %d: %+v, %+v, want shop", poll, got.Apps, fail)
		}
		lists := c.take()
		if poll == 1 && len(lists) > 12 {
			t.Errorf("poll 1: %d lists, want at most 12: %v", len(lists), lists)
		}
		if poll == 1 {
			for _, path := range lists {
				if strings.Contains(path, "/namespaces/") {
					t.Errorf("poll 1 read %s: a namespace apart", path)
				}
			}
		}
		if poll == 2 && len(lists) != 0 {
			t.Errorf("poll 2: %d lists, want none while the reading is held: %v", len(lists), lists)
		}
	}
	// A Stop or a Start on that cluster lets the next poll read again.
	server.forgetApps("prod")
	if _, fail := (apiReads{server}).Applications(context.Background(), "prod", selection); fail != nil {
		t.Fatalf("after forget: %+v", fail)
	}
	if len(c.take()) == 0 {
		t.Error("after forget: nothing read, want the selection read again")
	}
}

// A kind too large across the cluster: a few namespaces are read apart, more
// than maxReadsApart are refused, naming the kind and the cap.
func TestAWideKindFallsBackApartOnlyForAFewNamespaces(t *testing.T) {
	c := &countedCluster{wideDeployments: true}
	server := countedServer(t, c)

	few := namespacesNamed(pageReadsApart + 1)
	got, fail := apiReads{server}.Applications(context.Background(), "prod", few)
	if fail != nil || len(got.Apps) != 1 {
		t.Fatalf("%d namespaces: %+v, %+v, want shop read apart", len(few), got.Apps, fail)
	}
	apart := 0
	for _, path := range c.take() {
		if strings.Contains(path, "/namespaces/") {
			apart++
		}
	}
	if apart == 0 {
		t.Errorf("%d namespaces: no read apart after the wide read", len(few))
	}

	many := namespacesNamed(maxReadsApart + 1)
	_, fail = apiReads{server}.Applications(context.Background(), "prod", many)
	if fail == nil || fail.State != api.StateUnreadable || fail.Reason.Code != api.CodeNotSupportedHere ||
		!strings.Contains(fail.Reason.Message, "choose at most 10 namespaces: Deployment") {
		t.Fatalf("%d namespaces: %+v, want unreadable, choose at most 10, Deployment named", len(many), fail)
	}
	for _, path := range c.take() {
		if strings.Contains(path, "/namespaces/") {
			t.Errorf("%d namespaces: %s read apart, want none past the cap", len(many), path)
		}
	}
}
