package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// serverMCP is the switch under the server profile: not available, its
// write refused.
type serverMCP struct{}

func (serverMCP) MCPSettings() MCPSettings { return MCPSettings{} }

func (serverMCP) SetMCPEnabled(bool) (MCPSettings, error) {
	return MCPSettings{}, fmt.Errorf("%w: the desktop's only", ErrNotInProfile)
}

func mcpMux(sw MCPSwitch, inCluster bool) *http.ServeMux {
	mux := http.NewServeMux()
	New(Deps{Sessions: fakeSessions{}, Profile: fakeProfile{}, Clusters: fakeClusters{}, MCP: sw, InCluster: inCluster}).Mount(mux)
	return mux
}

func putMCP(mux *http.ServeMux, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPut, "/api/settings/mcp", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-KubeTower-Request", "1")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestTheMCPSwitchIsWrittenOnTheDesktop(t *testing.T) {
	sw := &fakeMCP{}
	mux := mcpMux(sw, false)
	if rec := putMCP(mux, `{"enabled":true}`); rec.Code != http.StatusOK || !sw.on ||
		!strings.Contains(rec.Body.String(), `"enabled":true`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if rec := putMCP(mux, `{}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("a write naming nothing answered %d", rec.Code)
	}
}

func TestTheServerProfileRefusesTheMCPSwitch(t *testing.T) {
	mux := mcpMux(serverMCP{}, true)
	get := httptest.NewRecorder()
	mux.ServeHTTP(get, httptest.NewRequest(http.MethodGet, "/api/settings/mcp", nil))
	if get.Code != http.StatusOK || !strings.Contains(get.Body.String(), `"available":false`) {
		t.Fatalf("GET answered %d %s", get.Code, get.Body)
	}
	rec := putMCP(mux, `{"enabled":true}`)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), string(ProblemNotInProfile)) {
		t.Fatalf("PUT answered %d %s; want 403 not_available_in_this_profile", rec.Code, rec.Body)
	}
}
