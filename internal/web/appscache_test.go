package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/apps"
	"github.com/thonicdev/kubetower/internal/cluster/clustertest"
)

// countedCluster is appsCluster counting every list it answers, by path,
// the namespaces list aside. wideDeployments answers the Deployments across
// every namespace as more than the console reads at once (a continue token
// with every page).
type countedCluster struct {
	appsCluster
	wideDeployments bool
	// added serves a StatefulSet of shop, added since a reading was held.
	added atomic.Bool

	mu     sync.Mutex
	lists  []string
	others []string // every request but a GET: the reviews
}

func (c *countedCluster) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && !strings.HasSuffix(r.URL.Path, "/namespaces") {
		c.mu.Lock()
		c.lists = append(c.lists, r.URL.Path)
		c.mu.Unlock()
	}
	if r.Method != http.MethodGet {
		c.mu.Lock()
		c.others = append(c.others, r.Method+" "+r.URL.Path)
		c.mu.Unlock()
	}
	if c.added.Load() && strings.HasSuffix(r.URL.Path, "/statefulsets") {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"kind": "StatefulSetList", "apiVersion": "apps/v1",
			"metadata": map[string]any{}, "items": []map[string]any{{"metadata": map[string]any{
				"name": "db", "namespace": "shop", "labels": map[string]string{apps.LabelPartOf: "shop"}},
				"spec": map[string]any{"replicas": 1}}}})
		return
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

func (c *countedCluster) takeOthers() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.others
	c.others = nil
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

// A reading one of whose kinds failed is held only briefly; a settled one,
// for the whole hold.
func TestAFailedReadingIsHeldOnlyBriefly(t *testing.T) {
	now := time.Unix(1000, 0)
	held := newAppsCache(func() time.Time { return now })
	ctx := context.Background()
	reads := 0
	read := func(state apps.State) func() (heldReading, error) {
		return func() (heldReading, error) {
			reads++
			return heldReading{Discovery: apps.Discovery{Kinds: []apps.KindRead{{Kind: "Deployment", State: state}}}}, nil
		}
	}
	for _, tc := range []struct {
		state apps.State
		held  bool
	}{{apps.Failed, false}, {apps.Unreviewable, false}, {apps.Read, true}, {apps.Denied, true}} {
		reads = 0
		scope := string(tc.state)
		_, _ = held.reads.ReadAs(ctx, "prod", "console", scope, read(tc.state))
		now = now.Add(appsUnsettledTTL + time.Second)
		_, _ = held.reads.ReadAs(ctx, "prod", "console", scope, read(tc.state))
		if again := reads == 2; again == tc.held {
			t.Errorf("%s: read %d times past %s, want held=%v", tc.state, reads, appsUnsettledTTL, tc.held)
		}
		now = now.Add(appsCacheTTL)
	}
}

// The page's Stop and Start are decided once per held reading, not at every
// poll.
func TestThePagesVerdictsAreHeldWithItsReading(t *testing.T) {
	c := &countedCluster{}
	server := countedServer(t, c)
	q := api.AppQuery{Cluster: "prod", Key: api.AppKey{Origin: "part-of", Namespace: "shop", Name: "shop"}}
	page := func(poll string) {
		t.Helper()
		if _, fail := (apiReads{server}).Application(context.Background(), q); fail != nil {
			t.Fatalf("%s: %+v", poll, fail)
		}
	}
	page("poll 1")
	c.take()
	if len(c.takeOthers()) == 0 {
		t.Fatal("poll 1 made no review: the test would prove nothing")
	}
	page("poll 2")
	if lists, others := c.take(), c.takeOthers(); len(lists)+len(others) != 0 {
		t.Errorf("poll 2 read %v and reviewed %v, want everything held", lists, others)
	}
	if n := server.appsHeld.actions.Len(); n != 1 {
		t.Fatalf("%d verdicts held after two polls, want the page's one", n)
	}
	// Verdicts are filed under their reading's stamp: a reading read again
	// is never paired with the verdicts of the one before.
	app := apps.App{Key: apps.Key{Origin: "part-of", Namespace: "shop", Name: "shop"}}
	server.heldAppActions(context.Background(), "prod", app, nil, []string{"shop"}, 1001)
	server.heldAppActions(context.Background(), "prod", app, nil, []string{"shop"}, 1002)
	if n := server.appsHeld.actions.Len(); n != 3 {
		t.Errorf("%d verdicts held, want one per reading", n)
	}
	// A reading nothing holds (stamp 0) is decided at every request.
	server.heldAppActions(context.Background(), "prod", app, nil, []string{"shop"}, 0)
	if n := server.appsHeld.actions.Len(); n != 3 {
		t.Errorf("%d verdicts held, want none for an unheld reading", n)
	}
}

// A cluster that disconnects drops what the Section held for it.
func TestADisconnectForgetsTheApplications(t *testing.T) {
	c := &countedCluster{}
	server := countedServer(t, c)
	for range 2 {
		if _, fail := (apiReads{server}).Applications(context.Background(), "prod", nil); fail != nil {
			t.Fatal(fail)
		}
	}
	c.take()
	server.forgetCluster("prod")
	if _, fail := (apiReads{server}).Applications(context.Background(), "prod", nil); fail != nil {
		t.Fatal(fail)
	}
	if len(c.take()) == 0 {
		t.Error("after a disconnect: nothing read, want the cluster read again")
	}
}

// Stop and Start read the application's members now, never from the page's
// held reading: a workload added since is stopped too.
func TestStopAndStartReadTheMembersNow(t *testing.T) {
	c := &countedCluster{}
	server := countedServer(t, c)
	q := api.AppQuery{Cluster: "prod", Key: api.AppKey{Origin: "part-of", Namespace: "shop", Name: "shop"}}
	if _, fail := (apiReads{server}).Application(context.Background(), q); fail != nil {
		t.Fatal(fail)
	}
	c.added.Store(true)
	app, err := server.findApp(context.Background(), "prod", apps.Key{Origin: "part-of", Namespace: "shop", Name: "shop"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, m := range app.Members {
		kinds = append(kinds, m.Kind+"/"+m.Name)
	}
	if !slices.Contains(kinds, "StatefulSet/db") {
		t.Errorf("members %v, want the StatefulSet added since the page's reading", kinds)
	}
}
