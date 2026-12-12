package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The Applications payload: every member the contract declares for an
// application, a part not read and an entry point, carried by the fixture,
// and nothing carried that the contract does not declare. Every member but
// the required ones is optional on the wire, so a response missing one would
// still validate and a card would draw a blank (helmmembers_test.go says the
// same of the Helm payloads).
func TestTheApplicationPayloadsCarryEveryMemberTheContractDeclares(t *testing.T) {
	mux := http.NewServeMux()
	New(Deps{
		Sessions: fakeSessions{}, Profile: fakeProfile{}, Clusters: fakeClusters{},
		Settings: fakeSettings{}, Prefs: fakePrefs{}, Reads: fakeReads{},
		Acts: fakeActs{}, Dock: fakeDock{}, Probe: fakeProbe{}, Apps: appsOnProd(),
	}).Mount(mux)

	listed := httptest.NewRecorder()
	mux.ServeHTTP(listed, httptest.NewRequest(http.MethodGet, "/api/c/prod/apps", nil))
	if listed.Code != http.StatusOK {
		t.Fatalf("GET /api/c/prod/apps answered %d: %s", listed.Code, listed.Body.String())
	}
	var list struct {
		State      string `json:"state"`
		Items      []any  `json:"items"`
		Unread     []any  `json:"unread"`
		AccessNote string `json:"accessNote"`
	}
	if err := json.Unmarshal(listed.Body.Bytes(), &list); err != nil {
		t.Fatalf("the list is not an envelope: %v", err)
	}
	if list.State != string(StateOK) || len(list.Items) == 0 || len(list.Unread) == 0 || list.AccessNote == "" {
		t.Fatalf("state=%q, %d applications, %d unread, note %q; there is nothing to measure",
			list.State, len(list.Items), len(list.Unread), list.AccessNote)
	}
	var parts, entries []any
	for _, item := range list.Items {
		app, _ := item.(map[string]any)
		if unread, ok := app["unread"].([]any); ok {
			parts = append(parts, unread...)
		}
		if entry, ok := app["entry"]; ok {
			entries = append(entries, entry)
		}
	}
	for _, subject := range []struct {
		schema  string
		carried map[string]bool
	}{
		{"AppSummary", unionOf(t, list.Items)},
		{"AppPart", unionOf(t, append(parts, list.Unread...))},
		{"AppEntry", unionOf(t, entries)},
	} {
		declared := schemaMembersInContract(t, subject.schema)
		for _, member := range sorted(declared) {
			if !subject.carried[member] {
				t.Errorf("the contract declares %s.%s and nothing in the response carries it", subject.schema, member)
			}
		}
		for _, member := range sorted(subject.carried) {
			if !declared[member] {
				t.Errorf("the response carries %s.%s and the contract does not declare it", subject.schema, member)
			}
		}
	}
}

// A namespace that is not a DNS label is the request's fault, refused before
// anything is read.
func TestApplicationsRefuseANamespaceThatIsNotOne(t *testing.T) {
	mux := http.NewServeMux()
	New(Deps{
		Sessions: fakeSessions{}, Profile: fakeProfile{}, Clusters: fakeClusters{},
		Settings: fakeSettings{}, Prefs: fakePrefs{}, Reads: fakeReads{},
		Acts: fakeActs{}, Dock: fakeDock{}, Probe: fakeProbe{}, Apps: appsOnProd(),
	}).Mount(mux)
	got := httptest.NewRecorder()
	mux.ServeHTTP(got, httptest.NewRequest(http.MethodGet, "/api/c/prod/apps?namespace=Not_A_Label", nil))
	if got.Code != http.StatusBadRequest {
		t.Errorf("answered %d, want 400: %s", got.Code, got.Body.String())
	}
}
