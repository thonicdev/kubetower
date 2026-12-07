package mcpgate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/audit"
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
		w.WriteHeader(http.StatusTeapot)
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
	if rec := h.do(windowSession, http.MethodGet, "/kt-api/terminal", upgrade); rec.Code != http.StatusTeapot {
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
		Resource: "secrets", Namespace: "payments", Name: "db", Decision: Allowed, Who: "operator", Via: identity.Launch}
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
		for _, target := range []string{"/api/c/prod/channels/exec", "/kt-api/terminal", "/api/logs"} {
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

func TestAnMCPSessionReadsOneExtensionRouteAndNoOther(t *testing.T) {
	h := newHarness()
	if rec := h.do(mcpSession, http.MethodGet, "/x/prod/argocd/", nil); rec.Code != http.StatusTeapot {
		t.Fatalf("the Argo CD list answered %d", rec.Code)
	}
	for _, target := range []string{"/x/prod/argocd/flux", "/x/prod/argocd/resource?kind=pods", "/x/prod/redis/",
		"/x/prod/runtime/", "/", "/c/prod/pods", "/static/app.js"} {
		if rec := h.do(mcpSession, http.MethodGet, target, nil); rec.Code != http.StatusForbidden {
			t.Errorf("%s answered %d; want 403", target, rec.Code)
		}
	}
	if h.reached != 1 {
		t.Fatalf("reached %d times; want only the Argo CD list", h.reached)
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
