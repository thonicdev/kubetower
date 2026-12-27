package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/thonicdev/kubetower/extras/cnpg"
	"github.com/thonicdev/kubetower/extras/security"
	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/cluster/clustertest"
	"github.com/thonicdev/kubetower/internal/registry"
)

// RefusePathValues in front of the console's own routes and CloudNativePG's:
// a namespace or a name that names no object is refused with 400 before any
// handler runs or the cluster is asked, and an ordinary address goes through.
func TestAnAddressNamingNoObjectIsRefusedBeforeAnyRoute(t *testing.T) {
	var asked atomic.Int64
	cluster := clustertest.Serve(t, "prod", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		http.Error(w, "not served", http.StatusNotFound)
	}))
	t.Setenv("KT_IN_CONTAINER", "0")
	console := http.NewServeMux()
	serverOver(t, cluster.Kubeconfig).Mount(console)
	mux := http.NewServeMux()
	mux.Handle("/", console)
	reached := 0
	for _, route := range cnpg.New().Routes(nil) {
		pattern, err := registry.Pattern("cnpg", route)
		if err != nil {
			t.Fatal(err)
		}
		mux.Handle(pattern, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached++ }))
	}
	// The routes of the console's mux are read through the outer one.
	guarded := RefusePathValues(mux, mux)

	serve := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		guarded.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil).WithContext(asAlice()))
		return rec
	}
	var refused []string
	for _, route := range []string{"/x/prod/cnpg/clusters/%s/%s/tables", "/api/c/prod/r/pods/%s/%s"} {
		for _, bad := range []string{"%2e%2e", "%2E%2E", ".", ".%2e", "%2F", "a%2Fb", ""} {
			refused = append(refused, fmt.Sprintf(route, bad, "main"), fmt.Sprintf(route, "db", bad))
		}
		refused = append(refused, fmt.Sprintf(route, "Db", "main"), fmt.Sprintf(route, "db_x", "main"))
	}
	for _, at := range refused {
		rec := serve(at)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_request"`) {
			t.Errorf("%s answered %d %s, want 400 invalid_request", at, rec.Code, rec.Body.String())
		}
	}
	if reached != 0 || asked.Load() != 0 {
		t.Fatalf("a refused address reached %d handlers and asked the cluster %d times", reached, asked.Load())
	}

	for _, at := range []string{"/x/prod/cnpg/clusters/db/main/tables", "/x/prod/cnpg/clusters/db/main.v2/tables"} {
		if rec := serve(at); rec.Code == http.StatusBadRequest {
			t.Errorf("%s answered 400 %s", at, rec.Body.String())
		}
	}
	if reached != 2 {
		t.Errorf("the ordinary CloudNativePG addresses reached %d handlers, want 2", reached)
	}
	if rec := serve("/api/c/prod/r/pods/default/web"); rec.Code == http.StatusBadRequest {
		t.Errorf("an ordinary object answered 400 %s", rec.Body.String())
	}
}

// A policy's detail is asked for by the name its report gives, namespace/name
// for a namespaced one: that form goes through; anything else that is not a
// name is refused.
func TestAPolicyIsAskedForByItsNameOrNamespaceAndName(t *testing.T) {
	mux := http.NewServeMux()
	reached := 0
	for _, route := range security.New().Routes(nil) {
		pattern, err := registry.Pattern("security", route)
		if err != nil {
			t.Fatal(err)
		}
		mux.Handle(pattern, http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached++ }))
	}
	guarded := RefusePathValues(mux, mux)
	serve := func(name string) int {
		rec := httptest.NewRecorder()
		guarded.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x/prod/security/policies/kyverno/"+name, nil).WithContext(asAlice()))
		return rec.Code
	}
	for _, good := range []string{"require-owner", "team-a%2Fp", "shop%2Frequire-owner"} {
		if code := serve(good); code == http.StatusBadRequest {
			t.Errorf("the policy %s answered 400", good)
		}
	}
	if reached != 3 {
		t.Fatalf("the policies reached %d handlers, want 3", reached)
	}
	for _, bad := range []string{"a%2Fb%2Fc", "%2Fp", "team-a%2F", "team-a%2F%2e%2e", "%2e%2e%2Fp", "team-a%2F.", "a%25b", "team-a%2Fp%5C"} {
		if code := serve(bad); code != http.StatusBadRequest {
			t.Errorf("the policy %s answered %d, want 400", bad, code)
		}
	}
	if reached != 3 {
		t.Errorf("a refused policy reached a handler (%d)", reached)
	}
}

// The API server admits a `\` in the names of RBAC objects: such an object
// opens, and a name that could climb out of a path is still refused.
func TestAnObjectWhoseNameHoldsABackslashOpens(t *testing.T) {
	cluster := clustertest.Serve(t, "prod", http.NotFoundHandler())
	t.Setenv("KT_IN_CONTAINER", "0")
	console := http.NewServeMux()
	serverOver(t, cluster.Kubeconfig).Mount(console)
	mux := http.NewServeMux()
	mux.Handle("/", console)
	guarded := RefusePathValues(mux, mux)
	serve := func(path string) int {
		rec := httptest.NewRecorder()
		guarded.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil).WithContext(asAlice()))
		return rec.Code
	}
	for _, route := range []string{"/api/c/prod/r/clusterroles/", "/api/c/prod/r/roles/shop/"} {
		if code := serve(route + "a%5Cb"); code == http.StatusBadRequest {
			t.Errorf("%sa%%5Cb answered 400", route)
		}
		for _, bad := range []string{"..%5Cx", "x%5C..", "a%5C.%5Cb", "a%5C%2e%2e%2Fb", "a%2Fb", "a%25b", "a%00b", "a%0Ab"} {
			if code := serve(route + bad); code != http.StatusBadRequest {
				t.Errorf("%s%s answered %d, want 400", route, bad, code)
			}
		}
	}
	// Only an object's own page takes one.
	if code := serve("/api/c/prod/helm/shop/a%5Cb"); code != http.StatusBadRequest {
		t.Errorf("a Helm release answered %d, want 400", code)
	}
}

// The rules on {ns} and {node}, and the bounds of a namespace and a name,
// read on a router of their own: no route of the console uses {ns} or {node}
// today, and the rule must hold for the first that does.
func TestEveryNamedValueKeepsItsRule(t *testing.T) {
	mux := http.NewServeMux()
	for _, pattern := range []string{"GET /x/{cluster}/z/ns/{ns}/x", "GET /x/{cluster}/z/node/{node}", "GET /x/{cluster}/z/obj/{namespace}/{name}"} {
		mux.HandleFunc(pattern, func(http.ResponseWriter, *http.Request) {})
	}
	long := strings.Repeat("a", 63)
	for path, want := range map[string]bool{
		"/x/prod/z/ns/shop/x":             true,
		"/x/prod/z/ns/Shop/x":             false,
		"/x/prod/z/ns/" + long + "/x":     true,
		"/x/prod/z/ns/" + long + "a/x":    false,
		"/x/prod/z/node/worker-1":         true,
		"/x/prod/z/node/a%2Fb":            false,
		"/x/prod/z/node/a%25b":            false,
		"/x/prod/z/obj/shop/web":          true,
		"/x/prod/z/obj/" + long + "a/web": false,
		"/x/prod/z/obj/shop/100%25":       false,
		"/x/prod/z/obj/shop/a%2Fb":        false,
	} {
		problem := api.PathValueProblem(mux, httptest.NewRequest(http.MethodGet, path, nil))
		if (problem == "") != want {
			t.Errorf("%s: problem %q, want accepted %v", path, problem, want)
		}
	}
}

// A control character anywhere, a `\` in a name, and a `.` or `..` part of an
// escaped segment, whatever value it is, are refused.
func TestNoSegmentHoldsAControlCharacterOrADotPart(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /x/{cluster}/z/pod/{namespace}/{name}/{container}", func(http.ResponseWriter, *http.Request) {})
	for path, want := range map[string]bool{
		"/x/prod/z/pod/shop/web/app":       true,
		"/x/prod/z/pod/shop/a%00b/app":     false,
		"/x/prod/z/pod/shop/web/a%0Ab":     false,
		"/x/prod/z/pod/shop/..%5Cx/app":    false,
		"/x/prod/z/pod/shop/web/..%2Fx":    false,
		"/x/prod/z/pod/shop/web/a%2F.%2Fb": false,
		"/x/prod/z/pod/shop/web/a%2F.b":    true,
	} {
		problem := api.PathValueProblem(mux, httptest.NewRequest(http.MethodGet, path, nil))
		if (problem == "") != want {
			t.Errorf("%s: problem %q, want accepted %v", path, problem, want)
		}
	}
}
