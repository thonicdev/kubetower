package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/extras/custom"
	"github.com/thonicdev/kubetower/internal/extras/custom/customapi"
	"github.com/thonicdev/kubetower/internal/mcp/mcpgate"
)

// The custom extras' tools against the console's own routes (customapi over
// a store in a temporary directory), behind the real gate.

const apiServerExtra = `{"id":"apiserver-requests","name":"API server requests","version":"1.0.0","contract":1,
  "sources":{"prometheus":[{"id":"by-verb","query":"sum by (verb) (rate(apiserver_request_total[5m]))","range":"6h","step":"1m"}]},
  "views":[{"id":"rate","title":"Requests by verb","widget":"timeseries","source":"by-verb"}]}`

func TestExtraSchemaServesTheContractEnforced(t *testing.T) {
	cs := session(t, newFakeConsole(t).console())
	text, failed := call(t, cs, ToolExtraSchema, nil)
	got := decode[ExtraSchemaOut](t, text)
	var enforced map[string]any
	if err := json.Unmarshal(custom.Schema(), &enforced); err != nil {
		t.Fatal(err)
	}
	served, _ := json.Marshal(got.Schema)
	want, _ := json.Marshal(enforced)
	if failed || string(served) != string(want) {
		t.Fatalf("extra_schema's schema is not schema.json: %v %s", failed, text)
	}
	if got.Contract != custom.Contract || len(got.Widgets) != len(custom.Widgets) || got.Caps.MaxPoints != custom.MaxPoints ||
		got.Caps.MaxRange != "1w" || got.Caps.MinStep != "10s" {
		t.Errorf("extra_schema: %s", text)
	}
	for _, w := range got.Widgets {
		if draws, _ := custom.Widget(w.Widget).Draws(); string(draws) != w.Draws {
			t.Errorf("widget %s draws %q, the contract says %q", w.Widget, w.Draws, draws)
		}
	}
}

func TestExtraValidateRefusesWithEveryReasonAndKeepsNothing(t *testing.T) {
	f := newFakeConsole(t)
	cs := session(t, f.console())
	bad := strings.Replace(apiServerExtra, `"contract":1`, `"contract":2,"actions":["delete"]`, 1)
	bad = strings.Replace(bad, `"range":"6h"`, `"range":"2d"`, 1)
	text, failed := call(t, cs, ToolExtraValidate, map[string]any{"manifest": bad})
	got := decode[ExtraCheckOut](t, text)
	paths := map[string]bool{}
	for _, r := range got.Reasons {
		paths[r.Path] = true
	}
	if failed || got.Valid || !paths["contract"] || !paths["actions"] || !paths["sources.prometheus[0]"] {
		t.Errorf("extra_validate on an invalid manifest: %v %s", failed, text)
	}
	text, failed = call(t, cs, ToolExtraValidate, map[string]any{"manifest": apiServerExtra})
	if good := decode[ExtraCheckOut](t, text); failed || !good.Valid || good.ID != "apiserver-requests" || len(good.Reasons) != 0 {
		t.Errorf("extra_validate on a valid manifest: %v %s", failed, text)
	}
	if all := f.customExtras.Load(); len(all) != 0 {
		t.Errorf("validating kept something: %+v", all)
	}
}

func TestExtraProposeKeepsAProposalToReviewAndInstallsNothing(t *testing.T) {
	f := newFakeConsole(t)
	cs := session(t, f.console())
	text, failed := call(t, cs, ToolExtraPropose, map[string]any{"manifest": apiServerExtra})
	got := decode[ExtraProposalOut](t, text)
	if failed || got.State != string(custom.StateReview) || got.Origin != string(custom.OriginClaude) ||
		got.ID != "apiserver-requests" || got.SHA256 != custom.Hash([]byte(apiServerExtra)) {
		t.Fatalf("extra_propose: %v %s", failed, text)
	}
	all := f.customExtras.Load()
	if len(all) != 1 || all[0].State != custom.StateReview || all[0].Manifest != nil || all[0].Proposed == nil {
		t.Fatalf("the store holds %+v", all)
	}
	records := f.recorded(t)
	if last := records[len(records)-1]; last.Tool != ToolExtraPropose || last.Act != audit.MCP || last.Verb != "post" ||
		last.Decision != mcpgate.Allowed {
		t.Errorf("the proposal was recorded as %+v", last)
	}

	// An invalid manifest is refused, with its reasons, and kept nowhere.
	invalid := strings.Replace(strings.Replace(apiServerExtra, `"version":"1.0.0"`, `"version":"1.1.0"`, 1),
		`"contract":1`, `"contract":2`, 1)
	text, failed = call(t, cs, ToolExtraPropose, map[string]any{"manifest": invalid})
	if !failed || !strings.Contains(text, "400") || strings.Contains(text, "\n") {
		t.Errorf("extra_propose on an invalid manifest: %v %q", failed, text)
	}
	if all := f.customExtras.Load(); len(all) != 1 || all[0].Version != "1.0.0" {
		t.Errorf("an invalid proposal changed the store: %+v", all)
	}
}

// Under the server profile the console registers no custom extras' route: the
// tools are not listed, and a call says why, having kept nothing.
func TestNoCustomExtraToolUnderTheServerProfile(t *testing.T) {
	f := newFakeConsole(t)
	f.serverProfile = true
	cs := session(t, f.console())
	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	named := map[string]bool{ToolExtraSchema: true, ToolExtraValidate: true, ToolExtraPropose: true, ToolExtraInstalled: true,
		ToolExtraQuery: true}
	for _, tool := range list.Tools {
		if customExtraTool(tool.Name) || named[tool.Name] {
			t.Errorf("%s is listed by a console that serves no custom extras", tool.Name)
		}
	}
	for tool, args := range map[string]map[string]any{ToolExtraSchema: nil, ToolExtraInstalled: nil,
		ToolExtraValidate: {"manifest": apiServerExtra}, ToolExtraPropose: {"manifest": apiServerExtra},
		ToolExtraQuery: {"cluster": "prod", "manifest": apiServerExtra, "query": "by-verb"}} {
		text, failed := call(t, cs, tool, args)
		if !failed || !strings.Contains(text, "not available") {
			t.Errorf("%s under the server profile: %v %q", tool, failed, text)
		}
	}
	// The generated extra (internal/extras/custom/testdata), the manifest the
	// recorded run proposed, is taken by neither tool there.
	generated, err := os.ReadFile(filepath.Join("..", "..", "extras", "custom", "testdata", "generated-extra.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{ToolExtraValidate, ToolExtraPropose} {
		text, failed := call(t, cs, tool, map[string]any{"manifest": string(generated)})
		if !failed || !strings.Contains(text, "not available") {
			t.Errorf("%s of the generated extra under the server profile: %v %q", tool, failed, text)
		}
	}
	if all := f.customExtras.Load(); len(all) != 0 {
		t.Errorf("a proposal was kept under the server profile: %+v", all)
	}
	if len(f.prom.sent) != 0 {
		t.Errorf("a query was sent under the server profile: %q", f.prom.sent)
	}
}

// listedStore serves the console's list of custom extras over a store, with
// the conversion Settings' list uses (customapi.List). Nothing else of the
// store's routes is reached by a tool.
type listedStore struct {
	store *custom.Store
	prom  *fakeProm
	f     *fakeConsole
}

// promMatrix is one series of two samples.
const promMatrix = `{"status":"success","data":{"resultType":"matrix","result":[
  {"metric":{"verb":"GET"},"values":[[1000,"1"],[1060,"2"]]}]}}`

// fakeProm answers every query with body and remembers what it was sent.
type fakeProm struct {
	body string
	sent []string
}

func (p *fakeProm) Query(_ context.Context, cluster, promQL string) ([]byte, error) {
	p.sent = append(p.sent, cluster+" query "+promQL)
	return []byte(p.body), nil
}

func (p *fakeProm) QueryRange(_ context.Context, cluster, promQL string, start, end time.Time, step time.Duration) ([]byte, error) {
	p.sent = append(p.sent, cluster+" query_range "+promQL+" "+end.Sub(start).String()+" "+step.String())
	return []byte(p.body), nil
}

// once writes the engine's records beside the gate's, in the fake's log.
type once struct{ log *audit.Log }

func (o once) Once(_ context.Context, r audit.Record) error { return o.log.Once(r) }

// Preview is the engine's, with the API's words for its refusals.
func (l listedStore) Preview(ctx context.Context, cluster string, raw []byte, query string) (api.CustomPreview, *api.Failure) {
	e := &custom.Engine{Prometheus: l.prom, Records: once{audit.New(l.f)}}
	p, err := e.Preview(ctx, cluster, raw, query)
	switch {
	case errors.Is(err, custom.ErrPrometheus):
		return api.CustomPreview{}, api.Unreadable(err.Error())
	case err != nil:
		return api.CustomPreview{}, api.InvalidRequest(err.Error())
	}
	return customapi.Preview(p), nil
}

func (l listedStore) List() (api.CustomExtraList, error) { return customapi.List(l.store) }

func (listedStore) Install(string, string, string) (api.CustomExtra, error) {
	return api.CustomExtra{}, errors.New("not served to a tool")
}

func (listedStore) SetEnabled(string, bool) (api.CustomExtra, error) {
	return api.CustomExtra{}, errors.New("not served to a tool")
}

func (listedStore) Remove(string, string) error { return errors.New("not served to a tool") }

func (listedStore) Draw(context.Context, string, string, string) (api.CustomView, *api.Failure) {
	return api.CustomView{}, api.Absent("not served to a tool")
}

// customManifest is apiServerExtra as id at version; wider adds a query the
// installed version does not read, so installing it from a file holds it.
func customManifest(id, version string, wider bool) []byte {
	m := strings.Replace(apiServerExtra, `"id":"apiserver-requests"`, `"id":"`+id+`"`, 1)
	m = strings.Replace(m, `"version":"1.0.0"`, `"version":"`+version+`"`, 1)
	if wider {
		m = strings.Replace(m, `"prometheus":[`, `"prometheus":[{"id":"by-code","query":"sum by (code) (rate(apiserver_request_total[5m]))"},`, 1)
	}
	return []byte(m)
}

func installCustom(t *testing.T, s *custom.Store, raw []byte) custom.Extra {
	t.Helper()
	e, err := s.Install(raw)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	return e
}

func TestExtraInstalledListsEachExtraWithItsVersionsAndState(t *testing.T) {
	f := newFakeConsole(t)
	s := f.customExtras
	installCustom(t, s, customManifest("a-active", "1.0.0", false))

	installCustom(t, s, customManifest("b-disabled", "1.2.0", false))
	if _, err := s.Enable("b-disabled", false); err != nil {
		t.Fatal(err)
	}

	installCustom(t, s, customManifest("c-held", "1.0.0", false))
	if e := installCustom(t, s, customManifest("c-held", "1.1.0", true)); e.Update == nil || e.Update.State != custom.StateHeld {
		t.Fatalf("the wider 1.1.0 was not held: %+v", e)
	}

	installCustom(t, s, customManifest("d-proposed", "1.0.0", false))
	if _, err := s.Propose(customManifest("d-proposed", "1.1.0", false), custom.OriginClaude); err != nil {
		t.Fatal(err)
	}

	if _, err := s.Propose(customManifest("e-only-proposed", "0.1.0", false), custom.OriginFile); err != nil {
		t.Fatal(err)
	}

	installCustom(t, s, customManifest("f-modified", "1.0.0", false))
	if err := os.WriteFile(s.ManifestPath("f-modified", "1.0.0"), append(customManifest("f-modified", "1.0.0", false), ' '), 0o600); err != nil {
		t.Fatal(err)
	}

	installCustom(t, s, customManifest("g-missing", "2.0.0", false))
	if err := os.Remove(s.ManifestPath("g-missing", "2.0.0")); err != nil {
		t.Fatal(err)
	}

	// Pinned as it is, and no longer a manifest this build loads.
	installCustom(t, s, customManifest("h-invalid", "1.0.0", false))
	invalid := strings.Replace(string(customManifest("h-invalid", "1.0.0", false)), `"contract":1`, `"contract":2`, 1)
	if err := os.WriteFile(s.ManifestPath("h-invalid", "1.0.0"), []byte(invalid), 0o600); err != nil {
		t.Fatal(err)
	}
	state, err := os.ReadFile(s.Path())
	if err != nil {
		t.Fatal(err)
	}
	repinned := strings.Replace(string(state), custom.Hash(customManifest("h-invalid", "1.0.0", false)), custom.Hash([]byte(invalid)), 1)
	if err := os.WriteFile(s.Path(), []byte(repinned), 0o600); err != nil {
		t.Fatal(err)
	}
	s = custom.Open(filepath.Dir(s.Path()), t.Logf)
	f.customExtras = s

	before, _ := json.Marshal(s.Load())
	cs := session(t, f.console())
	text, failed := call(t, cs, ToolExtraInstalled, nil)
	if failed {
		t.Fatalf("extra_installed: %s", text)
	}
	got := decode[ExtrasInstalledOut](t, text)
	// What the installed version reads and draws, and the held one's one
	// query more; nothing of a file modified or missing.
	byVerb := QueryOut{ID: "by-verb", Query: "sum by (verb) (rate(apiserver_request_total[5m]))", Range: "6h", Step: "1m"}
	content := func(more ...QueryOut) *ContentOut {
		return &ContentOut{Queries: append(more, byVerb), Kinds: []KindOut{},
			Views: []ViewOut{{ID: "rate", Title: "Requests by verb", Widget: "timeseries", Source: "by-verb"}}}
	}
	want := []CustomExtraOut{
		{ID: "a-active", Name: "API server requests", Version: "1.0.0", State: "active", Content: content()},
		{ID: "b-disabled", Name: "API server requests", Version: "1.2.0", State: "disabled", Content: content()},
		{ID: "c-held", Name: "API server requests", Version: "1.0.0", State: "active", Content: content(),
			Update: &HeldOut{Version: "1.1.0", State: "held",
				Content: content(QueryOut{ID: "by-code", Query: "sum by (code) (rate(apiserver_request_total[5m]))"})}},
		{ID: "d-proposed", Name: "API server requests", Version: "1.0.0", State: "active", Content: content(),
			Proposal: &PendingOut{Version: "1.1.0", Origin: "claude"}},
		{ID: "e-only-proposed", Name: "API server requests", Proposal: &PendingOut{Version: "0.1.0", Origin: "file"}},
		{ID: "f-modified", Name: "f-modified", Version: "1.0.0", State: "modified"},
		{ID: "g-missing", Name: "g-missing", Version: "2.0.0", State: "missing"},
		{ID: "h-invalid", Name: "h-invalid", Version: "1.0.0", State: "invalid"},
	}
	if !reflect.DeepEqual(got.Extras, want) {
		w, _ := json.Marshal(want)
		t.Fatalf("extra_installed:\n got  %s\n want %s", text, w)
	}
	// One read, recorded; nothing written.
	records := f.recorded(t)
	if last := records[len(records)-1]; last.Tool != ToolExtraInstalled || last.Act != audit.MCP || last.Verb != "get" ||
		last.Resource != "extras/custom" || last.Decision != mcpgate.Allowed {
		t.Errorf("the read was recorded as %+v", last)
	}
	if after, _ := json.Marshal(s.Load()); string(after) != string(before) {
		t.Errorf("reading changed the store:\n before %s\n after  %s", before, after)
	}
}

// With nothing installed nor proposed, the answer is an empty list, not a
// failure.
func TestExtraInstalledWithNothingIsAnEmptyList(t *testing.T) {
	cs := session(t, newFakeConsole(t).console())
	text, failed := call(t, cs, ToolExtraInstalled, nil)
	if got := decode[ExtrasInstalledOut](t, text); failed || got.Extras == nil || len(got.Extras) != 0 {
		t.Fatalf("extra_installed on an empty store: %v %s", failed, text)
	}
}

func TestTheReviewStateIsTheStoresProposalState(t *testing.T) {
	if stateReview != string(custom.StateReview) {
		t.Fatalf("stateReview %q, the store's %q", stateReview, custom.StateReview)
	}
}

// The desktop lists extra_installed, as a read.
func TestExtraInstalledIsListedOnTheDesktopAsARead(t *testing.T) {
	cs := session(t, newFakeConsole(t).console())
	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range list.Tools {
		if tool.Name == ToolExtraInstalled {
			if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
				t.Errorf("%s is not marked read-only: %+v", tool.Name, tool.Annotations)
			}
			return
		}
	}
	t.Fatalf("%s is not listed on the desktop", ToolExtraInstalled)
}

// Custom extras are reviewed and managed in Settings › Extra › Custom. No text
// an assistant reads, and repeats to the person, sends them to a page by
// another name: the skill, the guide, each tool's description and schemas.
func TestNoTextSendsThePersonToAnExtrasPage(t *testing.T) {
	page := regexp.MustCompile(`(?i:\bextras\s+(?:page|tab)\b)|\bin\s+Extras\b`)
	check := func(t *testing.T, where, text string) {
		t.Helper()
		if found := page.FindString(text); found != "" {
			t.Errorf("%s says %q; the place is Settings › Extra › Custom", where, found)
		}
	}
	t.Run("the guide", func(t *testing.T) { check(t, "docs/MCP.md", string(readDoc(t, docsPage))) })
	texts := map[string]string{"the skill": string(custom.Skill())}
	list, err := session(t, newFakeConsole(t).console()).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range list.Tools {
		raw, err := json.Marshal(tool)
		if err != nil {
			t.Fatal(err)
		}
		texts[tool.Name] = string(raw)
	}
	if _, ok := texts[ToolExtraPropose]; !ok {
		t.Fatalf("%s is not listed, so its texts are not read", ToolExtraPropose)
	}
	for where, text := range texts {
		check(t, where, text)
	}
}

// The shipped skill names every custom extras' tool the desktop lists, and
// reads extra_installed before it proposes.
func TestTheSkillUsesEveryCustomExtraTool(t *testing.T) {
	cs := session(t, newFakeConsole(t).console())
	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	skill := string(custom.Skill())
	listed := 0
	for _, tool := range list.Tools {
		if !customExtraTool(tool.Name) {
			continue
		}
		listed++
		if !strings.Contains(skill, "`"+tool.Name+"`") {
			t.Errorf("the skill never names %s", tool.Name)
		}
	}
	if listed < 5 {
		t.Fatalf("%d custom extras' tools listed", listed)
	}
	_, loop, _ := strings.Cut(skill, "## The loop")
	// The loop's steps, each named first in its order.
	last := -1
	for _, tool := range []string{ToolExtraInstalled, ToolExtraSchema, ToolExtraValidate, ToolExtraQuery, ToolExtraPropose} {
		at := strings.Index(loop, "**`"+tool+"`**")
		if at <= last {
			t.Errorf("the skill's loop names %s at %d, after %d wanted", tool, at, last)
		}
		last = at
	}
	_, example, _ := strings.Cut(skill, "## A worked example")
	if query, propose := strings.Index(example, "`"+ToolExtraQuery+"`"), strings.Index(example, "`"+ToolExtraPropose+"`"); query < 0 || query > propose {
		t.Errorf("the skill's example does not run %s before %s", ToolExtraQuery, ToolExtraPropose)
	}
}

// A state file that cannot be read is never answered as nothing installed:
// extra_installed fails, saying what is installed is not known and why.
func TestExtraInstalledOnAnUnreadableStateFileSaysItIsNotKnown(t *testing.T) {
	f := newFakeConsole(t)
	installCustom(t, f.customExtras, customManifest("a-active", "1.0.0", false))
	if err := os.WriteFile(f.customExtras.Path(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.customExtras = custom.Open(filepath.Dir(f.customExtras.Path()), t.Logf)
	cs := session(t, f.console())
	text, failed := call(t, cs, ToolExtraInstalled, nil)
	if !failed || !strings.Contains(text, "not known") || !strings.Contains(text, "cannot be read") ||
		strings.Contains(text, `"extras"`) {
		t.Fatalf("extra_installed on an unreadable state file: %v %q", failed, text)
	}
}

// An answer that holds no list is not an empty list.
func TestExtraInstalledRefusesAnAnswerWithNoList(t *testing.T) {
	for _, body := range []string{`{}`, `{"items":null}`, `[]`, `not json`} {
		f := newFakeConsole(t)
		f.customList = body
		cs := session(t, f.console())
		text, failed := call(t, cs, ToolExtraInstalled, nil)
		if !failed || !strings.Contains(text, "not known") {
			t.Errorf("extra_installed on %s: %v %q", body, failed, text)
		}
	}
}

// Every field of a manifest the page shows comes back with the installed
// version and with a held update, in the manifest's own words.
func TestExtraInstalledReturnsTheContentThePageShows(t *testing.T) {
	const full = `{"id":"full","name":"Full","version":"1.0.0","contract":1,
	  "sources":{"prometheus":[{"id":"now","query":"sum(up)"},{"id":"over-time","query":"up","range":"6h","step":"1m"}],
	    "kinds":[{"id":"apps","group":"apps","version":"v1","resource":"deployments","namespace":"shop"},{"id":"nodes","version":"v1","resource":"nodes"}]},
	  "views":[{"id":"up","title":"Up","widget":"value","source":"now"},{"id":"line","title":"Line","widget":"timeseries","source":"over-time"},
	    {"id":"apps","title":"Apps","widget":"objects","source":"apps","columns":["value:.status.readyReplicas"],"labelSelector":"tier=web"},
	    {"id":"nodes","title":"Nodes","widget":"objects","source":"nodes"}]}`
	f := newFakeConsole(t)
	installCustom(t, f.customExtras, []byte(full))
	held := strings.Replace(strings.Replace(full, `"version":"1.0.0"`, `"version":"1.1.0"`, 1),
		`{"id":"nodes","version":"v1","resource":"nodes"}`,
		`{"id":"nodes","version":"v1","resource":"nodes"},{"id":"pods","version":"v1","resource":"pods"}`, 1)
	installCustom(t, f.customExtras, []byte(held))

	text, failed := call(t, session(t, f.console()), ToolExtraInstalled, nil)
	got := decode[ExtrasInstalledOut](t, text)
	if failed || len(got.Extras) != 1 || got.Extras[0].Update == nil {
		t.Fatalf("extra_installed: %s", text)
	}
	want := ContentOut{
		Queries: []QueryOut{{ID: "now", Query: "sum(up)"}, {ID: "over-time", Query: "up", Range: "6h", Step: "1m"}},
		Kinds: []KindOut{{ID: "apps", Group: "apps", Version: "v1", Resource: "deployments", Namespace: "shop"},
			{ID: "nodes", Version: "v1", Resource: "nodes"}},
		Views: []ViewOut{{ID: "up", Title: "Up", Widget: "value", Source: "now"},
			{ID: "line", Title: "Line", Widget: "timeseries", Source: "over-time"},
			{ID: "apps", Title: "Apps", Widget: "objects", Source: "apps", Columns: []string{"value:.status.readyReplicas"}, LabelSelector: "tier=web"},
			{ID: "nodes", Title: "Nodes", Widget: "objects", Source: "nodes"}},
	}
	if !reflect.DeepEqual(got.Extras[0].Content, &want) {
		t.Errorf("the installed content is %+v, want %+v", got.Extras[0].Content, want)
	}
	want.Kinds = append(want.Kinds, KindOut{ID: "pods", Version: "v1", Resource: "pods"})
	if !reflect.DeepEqual(got.Extras[0].Update.Content, &want) {
		t.Errorf("the held content is %+v, want %+v", got.Extras[0].Update.Content, want)
	}
}

// extra_query runs the draft's query on the cluster, through the gate: the
// series, one record of the gate and one of the read with the draft's id and
// version, and nothing kept.
func TestExtraQueryRunsADraftsQueryAndKeepsNothing(t *testing.T) {
	f := newFakeConsole(t)
	cs := session(t, f.console())
	text, failed := call(t, cs, ToolExtraQuery, map[string]any{"cluster": "prod", "manifest": apiServerExtra, "query": "by-verb"})
	got := decode[ExtraQueryOut](t, text)
	if failed || got.State != "ok" || got.Kind != "range query" || got.Total == nil || *got.Total != 1 || len(got.Series) != 1 ||
		got.Series[0].Labels["verb"] != "GET" || got.Series[0].Samples != 2 ||
		!reflect.DeepEqual(got.Series[0].Points, []PointOut{{1000, 1}, {1060, 2}}) {
		t.Fatalf("extra_query: %v %s", failed, text)
	}
	if want := []string{"prod query_range sum by (verb) (rate(apiserver_request_total[5m])) 6h0m0s 1m0s"}; !reflect.DeepEqual(f.prom.sent, want) {
		t.Errorf("sent %q, want %q", f.prom.sent, want)
	}
	var gate, read []audit.Record
	for _, r := range f.recorded(t) {
		switch r.Act {
		case audit.Custom:
			read = append(read, r)
		case audit.MCP:
			if r.Tool == ToolExtraQuery {
				gate = append(gate, r)
			}
		}
	}
	if len(gate) != 1 || gate[0].Decision != mcpgate.Allowed || gate[0].Cluster != "prod" {
		t.Errorf("the request was recorded as %+v", gate)
	}
	if len(read) != 1 || read[0].Extension != "apiserver-requests" || read[0].ExtraVersion != "1.0.0" || read[0].Name != "by-verb" {
		t.Errorf("the read was recorded as %+v", read)
	}
	if all := f.customExtras.Load(); len(all) != 0 {
		t.Errorf("running a query kept something: %+v", all)
	}
}

// No series is zero, said; Prometheus's refusal is a state and its reason,
// with no count; a draft or a query refused fails, sending nothing.
func TestExtraQueryTellsNoSeriesFromNoAnswer(t *testing.T) {
	f := newFakeConsole(t)
	cs := session(t, f.console())
	args := map[string]any{"cluster": "prod", "manifest": apiServerExtra, "query": "by-verb"}

	f.prom.body = `{"status":"success","data":{"resultType":"matrix","result":[]}}`
	text, failed := call(t, cs, ToolExtraQuery, args)
	if got := decode[ExtraQueryOut](t, text); failed || got.State != "ok" || got.Total == nil || *got.Total != 0 {
		t.Errorf("no series: %v %s", failed, text)
	}
	// A partial answer of none: what Prometheus warned of, and no count.
	f.prom.body = `{"status":"success","warnings":["a store did not answer"],"data":{"resultType":"matrix","result":[]}}`
	text, failed = call(t, cs, ToolExtraQuery, args)
	if got := decode[ExtraQueryOut](t, text); failed || got.State != "ok" || got.Total != nil ||
		!reflect.DeepEqual(got.Warnings, []string{"a store did not answer"}) {
		t.Errorf("no series with a warning: %v %s", failed, text)
	}
	// A partial answer of some keeps its count; a label of 8 MiB reaches the
	// assistant shortened, and said so.
	f.prom.body = `{"status":"success","warnings":["a store did not answer"],"data":{"resultType":"matrix","result":[
		{"metric":{"verb":"` + strings.Repeat("G", 8<<20) + `"},"values":[[1000,"1"]]}]}}`
	text, failed = call(t, cs, ToolExtraQuery, args)
	if got := decode[ExtraQueryOut](t, text); failed || got.Total == nil || *got.Total != 1 || len(got.Warnings) != 1 ||
		!got.Series[0].LabelsCut || len(text) > 4<<10 {
		t.Errorf("a series with a warning and a long label: %v, %d bytes", failed, len(text))
	}
	f.prom.body = `{"status":"error","error":"parse error: unexpected end of input"}`
	text, failed = call(t, cs, ToolExtraQuery, args)
	if got := decode[ExtraQueryOut](t, text); failed || got.State != "unreadable" || got.Total != nil ||
		!strings.Contains(got.Reason, "unexpected end of input") {
		t.Errorf("refused by Prometheus: %v %s", failed, text)
	}
	// Neither absent total above has the other's fields: the description names
	// all three.
	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(list.Tools, func(tool *mcp.Tool) bool { return tool.Name == ToolExtraQuery })
	if at < 0 || !strings.Contains(list.Tools[at].Description, "no total means that is not known: see state, reason and warnings.") {
		t.Errorf("extra_query's description does not say where to look with no total")
	}

	f.prom.sent = nil
	for name, c := range map[string]struct{ manifest, query, says string }{
		"past a cap":           {strings.Replace(apiServerExtra, `"range":"6h"`, `"range":"2d"`, 1), "by-verb", "2881 points"},
		"a query not declared": {apiServerExtra, "by-code", "it declares by-verb"},
		"not a manifest":       {"{}", "by-verb", "400"},
		"not an id":            {apiServerExtra, "sum(up)", "by its id"},
	} {
		text, failed := call(t, cs, ToolExtraQuery, map[string]any{"cluster": "prod", "manifest": c.manifest, "query": c.query})
		if !failed || !strings.Contains(text, c.says) || strings.Contains(text, "not available") {
			t.Errorf("%s: %v %q", name, failed, text)
		}
	}
	if len(f.prom.sent) != 0 {
		t.Errorf("sent %q", f.prom.sent)
	}
}

func TestExtraQueryIsTheToolItsRecordNames(t *testing.T) {
	if ToolExtraQuery != custom.PreviewTool {
		t.Fatalf("the tool is %q, the record names %q", ToolExtraQuery, custom.PreviewTool)
	}
}
