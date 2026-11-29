package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/extras/argocd"
	"github.com/thonicdev/kubetower/extras/cnpg"
	"github.com/thonicdev/kubetower/internal/extras"
	"github.com/thonicdev/kubetower/internal/registry"
)

// TestAnExtensionRouteStartedByAnotherSiteIsRefusedBeforeItsHandler: the
// session cookie is Lax, so a top-level GET from another site carries it and
// sends no Origin. CloudNativePG's stats, tables and lag and Argo CD's
// resource are GETs that open a tunnel, run psql or read a configured Secret:
// each, and every other route of those two extensions, is refused by the gate
// when the browser says another site started it, or when it carries a foreign
// Origin, and its handler is never entered.
//
// The routes are the extensions' own methods and patterns, mounted under the
// fixture's key, one mux per extension, so the per-cluster switch can be
// turned on for the controls;
// the gate reads nothing of the key before it refuses. Each handler is replaced
// by one that records it was reached, so nothing reaches a cluster.
func TestAnExtensionRouteStartedByAnotherSiteIsRefusedBeforeItsHandler(t *testing.T) {
	t.Setenv(extras.EnvExtras, "")
	const here = "prod"
	server := navFixture(t, here)
	server.extras = extras.New(t.TempDir(), []string{here}, nil)
	if err := server.extras.SetOn(here, fixtureKey, true); err != nil {
		t.Fatal(err)
	}

	type mounted struct {
		from, method, path string
		mux                *http.ServeMux
	}
	reached := map[string]int{}
	var routes []mounted
	for _, e := range []extension.Extension{cnpg.New(), argocd.New()} {
		// One mux each: both are mounted under the one key.
		mux := http.NewServeMux()
		for _, route := range e.Routes(nil) {
			pattern, err := registry.Pattern(fixtureKey, route)
			if err != nil {
				t.Fatalf("%s %s %s: %v", e.Key(), route.Method, route.Pattern, err)
			}
			id := e.Key() + " " + route.Method + " " + route.Pattern
			if err := registry.Handle(mux, pattern, server.gateExtension(fixtureKey, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				reached[id]++
				_, _ = w.Write([]byte("reached " + id))
			}))); err != nil {
				t.Fatalf("mounting %s: %v", id, err)
			}
			path := "/x/" + here + "/" + fixtureKey + strings.NewReplacer(
				"{namespace}", "db", "{name}", "main", "{schema}", "public", "{table}", "orders", "{$}", "",
			).Replace(route.Pattern)
			routes = append(routes, mounted{from: id, method: route.Method, path: path, mux: mux})
		}
	}
	for _, want := range []string{
		"cnpg GET /clusters/{namespace}/{name}/stats",
		"cnpg GET /clusters/{namespace}/{name}/tables",
		"cnpg GET /clusters/{namespace}/{name}/lag",
		"argocd GET /resource",
	} {
		found := false
		for _, m := range routes {
			found = found || m.from == want
		}
		if !found {
			t.Fatalf("%s is no longer a route; this test no longer covers it", want)
		}
	}

	serve := func(m mounted, header map[string]string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(m.method, m.path, nil)
		// Marked, so a POST is refused for where it came from and not for a
		// missing marker.
		request.Header.Set("X-KubeTower-Request", "1")
		for k, v := range header {
			request.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		m.mux.ServeHTTP(rec, request)
		return rec
	}

	for _, m := range routes {
		for _, refused := range []struct {
			name   string
			header map[string]string
		}{
			{"started by another site", map[string]string{"Sec-Fetch-Site": "cross-site"}},
			{"started by a sibling site", map[string]string{"Sec-Fetch-Site": "same-site"}},
			{"from a foreign Origin, without Sec-Fetch-Site", map[string]string{"Origin": "https://evil.example"}},
			{"from a foreign Origin, saying same-origin", map[string]string{"Origin": "https://evil.example", "Sec-Fetch-Site": "same-origin"}},
		} {
			rec := serve(m, refused.header)
			if rec.Code != http.StatusForbidden || reached[m.from] != 0 {
				t.Errorf("%s %s was served: %d %q", m.from, refused.name, rec.Code, firstLine(rec.Body.String()))
			}
			if !strings.Contains(rec.Body.String(), "origin_rejected") {
				t.Errorf("%s %s was refused for another reason: %q", m.from, refused.name, firstLine(rec.Body.String()))
			}
		}
		// The controls: the console's own page, an address typed by the person,
		// and a client that sends no fetch metadata all reach the handler.
		for _, header := range []map[string]string{
			{"Sec-Fetch-Site": "same-origin", "Origin": "http://example.com"},
			{"Sec-Fetch-Site": "none"},
			{},
		} {
			before := reached[m.from]
			if rec := serve(m, header); reached[m.from] != before+1 {
				t.Errorf("%s with %v was refused: %d %q", m.from, header, rec.Code, firstLine(rec.Body.String()))
			}
		}
	}
}
