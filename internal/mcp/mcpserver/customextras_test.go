package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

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
// three tools are not listed, and a call says why, having kept nothing.
func TestNoCustomExtraToolUnderTheServerProfile(t *testing.T) {
	f := newFakeConsole(t)
	f.serverProfile = true
	cs := session(t, f.console())
	list, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	named := map[string]bool{ToolExtraSchema: true, ToolExtraValidate: true, ToolExtraPropose: true, ToolExtraInstalled: true}
	for _, tool := range list.Tools {
		if customExtraTool(tool.Name) || named[tool.Name] {
			t.Errorf("%s is listed by a console that serves no custom extras", tool.Name)
		}
	}
	for tool, args := range map[string]map[string]any{ToolExtraSchema: nil, ToolExtraInstalled: nil,
		ToolExtraValidate: {"manifest": apiServerExtra}, ToolExtraPropose: {"manifest": apiServerExtra}} {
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
}

// listedStore serves the console's list of custom extras over a store, with
// the conversion Settings' list uses (customapi.List). Nothing else of the
// store's routes is reached by a tool.
type listedStore struct{ store *custom.Store }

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

	before, _ := json.Marshal(s.Load())
	cs := session(t, f.console())
	text, failed := call(t, cs, ToolExtraInstalled, nil)
	if failed {
		t.Fatalf("extra_installed: %s", text)
	}
	got := decode[ExtrasInstalledOut](t, text)
	want := []CustomExtraOut{
		{ID: "a-active", Name: "API server requests", Version: "1.0.0", State: "active"},
		{ID: "b-disabled", Name: "API server requests", Version: "1.2.0", State: "disabled"},
		{ID: "c-held", Name: "API server requests", Version: "1.0.0", State: "active",
			Update: &HeldOut{Version: "1.1.0", State: "held"}},
		{ID: "d-proposed", Name: "API server requests", Version: "1.0.0", State: "active",
			Proposal: &PendingOut{Version: "1.1.0", Origin: "claude"}},
		{ID: "e-only-proposed", Name: "API server requests", Proposal: &PendingOut{Version: "0.1.0", Origin: "file"}},
		{ID: "f-modified", Name: "f-modified", Version: "1.0.0", State: "modified"},
		{ID: "g-missing", Name: "g-missing", Version: "2.0.0", State: "missing"},
	}
	if !reflect.DeepEqual(got.Extras, want) {
		w, _ := json.Marshal(want)
		t.Fatalf("extra_installed:\n got  %s\n want %s", text, w)
	}
	// What the page shows of a manifest stays on the page: no query, no view.
	for _, leak := range []string{"apiserver_request_total", "by-verb", "timeseries", "sha256"} {
		if strings.Contains(text, leak) {
			t.Errorf("extra_installed hands over %q: %s", leak, text)
		}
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
	if listed < 4 {
		t.Fatalf("%d custom extras' tools listed", listed)
	}
	_, loop, _ := strings.Cut(skill, "## The loop")
	installed, propose := strings.Index(loop, "`"+ToolExtraInstalled+"`"), strings.Index(loop, "`"+ToolExtraPropose+"`")
	if installed < 0 || propose < 0 || installed > propose {
		t.Errorf("the skill's loop does not read %s before %s", ToolExtraInstalled, ToolExtraPropose)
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
