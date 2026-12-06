package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The Settings page's Extra tab reads every member of an extension row: the
// Unavailable badge is drawn from `unavailable`, and the Edit window puts a
// setting under the cluster's name from `perCluster`. A row that omits either
// still validates against the contract, so the members are measured here,
// against the names the contract declares, over the real handler.
func TestTheExtensionListingCarriesEveryMemberTheContractDeclares(t *testing.T) {
	mux := http.NewServeMux()
	New(Deps{
		Sessions: fakeSessions{}, Profile: fakeProfile{}, Clusters: fakeClusters{},
		Settings: fakeSettings{}, Prefs: fakePrefs{}, Reads: fakeReads{},
		Acts: fakeActs{}, Dock: fakeDock{}, Probe: fakeProbe{},
	}).Mount(mux)

	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/c/prod/extensions", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET /api/c/prod/extensions answered %d: %s", recorder.Code, recorder.Body.String())
	}
	var envelope struct {
		Items []any `json:"items"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("the answer is not an envelope: %v", err)
	}
	if len(envelope.Items) == 0 {
		t.Fatal("the listing carries no row; there is nothing to measure")
	}
	var settings, unavailable []any
	for _, item := range envelope.Items {
		row, _ := item.(map[string]any)
		if each, ok := row["settings"].([]any); ok {
			settings = append(settings, each...)
		}
		if one, ok := row["unavailable"]; ok {
			unavailable = append(unavailable, one)
		}
	}
	if len(settings) == 0 || len(unavailable) == 0 {
		t.Fatalf("%d settings and %d unavailable; the fake row must carry both", len(settings), len(unavailable))
	}
	for _, subject := range []struct {
		schema  string
		carried map[string]bool
	}{
		{"Extension", unionOf(t, envelope.Items)},
		{"ExtensionSetting", unionOf(t, settings)},
		{"ExtensionUnavailable", unionOf(t, unavailable)},
	} {
		declared := schemaMembersInContract(t, subject.schema)
		for _, member := range sorted(declared) {
			if !subject.carried[member] {
				t.Errorf("%s declares %q and the listing does not carry it", subject.schema, member)
			}
		}
		for _, member := range sorted(subject.carried) {
			if !declared[member] {
				t.Errorf("%s carries %q and the contract does not declare it", subject.schema, member)
			}
		}
	}
}
