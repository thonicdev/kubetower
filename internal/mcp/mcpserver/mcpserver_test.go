package mcpserver

// `kubetower mcp` driven over MCP against a fake console: an httptest server
// that opens a session from a code, and answers the console's routes behind
// the real gate (internal/mcp/mcpgate) with its records in a buffer.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/auth"
	"github.com/thonicdev/kubetower/internal/identity"
	"github.com/thonicdev/kubetower/internal/mcp/mcpgate"
)

const (
	goodCode = "a-one-time-code"
	cookie   = "kt_session"
	theValue = "hunter2-the-value"
)

// The console's answers, as its routes write them.
var routes = map[string]string{
	"/api/clusters": `{"state":"ok","items":[
		{"name":"prod","label":"Production","initials":"PR","colour":"a","state":"ok"},
		{"name":"lab","label":"lab","initials":"LA","colour":"b","state":"unreachable","readOnly":true,
		 "reason":{"code":"cluster_unreachable","message":"the API server did not answer"}}]}`,
	"/api/c/prod/r/pods": `{"state":"ok","data":{"kind":"pods","label":"Pods","namespaced":true,"count":1,
		"columns":[{"key":"name","label":"Name","visible":true,"order":0,"width":null,"secondary":false,"gauged":false,"copyable":false,"prose":false,"role":"name","filterable":false},
		           {"key":"status","label":"Status","visible":true,"order":1,"width":null,"secondary":false,"gauged":false,"copyable":false,"prose":false,"role":"other","filterable":true}],
		"rows":[{"id":"default/api-1","name":"api-1","namespace":"default","href":"/c/prod/pods?namespace=default&open=api-1",
		         "cells":{"name":{"text":"api-1"},"status":{"text":"Running"}}}]}}`,
	"/api/c/prod/r/secrets": `{"state":"ok","data":{"kind":"secrets","label":"Secrets","namespaced":true,"count":1,
		"columns":[{"key":"name","label":"Name"},{"key":"keys","label":"Key names"},{"key":"x","label":"Something new"}],
		"rows":[{"id":"payments/db","name":"db","namespace":"payments",
		         "cells":{"name":{"text":"db"},"keys":{"text":"password"},"x":{"text":"` + theValue + `"}}}]}}`,
	// A console that names the kind otherwise, and says no kind in its answer.
	"/api/c/prod/r/core.secrets/payments/db": `{"state":"ok","data":{"kind":"","namespace":"payments","name":"db",
		"tabs":[],"sections":[{"key":"facts","label":"Facts","fields":[{"label":"Value","value":"` + theValue + `"}]}],
		"stringData":{"token":"` + theValue + `"}}}`,
	"/api/c/prod/r/secrets/payments/db": `{"state":"ok","data":{"kind":"secrets","namespace":"payments","name":"db",
		"tabs":[],"sections":[{"key":"facts","label":"Facts","fields":[{"label":"Type","value":"Opaque"},
			{"label":"Something new","value":"` + theValue + `"}]}],
		"annotations":{"note":"` + theValue + `"},
		"data":"/api/c/prod/data?kind=secrets&namespace=payments&name=db",
		"stringData":{"token":"` + theValue + `"},
		"extra":[{"data":{"nested":"` + theValue + `"}}]}}`,
	"/api/c/prod/r/pods/default/api-1": `{"state":"ok","data":{"kind":"pods","namespace":"default","name":"api-1",
		"title":"api-1","tabs":[],"sections":[{"key":"status","label":"Status","fields":[{"label":"Phase","value":"Running"}]}],
		"labels":{"app":"api"},
		"events":[{"type":"Warning","reason":"BackOff","message":"Back-off restarting failed container","count":3,
		           "last":"2026-12-06T10:00:00Z"}]}}`,
	"/api/c/prod/r/events": `{"state":"ok","data":{"kind":"events","label":"Events","namespaced":true,"count":1,
		"columns":[{"key":"namespace","label":"Namespace"},{"key":"type","label":"Type"},{"key":"reason","label":"Reason"},
		           {"key":"object","label":"Object"},{"key":"message","label":"Message"},{"key":"count","label":"Count"},{"key":"age","label":"Age"}],
		"rows":[{"id":"e1","name":"e1","namespace":"default","cells":{"namespace":{"text":"default"},"type":{"text":"Warning"},
		         "reason":{"text":"BackOff"},"object":{"text":"Pod/api-1"},"message":{"text":"Back-off"},"count":{"text":"3"},"age":{"text":"2m"}}}]}}`,
	"/api/c/empty/r/pods": `{"state":"forbidden","reason":{"code":"read_denied","message":"pods is not readable here"}}`,
	"/x/prod/argocd/": `{"applications":[{"namespace":"argocd","name":"web","sync":"OutOfSync","health":"Degraded",
		"deleting":false,"project":"default","destination":{},"outOfSyncCount":2,"source":{},"sources":1,
		"automatedSync":false,"lastSync":{"phase":"Failed"}}],"complete":true}`,
}

// fakeConsole is the console a test drives.
type fakeConsole struct {
	srv     *httptest.Server
	on      atomic.Bool
	mu      sync.Mutex
	records bytes.Buffer
	reads   atomic.Int32
}

func (f *fakeConsole) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.records.Write(p)
}

func (f *fakeConsole) recorded(t *testing.T) []audit.Record {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []audit.Record
	for _, line := range strings.Split(strings.TrimSpace(f.records.String()), "\n") {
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

func newFakeConsole(t *testing.T) *fakeConsole {
	t.Helper()
	f := &fakeConsole{}
	f.on.Store(true)
	gate := mcpgate.New(f.on.Load, audit.New(f), nil)
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.reads.Add(1)
		body, ok := routes[r.URL.Path]
		if !ok {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"title":"Not found","status":404,"code":"not_found","detail":"no operation at ` + r.URL.Path + `"}`))
			return
		}
		_, _ = w.Write([]byte(body))
	})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /auth/launch", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("code") != goodCode || !f.on.Load() {
			http.Redirect(w, r, "/login", http.StatusFound)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: cookie, Value: "mcp", Path: "/", HttpOnly: true})
		http.Redirect(w, r, "/", http.StatusFound)
	})
	guarded := gate.Wrap(api)
	mux.Handle("/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(cookie); err != nil || c.Value != "mcp" {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"title":"Not signed in","status":401,"code":"session_expired"}`))
			return
		}
		who := identity.Who{Name: "operator", Method: identity.Launch, MCP: true}
		guarded.ServeHTTP(w, r.WithContext(identity.With(r.Context(), who)))
	}))
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeConsole) console() *Console {
	return &Console{
		Find: func() (string, string, error) {
			return strings.TrimPrefix(f.srv.URL, "http://"), "the-secret", nil
		},
		Handoff: func(context.Context, string, string) (string, error) {
			if !f.on.Load() {
				return "", auth.ErrMCPOff
			}
			return goodCode, nil
		},
	}
}

// session is an MCP client connected to the server over console.
func session(t *testing.T, console *Console) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	server := NewServer(console, "test")
	st, ct := mcp.NewInMemoryTransports()
	ss, err := server.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

// call calls a tool and answers its text, and whether it failed.
func call(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any) (string, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	var text strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*mcp.TextContent); ok {
			text.WriteString(tc.Text)
		}
	}
	return text.String(), res.IsError
}

func decode[T any](t *testing.T, text string) T {
	t.Helper()
	var out T
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("the result %q is not structured: %v", text, err)
	}
	return out
}

func TestEveryToolIsReadOnlyAndListed(t *testing.T) {
	cs := session(t, newFakeConsole(t).console())
	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range list.Tools {
		names = append(names, tool.Name)
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s is not marked read-only", tool.Name)
		}
	}
	want := "argocd_applications get_resource list_clusters list_events list_resources"
	if strings.Join(names, " ") != want {
		t.Fatalf("tools %v; want %s", names, want)
	}
}

func TestEachToolAnswersFromTheConsole(t *testing.T) {
	f := newFakeConsole(t)
	cs := session(t, f.console())

	text, failed := call(t, cs, ToolListClusters, nil)
	clusters := decode[ClustersOut](t, text)
	if failed || clusters.State != "ok" || len(clusters.Clusters) != 2 ||
		clusters.Clusters[1].State != "unreachable" || !clusters.Clusters[1].ReadOnly ||
		clusters.Clusters[1].Reason != "the API server did not answer" {
		t.Errorf("list_clusters: %s", text)
	}

	text, failed = call(t, cs, ToolListResources, map[string]any{"cluster": "prod", "kind": "pods"})
	list := decode[ListOut](t, text)
	if failed || list.Count != 1 || len(list.Rows) != 1 || list.Rows[0].Cells["Status"] != "Running" ||
		list.Rows[0].URL != f.srv.URL+"/c/prod/pods?namespace=default&open=api-1" {
		t.Errorf("list_resources: %s", text)
	}

	// A read the console could not make is an answer, not an empty list.
	text, failed = call(t, cs, ToolListResources, map[string]any{"cluster": "empty", "kind": "pods"})
	denied := decode[ListOut](t, text)
	if failed || denied.State != "forbidden" || denied.Reason != "pods is not readable here" {
		t.Errorf("a forbidden list: %s", text)
	}

	text, failed = call(t, cs, ToolGetResource, map[string]any{"cluster": "prod", "kind": "pods",
		"namespace": "default", "name": "api-1"})
	pod := decode[ResourceOut](t, text)
	if failed || pod.Labels["app"] != "api" || len(pod.Sections) != 1 || pod.Sections[0].Fields[0].Value != "Running" ||
		len(pod.Events) != 1 || pod.Events[0].Reason != "BackOff" {
		t.Errorf("get_resource: %s", text)
	}

	text, failed = call(t, cs, ToolListEvents, map[string]any{"cluster": "prod", "namespace": "default"})
	events := decode[EventsOut](t, text)
	if failed || len(events.Events) != 1 || events.Events[0].Object != "Pod/api-1" || events.Events[0].When != "2m" {
		t.Errorf("list_events: %s", text)
	}

	text, failed = call(t, cs, ToolListEvents, map[string]any{"cluster": "prod", "namespace": "default",
		"kind": "pods", "name": "api-1"})
	own := decode[EventsOut](t, text)
	if failed || len(own.Events) != 1 || own.Events[0].Count != "3" || own.Events[0].When != "2026-12-06T10:00:00Z" {
		t.Errorf("list_events for one object: %s", text)
	}

	text, failed = call(t, cs, ToolArgoApplications, map[string]any{"cluster": "prod"})
	apps := decode[ApplicationsOut](t, text)
	if failed || len(apps.Applications) != 1 || apps.Applications[0].Sync != "OutOfSync" ||
		apps.Applications[0].Health != "Degraded" || apps.Applications[0].LastSync != "Failed" {
		t.Errorf("argocd_applications: %s", text)
	}

	// The extension's refusal is the console's, said in one line.
	text, failed = call(t, cs, ToolArgoApplications, map[string]any{"cluster": "lab"})
	if !failed || !strings.Contains(text, "404") || strings.Contains(text, "\n") {
		t.Errorf("argocd_applications on a cluster without it: %v %q", failed, text)
	}
}

func TestASecretIsReturnedWithItsKeysAndNoValue(t *testing.T) {
	cs := session(t, newFakeConsole(t).console())
	for _, args := range []map[string]any{
		{"cluster": "prod", "kind": "secrets", "namespace": "payments", "name": "db"},
		{"cluster": "prod", "kind": "Secret", "namespace": "payments", "name": "db"},
	} {
		// The fake console answers on the plural only; the singular is the
		// console's 404.
		text, failed := call(t, cs, ToolGetResource, args)
		if strings.Contains(text, theValue) {
			t.Fatalf("a Secret's value left the tool: %s", text)
		}
		if args["kind"] != "secrets" {
			continue
		}
		got := decode[ResourceOut](t, text)
		if failed || got.Annotations["note"] != masked || got.Sections[0].Fields[0].Value != "Opaque" ||
			got.Sections[0].Fields[1].Value != masked {
			t.Errorf("the Secret: %s", text)
		}
	}
	// Spelt `core.secrets`, with no kind in the console's answer: still a Secret.
	text, failed := call(t, cs, ToolGetResource, map[string]any{"cluster": "prod", "kind": "core.secrets", "namespace": "payments", "name": "db"})
	if failed || strings.Contains(text, theValue) {
		t.Fatalf("a Secret named core.secrets: %v %s", failed, text)
	}
	text, failed = call(t, cs, ToolListResources, map[string]any{"cluster": "prod", "kind": "secrets"})
	if failed || strings.Contains(text, theValue) {
		t.Fatalf("a Secret's value left the list: %s", text)
	}
	list := decode[ListOut](t, text)
	if list.Rows[0].Cells["Key names"] != "password" || list.Rows[0].Cells["Something new"] != masked {
		t.Errorf("the Secrets list: %s", text)
	}
}

func TestEverySpellingOfSecretsIsASecret(t *testing.T) {
	for _, kind := range []string{"secrets", "Secret", "secrets.v1", "core.secrets", "v1/secrets", "core/v1/Secrets"} {
		if !isSecret(kind) {
			t.Errorf("%q is not read as Secrets", kind)
		}
	}
	for _, kind := range []string{"pods", "configmaps", "sealedsecrets.bitnami.com", ""} {
		if isSecret(kind) {
			t.Errorf("%q is read as Secrets", kind)
		}
	}
}

func TestTheStripKeepsKeysAndDropsEveryValue(t *testing.T) {
	raw := []byte(`{"kind":"secrets","data":{"a":"1","b":"2"},"stringData":{"c":"3"},"annotations":{"d":"4"},
		"deep":[{"data":{"e":"5"}}],"name":"keep"}`)
	out, err := payload(raw, true)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	_ = json.Unmarshal(out, &got)
	for _, value := range []string{`"1"`, `"2"`, `"3"`, `"4"`, `"5"`} {
		if strings.Contains(string(out), value) {
			t.Errorf("value %s kept in %s", value, out)
		}
	}
	for _, key := range []string{`"a"`, `"b"`, `"c"`, `"d"`, `"e"`, `"keep"`} {
		if !strings.Contains(string(out), key) {
			t.Errorf("%s lost in %s", key, out)
		}
	}
	if same, _ := payload(raw, false); !bytes.Equal(same, raw) {
		t.Error("a payload that is not a Secret's was changed")
	}
}

func TestOneAuditRecordPerCall(t *testing.T) {
	f := newFakeConsole(t)
	cs := session(t, f.console())
	calls := []struct {
		tool string
		args map[string]any
	}{
		{ToolListClusters, nil},
		{ToolListResources, map[string]any{"cluster": "prod", "kind": "pods"}},
		{ToolGetResource, map[string]any{"cluster": "prod", "kind": "secrets", "namespace": "payments", "name": "db"}},
		{ToolListEvents, map[string]any{"cluster": "prod"}},
		{ToolListEvents, map[string]any{"cluster": "prod", "kind": "pods", "namespace": "default", "name": "api-1"}},
		{ToolArgoApplications, map[string]any{"cluster": "prod"}},
	}
	for _, c := range calls {
		call(t, cs, c.tool, c.args)
	}
	records := f.recorded(t)
	if len(records) != len(calls) || int(f.reads.Load()) != len(calls) {
		t.Fatalf("%d calls made %d records and %d reads; want one each", len(calls), len(records), f.reads.Load())
	}
	for i, r := range records {
		if r.Tool != calls[i].tool || r.Act != audit.MCP || r.Who != "operator" || r.Decision != mcpgate.Allowed {
			t.Errorf("call %d (%s) was recorded as %+v", i, calls[i].tool, r)
		}
		if strings.Contains(r.Name+r.Resource+r.Namespace, theValue) {
			t.Errorf("a record carries a value: %+v", r)
		}
	}
	if got := records[2]; got.Cluster != "prod" || got.Resource != "secrets" || got.Namespace != "payments" || got.Name != "db" {
		t.Errorf("get_resource was recorded as %+v", got)
	}
}

func TestTheSwitchOffFailsEveryCallInOneReason(t *testing.T) {
	f := newFakeConsole(t)
	f.on.Store(false)
	cs := session(t, f.console())
	for tool, args := range everyTool() {
		text, failed := call(t, cs, tool, args)
		if !failed || text != ErrOff.Error() {
			t.Errorf("%s with the switch off: %v %q", tool, failed, text)
		}
	}
	if f.reads.Load() != 0 {
		t.Fatalf("%d reads with the switch off", f.reads.Load())
	}

	// Turned off during a session: the console's refusal, said the same way.
	f.on.Store(true)
	if _, failed := call(t, cs, ToolListClusters, nil); failed {
		t.Fatal("the switch turned on did not let a call through")
	}
	f.on.Store(false)
	if text, failed := call(t, cs, ToolListClusters, nil); !failed || text != ErrOff.Error() {
		t.Fatalf("a call after the switch went off: %v %q", failed, text)
	}
}

func TestTheConsoleAbsentFailsEveryCallInOneReason(t *testing.T) {
	f := newFakeConsole(t)
	gone := f.console()
	gone.Find = func() (string, string, error) { return "", "", errors.New("no launcher secret") }
	closed := newFakeConsole(t)
	stopped := closed.console()
	closed.srv.Close()
	for name, console := range map[string]*Console{"never started": gone, "stopped": stopped} {
		cs := session(t, console)
		for tool, args := range everyTool() {
			text, failed := call(t, cs, tool, args)
			if !failed || text != ErrNotRunning.Error() {
				t.Errorf("%s, %s: %v %q", name, tool, failed, text)
			}
		}
	}
}

func TestTheServerProfileHandsNoSession(t *testing.T) {
	// The server profile registers no handoff: the address answers 404, as
	// every path that never existed does. The real client refuses it.
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	console := NewConsole(func() (string, string, error) {
		return strings.TrimPrefix(srv.URL, "http://"), strings.Repeat("ab", 32), nil
	})
	cs := session(t, console)
	text, failed := call(t, cs, ToolListClusters, nil)
	if !failed || text != ErrNotRunning.Error() {
		t.Fatalf("against a console with no handoff: %v %q", failed, text)
	}
}

func TestASessionThatLapsedIsOpenedAgainOnce(t *testing.T) {
	f := newFakeConsole(t)
	console := f.console()
	cs := session(t, console)
	if _, failed := call(t, cs, ToolListClusters, nil); failed {
		t.Fatal("the first call failed")
	}
	// The console forgot the session (a restart): the cookie no longer opens.
	console.mu.Lock()
	jar := console.session.Jar
	console.mu.Unlock()
	jar.SetCookies(mustURL(t, f.srv.URL), []*http.Cookie{{Name: cookie, Value: "stale", Path: "/"}})
	if text, failed := call(t, cs, ToolListClusters, nil); failed {
		t.Fatalf("a lapsed session was not opened again: %s", text)
	}
}

func TestArgumentsAreChecked(t *testing.T) {
	cs := session(t, newFakeConsole(t).console())
	if text, failed := call(t, cs, ToolListEvents, map[string]any{"cluster": "prod", "name": "api-1"}); !failed {
		t.Errorf("events for a name with no kind: %s", text)
	}
	if text, failed := call(t, cs, ToolGetResource, map[string]any{"cluster": "prod", "kind": "pods", "name": " "}); !failed {
		t.Errorf("a blank name: %s", text)
	}
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// everyTool is one valid call of each tool.
func everyTool() map[string]map[string]any {
	return map[string]map[string]any{
		ToolListClusters:     nil,
		ToolListResources:    {"cluster": "prod", "kind": "pods"},
		ToolGetResource:      {"cluster": "prod", "kind": "pods", "namespace": "default", "name": "api-1"},
		ToolListEvents:       {"cluster": "prod"},
		ToolArgoApplications: {"cluster": "prod"},
	}
}
