package web

import (
	"net/http"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/cluster/clustertest"
	"github.com/thonicdev/kubetower/internal/extras"
)

// An extension's switch is one for every cluster; whether it can run on one
// cluster is that cluster's answer. An extension that is on and requires a
// resource the cluster does not serve is unavailable there: its route answers
// 404 naming the resource, the menu leaves it out, and its listing row says
// not_served. On a cluster that serves it, the same switch reaches the page.

// requiringServer is a desktop console in front of one cluster, prod, serving
// the Gateway API or not, with the requiring fixture turned on and the
// extension routes mounted.
func requiringServer(t *testing.T, gatewayAPI bool) (*Server, *http.ServeMux) {
	t.Helper()
	t.Setenv(extras.EnvExtras, "")
	s := projectServer(t, apiServer{gatewayAPI: gatewayAPI})
	s.extras = extras.New(t.TempDir(), []string{"prod"}, nil)
	if err := s.extras.Set(fixtureRequiringKey, true); err != nil {
		t.Fatalf("turning %s on: %v", fixtureRequiringKey, err)
	}
	mux := http.NewServeMux()
	s.mountExtensions(mux)
	return s, mux
}

// **Not served here**: the route answers 404 not_found naming the resource,
// the menu has no entry, the listing row says not_served - and the switch is
// still on, for every cluster.
func TestAnExtensionThatIsOnIsUnavailableOnAClusterThatDoesNotServeWhatItRequires(t *testing.T) {
	s, mux := requiringServer(t, false)

	for what, path := range extraRoutes(fixtureRequiringKey) {
		rec := reach(mux, alice, path)
		if rec.Code != http.StatusNotFound || problemCode(rec) != string(api.ProblemNotFound) ||
			!strings.Contains(rec.Body.String(), fixtureRequired+" is not served on this cluster.") ||
			strings.Contains(rec.Body.String(), "reached") {
			t.Errorf("%s on a cluster without %s answered %d %q, want 404 not_found naming it",
				what, fixtureRequired, rec.Code, firstLine(rec.Body.String()))
		}
	}
	if menuHas(t, s, alice, fixtureRequiringKey) {
		t.Error("the menu offers an extension the cluster cannot run")
	}
	row := listed(t, s, alice)[fixtureRequiringKey]
	if !row.Enabled {
		t.Error("the switch reads off: unavailable on one cluster is not off")
	}
	if row.Unavailable == nil || row.Unavailable.Code != api.UnavailableNotServed ||
		!strings.Contains(row.Unavailable.Reason, fixtureRequired) {
		t.Errorf("the listing row's unavailable is %+v, want not_served naming %s", row.Unavailable, fixtureRequired)
	}
	// An extension that requires nothing is not held to it.
	if row := listed(t, s, alice)[fixtureKey]; row.Unavailable != nil {
		t.Errorf("an extension that requires nothing is unavailable: %+v", row.Unavailable)
	}
}

// **Served here**: the same switch reaches every route, the menu draws the
// entry, and the listing row carries no unavailable.
func TestAnExtensionThatIsOnRunsOnAClusterThatServesWhatItRequires(t *testing.T) {
	s, mux := requiringServer(t, true)

	for what, path := range extraRoutes(fixtureRequiringKey) {
		if rec := reach(mux, alice, path); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "reached "+what) {
			t.Errorf("%s on a cluster serving %s answered %d %q", what, fixtureRequired, rec.Code, firstLine(rec.Body.String()))
		}
	}
	if !menuHas(t, s, alice, fixtureRequiringKey) {
		t.Error("the menu leaves out an extension the cluster can run")
	}
	if row := listed(t, s, alice)[fixtureRequiringKey]; row.Unavailable != nil {
		t.Errorf("the listing row says unavailable on a cluster serving %s: %+v", fixtureRequired, row.Unavailable)
	}
}

// **Two clusters behind one console**: one switch, and each cluster's own
// answer, asked of that cluster - prod serves no Gateway API, staging does -
// in either order, so nothing one cluster answered is taken for the other's.
func TestOneSwitchIsAvailableWhereEachClusterServesWhatItRequires(t *testing.T) {
	t.Setenv("KT_IN_CONTAINER", "0")
	t.Setenv(extras.EnvExtras, "")
	prod := clustertest.Serve(t, "prod", apiServer{gatewayAPI: false})
	staging := clustertest.Serve(t, "staging", apiServer{gatewayAPI: true})
	manager, err := cluster.NewManager(prod.Kubeconfig, staging.Kubeconfig)
	if err != nil {
		t.Fatal(err)
	}
	for _, order := range [][]string{{"prod", "staging"}, {"staging", "prod"}} {
		s, err := New(Options{Clusters: manager})
		if err != nil {
			t.Fatal(err)
		}
		s.extras = extras.New(t.TempDir(), []string{"prod", "staging"}, nil)
		if err := s.extras.Set(fixtureRequiringKey, true); err != nil {
			t.Fatal(err)
		}
		mux := http.NewServeMux()
		s.mountExtensions(mux)
		for _, name := range order {
			rows, failure := apiClusters{s}.Extensions(as(alice), name)
			if failure != nil {
				t.Fatalf("%s: %+v", name, failure)
			}
			var row api.Extension
			for _, each := range rows {
				if each.Key == fixtureRequiringKey {
					row = each
				}
			}
			served := name == "staging"
			if !row.Enabled || (row.Unavailable == nil) != served {
				t.Errorf("%v, %s: enabled %v, unavailable %+v", order, name, row.Enabled, row.Unavailable)
			}
			rec := reach(mux, alice, "/x/"+name+"/"+fixtureRequiringKey+"/")
			if want := map[bool]int{true: http.StatusOK, false: http.StatusNotFound}[served]; rec.Code != want {
				t.Errorf("%v, %s: the page answered %d, want %d", order, name, rec.Code, want)
			}
		}
	}
}

// **Discovery that fails is not "not served"**: the cluster's answer could
// not be read, and the extension is left available - its own page then says
// what it can read - rather than hidden on a cluster that may serve it.
func TestAnExtensionIsLeftAvailableWhereDiscoveryFails(t *testing.T) {
	t.Setenv(extras.EnvExtras, "")
	s := projectServer(t, apiServer{refuse: true})
	s.extras = extras.New(t.TempDir(), []string{"prod"}, nil)
	if err := s.extras.Set(fixtureRequiringKey, true); err != nil {
		t.Fatal(err)
	}
	if row := listed(t, s, alice)[fixtureRequiringKey]; row.Unavailable != nil {
		t.Errorf("a failed discovery hid the extension: %+v", row.Unavailable)
	}
}
