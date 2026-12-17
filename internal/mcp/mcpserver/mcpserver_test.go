package mcpserver

// `kubetower mcp` driven over MCP against a fake console: an httptest server
// that opens a session from a code, and answers the console's routes behind
// the real gate (internal/mcp/mcpgate) with its records in a buffer.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/auth"
	"github.com/thonicdev/kubetower/internal/extras/custom"
	"github.com/thonicdev/kubetower/internal/extras/custom/customapi"
	"github.com/thonicdev/kubetower/internal/identity"
	"github.com/thonicdev/kubetower/internal/mcp/mcpgate"
)

const (
	goodCode = "a-one-time-code"
	cookie   = "kt_session"
	theValue = "hunter2-the-value"
	// A badge on a Secrets cell that may hold a value: masked with the cell.
	theBadge = "hunter2-the-badge"
)

// The console's answers, as its routes write them.
var routes = map[string]string{
	"/api/clusters": `{"state":"ok","items":[
		{"name":"prod","label":"Production","initials":"PR","colour":"a","state":"ok"},
		{"name":"lab","label":"lab","initials":"LA","colour":"b","state":"unreachable","readOnly":true,
		 "reason":{"code":"cluster_unreachable","message":"the API server did not answer"}}]}`,
	"/api/c/prod/r/pods": `{"state":"ok","data":{"kind":"pods","label":"Pods","namespaced":true,"count":1,
		"columns":[{"key":"name","label":"Name","visible":true,"order":0,"width":null,"secondary":false,"gauged":false,"copyable":false,"prose":false,"role":"name","filterable":false},
		           {"key":"status","label":"Status","visible":true,"order":1,"width":null,"secondary":false,"gauged":false,"copyable":false,"prose":false,"role":"other","filterable":true},
		           {"key":"ip","label":"IP","visible":false,"order":2,"width":null,"secondary":true,"gauged":false,"copyable":true,"prose":false,"role":"other","filterable":false}],
		"rows":[{"id":"default/api-1","name":"api-1","namespace":"default","href":"/c/prod/pods?namespace=default&open=api-1",
		         "cells":{"name":{"text":"api-1"},"status":{"text":"Running"},"ip":{"text":"192.168.1.27","copy":"192.168.1.27","badge":"host"}}}],
		"accessNote":"Some namespaces are not shown."}}`,
	"/api/c/prod/r/secrets": `{"state":"ok","data":{"kind":"secrets","label":"Secrets","namespaced":true,"count":1,
		"columns":[{"key":"name","label":"Name"},{"key":"keys","label":"Key names"},{"key":"x","label":"Something new"}],
		"rows":[{"id":"payments/db","name":"db","namespace":"payments",
		         "cells":{"name":{"text":"db"},"keys":{"text":"password","badge":"keys"},"x":{"text":"` + theValue + `","badge":"` + theBadge + `"}}}]}}`,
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
		           "last":"2026-12-06T10:00:00Z"}],
		"eventsNote":"Kubernetes keeps about an hour of these."}}`,
	"/api/c/prod/r/events": `{"state":"ok","data":{"kind":"events","label":"Events","namespaced":true,"count":1,
		"columns":[{"key":"namespace","label":"Namespace"},{"key":"type","label":"Type"},{"key":"reason","label":"Reason"},
		           {"key":"object","label":"Object"},{"key":"message","label":"Message"},{"key":"count","label":"Count"},{"key":"age","label":"Age"}],
		"rows":[{"id":"e1","name":"e1","namespace":"default","cells":{"namespace":{"text":"default"},"type":{"text":"Warning"},
		         "reason":{"text":"BackOff"},"object":{"text":"Pod/api-1"},"message":{"text":"Back-off"},"count":{"text":"3"},"age":{"text":"2m"}}}],
		"accessNote":"Some namespaces are not shown."}}`,
	"/api/c/empty/r/pods": `{"state":"forbidden","reason":{"code":"read_denied","message":"pods is not readable here"}}`,
	"/x/prod/argocd/": `{"applications":[{"namespace":"argocd","name":"web","sync":"OutOfSync","health":"Degraded",
		"deleting":false,"project":"default","destination":{},"outOfSyncCount":2,"source":{},"sources":1,
		"automatedSync":false,"lastSync":{"phase":"Failed"}}],"complete":true,"note":"Some projects are not shown."}`,
}

// fakeConsole is the console a test drives.
type fakeConsole struct {
	srv     *httptest.Server
	on      atomic.Bool
	mu      sync.Mutex
	records bytes.Buffer
	reads   atomic.Int32

	// logLines is the container's log, oldest first, that the log stream
	// serves a tail of; asked is every request the stream and the statement
	// route took.
	logLines []string
	asked    []*http.Request
	bodies   []string

	// off are the extras switched off in Settings; unavailable, by cluster,
	// the extras switched on that cannot run there.
	off         map[string]bool
	unavailable map[string]map[string]bool
	// huge are extension addresses that answer past MaxExtraBytes.
	huge map[string]bool

	// customExtras is the store behind the custom extras' routes, served by
	// the console's own API (customapi); serverProfile serves them as the
	// server profile does, which registers none.
	customExtras  *custom.Store
	serverProfile bool
	// customList, when set, is the console's answer to its list of custom
	// extras, in place of the store's.
	customList string
	// prom answers a draft's query, through the console's own engine.
	prom *fakeProm
}

// extraMessage is a free text every extra's answer holds, and
// unavailableNote the start of an extra's reason for not running on a
// cluster: data_test puts the cluster's words in both.
var (
	extraMessage    = "ready"
	unavailableNote = "No resource of "
)

// extensions answers `/api/c/{cluster}/extensions`: every extra a view reads
// through, on or off, and where it cannot run.
func (f *fakeConsole) extensions(w http.ResponseWriter, r *http.Request) {
	cluster := r.PathValue("cluster")
	seen := map[string]bool{}
	var items []api.Extension
	for _, v := range ExtraViews {
		if seen[v.Extension] {
			continue
		}
		seen[v.Extension] = true
		x := api.Extension{Key: v.Extension, Label: v.Extension, Enabled: !f.off[v.Extension]}
		if f.unavailable[cluster][v.Extension] {
			x.Unavailable = &api.ExtensionUnavailable{Code: api.UnavailableNotServed,
				Reason: unavailableNote + v.Extension + " is served on this cluster."}
		}
		items = append(items, x)
	}
	body, _ := json.Marshal(map[string]any{"state": "ok", "items": items})
	_, _ = w.Write(body)
}

// extra answers an extension's address as the console's gate does: off is a
// sentence, unavailable a problem, and otherwise the route's own answer, or
// one naming the address with a repository URL that carries a token.
func (f *fakeConsole) extra(w http.ResponseWriter, r *http.Request) {
	key, cluster := r.PathValue("key"), r.PathValue("cluster")
	switch {
	case f.off[key]:
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(key + " is turned off. Turn it on in Settings.\n"))
	case f.unavailable[cluster][key]:
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"title":"Unavailable on this cluster","status":404,"code":"extension_unavailable",` +
			`"detail":"No resource of ` + key + ` is served on this cluster."}`))
	default:
		if body, ok := routes[r.URL.Path]; ok {
			_, _ = w.Write([]byte(body))
			return
		}
		if f.huge[r.URL.Path] {
			_, _ = w.Write([]byte(`{"items":"` + strings.Repeat("x", MaxExtraBytes) + `"}`))
			return
		}
		if key == "argocd" && r.URL.Path == "/x/"+cluster+"/argocd/" {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"title":"Not found","status":404,"code":"not_found","detail":"no Argo CD here"}`))
			return
		}
		body, _ := json.Marshal(map[string]any{"path": r.URL.Path, "query": r.URL.RawQuery,
			"source":  map[string]any{"repoURL": "https://deploy:" + theValue + "@git.example/shop.git"},
			"note":    "cloned from ssh://git:" + theValue + "@git.example:22/shop and https://git.example/open",
			"message": extraMessage})
		_, _ = w.Write(body)
	}
}

func (f *fakeConsole) took(r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(body))
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, r)
	f.bodies = append(f.bodies, string(body))
}

func (f *fakeConsole) last(t *testing.T) (*http.Request, string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.asked) == 0 {
		t.Fatal("the console was asked nothing")
	}
	return f.asked[len(f.asked)-1], f.bodies[len(f.bodies)-1]
}

// logStream is the console's log stream, as internal/web writes it: the
// newest tailLines lines, then an end that says whether it reached the start.
func (f *fakeConsole) logStream(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	frame := func(event api.LogEvent) {
		body, _ := json.Marshal(event)
		_, _ = w.Write([]byte("event: message\ndata: " + string(body) + "\n\n"))
	}
	w.Header().Set("Content-Type", "text/event-stream")
	if q.Get("name") == "gone" {
		frame(api.LogEvent{Type: "state", State: api.StateAbsent,
			Reason: reasonOf("the pod is gone")})
		frame(api.LogEvent{Type: "end"})
		return
	}
	tail, _ := strconv.Atoi(q.Get("tailLines"))
	f.mu.Lock()
	lines := f.logLines
	f.mu.Unlock()
	from := max(len(lines)-tail, 0)
	for _, line := range lines[from:] {
		frame(api.LogEvent{Type: "line", Container: "app", Text: line})
	}
	end := api.LogEvent{Type: "end"}
	if len(lines)-from < tail {
		atStart := true
		end.AtStart = &atStart
	}
	frame(end)
}

func reasonOf(message string) *api.Reason {
	r := api.Because(api.CodeReadDenied, message)
	return &r
}

// statement is CloudNativePG's statement route as the console answers it: a
// statement that is not a read refused before anything is opened, a cluster
// whose role does not own its database refused by the owner guard, and a
// read answered.
func (f *fakeConsole) statement(w http.ResponseWriter, r *http.Request) {
	var ask struct{ Database, Statement string }
	_ = json.Unmarshal([]byte(f.bodies[len(f.bodies)-1]), &ask)
	w.Header().Set("Content-Type", "application/json")
	switch {
	case r.PathValue("name") == "foreign":
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"code":"not_owner","message":"app does not own shop, owned by postgres: not read."}`))
	case !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(ask.Statement)), "SELECT"):
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"code":"not_a_read","message":"Only a read runs here: a statement that starts with SELECT, TABLE or VALUES."}`))
	default:
		_, _ = w.Write([]byte(`{"database":"shop","role":"` + sqlRole + `","verified":true,"command":"SELECT 2",
			"columns":[{"name":"id","type":"integer"},{"name":"note","type":"text"}],
			"rows":[[{"text":"1"},{"null":true}],[{"text":"2"},{"text":"` + sqlNote + `","cut":true}]],"more":false}`))
	}
}

// sqlNote is the text of the statement route's one long cell, and sqlRole
// the role it ran as.
var (
	sqlNote = "long"
	sqlRole = "app"
)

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
	special := http.NewServeMux()
	special.HandleFunc("GET /api/logs", f.logStream)
	special.HandleFunc("POST /x/{cluster}/cnpg/clusters/{namespace}/{name}/statement", f.statement)
	special.HandleFunc("GET /api/c/{cluster}/extensions", f.extensions)
	special.HandleFunc("GET /x/{cluster}/{key}/", f.extra)
	f.customExtras = custom.Open(t.TempDir(), t.Logf)
	customRoutes := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f.customList != "" && r.Method == http.MethodGet && r.URL.Path == api.CustomExtrasPath {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(f.customList))
			return
		}
		api.New(api.Deps{CustomExtras: customapi.New(f.customExtras), CustomExtraStore: listedStore{f.customExtras, f.prom, f},
			InCluster: f.serverProfile}).ServeHTTP(w, r)
	})
	f.prom = &fakeProm{body: promMatrix}
	special.Handle("POST "+api.CustomExtraPreviewPath, customRoutes)
	special.Handle("/api/extras/custom/", customRoutes)
	special.Handle("/api/extras/custom", customRoutes)
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.reads.Add(1)
		if _, pattern := special.Handler(r); pattern != "" {
			f.took(r)
			special.ServeHTTP(w, r)
			return
		}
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
		switch {
		case tool.Name == ToolExtraPropose:
			// The one that keeps something: a proposal, never destructive.
			if tool.Annotations == nil || tool.Annotations.ReadOnlyHint || tool.Annotations.DestructiveHint == nil ||
				*tool.Annotations.DestructiveHint {
				t.Errorf("%s is not marked as keeping something, never destroying", tool.Name)
			}
		case tool.Annotations == nil || !tool.Annotations.ReadOnlyHint:
			t.Errorf("%s is not marked read-only", tool.Name)
		}
	}
	want := []string{ToolArgoApplications, ToolGetResource, ToolListClusters, ToolListEvents, ToolListExtras,
		ToolListResources, ToolReadLogs, ToolRunSQL, ToolExtraSchema, ToolExtraValidate, ToolExtraQuery,
		ToolExtraPropose, ToolExtraInstalled}
	for _, v := range ExtraViews {
		want = append(want, v.Tool)
	}
	sort.Strings(want)
	if strings.Join(names, " ") != strings.Join(want, " ") {
		t.Fatalf("tools %v; want %v", names, want)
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
	// A hostNetwork pod's IP is its node's: the badge that says so reaches the
	// client beside the text, which stays the address alone.
	if list.Rows[0].Cells["IP"] != "192.168.1.27" || list.Rows[0].Badges["IP"] != "host" ||
		len(list.Rows[0].Badges) != 1 {
		t.Errorf("list_resources: the host badge did not reach the client: %s", text)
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
	// A badge goes where its cell goes: kept beside a column that names, dropped
	// beside one that may hold a value.
	if strings.Contains(text, theBadge) || list.Rows[0].Badges["Key names"] != "keys" || len(list.Rows[0].Badges) != 1 {
		t.Errorf("a Secrets list's badges: %s", text)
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
		ToolExtraSchema:      nil,
		ToolExtraValidate:    {"manifest": "{}"},
		ToolExtraQuery:       {"cluster": "prod", "manifest": apiServerExtra, "query": "by-verb"},
		ToolExtraPropose:     {"manifest": "{}"},
		ToolExtraInstalled:   nil,
	}
}

func numbered(n, width int) []string {
	out := make([]string, n)
	for i := range out {
		line := "line " + strconv.Itoa(i+1) + " "
		out[i] = line + strings.Repeat("x", max(width-len(line), 0))
	}
	return out
}

// read_logs asks for a tail that ends, bounded in lines, and hands back the
// newest lines within MaxLogBytes, saying when older ones were cut.
func TestReadLogsReadsABoundedTailAndSaysWhereItWasCut(t *testing.T) {
	f := newFakeConsole(t)
	cs := session(t, f.console())
	args := map[string]any{"cluster": "prod", "namespace": "default", "pod": "api-1"}
	with := func(extra map[string]any) map[string]any {
		out := map[string]any{}
		for k, v := range args {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}

	// A short log: every line, from the start, nothing cut.
	f.logLines = numbered(3, 10)
	text, failed := call(t, cs, ToolReadLogs, with(map[string]any{"container": "app", "previous": true}))
	got := decode[LogsOut](t, text)
	if failed || got.State != "ok" || len(got.Lines) != 3 || !got.AtStart || got.Cut != "" || got.Container != "app" ||
		got.URL != f.srv.URL+"/c/prod/pods/default/api-1" {
		t.Fatalf("a short log: %s", text)
	}
	req, _ := f.last(t)
	q := req.URL.Query()
	if q.Get("follow") != "false" || q.Get("tailLines") != "200" || q.Get("kind") != "pods" || q.Get("cluster") != "prod" ||
		q.Get("container") != "app" || q.Get("previous") != "true" {
		t.Fatalf("the log read asked %s", req.URL.RawQuery)
	}

	// The lines bound: more asked than allowed reads the bound, and says the
	// older lines were cut.
	f.logLines = numbered(1000, 10)
	text, failed = call(t, cs, ToolReadLogs, with(map[string]any{"lines": 100000}))
	got = decode[LogsOut](t, text)
	if failed || len(got.Lines) != mcpgate.MaxLogLines || got.Cut != CutLines || got.AtStart || got.Note == "" ||
		!strings.HasPrefix(got.Lines[0], "line 501 ") || !strings.HasPrefix(got.Lines[len(got.Lines)-1], "line 1000 ") {
		t.Fatalf("past the lines bound: %d lines, cut %q, note %q, first %q", len(got.Lines), got.Cut, got.Note, got.Lines[0])
	}
	if req, _ := f.last(t); req.URL.Query().Get("tailLines") != strconv.Itoa(mcpgate.MaxLogLines) {
		t.Fatalf("past the lines bound the read asked %s", req.URL.RawQuery)
	}

	// The bytes bound: the newest lines that fit, the oldest dropped.
	f.logLines = numbered(100, 1024)
	text, failed = call(t, cs, ToolReadLogs, with(map[string]any{"lines": 100}))
	got = decode[LogsOut](t, text)
	size := 0
	for _, line := range got.Lines {
		size += len(line)
	}
	if failed || got.Cut != CutBytes || got.AtStart || size > MaxLogBytes || len(got.Lines) != MaxLogBytes/1024 ||
		!strings.HasPrefix(got.Lines[len(got.Lines)-1], "line 100 ") {
		t.Fatalf("past the bytes bound: %d lines, %d bytes, cut %q", len(got.Lines), size, got.Cut)
	}

	// One line longer than the bound alone: kept up to it.
	f.logLines = []string{"old", strings.Repeat("é", MaxLogBytes)}
	text, failed = call(t, cs, ToolReadLogs, args)
	got = decode[LogsOut](t, text)
	if failed || got.Cut != CutBytes || len(got.Lines) != 1 || len(got.Lines[0]) > MaxLogBytes ||
		len(got.Lines[0]) < MaxLogBytes-1 || !strings.HasPrefix(got.Lines[0], "é") {
		t.Fatalf("one long line: %d lines, cut %q", len(got.Lines), got.Cut)
	}

	// The stream's own state is the answer's.
	text, failed = call(t, cs, ToolReadLogs, with(map[string]any{"pod": "gone"}))
	got = decode[LogsOut](t, text)
	if failed || got.State != string(api.StateAbsent) || got.Reason != "the pod is gone" || len(got.Lines) != 0 {
		t.Fatalf("a pod that is gone: %s", text)
	}
}

// The console holds the rate: past LogReadsPerMinute reads in a minute the
// next is refused, in one line, and still recorded.
func TestReadLogsIsHeldToTheConsolesRate(t *testing.T) {
	f := newFakeConsole(t)
	f.logLines = numbered(2, 10)
	cs := session(t, f.console())
	args := map[string]any{"cluster": "prod", "namespace": "default", "pod": "api-1", "lines": 1}
	for i := 0; i < mcpgate.LogReadsPerMinute; i++ {
		if text, failed := call(t, cs, ToolReadLogs, args); failed {
			t.Fatalf("read %d failed: %s", i+1, text)
		}
	}
	text, failed := call(t, cs, ToolReadLogs, args)
	if !failed || !strings.Contains(text, "429") || !strings.Contains(text, "log reads a minute") || strings.Contains(text, "\n") {
		t.Fatalf("read %d: %v %q", mcpgate.LogReadsPerMinute+1, failed, text)
	}
	records := f.recorded(t)
	if len(records) != mcpgate.LogReadsPerMinute+1 || records[len(records)-1].Decision != "rate_limited" ||
		records[0].Tool != ToolReadLogs || records[0].Resource != "logs" || records[0].Name != "api-1" {
		t.Fatalf("%d records, the last %+v", len(records), records[len(records)-1])
	}
}

// run_sql posts the statement as it was given to the console's statement
// route; what refuses a statement is the console, and its refusal is handed
// back in one line.
func TestRunSQLGoesThroughTheConsolesStatementRoute(t *testing.T) {
	f := newFakeConsole(t)
	cs := session(t, f.console())
	args := map[string]any{"cluster": "prod", "namespace": "db", "name": "pg", "database": "shop",
		"statement": "SELECT id, note FROM orders"}
	text, failed := call(t, cs, ToolRunSQL, args)
	got := decode[SQLOut](t, text)
	if failed || got.Role != "app" || got.Database != "shop" || got.Command != "SELECT 2" || len(got.Columns) != 2 ||
		got.Columns[0].Type != "integer" || len(got.Rows) != 2 || !got.Rows[0][1].Null || !got.Rows[1][1].Cut ||
		got.URL != f.srv.URL+"/c/prod/x/cnpg/clusters/db/pg" {
		t.Fatalf("a read: %s", text)
	}
	req, body := f.last(t)
	if req.Method != http.MethodPost || req.Header.Get(api.RequestMarker) != "1" ||
		req.Header.Get("Content-Type") != "application/json" || req.Header.Get(mcpgate.ToolHeader) != ToolRunSQL ||
		body != `{"database":"shop","statement":"SELECT id, note FROM orders"}` {
		t.Fatalf("the statement was sent as %s %v %s", req.Method, req.Header, body)
	}

	// A writing statement goes to the console as it was given, and the
	// console refuses it.
	write := "DELETE FROM orders; -- gone"
	args["statement"] = write
	text, failed = call(t, cs, ToolRunSQL, args)
	if !failed || !strings.Contains(text, "400") || !strings.Contains(text, "Only a read runs here") {
		t.Fatalf("a writing statement: %v %q", failed, text)
	}
	if _, body := f.last(t); !strings.Contains(body, `"statement":"DELETE FROM orders; -- gone"`) {
		t.Fatalf("the writing statement reached the console as %s", body)
	}

	// The owner guard's refusal, said as the console says it.
	args["name"], args["statement"] = "foreign", "SELECT 1"
	text, failed = call(t, cs, ToolRunSQL, args)
	if !failed || !strings.Contains(text, "403") || !strings.Contains(text, "does not own shop") {
		t.Fatalf("a database another role owns: %v %q", failed, text)
	}

	records := f.recorded(t)
	if len(records) != 3 {
		t.Fatalf("%d records for 3 statements", len(records))
	}
	for _, r := range records {
		if r.Tool != ToolRunSQL || r.Verb != "post" || r.Extension != "cnpg" || r.Decision != mcpgate.Allowed ||
			strings.Contains(r.Resource+r.Name, "SELECT") || strings.Contains(r.Resource+r.Name, "DELETE") {
			t.Errorf("a statement was recorded as %+v", r)
		}
	}
}

// Every answer about an object links to that object's page in the console.
func TestEveryAnswerAboutAnObjectLinksToItsPage(t *testing.T) {
	f := newFakeConsole(t)
	cs := session(t, f.console())
	base := f.srv.URL

	text, _ := call(t, cs, ToolListClusters, nil)
	if got := decode[ClustersOut](t, text); got.Clusters[0].URL != base+"/c/prod" {
		t.Errorf("a cluster links to %q", got.Clusters[0].URL)
	}
	text, _ = call(t, cs, ToolGetResource, map[string]any{"cluster": "prod", "kind": "pods", "namespace": "default", "name": "api-1"})
	if got := decode[ResourceOut](t, text); got.URL != base+"/c/prod/pods/default/api-1" || got.Events[0].URL != got.URL {
		t.Errorf("an object links to %q, its event to %q", got.URL, got.Events[0].URL)
	}
	text, _ = call(t, cs, ToolListEvents, map[string]any{"cluster": "prod", "namespace": "default", "kind": "pods", "name": "api-1"})
	if got := decode[EventsOut](t, text); got.URL != base+"/c/prod/pods/default/api-1" {
		t.Errorf("one object's events link to %q", got.URL)
	}
	text, _ = call(t, cs, ToolArgoApplications, map[string]any{"cluster": "prod"})
	if got := decode[ApplicationsOut](t, text); got.Applications[0].URL != base+"/c/prod/x/argocd/applications/argocd/web" {
		t.Errorf("an application links to %q", got.Applications[0].URL)
	}
	text, _ = call(t, cs, ToolListResources, map[string]any{"cluster": "prod", "kind": "secrets"})
	if got := decode[ListOut](t, text); got.Rows[0].URL != base+"/c/prod/secrets/payments/db" {
		t.Errorf("a row the console gave no address links to %q", got.Rows[0].URL)
	}
	// A cluster's name holding a slash stays one segment.
	if got := objectURL(base, "arn:aws:eks:eu/prod", "pods", "default", "api-1"); got != base+"/c/arn:aws:eks:eu%2Fprod/pods/default/api-1" {
		t.Errorf("a cluster with a slash links to %q", got)
	}
}

// The lines a read may ask for are said to the assistant as the console holds
// them.
func TestTheLogBoundsAreSaidAsTheConsoleHoldsThem(t *testing.T) {
	field, _ := reflect.TypeOf(LogsIn{}).FieldByName("Lines")
	tag := field.Tag.Get("jsonschema")
	if !strings.Contains(tag, "from 1 to "+strconv.Itoa(mcpgate.MaxLogLines)) || !strings.Contains(tag, "Omitted: "+strconv.Itoa(DefaultLogLines)) {
		t.Fatalf("the lines are described as %q", tag)
	}
	cs := session(t, newFakeConsole(t).console())
	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range list.Tools {
		if tool.Name == ToolReadLogs && (!strings.Contains(tool.Description, strconv.Itoa(mcpgate.MaxLogLines)+" lines") ||
			!strings.Contains(tool.Description, strconv.Itoa(mcpgate.LogReadsPerMinute)+" reads a minute")) {
			t.Fatalf("read_logs is described as %q", tool.Description)
		}
	}
}

// An extra switched off in Settings has no tool, and a call made to one of
// its tools anyway is refused with the console's sentence; the other extras'
// tools stay.
func TestAnExtraSwitchedOffHasNoToolAndACallToItIsRefused(t *testing.T) {
	f := newFakeConsole(t)
	f.off = map[string]bool{"kubeadjust": true, "argocd": true}
	cs := session(t, f.console())
	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, tool := range list.Tools {
		listed[tool.Name] = true
	}
	for _, v := range ExtraViews {
		if listed[v.Tool] == f.off[v.Extension] {
			t.Errorf("%s (%s) listed %v with the extra off %v", v.Tool, v.Extension, listed[v.Tool], f.off[v.Extension])
		}
	}
	if listed[ToolArgoApplications] || !listed[ToolListClusters] || !listed[ToolListExtras] {
		t.Errorf("listed %v", listed)
	}
	text, failed := call(t, cs, "kubeadjust_overview", map[string]any{"cluster": "prod"})
	if !failed || !strings.Contains(text, "kubeadjust is turned off") || strings.Count(text, "\n") > 0 {
		t.Fatalf("a call to an extra switched off answered %v %q", failed, text)
	}
	extras := decode[ExtrasOut](t, mustCall(t, cs, ToolListExtras, map[string]any{"cluster": "prod"}))
	for _, x := range extras.Extras {
		if x.Extension == "kubeadjust" || x.Extension == "argocd" {
			t.Errorf("list_extras names %s, switched off", x.Extension)
		}
	}
}

// With the console unable to say which extras are on, none of their tools is
// offered: the console's own stay.
func TestNoExtraToolIsOfferedWhenTheConsoleCannotSayWhichAreOn(t *testing.T) {
	f := newFakeConsole(t)
	cs := session(t, f.console())
	f.on.Store(false)
	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range list.Tools {
		if ToolExtension(tool.Name) != "" {
			t.Errorf("%s offered while the console said nothing", tool.Name)
		}
	}
	if len(list.Tools) != 7 {
		t.Errorf("%d tools offered; want the console's 7", len(list.Tools))
	}
}

// An extra on but unavailable on one cluster: list_extras says so there with
// the reason and offers it on the other; its tool is refused there with the
// console's reason and answers on the other.
func TestAnExtraUnavailableOnOneClusterIsReadOnTheOther(t *testing.T) {
	f := newFakeConsole(t)
	f.unavailable = map[string]map[string]bool{"lab": {"redis": true}}
	cs := session(t, f.console())
	byKey := func(cluster string) map[string]ExtraOn {
		out := map[string]ExtraOn{}
		for _, x := range decode[ExtrasOut](t, mustCall(t, cs, ToolListExtras, map[string]any{"cluster": cluster})).Extras {
			out[x.Extension] = x
		}
		return out
	}
	lab, prod := byKey("lab"), byKey("prod")
	if x := lab["redis"]; x.Available || !strings.Contains(x.Reason, "No resource of redis") ||
		strings.Join(x.Tools, " ") != "redis_overview redis_service" {
		t.Errorf("redis on lab is %+v", x)
	}
	if x := prod["redis"]; !x.Available || x.Reason != "" {
		t.Errorf("redis on prod is %+v", x)
	}
	if x := lab["security"]; !x.Available {
		t.Errorf("security on lab is %+v", x)
	}
	text, failed := call(t, cs, "redis_overview", map[string]any{"cluster": "lab"})
	if !failed || !strings.Contains(text, "No resource of redis is served on this cluster.") {
		t.Fatalf("redis on lab answered %v %q", failed, text)
	}
	out := decode[ExtraOut](t, mustCall(t, cs, "redis_overview", map[string]any{"cluster": "prod", "namespace": "cache"}))
	if out.Extension != "redis" || out.Cluster != "prod" || !strings.HasSuffix(out.URL, "/c/prod/x/redis") {
		t.Errorf("redis on prod answered %+v", out)
	}
}

// Every view asks for its own route with its arguments in place, hands back
// the extension's answer with no credential in any address, and makes one
// record.
func TestEveryExtraViewReadsItsRouteAndHandsBackNoCredential(t *testing.T) {
	f := newFakeConsole(t)
	cs := session(t, f.console())
	args := map[string]any{"cluster": "prod", "namespace": "shop", "name": "api", "kind": "Deployment",
		"from": "shop/api-1", "to": "svc:shop/db", "port": "5432", "protocol": "TCP", "database": "orders",
		"id": "run-7", "day": "2026-12-07", "before": "run-6", "engine": "kyverno"}
	for i, v := range ExtraViews {
		text, failed := call(t, cs, v.Tool, args)
		if failed {
			t.Errorf("%s failed: %s", v.Tool, text)
			continue
		}
		if strings.Contains(text, theValue) || strings.Contains(text, "deploy:") || strings.Contains(text, "git:") {
			t.Errorf("%s handed back a credential: %s", v.Tool, text)
		}
		req, _ := f.last(t)
		want := "/x/prod/" + v.Extension + strings.NewReplacer("{$}", "", "{namespace}", "shop", "{name}", "api",
			"{kind}", "Deployment", "{id}", "run-7", "{day}", "2026-12-07", "{engine}", "kyverno").Replace(v.Pattern)
		if req.URL.Path != want {
			t.Errorf("%s asked for %s; want %s", v.Tool, req.URL.Path, want)
		}
		for arg, param := range v.Query {
			if got := req.URL.Query().Get(param); got != args[arg] {
				t.Errorf("%s sent %s=%q; want %q", v.Tool, param, got, args[arg])
			}
		}
		if len(v.Query) == 0 && req.URL.RawQuery != "" {
			t.Errorf("%s sent a query %q it does not read", v.Tool, req.URL.RawQuery)
		}
		out := decode[ExtraOut](t, text)
		data, _ := json.Marshal(out.Data)
		if !strings.Contains(string(data), "https://git.example/shop.git") ||
			!strings.Contains(string(data), "ssh://git.example:22/shop and https://git.example/open") {
			t.Errorf("%s answered %s", v.Tool, data)
		}
		if records := f.recorded(t); len(records) != i+1 || records[i].Tool != v.Tool || records[i].Extension != v.Extension {
			t.Fatalf("%s: %d records, the last %+v", v.Tool, len(records), records[len(records)-1])
		}
	}
}

// A required argument missing is said before anything is asked.
func TestAnExtraViewWithoutItsObjectAsksNothing(t *testing.T) {
	f := newFakeConsole(t)
	cs := session(t, f.console())
	text, failed := call(t, cs, "pending_pod", map[string]any{"cluster": "prod", "namespace": "shop", "name": " "})
	if !failed || !strings.Contains(text, "name") || f.reads.Load() != 0 {
		t.Fatalf("a view without its object answered %v %q after %d reads", failed, text, f.reads.Load())
	}
}

func mustCall(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any) string {
	t.Helper()
	text, failed := call(t, cs, tool, args)
	if failed {
		t.Fatalf("%s failed: %s", tool, text)
	}
	return text
}

// A view past MaxExtraBytes is not handed back cut: the tool says how to
// narrow it.
func TestAnExtraViewTooLargeIsNotHandedBackCut(t *testing.T) {
	f := newFakeConsole(t)
	f.huge = map[string]bool{"/x/prod/security/": true}
	cs := session(t, f.console())
	text, failed := call(t, cs, "security_overview", map[string]any{"cluster": "prod"})
	if !failed || !strings.Contains(text, "narrow it") || len(text) > 200 {
		t.Fatalf("a view too large answered %v %d bytes: %.200s", failed, len(text), text)
	}
}

// A KubeCron run's stored log never reaches the assistant: read_logs is the
// bounded way to a log. The rest of the run is handed back.
func TestAKubeCronRunIsHandedBackWithoutItsLog(t *testing.T) {
	f := newFakeConsole(t)
	cs := session(t, f.console())
	routes["/x/prod/kubecron/runs/run-7"] = `{"run":{"id":"run-7","outcome":"failed"},"namespace":"shop","cronJob":"nightly",` +
		`"log":{"lines":["password=` + theValue + `"]},"logNote":"read from the collector"}`
	t.Cleanup(func() { delete(routes, "/x/prod/kubecron/runs/run-7") })
	text := mustCall(t, cs, "kubecron_run", map[string]any{"cluster": "prod", "id": "run-7"})
	out := decode[ExtraOut](t, text)
	data, _ := out.Data.(map[string]any)
	if strings.Contains(text, theValue) || data["log"] != nil || data["cronJob"] != "nightly" || data["run"] == nil {
		t.Fatalf("kubecron_run answered %s", text)
	}
}

// A view's required query argument missing is said before anything is asked.
func TestAnExtraViewWithoutItsRequiredQueryAsksNothing(t *testing.T) {
	f := newFakeConsole(t)
	cs := session(t, f.console())
	text, failed := call(t, cs, "argocd_resource", map[string]any{"cluster": "prod", "kind": "deployments",
		"namespace": "shop", "name": "  "})
	if !failed || !strings.Contains(text, "name is required") || f.reads.Load() != 0 {
		t.Fatalf("argocd_resource without its name answered %v %q after %d reads", failed, text, f.reads.Load())
	}
}
