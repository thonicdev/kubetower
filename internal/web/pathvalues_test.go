package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/extras/cnpg"
	"github.com/thonicdev/kubetower/internal/registry"
)

// RefusePathValues in front of the console's own routes and CloudNativePG's:
// a namespace or a name that names no object is refused with 400 before any
// handler runs or the cluster is asked, and an ordinary address goes through.
func TestAnAddressNamingNoObjectIsRefusedBeforeAnyRoute(t *testing.T) {
	cluster := &countingCluster{}
	_, console := appsConsole(t, cluster)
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
	refused = append(refused, "/api/c/prod/apps/argo/%2e%2e/shop", "/api/c/prod/apps/argo/games/%2e%2e")
	for _, at := range refused {
		rec := serve(at)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"invalid_request"`) {
			t.Errorf("%s answered %d %s, want 400 invalid_request", at, rec.Code, rec.Body.String())
		}
	}
	if reached != 0 || cluster.asked.Load() != 0 {
		t.Fatalf("a refused address reached %d handlers and asked the cluster %d times", reached, cluster.asked.Load())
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
