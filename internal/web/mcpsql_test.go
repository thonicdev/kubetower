package web

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/identity"
	"github.com/thonicdev/kubetower/internal/mcp/mcpgate"
)

// A statement of `kubetower mcp` reaches the Postgres page's own statement
// route through internal/mcp/mcpgate, and what refuses a statement that is
// not a read, or a cluster marked read-only, is that route and the console's
// extension host, not the tool: nothing is dug and no Secret is read.

func postMCPStatement(t *testing.T, mux http.Handler, body string) (*httptest.ResponseRecorder, []byte) {
	t.Helper()
	var records bytes.Buffer
	gate := mcpgate.New(func() bool { return true }, audit.New(&records), nil)
	who := identity.Who{Name: "operator", Method: identity.Launch, MCP: true}
	req := httptest.NewRequest(http.MethodPost, "/x/prod/cnpg/clusters/db/pg/statement", strings.NewReader(body)).
		WithContext(identity.With(grace(), who))
	req.Header.Set(api.RequestMarker, "1")
	req.Header.Set(mcpgate.ToolHeader, "run_sql")
	rec := httptest.NewRecorder()
	gate.Wrap(mux).ServeHTTP(rec, req)
	return rec, records.Bytes()
}

func TestAnMCPSessionsWritingStatementIsRefusedByThePostgresPage(t *testing.T) {
	for _, statement := range []string{"DELETE FROM orders", "UPDATE orders SET paid = true", "COMMIT", "SET TRANSACTION READ WRITE"} {
		mux, fake, dig, _, _ := pgPage(t, false)
		rec, records := postMCPStatement(t, mux, `{"database":"shop","statement":"`+statement+`"}`)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"not_a_read"`) {
			t.Errorf("%q answered %d %s; want 400 not_a_read", statement, rec.Code, rec.Body.String())
		}
		if dig.count() != 0 || len(fake.askedSecrets()) != 0 {
			t.Errorf("%q dug %d tunnels and read %v", statement, dig.count(), fake.askedSecrets())
		}
		if n := bytes.Count(records, []byte("\n")); n != 1 || !bytes.Contains(records, []byte(`"tool":"run_sql"`)) ||
			bytes.Contains(records, []byte(statement)) {
			t.Errorf("%q left %d records: %s", statement, n, records)
		}
	}
}

func TestAnMCPSessionsStatementOnAReadOnlyClusterIsRefusedByTheHost(t *testing.T) {
	mux, fake, dig, _, _ := pgPage(t, true)
	rec, _ := postMCPStatement(t, mux, `{"database":"shop","statement":"SELECT 1"}`)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"read_only"`) {
		t.Fatalf("answered %d %s; want 403 read_only", rec.Code, rec.Body.String())
	}
	if dig.count() != 0 || len(fake.askedSecrets()) != 0 {
		t.Fatalf("a read-only cluster dug %d tunnels and read %v", dig.count(), fake.askedSecrets())
	}
}
