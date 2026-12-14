package customapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/extras/custom"
	"github.com/thonicdev/kubetower/internal/identity"
)

// manifest is a valid manifest, at version.
func manifest(version string) string {
	return `{"id":"api-requests","name":"API server requests","version":"` + version + `","contract":1,
  "sources":{"prometheus":[{"id":"by-verb","query":"sum by (verb) (rate(apiserver_request_total[5m]))","range":"6h","step":"1m"}]},
  "views":[{"id":"rate","title":"Requests by verb","widget":"timeseries","source":"by-verb"}]}`
}

// console is the API's routes over a store in a temporary directory.
func console(t *testing.T, inCluster bool) (*custom.Store, *http.ServeMux) {
	t.Helper()
	store := custom.Open(t.TempDir(), t.Logf)
	mux := http.NewServeMux()
	api.New(api.Deps{CustomExtras: New(store), InCluster: inCluster}).Mount(mux)
	return store, mux
}

func call(mux *http.ServeMux, who *identity.Who, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if method != http.MethodGet {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(api.RequestMarker, "1")
	}
	if who != nil {
		req = req.WithContext(identity.With(req.Context(), *who))
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

var (
	assistant = &identity.Who{Name: "operator", Method: identity.Launch, MCP: true}
	person    = &identity.Who{Name: "operator", Method: identity.Launch, Window: true}
)

func TestTheSchemaIsTheOneEnforced(t *testing.T) {
	_, mux := console(t, false)
	rec := call(mux, assistant, http.MethodGet, api.CustomExtraSchemaPath, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	var got api.CustomExtraSchema
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	var served, enforced any
	_ = json.Unmarshal(got.Schema, &served)
	_ = json.Unmarshal(custom.Schema(), &enforced)
	if served == nil || !equalJSON(served, enforced) {
		t.Error("the schema served is not schema.json")
	}
	if got.Contract != custom.Contract || len(got.Widgets) != len(custom.Widgets) || got.Caps.MaxRange != "1w" ||
		got.Caps.MinStep != "10s" || got.Caps.MaxPoints != custom.MaxPoints {
		t.Errorf("the contract served: %+v", got)
	}
	for _, w := range got.Widgets {
		if w.Draws == "" {
			t.Errorf("widget %s draws nothing", w.Widget)
		}
	}
}

func equalJSON(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func TestAnInvalidManifestIsRefusedWithEveryReasonAndNothingKept(t *testing.T) {
	store, mux := console(t, false)
	bad := strings.Replace(manifest("1.0.0"), `"contract":1`, `"contract":2,"actions":["delete"]`, 1)
	rec := call(mux, assistant, http.MethodPost, api.CustomExtraValidatePath, bad)
	var check api.CustomExtraCheck
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &check) != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	paths := map[string]bool{}
	for _, r := range check.Reasons {
		paths[r.Path] = true
	}
	if check.Valid || !paths["contract"] || !paths["actions"] {
		t.Errorf("the validator answered %+v", check)
	}
	good := call(mux, assistant, http.MethodPost, api.CustomExtraValidatePath, manifest("1.0.0"))
	if !strings.Contains(good.Body.String(), `"valid":true`) || !strings.Contains(good.Body.String(), `"reasons":[]`) {
		t.Errorf("a valid manifest: %s", good.Body)
	}
	if all := store.Load(); len(all) != 0 {
		t.Errorf("validating kept something: %+v", all)
	}

	rec = call(mux, assistant, http.MethodPost, api.CustomExtraProposalsPath, bad)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "contract 2 is outside") {
		t.Errorf("proposing it answered %d %s", rec.Code, rec.Body)
	}
	if all := store.Load(); len(all) != 0 {
		t.Errorf("an invalid proposal was kept: %+v", all)
	}
}

func TestAProposalIsKeptToReviewAndNeverInstalled(t *testing.T) {
	store, mux := console(t, false)
	rec := call(mux, assistant, http.MethodPost, api.CustomExtraProposalsPath, manifest("1.0.0"))
	var out api.CustomExtraProposal
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if out.State != string(custom.StateReview) || out.Origin != string(custom.OriginClaude) || out.ID != "api-requests" ||
		out.Name != "API server requests" || out.SHA256 != custom.Hash([]byte(manifest("1.0.0"))) {
		t.Errorf("the proposal: %+v", out)
	}
	all := store.Load()
	if len(all) != 1 || all[0].State != custom.StateReview || all[0].Manifest != nil {
		t.Fatalf("Load: %+v", all)
	}

	// The person's own file is a proposal too, from a file.
	rec = call(mux, person, http.MethodPost, api.CustomExtraProposalsPath, manifest("1.1.0"))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"origin":"file"`) {
		t.Errorf("a proposal from the person: %d %s", rec.Code, rec.Body)
	}
	for _, e := range store.Load() {
		if e.State == custom.StateActive || e.Manifest != nil {
			t.Errorf("a proposal is active: %+v", e)
		}
	}
}

func TestAProposalThatCouldNeverBeInstalledIsAConflict(t *testing.T) {
	store, mux := console(t, false)
	if _, err := store.Install([]byte(manifest("2.0.0"))); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"2.0.0", "1.0.0"} {
		if rec := call(mux, assistant, http.MethodPost, api.CustomExtraProposalsPath, manifest(v)); rec.Code != http.StatusConflict {
			t.Errorf("proposing %s beside the installed 2.0.0 answered %d %s", v, rec.Code, rec.Body)
		}
	}
}

func TestTheSkillIsAFileToSave(t *testing.T) {
	_, mux := console(t, false)
	rec := call(mux, person, http.MethodGet, api.CustomExtraSkillPath, "")
	if rec.Code != http.StatusOK || rec.Body.String() != string(custom.Skill()) ||
		!strings.HasPrefix(rec.Header().Get("Content-Type"), "text/markdown") ||
		rec.Header().Get("Content-Disposition") != `attachment; filename="SKILL.md"` {
		t.Errorf("%d %v", rec.Code, rec.Header())
	}
}

// None of the four exists under the server profile, whatever it is handed,
// nor without a store.
func TestNoCustomExtraRouteUnderTheServerProfile(t *testing.T) {
	if New(nil) != nil {
		t.Fatal("no store is a CustomExtras that is not nil: its routes would be registered")
	}
	_, server := console(t, true)
	none := http.NewServeMux()
	api.New(api.Deps{CustomExtras: New(nil)}).Mount(none)
	for name, mux := range map[string]*http.ServeMux{"server profile": server, "no store": none} {
		for _, route := range []struct{ method, path string }{
			{http.MethodGet, api.CustomExtraSchemaPath},
			{http.MethodPost, api.CustomExtraValidatePath},
			{http.MethodPost, api.CustomExtraProposalsPath},
			{http.MethodGet, api.CustomExtraSkillPath},
		} {
			if rec := call(mux, person, route.method, route.path, manifest("1.0.0")); rec.Code != http.StatusNotFound {
				t.Errorf("%s: %s %s answered %d", name, route.method, route.path, rec.Code)
			}
		}
	}
}

// The list of a store whose state file cannot be read is an error, never an
// empty list.
func TestTheListOfAnUnreadableStateFileIsAnError(t *testing.T) {
	dir := t.TempDir()
	if _, err := custom.Open(dir, t.Logf).Install([]byte(manifest("1.0.0"))); err != nil {
		t.Fatal(err)
	}
	if got, err := List(custom.Open(dir, t.Logf)); err != nil || len(got.Items) != 1 {
		t.Fatalf("a readable store: %+v %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(dir, custom.FileName), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := List(custom.Open(dir, t.Logf))
	if !errors.Is(err, custom.ErrStateUnreadable) || got.Items != nil {
		t.Fatalf("an unreadable store: %+v %v", got, err)
	}
}
