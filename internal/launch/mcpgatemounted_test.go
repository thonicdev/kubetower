package launch

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/auth"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/terminal"
	"github.com/thonicdev/kubetower/internal/web"
)

// A session of `kubetower mcp` is held to reads where the console really
// mounts its routes, not only in front of a stand-in handler: mountRoutes'
// handler, behind the same front door, refuses its writes with
// mcp_read_only and lets its reads through to the routes (#717). Taking the
// gate out of mountRoutes fails this test.
func TestAnMCPSessionIsHeldToReadsWhereTheRoutesAreMounted(t *testing.T) {
	dir := aFirstRun(t, "127.0.0.1:5823", "false")
	// The records' file Run opens: a session of `kubetower mcp` reads nothing
	// that is not recorded.
	t.Cleanup(forgetAuditFile)
	if _, err := openAuditFile(dir); err != nil {
		t.Fatal(err)
	}
	front, _, err := frontDoor(false, nil)
	if err != nil {
		t.Fatal(err)
	}
	front.OfferLaunches()
	front.AcceptHandoffs(strings.Repeat("ab", 32), "127.0.0.1:5823")
	sw := wireMCP(front)
	if _, err := sw.SetMCPEnabled(true); err != nil {
		t.Fatal(err)
	}
	code, err := front.IssueMCPCode()
	if err != nil {
		t.Fatal(err)
	}
	arrive := httptest.NewRequest(http.MethodGet, "/auth/launch?"+auth.LaunchCodeParam+"="+code, nil)
	arrive.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	front.LaunchSignIn(rec, arrive)
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatalf("the MCP code opened no session: %d %q", rec.Code, rec.Header().Get("Location"))
	}

	// One cluster, at an address nothing answers: the gate decides before
	// any route asks the cluster anything.
	kubeconfig := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(kubeconfig, []byte(`apiVersion: v1
kind: Config
current-context: kind
clusters:
- name: kind
  cluster: {server: "https://127.0.0.1:1"}
contexts:
- name: kind
  context: {cluster: kind, user: u}
users:
- name: u
  user: {token: t}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	manager, err := cluster.NewManager(kubeconfig)
	if err != nil {
		t.Fatal(err)
	}
	shells, err := terminal.New(manager, terminal.Options{})
	if err != nil {
		t.Fatal(err)
	}
	opts := web.Options{Clusters: manager, Terminal: shells, MCP: sw}
	_, handler, err := mountRoutes(opts, front, shells, newReadiness(nil, nil, false), false, mcpAuditLog(false))
	if err != nil {
		t.Fatal(err)
	}

	send := func(method, target, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, strings.NewReader(body))
		req.RemoteAddr = "127.0.0.1:50001"
		req.Header.Set("Accept", "application/json")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Requested-With", "fetch")
		// The console's own mutation marker, so a write the gate let through
		// would reach its handler rather than stop at the origin check.
		req.Header.Set(api.RequestMarker, "1")
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	problem := func(rec *httptest.ResponseRecorder) string {
		var body struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return body.Code
	}

	// Writes of other kinds, each refused by the gate before its route: an
	// action on a cluster's objects and a manifest applied (the console's
	// edit). Each is a route the console mounts that answers 400 to this
	// request with the gate taken out, so a 403 here is the gate's. No DELETE:
	// the console's two answer 403 or 404 here without the gate, which would
	// prove nothing.
	for _, w := range []struct{ method, target string }{
		{http.MethodPost, "/api/c/kind/actions"},
		{http.MethodPost, "/api/c/kind/manifest/apply"},
	} {
		rec := send(w.method, w.target, "{}")
		if rec.Code != http.StatusForbidden || problem(rec) != string(api.ProblemMCPReadOnly) {
			t.Errorf("%s %s from an MCP session answered %d %q; want 403 %s",
				w.method, w.target, rec.Code, problem(rec), api.ProblemMCPReadOnly)
		}
	}
	// A read goes past the gate to its route.
	if rec := send(http.MethodGet, "/api/clusters", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"kind"`) {
		t.Errorf("GET /api/clusters from an MCP session answered %d %q; want 200 naming the cluster, past the gate", rec.Code, problem(rec))
	}

	// Last, the write that would succeed without the gate: turning the MCP
	// switch off, a route that answers 200 to this very request when nothing
	// stands in front of it. Refused, and the switch is still on. Last because,
	// without the gate, it ends the session and every request after it would
	// answer 401 rather than reach its route.
	if rec := send(http.MethodPut, "/api/settings/mcp", `{"enabled":false}`); rec.Code != http.StatusForbidden || problem(rec) != string(api.ProblemMCPReadOnly) {
		t.Errorf("PUT /api/settings/mcp from an MCP session answered %d %q; want 403 %s", rec.Code, problem(rec), api.ProblemMCPReadOnly)
	}
	if !sw.MCPSettings().Enabled {
		t.Error("an MCP session turned the MCP switch off")
	}
}
