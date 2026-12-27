package mcpgate

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/extras/custom"
	"github.com/thonicdev/kubetower/internal/identity"
)

var (
	mcpSession    = identity.Who{Name: "operator", Method: identity.Launch, MCP: true}
	windowSession = identity.Who{Name: "operator", Method: identity.Launch, Window: true}
)

// harness is a gate in front of a handler that counts what reaches it, with
// its records in a buffer.
type harness struct {
	gate    *Gate
	on      bool
	reached int
	status  int // what the handler answers; 0 is 418
	records bytes.Buffer
}

func newHarness() *harness {
	h := &harness{on: true}
	h.gate = New(func() bool { return h.on }, audit.New(&h.records), nil)
	return h
}

func (h *harness) do(who identity.Who, method, target string, header http.Header) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	for k, values := range header {
		for _, v := range values {
			req.Header.Add(k, v)
		}
	}
	req = req.WithContext(identity.With(req.Context(), who))
	rec := httptest.NewRecorder()
	h.gate.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		h.reached++
		w.WriteHeader(cmp.Or(h.status, http.StatusTeapot))
	})).ServeHTTP(rec, req)
	return rec
}

func (h *harness) lines(t *testing.T) []audit.Record {
	t.Helper()
	var out []audit.Record
	for _, line := range strings.Split(strings.TrimSpace(h.records.String()), "\n") {
		if line == "" {
			continue
		}
		var r audit.Record
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("a record is not JSON: %q", line)
		}
		out = append(out, r)
	}
	return out
}

func codeOf(t *testing.T, rec *httptest.ResponseRecorder) api.ProblemCode {
	t.Helper()
	var p api.Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("the refusal %q is not a problem object", rec.Body.String())
	}
	return p.Code
}

func TestANormalSessionPassesUntouched(t *testing.T) {
	h := newHarness()
	h.on = false
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		if rec := h.do(windowSession, method, "/api/c/prod/actions", nil); rec.Code != http.StatusTeapot {
			t.Errorf("%s from a window answered %d; the gate must let it through", method, rec.Code)
		}
	}
	upgrade := http.Header{"Upgrade": {"websocket"}, "Connection": {"Upgrade"}}
	if rec := h.do(windowSession, http.MethodGet, "/api/c/prod/ws/terminal", upgrade); rec.Code != http.StatusTeapot {
		t.Errorf("a window's upgrade answered %d", rec.Code)
	}
	if h.reached != 4 || h.records.Len() != 0 {
		t.Fatalf("reached %d times with records %q; want 4 and none", h.reached, h.records.String())
	}
}

func TestAnMCPReadIsLetThroughAndRecordedOnce(t *testing.T) {
	h := newHarness()
	rec := h.do(mcpSession, http.MethodGet, "/api/c/prod/r/secrets/payments/db?namespace=ignored",
		http.Header{ToolHeader: {"get_resource"}})
	if rec.Code != http.StatusTeapot || h.reached != 1 {
		t.Fatalf("a read answered %d, reached %d", rec.Code, h.reached)
	}
	records := h.lines(t)
	if len(records) != 1 {
		t.Fatalf("%d records for one read; want 1", len(records))
	}
	got := records[0]
	want := audit.Record{Act: audit.MCP, Phase: audit.Once, Tool: "get_resource", Cluster: "prod", Verb: "get",
		Resource: "secrets", Namespace: "payments", Name: "db", Decision: Allowed, Who: "operator", Via: identity.Launch, MCP: true}
	got.Time, got.ID = "", ""
	if got != want {
		t.Fatalf("the record is\n%+v\nwant\n%+v", got, want)
	}
}

func TestAnMCPSessionCannotWrite(t *testing.T) {
	h := newHarness()
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions} {
		rec := h.do(mcpSession, method, "/api/c/prod/actions", nil)
		if rec.Code != http.StatusForbidden || codeOf(t, rec) != api.ProblemMCPReadOnly {
			t.Errorf("%s answered %d %q; want 403 mcp_read_only", method, rec.Code, rec.Body.String())
		}
	}
	// Nor its own switch: an assistant never turns itself on or off.
	for _, body := range []string{`{"enabled":true}`, `{"enabled":false}`} {
		req := httptest.NewRequest(http.MethodPut, "/api/settings/mcp", strings.NewReader(body))
		req = req.WithContext(identity.With(req.Context(), mcpSession))
		rec := httptest.NewRecorder()
		h.gate.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			h.reached++
		})).ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden || codeOf(t, rec) != api.ProblemMCPReadOnly {
			t.Errorf("an MCP session writing its switch %s answered %d", body, rec.Code)
		}
	}
	if h.reached != 0 {
		t.Fatalf("a write reached the handler %d times", h.reached)
	}
	for _, r := range h.lines(t) {
		if r.Outcome != audit.Refused || r.Decision != string(api.ProblemMCPReadOnly) {
			t.Errorf("a refused write was recorded as %+v", r)
		}
	}
}

func TestAnMCPSessionCannotUpgrade(t *testing.T) {
	h := newHarness()
	for _, header := range []http.Header{
		{"Upgrade": {"websocket"}, "Connection": {"Upgrade"}},
		{"Connection": {"keep-alive, Upgrade"}},
		{"Upgrade": {"SPDY/3.1"}},
	} {
		for _, target := range []string{"/api/c/prod/channels/exec", "/api/c/prod/ws/terminal", "/api/logs"} {
			rec := h.do(mcpSession, http.MethodGet, target, header)
			if rec.Code != http.StatusForbidden || codeOf(t, rec) != api.ProblemMCPReadOnly {
				t.Errorf("an upgrade to %s with %v answered %d", target, header, rec.Code)
			}
		}
	}
	if h.reached != 0 {
		t.Fatalf("an upgrade reached the handler %d times", h.reached)
	}
}

// A socket channel is refused by its address too, with no upgrade asked for:
// its handler may act before it upgrades. So is the log stream, which a follow
// keeps open past the switch.
func TestAnMCPSessionReachesNoChannelAndNoLogStream(t *testing.T) {
	h := newHarness()
	for _, target := range []string{
		"/api/c/prod/ws/exec", "/api/c/prod/ws/terminal", "/api/c/prod/ws/debug", "/api/c/prod/ws/nodeshell",
		"/api/ws/assistant", "/api/logs?follow=1", "/api/logs/containers",
	} {
		rec := h.do(mcpSession, http.MethodGet, target, nil)
		if rec.Code != http.StatusForbidden || codeOf(t, rec) != api.ProblemMCPReadOnly {
			t.Errorf("a plain GET of %s answered %d; want 403 mcp_read_only", target, rec.Code)
		}
	}
	if h.reached != 0 {
		t.Fatalf("a channel or the log stream reached the handler %d times", h.reached)
	}
	// A window's session still reaches them.
	if rec := h.do(windowSession, http.MethodGet, "/api/logs?follow=1", nil); rec.Code != http.StatusTeapot {
		t.Fatalf("a window's log stream answered %d", rec.Code)
	}
}

func TestAnMCPSessionNeverReadsAMaskedValue(t *testing.T) {
	h := newHarness()
	for _, target := range []string{
		"/api/c/prod/env?kind=pods&namespace=a&name=b&key=PASSWORD",
		"/api/c/prod/helm/apps/web/values",
		"/api/c/prod/helm/apps/web/notes",
	} {
		rec := h.do(mcpSession, http.MethodGet, target, nil)
		if rec.Code != http.StatusForbidden || codeOf(t, rec) != api.ProblemMCPReadOnly {
			t.Errorf("%s answered %d; want 403 mcp_read_only", target, rec.Code)
		}
	}
	if h.reached != 0 {
		t.Fatalf("a reveal reached the handler %d times", h.reached)
	}
}

// The audit records are the person's to read in Settings, never their
// assistant's: refused, recorded as refused, never an empty answer; and a
// window still reads them.
func TestAnMCPSessionNeverReadsTheAuditRecords(t *testing.T) {
	h := newHarness()
	for _, target := range []string{"/api/audit", "/api/audit/", "//api//audit", "/api/%61udit", "/api/audit?source=mcp"} {
		rec := h.do(mcpSession, http.MethodGet, target, http.Header{ToolHeader: {"get_audit"}})
		if rec.Code != http.StatusForbidden || codeOf(t, rec) != api.ProblemMCPReadOnly {
			t.Errorf("%s answered %d; want 403 mcp_read_only", target, rec.Code)
		}
	}
	if rec := h.do(mcpSession, http.MethodHead, "/api/audit", nil); rec.Code != http.StatusForbidden {
		t.Errorf("HEAD /api/audit answered %d; want 403", rec.Code)
	}
	if h.reached != 0 {
		t.Fatalf("the audit records reached an MCP session %d times", h.reached)
	}
	records := h.lines(t)
	if len(records) != 6 {
		t.Fatalf("%d records for 6 refused reads; want 6", len(records))
	}
	for _, r := range records {
		if r.Outcome != audit.Refused || r.Decision != string(api.ProblemMCPReadOnly) {
			t.Errorf("a refused audit read was recorded as %s / %s", r.Decision, r.Outcome)
		}
	}
	if rec := h.do(windowSession, http.MethodGet, "/api/audit", nil); rec.Code != http.StatusTeapot {
		t.Errorf("a window's read of the audit records answered %d", rec.Code)
	}
}

// An MCP session reads the extensions' listed read views, and no other
// address of theirs: not a route that tunnels, runs or reveals, not a write,
// not a step aside out of a listed pattern, and nothing outside /api/ and /x/.
func TestAnMCPSessionReadsTheExtensionsReadViewsAndNoOther(t *testing.T) {
	h := newHarness()
	allowed := []string{"/x/prod/argocd/", "/x/prod/argocd/flux", "/x/prod/redis/", "/x/prod/runtime/pod/shop/api-1/history",
		"/x/prod/security/workload/shop/Deployment/api/sbom", "/x/prod/cnpg/clusters/db/pg", "/x/prod/pending/pod/shop/api-1",
		"/x/prod/argocd/resource?kind=pods&namespace=shop&name=api-1", "/x/prod/kubecron/", "/x/prod/kubecron/runs/42",
		"/x/prod/cnpg/clusters/db/pg/stats", "/x/prod/cnpg/clusters/db/pg/tables", "/x/prod/cnpg/clusters/db/pg/statement"}
	for _, target := range allowed {
		if rec := h.do(mcpSession, http.MethodGet, target, nil); rec.Code != http.StatusTeapot {
			t.Errorf("%s answered %d; want it let through", target, rec.Code)
		}
	}
	for _, target := range []string{
		"/x/prod/argocd/column", "/x/prod/argocd/settings", "/x/prod/kubecron/runs/42/more",
		"/x/prod/cnpg/clusters/db/pg/lag", "/x/prod/dns/", "/x/prod/nothing/",
		"/x/prod/redis/services/shop", "/x/prod/redis/services/shop/cache/more",
		"/x/prod/cnpg/clusters/%2e%2e/pg", "/x/prod/cnpg/clusters/./pg", "/x/prod/cnpg/clusters//pg",
		"/x/prod/cnpg/clusters/db%2Fx/pg", "/x/prod/runtime/pod/shop/%2e%2e/history",
		"/x/prod/kubeadjust/node/%2e%2e", "/x/prod/security/policies/%2e",
		"/", "/c/prod/pods", "/static/app.js",
	} {
		if rec := h.do(mcpSession, http.MethodGet, target, nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s answered %d; want 403", target, rec.Code)
		}
	}
	if h.reached != len(allowed) {
		t.Fatalf("reached %d times; want only the %d read views", h.reached, len(allowed))
	}
	if r := h.lines(t)[0]; r.Cluster != "prod" || r.Extension != "argocd" {
		t.Errorf("the extension read was recorded as %+v", r)
	}
}

func TestTheSwitchOffEndsEveryMCPSession(t *testing.T) {
	h := newHarness()
	h.on = false
	rec := h.do(mcpSession, http.MethodGet, "/api/clusters", http.Header{ToolHeader: {"list_clusters"}})
	if rec.Code != http.StatusForbidden || codeOf(t, rec) != api.ProblemMCPOff {
		t.Fatalf("a read with the switch off answered %d %q; want 403 mcp_off", rec.Code, rec.Body.String())
	}
	if h.reached != 0 {
		t.Fatal("a read with the switch off reached the handler")
	}
	if r := h.lines(t); len(r) != 1 || r[0].Decision != string(api.ProblemMCPOff) || r[0].Tool != "list_clusters" {
		t.Fatalf("the refusal was recorded as %+v", r)
	}
	// A nil switch is off.
	gate := New(nil, nil, nil)
	req := httptest.NewRequest(http.MethodGet, "/api/clusters", nil)
	req = req.WithContext(identity.With(context.Background(), mcpSession))
	out := httptest.NewRecorder()
	gate.Wrap(http.NotFoundHandler()).ServeHTTP(out, req)
	if out.Code != http.StatusForbidden {
		t.Fatalf("a gate with no switch answered %d", out.Code)
	}
}

type failing struct{}

func (failing) Write([]byte) (int, error) { return 0, errors.New("the sink is gone") }

func TestAReadWhoseRecordCannotBeWrittenIsRefused(t *testing.T) {
	gate := New(func() bool { return true }, audit.New(failing{}), nil)
	reached := false
	req := httptest.NewRequest(http.MethodGet, "/api/clusters", nil)
	req = req.WithContext(identity.With(context.Background(), mcpSession))
	rec := httptest.NewRecorder()
	gate.Wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })).ServeHTTP(rec, req)
	if reached || rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("a read with no record answered %d, reached %v", rec.Code, reached)
	}
}

func TestATaggedToolNameIsRecordedOnlyInItsShape(t *testing.T) {
	h := newHarness()
	h.do(mcpSession, http.MethodGet, "/api/clusters", http.Header{ToolHeader: {"list_clusters\nforged"}})
	if r := h.lines(t); len(r) != 1 || r[0].Tool != "" {
		t.Fatalf("a tool name out of shape was recorded: %+v", r)
	}
}

// The one POST an MCP session makes is CloudNativePG's statement route, which
// refuses any statement but a read itself. Every other POST stays refused, the
// same extension's included.
func TestAnMCPSessionPostsOnlyToTheStatementRoute(t *testing.T) {
	h := newHarness()
	rec := h.do(mcpSession, http.MethodPost, "/x/prod/cnpg/clusters/db/pg/statement", http.Header{ToolHeader: {"run_sql"}})
	if rec.Code != http.StatusTeapot || h.reached != 1 {
		t.Fatalf("the statement route answered %d, reached %d", rec.Code, h.reached)
	}
	if got := h.lines(t); len(got) != 1 || got[0].Decision != Allowed || got[0].Verb != "post" ||
		got[0].Cluster != "prod" || got[0].Extension != "cnpg" || got[0].Tool != "run_sql" {
		t.Fatalf("the statement was recorded as %+v", got)
	}
	for _, target := range []string{
		"/x/prod/cnpg/clusters/db/pg/tables/public/orders",
		"/x/prod/cnpg/clusters/db/pg/statement/more",
		"/x/prod/argocd/clusters/db/pg/statement",
		"/x/prod/cnpg/clusters//pg/statement",
		// An empty cluster, and an empty name: each segment of the route
		// that names something must name it.
		"/x//cnpg/clusters/db/pg/statement",
		"/x/prod/cnpg/clusters/db//statement",
		"/api/c/prod/actions",
	} {
		if rec := h.do(mcpSession, http.MethodPost, target, nil); rec.Code != http.StatusForbidden || codeOf(t, rec) != api.ProblemMCPReadOnly {
			t.Errorf("POST %s answered %d; want 403 mcp_read_only", target, rec.Code)
		}
	}
	for _, method := range []string{http.MethodPut, http.MethodDelete, http.MethodPatch} {
		if rec := h.do(mcpSession, method, "/x/prod/cnpg/clusters/db/pg/statement", nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s on the statement route answered %d", method, rec.Code)
		}
	}
	if h.reached != 1 {
		t.Fatalf("a refused POST reached the handler (%d)", h.reached)
	}
}

// A log read is a tail that ends: follow false and tailLines from 1 to the
// bound, as the console reads them. Anything else is refused.
func TestAnMCPSessionReadsLogsOnlyAsABoundedTail(t *testing.T) {
	h := newHarness()
	const base = "/api/logs?cluster=prod&kind=pods&namespace=shop&name=api-1"
	for _, query := range []string{"&follow=false&tailLines=1", "&follow=0&tailLines=500", "&follow=false&follow=true&tailLines=20"} {
		if rec := h.do(mcpSession, http.MethodGet, base+query, nil); rec.Code != http.StatusTeapot {
			t.Errorf("a bounded read %s answered %d", query, rec.Code)
		}
	}
	for _, query := range []string{
		"&tailLines=20", "&follow=true&tailLines=20", "&follow=&tailLines=20", "&follow=nope&tailLines=20",
		"&follow=false", "&follow=false&tailLines=0", "&follow=false&tailLines=501", "&follow=false&tailLines=+20",
		"&follow=false&tailLines=abc", "&follow=false&tailLines=20&before=40",
	} {
		rec := h.do(mcpSession, http.MethodGet, base+query, nil)
		if rec.Code != http.StatusForbidden || codeOf(t, rec) != api.ProblemMCPReadOnly {
			t.Errorf("a log read %s answered %d; want 403 mcp_read_only", query, rec.Code)
		}
	}
	if h.reached != 3 {
		t.Fatalf("%d log reads reached the console; want the 3 bounded ones", h.reached)
	}
	got := h.lines(t)[0]
	if got.Cluster != "prod" || got.Namespace != "shop" || got.Name != "api-1" || got.Resource != "logs" {
		t.Fatalf("a log read was recorded as %+v", got)
	}
}

// At most LogReadsPerMinute log reads a person in any minute: the next is
// refused 429 and recorded, another person is not held by it, and a minute
// later the reads go through again. Other reads are not counted.
func TestAnMCPSessionsLogReadsAreRateLimitedPerPerson(t *testing.T) {
	h := newHarness()
	now := time.Unix(1_800_000_000, 0)
	h.gate.now = func() time.Time { return now }
	const read = "/api/logs?cluster=prod&kind=pods&namespace=shop&name=api-1&follow=false&tailLines=10"
	for i := 0; i < LogReadsPerMinute; i++ {
		if rec := h.do(mcpSession, http.MethodGet, read, nil); rec.Code != http.StatusTeapot {
			t.Fatalf("log read %d answered %d", i+1, rec.Code)
		}
		h.do(mcpSession, http.MethodGet, "/api/c/prod/r/pods", nil)
	}
	now = now.Add(59 * time.Second)
	rec := h.do(mcpSession, http.MethodGet, read, nil)
	if rec.Code != http.StatusTooManyRequests || codeOf(t, rec) != api.ProblemRateLimited {
		t.Fatalf("read %d within a minute answered %d; want 429 rate_limited", LogReadsPerMinute+1, rec.Code)
	}
	if last := h.lines(t); last[len(last)-1].Outcome != audit.Refused || last[len(last)-1].Decision != string(api.ProblemRateLimited) {
		t.Fatalf("the refused read was recorded as %+v", last[len(last)-1])
	}
	other := mcpSession
	other.Name = "someone-else"
	if rec := h.do(other, http.MethodGet, read, nil); rec.Code != http.StatusTeapot {
		t.Fatalf("another person's read answered %d", rec.Code)
	}
	now = now.Add(time.Second)
	if rec := h.do(mcpSession, http.MethodGet, read, nil); rec.Code != http.StatusTeapot {
		t.Fatalf("a read a minute after the first answered %d", rec.Code)
	}
}

// At most PreviewsPerMinute queries of drafts a person in any minute, on
// every cluster together: the next is refused 429, reaches nothing and is
// recorded. They are counted apart from the logs, per person, and one whose
// record could not be written is not counted.
func TestAnMCPSessionsPreviewsAreRateLimitedPerPerson(t *testing.T) {
	h := newHarness()
	now := time.Unix(1_800_000_000, 0)
	h.gate.now = func() time.Time { return now }
	ask := func(who identity.Who, cluster string) *httptest.ResponseRecorder {
		return h.do(who, http.MethodPost, "/api/c/"+cluster+"/extras/custom/preview?query=now", nil)
	}
	for i := 0; i < PreviewsPerMinute; i++ {
		if rec := ask(mcpSession, []string{"prod", "staging"}[i%2]); rec.Code != http.StatusTeapot {
			t.Fatalf("preview %d answered %d", i+1, rec.Code)
		}
	}
	now = now.Add(59 * time.Second)
	reached := h.reached
	if rec := ask(mcpSession, "prod"); rec.Code != http.StatusTooManyRequests || codeOf(t, rec) != api.ProblemRateLimited || h.reached != reached {
		t.Fatalf("preview %d within a minute answered %d, reached %d", PreviewsPerMinute+1, rec.Code, h.reached-reached)
	}
	if last := h.lines(t); last[len(last)-1].Outcome != audit.Refused || last[len(last)-1].Cluster != "prod" {
		t.Fatalf("the refused preview was recorded as %+v", last[len(last)-1])
	}
	const read = "/api/logs?cluster=prod&kind=pods&namespace=shop&name=api-1&follow=false&tailLines=10"
	if rec := h.do(mcpSession, http.MethodGet, read, nil); rec.Code != http.StatusTeapot {
		t.Fatalf("a log read after them answered %d", rec.Code)
	}
	if rec := h.do(mcpSession, http.MethodPost, api.CustomExtraValidatePath, nil); rec.Code != http.StatusTeapot {
		t.Fatalf("a validation after them answered %d", rec.Code)
	}
	other := mcpSession
	other.Name = "someone-else"
	if rec := ask(other, "prod"); rec.Code != http.StatusTeapot {
		t.Fatalf("another person's preview answered %d", rec.Code)
	}
	now = now.Add(time.Second)
	if rec := ask(mcpSession, "prod"); rec.Code != http.StatusTeapot {
		t.Fatalf("a preview a minute after the first answered %d", rec.Code)
	}

	broken := New(func() bool { return true }, audit.New(failing{}), nil)
	req := httptest.NewRequest(http.MethodPost, "/api/c/prod/extras/custom/preview?query=now", nil)
	broken.Wrap(http.NotFoundHandler()).ServeHTTP(httptest.NewRecorder(), req.WithContext(identity.With(context.Background(), mcpSession)))
	if n := len(broken.previews[mcpSession.Name]); n != 0 {
		t.Fatalf("%d previews never made were counted", n)
	}
}

// A statement's record names its CloudNativePG cluster and the database the
// body asks for, never the statement; and the route reads the body the
// client sent, byte for byte.
func TestAStatementIsRecordedWithItsDatabaseAndReachesTheRouteWhole(t *testing.T) {
	var records bytes.Buffer
	gate := New(func() bool { return true }, audit.New(&records), nil)
	for _, c := range []struct{ body, database string }{
		{`{"database":"shop","statement":"select secret_column from orders"}`, "shop"},
		{`{"statement":"select 1"}`, DefaultDatabase},
		{`{"database":"","statement":"select 1"}`, DefaultDatabase},
		{`not json`, ""},
		{`{"database":"` + strings.Repeat("d", 64) + `","statement":"select 1"}`, ""},
		{`{"database":"shop","statement":"select '` + strings.Repeat("x", maxPeek) + `'"}`, ""},
		{`{"database":"shop","statement":"select 1"}` + strings.Repeat(" ", maxPeek), ""},
	} {
		records.Reset()
		req := httptest.NewRequest(http.MethodPost, "/x/prod/cnpg/clusters/db/pg/statement", strings.NewReader(c.body))
		req = req.WithContext(identity.With(context.Background(), mcpSession))
		var got []byte
		gate.Wrap(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			got, _ = io.ReadAll(r.Body)
		})).ServeHTTP(httptest.NewRecorder(), req)
		if string(got) != c.body {
			t.Errorf("the route read %d bytes of a %d-byte body", len(got), len(c.body))
		}
		var r audit.Record
		if err := json.Unmarshal(records.Bytes(), &r); err != nil {
			t.Fatalf("the record %q: %v", records.String(), err)
		}
		if r.Target != c.database || r.Namespace != "db" || r.Name != "pg" || r.Resource != "clusters" ||
			r.Subresource != "statement" || r.Extension != "cnpg" || strings.Contains(records.String(), "select") {
			t.Errorf("a statement naming %q was recorded as %s", c.database, records.String())
		}
	}
}

// The default's mark is longer than any database name Postgres keeps, so no
// database named in a body is ever recorded as it.
func TestTheDefaultDatabaseIsNoDatabaseName(t *testing.T) {
	if len(DefaultDatabase) <= maxDatabase {
		t.Fatalf("the default's mark is %d bytes, a name Postgres could keep", len(DefaultDatabase))
	}
}

// A statement refused because the switch is off is never read, and its
// record names no database.
func TestAStatementWhileTheSwitchIsOffIsNeverRead(t *testing.T) {
	var records bytes.Buffer
	gate := New(func() bool { return false }, audit.New(&records), nil)
	body := &countingReader{r: strings.NewReader(`{"database":"shop","statement":"select 1"}`)}
	req := httptest.NewRequest(http.MethodPost, "/x/prod/cnpg/clusters/db/pg/statement", body)
	req = req.WithContext(identity.With(context.Background(), mcpSession))
	rec := httptest.NewRecorder()
	gate.Wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("the route ran")
	})).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("answered %d, want 403", rec.Code)
	}
	if body.read != 0 {
		t.Errorf("%d bytes of a statement were read while the switch is off", body.read)
	}
	var r audit.Record
	if err := json.Unmarshal(records.Bytes(), &r); err != nil || r.Target != "" {
		t.Errorf("the refusal was recorded as %s (%v)", records.String(), err)
	}
}

// countingReader counts the bytes read through it.
type countingReader struct {
	r    io.Reader
	read int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.read += n
	return n, err
}

// Logs are read with GET only: a HEAD runs the same handler. It is refused,
// and takes none of the minute's reads.
func TestALogReadByHEADIsRefusedAndNotCounted(t *testing.T) {
	h := newHarness()
	const read = "/api/logs?cluster=prod&kind=pods&namespace=shop&name=api-1&follow=false&tailLines=10"
	if rec := h.do(mcpSession, http.MethodHead, read, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("a HEAD log read answered %d", rec.Code)
	}
	for i := 0; i < LogReadsPerMinute; i++ {
		if rec := h.do(mcpSession, http.MethodGet, read, nil); rec.Code != http.StatusTeapot {
			t.Fatalf("log read %d after a HEAD answered %d", i+1, rec.Code)
		}
	}
}

// A log read refused because its record could not be written gives its slot
// back: the person still has the minute's reads.
func TestALogReadWithNoRecordTakesNoneOfTheMinutesReads(t *testing.T) {
	broken := New(func() bool { return true }, audit.New(failing{}), nil)
	now := time.Unix(1_800_000_000, 0)
	broken.now = func() time.Time { return now }
	const read = "/api/logs?cluster=prod&kind=pods&namespace=shop&name=api-1&follow=false&tailLines=10"
	ask := func(g *Gate) int {
		req := httptest.NewRequest(http.MethodGet, read, nil).WithContext(identity.With(context.Background(), mcpSession))
		rec := httptest.NewRecorder()
		g.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })).ServeHTTP(rec, req)
		return rec.Code
	}
	for i := 0; i < 2*LogReadsPerMinute; i++ {
		if code := ask(broken); code != http.StatusServiceUnavailable {
			t.Fatalf("read %d with no record answered %d", i+1, code)
		}
	}
	if n := len(broken.logReads[mcpSession.Name]); n != 0 {
		t.Fatalf("%d of the minute's reads were taken by reads never made", n)
	}
}

// The console reads a credential for an MCP session on CredentialRoutes
// only, each at its method, under its own extension, and never once a
// segment steps aside.
func TestACredentialIsUsedForAnMCPSessionOnTheListedRoutesOnly(t *testing.T) {
	for _, c := range []struct {
		ext, method, path string
		want              bool
	}{
		{"argocd", http.MethodGet, "/x/prod/argocd/resource", true},
		{"cnpg", http.MethodPost, "/x/prod/cnpg/clusters/db/pg/statement", true},
		{"cnpg", http.MethodGet, "/x/prod/cnpg/clusters/db/pg/statement", true},
		{"cnpg", http.MethodGet, "/x/prod/cnpg/clusters/db/pg/stats", true},
		{"cnpg", http.MethodGet, "/x/prod/cnpg/clusters/db/pg/tables", true},
		{"kubecron", http.MethodGet, "/x/prod/kubecron/", true},
		{"kubecron", http.MethodGet, "/x/prod/kubecron/cronjobs/shop/nightly", true},
		{"kubecron", http.MethodGet, "/x/prod/kubecron/runs/42", true},
		{"kubecron", http.MethodGet, "/x/prod/kubecron/jobs/shop/nightly-1", true},
		{"kubecron", http.MethodGet, "/x/prod/kubecron/pods/shop/nightly-1-abc", true},
		{"kubecron", http.MethodGet, "/x/prod/kubecron/daily", true},
		{"kubecron", http.MethodGet, "/x/prod/kubecron/days/2026-12-07", true},
		{"kubecron", http.MethodGet, "/x/prod/kubecron/status", true},
		{"cnpg", http.MethodGet, "/x/prod/cnpg/clusters/db/pg/lag", false},
		{"cnpg", http.MethodPost, "/x/prod/cnpg/clusters/db/pg/tables/public/orders", false},
		{"cnpg", http.MethodGet, "/x/prod/cnpg/clusters/db/pg", false},
		{"argocd", http.MethodPost, "/x/prod/argocd/resource", false},
		{"argocd", http.MethodGet, "/x/prod/argocd/", false},
		{"redis", http.MethodGet, "/x/prod/kubecron/status", false},
		{"kubecron", http.MethodPost, "/x/prod/kubecron/status", false},
		{"redis", http.MethodPost, "/x/prod/redis/instances/cache/redis/6379/key", false},
		{"cnpg", http.MethodGet, "/x/prod/cnpg/clusters/%2e%2e/pg/stats", false},
		{"kubecron", http.MethodGet, "/x/prod/kubecron/runs/%2e%2e", false},
		{"kubecron", http.MethodGet, "/api/c/prod/env", false},
	} {
		if got := UsesCredential(c.ext, httptest.NewRequest(c.method, c.path, nil)); got != c.want {
			t.Errorf("%s %s %s: %v, want %v", c.ext, c.method, c.path, got, c.want)
		}
	}
}

// The preview of a draft's query is the last of the POSTs: let through at its
// exact address on a named cluster, at no other address and no other method,
// and recorded with its cluster and its tool.
func TestAnMCPSessionPostsToTheCustomExtrasPreviewOnItsExactAddressOnly(t *testing.T) {
	h := newHarness()
	for i, target := range []string{"/api/c/prod/extras/custom/preview?query=now", "/api/c/ctx%2Fprod/extras/custom/preview?query=now"} {
		if rec := h.do(mcpSession, http.MethodPost, target, http.Header{ToolHeader: {"extra_query"}}); rec.Code != http.StatusTeapot ||
			h.reached != i+1 {
			t.Fatalf("POST %s answered %d, reached %d", target, rec.Code, h.reached)
		}
	}
	if got := h.lines(t); len(got) != 2 || got[0].Decision != Allowed || got[0].Verb != "post" || got[0].Cluster != "prod" ||
		got[0].Tool != "extra_query" || got[1].Cluster != "ctx/prod" {
		t.Fatalf("the previews were recorded as %+v", got)
	}
	for _, target := range []string{
		"/api/c/prod/extras/custom/preview/",
		"/api/c/prod/extras/custom/preview/now",
		"/api/c/prod/extras/custom",
		"/api/c/prod/extras/custom/install",
		"/api/c/prod/extras/shipped/preview",
		"/api/c/prod/r/pods/preview",
		"/api/c//extras/custom/preview",
		"/api/c/%2e%2e/extras/custom/preview",
		"/api/c/prod/extras/custom%2Fpreview",
		"/api/extras/custom/preview",
		"/x/prod/extras/custom/preview",
	} {
		if rec := h.do(mcpSession, http.MethodPost, target, nil); rec.Code != http.StatusForbidden || codeOf(t, rec) != api.ProblemMCPReadOnly {
			t.Errorf("POST %s answered %d; want 403 mcp_read_only", target, rec.Code)
		}
	}
	for _, method := range []string{http.MethodPut, http.MethodDelete, http.MethodPatch} {
		if rec := h.do(mcpSession, method, "/api/c/prod/extras/custom/preview", nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s answered %d", method, rec.Code)
		}
	}
	if h.reached != 2 {
		t.Fatalf("a refused request reached the handler (%d)", h.reached)
	}
}

// The custom extras' validator keeps nothing and their proposals keep a
// manifest to review: both are let through. No other custom extras' route
// without a cluster, and no other method on those two.
func TestAnMCPSessionPostsToTheCustomExtrasValidatorAndProposalsOnly(t *testing.T) {
	h := newHarness()
	for i, target := range []string{api.CustomExtraValidatePath, api.CustomExtraProposalsPath} {
		rec := h.do(mcpSession, http.MethodPost, target, http.Header{ToolHeader: {"extra_propose"}})
		if rec.Code != http.StatusTeapot || h.reached != i+1 {
			t.Fatalf("POST %s answered %d, reached %d", target, rec.Code, h.reached)
		}
	}
	if got := h.lines(t); len(got) != 2 || got[1].Decision != Allowed || got[1].Verb != "post" ||
		got[1].Resource != "extras/custom/proposals" || got[1].Tool != "extra_propose" {
		t.Fatalf("the proposal was recorded as %+v", got)
	}
	for _, target := range []string{
		"/api/extras/custom/install",
		"/api/extras/custom/proposals/node-cpu/accept",
		"/api/extras/custom/proposals/",
		"/api/extras/custom/schema",
		"/api/extras/custom",
		"/api/extras/custom/validate/../install",
		"/api/extras/custom%2Fproposals",
		"/x/prod/custom/proposals",
	} {
		if rec := h.do(mcpSession, http.MethodPost, target, nil); rec.Code != http.StatusForbidden || codeOf(t, rec) != api.ProblemMCPReadOnly {
			t.Errorf("POST %s answered %d; want 403 mcp_read_only", target, rec.Code)
		}
	}
	for _, method := range []string{http.MethodPut, http.MethodDelete, http.MethodPatch} {
		for _, target := range []string{api.CustomExtraValidatePath, api.CustomExtraProposalsPath} {
			if rec := h.do(mcpSession, method, target, nil); rec.Code != http.StatusForbidden {
				t.Errorf("%s %s answered %d", method, target, rec.Code)
			}
		}
	}
	if h.reached != 2 {
		t.Fatalf("a refused request reached the handler (%d)", h.reached)
	}
}

// Of the custom extras' store, an MCP session reads the list
// (`GET /api/extras/custom`, extra_installed) and nothing else: installing,
// turning on or off and removing are refused, at every method, before the
// handler, each refusal recorded.
func TestAnMCPSessionReadsTheCustomExtrasListAndChangesNothing(t *testing.T) {
	h := newHarness()
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		rec := h.do(mcpSession, method, api.CustomExtrasPath, http.Header{ToolHeader: {"extra_installed"}})
		if rec.Code != http.StatusTeapot {
			t.Fatalf("%s %s answered %d", method, api.CustomExtrasPath, rec.Code)
		}
	}
	if got := h.lines(t); len(got) != 2 || got[0].Decision != Allowed || got[0].Verb != "get" ||
		got[0].Resource != "extras/custom" || got[0].Tool != "extra_installed" {
		t.Fatalf("the list was recorded as %+v", got)
	}
	for _, c := range []struct{ method, target string }{
		{http.MethodPost, "/api/extras/custom/node-cpu/install"},
		{http.MethodPut, "/api/extras/custom/node-cpu/enabled"},
		{http.MethodDelete, "/api/extras/custom/node-cpu/1.0.0"},
		{http.MethodPost, api.CustomExtrasPath},
		{http.MethodPut, api.CustomExtrasPath},
		{http.MethodDelete, api.CustomExtrasPath},
		{http.MethodPatch, api.CustomExtrasPath},
		{http.MethodPost, "/api/extras/custom/node-cpu%2Finstall"},
		{http.MethodPost, "/api/extras/custom/validate/../node-cpu/install"},
	} {
		if rec := h.do(mcpSession, c.method, c.target, http.Header{ToolHeader: {"extra_installed"}}); rec.Code != http.StatusForbidden ||
			codeOf(t, rec) != api.ProblemMCPReadOnly {
			t.Errorf("%s %s answered %d; want 403 mcp_read_only", c.method, c.target, rec.Code)
		}
	}
	if h.reached != 2 {
		t.Fatalf("a refused request reached the handler (%d)", h.reached)
	}
	if got := h.lines(t); len(got) != 11 || got[len(got)-1].Decision != string(api.ProblemMCPReadOnly) {
		t.Fatalf("the refusals were recorded as %+v", got)
	}
}

// A namespaced policy's name, namespace/name, is let through on the
// security policy's route, as the console admits it (api.PolicyName), and
// recorded allowed; any other shape of it, or a slash in any other
// extension segment, is refused and recorded (#694).
func TestAnMCPSessionReadsANamespacedPolicy(t *testing.T) {
	h := newHarness()
	for _, target := range []string{"/x/prod/security/policies/kyverno/shop%2Frequire-owner",
		"/x/prod/security/policies/kyverno/require-owner"} {
		if rec := h.do(mcpSession, http.MethodGet, target, http.Header{ToolHeader: {"security_policy"}}); rec.Code != http.StatusTeapot {
			t.Errorf("%s answered %d; want it let through", target, rec.Code)
		}
	}
	refused := []string{
		"/x/prod/security/policies/kyverno/a%2Fb%2Fc", "/x/prod/security/policies/kyverno/%2Fp",
		"/x/prod/security/policies/kyverno/shop%2F", "/x/prod/security/policies/kyverno/..%2Fp",
		"/x/prod/security/policies/kyverno/shop%2F..", "/x/prod/security/policies/kyverno/shop%2F.",
		"/x/prod/security/policies/shop%2Fkyverno/p", "/x/prod/security/policies%2Fx/kyverno/p",
		"/x/prod/security/workload/shop/Deployment/a%2Fb", "/x/prod/cnpg/clusters/a%2Fb/pg",
		"/x/prod/cnpg/clusters/db/a%2Fb",
	}
	for _, target := range refused {
		if rec := h.do(mcpSession, http.MethodGet, target, http.Header{ToolHeader: {"security_policy"}}); rec.Code != http.StatusForbidden {
			t.Errorf("%s answered %d; want 403", target, rec.Code)
		}
	}
	if h.reached != 2 {
		t.Fatalf("reached %d times; want only the two policies", h.reached)
	}
	records := h.lines(t)
	if len(records) != 2+len(refused) {
		t.Fatalf("%d records; want one per request, %d", len(records), 2+len(refused))
	}
	if r := records[0]; r.Decision != Allowed || r.Extension != "security" || r.Tool != "security_policy" {
		t.Errorf("the namespaced policy's read was recorded as %+v", r)
	}
	for _, r := range records[2:] {
		if r.Decision == Allowed {
			t.Errorf("a refused read was recorded allowed: %+v", r)
		}
	}
}

// A statement whose body is still coming in when the switch goes off is
// refused mcp_off once it is in: the route never runs, and the record says
// so.
func TestAStatementStillComingInWhenTheSwitchGoesOffIsRefused(t *testing.T) {
	var records bytes.Buffer
	var on atomic.Bool
	on.Store(true)
	gate := New(on.Load, audit.New(&records), nil)
	body := &switchingReader{r: strings.NewReader(`{"database":"shop","statement":"select 1"}`), off: func() { on.Store(false) }}
	req := httptest.NewRequest(http.MethodPost, "/x/prod/cnpg/clusters/db/pg/statement", body)
	req = req.WithContext(identity.With(context.Background(), mcpSession))
	rec := httptest.NewRecorder()
	gate.Wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("the route ran after the switch went off")
	})).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), string(api.ProblemMCPOff)) {
		t.Errorf("answered %d %s, want 403 %s", rec.Code, rec.Body.String(), api.ProblemMCPOff)
	}
	var r audit.Record
	if err := json.Unmarshal(records.Bytes(), &r); err != nil || r.Outcome != audit.Refused || r.Decision != string(api.ProblemMCPOff) {
		t.Errorf("recorded %s (%v), want one refusal for %s", records.String(), err, api.ProblemMCPOff)
	}
	if r.Target != "" {
		t.Errorf("a refused statement's record names the database %q", r.Target)
	}
}

// switchingReader turns the switch off as the body's last byte is read.
type switchingReader struct {
	r   io.Reader
	off func()
}

func (s *switchingReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if err == io.EOF {
		s.off()
	}
	return n, err
}

// Settings › Audit reads the default's mark as `default`: it holds the same
// words, or it would show the whole sentence.
func TestTheAuditTabKnowsTheDefaultsMark(t *testing.T) {
	raw, err := os.ReadFile("../../../web/ui/src/pages/settings/AuditTab.tsx")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"`+DefaultDatabase+`"`) {
		t.Fatalf("AuditTab.tsx's DEFAULT_DATABASE is not %q", DefaultDatabase)
	}
}

// At most ProposalsPerMinute custom extras proposed by a person's assistant
// in any minute: the next is refused 429 and reaches nothing.
func TestAnMCPSessionsProposalsAreRateLimitedPerPerson(t *testing.T) {
	h := newHarness()
	now := time.Unix(1_800_000_000, 0)
	h.gate.now = func() time.Time { return now }
	propose := func() *httptest.ResponseRecorder {
		return h.do(mcpSession, http.MethodPost, api.CustomExtraProposalsPath, nil)
	}
	for i := 0; i < ProposalsPerMinute; i++ {
		if rec := propose(); rec.Code != http.StatusTeapot {
			t.Fatalf("proposal %d answered %d", i+1, rec.Code)
		}
	}
	reached := h.reached
	if rec := propose(); rec.Code != http.StatusTooManyRequests || codeOf(t, rec) != api.ProblemRateLimited || h.reached != reached {
		t.Fatalf("proposal %d within a minute answered %d, reached %d", ProposalsPerMinute+1, rec.Code, h.reached-reached)
	}
	// Another person's assistant has a count of its own.
	other := identity.Who{Name: "grace", Method: identity.Launch, MCP: true}
	if rec := h.do(other, http.MethodPost, api.CustomExtraProposalsPath, nil); rec.Code != http.StatusTeapot {
		t.Fatalf("another person's first proposal answered %d", rec.Code)
	}
	now = now.Add(time.Minute)
	if rec := propose(); rec.Code != http.StatusTeapot {
		t.Fatalf("a proposal a minute later answered %d", rec.Code)
	}
}

// A proposal the store refuses as invalid is given back: only what was
// proposed counts toward the rate.
func TestAnInvalidProposalIsNotCounted(t *testing.T) {
	h := newHarness()
	h.gate.now = func() time.Time { return time.Unix(1_800_000_000, 0) }
	for _, status := range []int{http.StatusBadRequest, http.StatusUnprocessableEntity} {
		h.status = status
		for i := 0; i < ProposalsPerMinute+2; i++ {
			if rec := h.do(mcpSession, http.MethodPost, api.CustomExtraProposalsPath, nil); rec.Code != status {
				t.Fatalf("invalid proposal %d answered %d, want %d", i+1, rec.Code, status)
			}
		}
	}
	h.status = 0
	for i := 0; i < ProposalsPerMinute; i++ {
		if rec := h.do(mcpSession, http.MethodPost, api.CustomExtraProposalsPath, nil); rec.Code != http.StatusTeapot {
			t.Fatalf("valid proposal %d after invalid ones answered %d", i+1, rec.Code)
		}
	}
	// A proposal refused for anything else - the store full - counts.
	h2 := newHarness()
	h2.gate.now = h.gate.now
	h2.status = http.StatusConflict
	for i := 0; i < ProposalsPerMinute; i++ {
		h2.do(mcpSession, http.MethodPost, api.CustomExtraProposalsPath, nil)
	}
	if rec := h2.do(mcpSession, http.MethodPost, api.CustomExtraProposalsPath, nil); rec.Code != http.StatusTooManyRequests {
		t.Errorf("after %d refused as conflicts: %d, want 429", ProposalsPerMinute, rec.Code)
	}
}

// The skill the assistant reads says the rate this gate holds it to.
func TestTheSkillSaysTheProposalRate(t *testing.T) {
	flat := strings.Join(strings.Fields(string(custom.Skill())), " ")
	if want := "At most " + strconv.Itoa(ProposalsPerMinute) + " proposals a minute"; !strings.Contains(flat, want) {
		t.Errorf("the skill does not say %q", want)
	}
}
