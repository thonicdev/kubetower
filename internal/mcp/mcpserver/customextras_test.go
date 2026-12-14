package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/extras/custom"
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
	for _, tool := range list.Tools {
		if customExtraTool(tool.Name) {
			t.Errorf("%s is listed by a console that serves no custom extras", tool.Name)
		}
	}
	for tool, args := range map[string]map[string]any{ToolExtraSchema: nil,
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
