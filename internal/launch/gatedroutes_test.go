package launch

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/identity"
	"github.com/thonicdev/kubetower/internal/mcp/mcpgate"
)

// An address of an MCP session that names no object is recorded once, as the
// gate records every request it sees, whether the switch is on or off: the
// gate stands in front of the path check, not behind it.
func TestAnMCPAddressThatNamesNoObjectIsRecordedOnce(t *testing.T) {
	mux := http.NewServeMux()
	ran := false
	for _, pattern := range []string{"GET /x/{cluster}/cnpg/clusters/{namespace}/{name}", "GET /api/c/{cluster}/r/{kind}/{namespace}/{name}"} {
		mux.HandleFunc(pattern, func(http.ResponseWriter, *http.Request) { ran = true })
	}
	session := identity.Who{Name: "operator", Method: identity.Launch, MCP: true}
	for _, on := range []bool{true, false} {
		for _, address := range []string{"/x/prod/cnpg/clusters/%2e%2e/pg", "/x/prod/cnpg/clusters/Db/pg", "/api/c/prod/r/pods/%2e%2e/web"} {
			var records bytes.Buffer
			gate := mcpgate.New(func() bool { return on }, audit.New(&records), nil)
			req := httptest.NewRequest(http.MethodGet, address, nil)
			req = req.WithContext(identity.With(req.Context(), session))
			rec := httptest.NewRecorder()
			gatedRoutes(gate, mux).ServeHTTP(rec, req)
			if ran {
				t.Fatalf("switch on %v, %s: a route ran", on, address)
			}
			if rec.Code != http.StatusBadRequest && rec.Code != http.StatusForbidden {
				t.Errorf("switch on %v, %s answered %d, want a refusal", on, address, rec.Code)
			}
			if n := strings.Count(strings.TrimSpace(records.String()), "\n") + 1; records.Len() == 0 || n != 1 {
				t.Errorf("switch on %v, %s answered %d with records %q, want one", on, address, rec.Code, records.String())
			}
		}
	}
}

// `allowed` is the gate's decision, recorded before the read (docs/MCP.md): an
// address the gate lets through and the path check behind it refuses 400 is
// recorded allowed, though nothing was read.
func TestAnMCPReadThePathCheckRefusesIsRecordedAllowed(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /x/{cluster}/cnpg/clusters/{namespace}/{name}", func(http.ResponseWriter, *http.Request) {
		t.Error("the route ran")
	})
	var records bytes.Buffer
	gate := mcpgate.New(func() bool { return true }, audit.New(&records), nil)
	req := httptest.NewRequest(http.MethodGet, "/x/prod/cnpg/clusters/Db/pg", nil)
	req = req.WithContext(identity.With(req.Context(), identity.Who{Name: "operator", Method: identity.Launch, MCP: true}))
	rec := httptest.NewRecorder()
	gatedRoutes(gate, mux).ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("answered %d, want 400", rec.Code)
	}
	var got audit.Record
	if err := json.Unmarshal(records.Bytes(), &got); err != nil || got.Decision != mcpgate.Allowed {
		t.Errorf("recorded %q (%v), want one record, %s", records.String(), err, mcpgate.Allowed)
	}
}

// An MCP session's read of a namespaced policy, as the security_policy tool
// sends it (the name escaped whole), passes the gate and the path check and
// reaches the route with namespace/name as its name, recorded allowed
// (#694). A three-part name is refused before any route runs.
func TestAnMCPReadOfANamespacedPolicyReachesItsRoute(t *testing.T) {
	mux := http.NewServeMux()
	var got []string
	mux.HandleFunc("GET /x/{cluster}/security/policies/{engine}/{name}", func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.PathValue("name"))
	})
	session := identity.Who{Name: "operator", Method: identity.Launch, MCP: true}
	for _, c := range []struct {
		name string
		want int
	}{{"shop/require-owner", http.StatusOK}, {"a/b/c", http.StatusForbidden}} {
		var records bytes.Buffer
		gate := mcpgate.New(func() bool { return true }, audit.New(&records), nil)
		req := httptest.NewRequest(http.MethodGet, "/x/prod/security/policies/kyverno/"+url.PathEscape(c.name), nil)
		req.Header.Set(mcpgate.ToolHeader, "security_policy")
		req = req.WithContext(identity.With(req.Context(), session))
		rec := httptest.NewRecorder()
		gatedRoutes(gate, mux).ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s answered %d, want %d", c.name, rec.Code, c.want)
		}
		allowed := strings.Contains(records.String(), `"decision":"`+mcpgate.Allowed+`"`)
		if allowed != (c.want == http.StatusOK) {
			t.Errorf("%s recorded %q", c.name, records.String())
		}
	}
	if len(got) != 1 || got[0] != "shop/require-owner" {
		t.Errorf("the route ran with %q, want only shop/require-owner", got)
	}
}
