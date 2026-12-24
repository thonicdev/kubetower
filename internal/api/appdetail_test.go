package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The page of one application: what the route hands the reader, what it
// refuses before reading, and every member the contract declares carried.

// appAsked is fakeReads recording the page queries it is asked.
type appAsked struct {
	fakeReads
	asked *[]AppQuery
}

func (r appAsked) Application(ctx context.Context, q AppQuery) (AppDetail, *Failure) {
	*r.asked = append(*r.asked, q)
	return r.fakeReads.Application(ctx, q)
}

func appMux(t *testing.T, apps AppsSwitch, asked *[]AppQuery) *http.ServeMux {
	t.Helper()
	mux := http.NewServeMux()
	New(Deps{
		Sessions: fakeSessions{}, Profile: fakeProfile{}, Clusters: fakeClusters{},
		Settings: fakeSettings{}, Prefs: fakePrefs{}, Reads: appAsked{asked: asked},
		Acts: fakeActs{}, Dock: fakeDock{}, Probe: fakeProbe{}, Apps: apps,
	}).Mount(mux)
	return mux
}

func getPath(h http.Handler, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

// The name is one segment, percent-encoded, and reaches the reader decoded
// once: a `/`, a space, a `%` and a `?` survive. The namespaces added ride
// as the list's repeatable parameter.
func TestTheApplicationsNameSurvivesItsAddress(t *testing.T) {
	for encoded, want := range map[string]string{
		"minigames":        "minigames",
		"team%2Fshop":      "team/shop",
		"my%20app":         "my app",
		"100%25%20done%3F": "100% done?",
		"a%2F%2Fb%23c":     "a//b#c",
		// Decoded once: an encoded escape stays the text it names.
		"a%252Fb%2520c": "a%2Fb%20c",
	} {
		var asked []AppQuery
		rec := getPath(appMux(t, appsOnProd(), &asked), "/api/c/prod/apps/argo/games/"+encoded+"?namespace=games-db&namespace=edge")
		if rec.Code != http.StatusOK || len(asked) != 1 {
			t.Fatalf("%s: answered %d, asked %d: %s", encoded, rec.Code, len(asked), rec.Body.String())
		}
		q := asked[0]
		if q.Cluster != "prod" || q.Key != (AppKey{Origin: "argo", Namespace: "games", Name: want}) ||
			len(q.Namespaces) != 2 || q.Namespaces[0] != "games-db" || q.Namespaces[1] != "edge" {
			t.Errorf("%s: the reader was asked %+v, want argo/games/%q in games-db and edge", encoded, q, want)
		}
	}
}

// Off on the cluster - no switch, off there, never turned on - the page's
// read answers 404 not_enabled and the reader is never asked.
func TestTheApplicationPageIsRefusedWhereApplicationsIsOff(t *testing.T) {
	for name, apps := range map[string]AppsSwitch{
		"no switch":       nil,
		"off on prod":     &fakeApps{on: map[string]bool{"staging": true}},
		"never turned on": &fakeApps{},
	} {
		var asked []AppQuery
		rec := getPath(appMux(t, apps, &asked), "/api/c/prod/apps/part-of/games/minigames")
		var p Problem
		_ = json.Unmarshal(rec.Body.Bytes(), &p)
		if rec.Code != http.StatusNotFound || p.Code != ProblemNotEnabled {
			t.Errorf("%s: answered %d %q, want 404 not_enabled: %s", name, rec.Code, p.Code, rec.Body.String())
		}
		if len(asked) != 0 {
			t.Errorf("%s: the reader was asked %+v", name, asked)
		}
	}
}

// What is not an application's address is the request's fault, refused
// before anything is read.
func TestTheApplicationPageRefusesWhatNamesNoApplication(t *testing.T) {
	for _, target := range []string{
		"/api/c/prod/apps/chart/games/minigames",
		"/api/c/prod/apps/part-of/Not_A_Label/minigames",
		"/api/c/prod/apps/part-of/games/minigames?namespace=Not_A_Label",
		"/api/c/prod/apps/part-of/games/minigames?namespace=",
	} {
		var asked []AppQuery
		rec := getPath(appMux(t, appsOnProd(), &asked), target)
		if rec.Code != http.StatusBadRequest || len(asked) != 0 {
			t.Errorf("GET %s answered %d and asked %d, want 400 and nothing read: %s", target, rec.Code, len(asked), rec.Body.String())
		}
	}
}

// Every member the contract declares for the page carried by the fixture,
// and nothing carried that it does not declare.
func TestTheApplicationPagePayloadCarriesEveryMemberTheContractDeclares(t *testing.T) {
	var asked []AppQuery
	rec := getPath(appMux(t, appsOnProd(), &asked), "/api/c/prod/apps/part-of/games/minigames")
	if rec.Code != http.StatusOK {
		t.Fatalf("answered %d: %s", rec.Code, rec.Body.String())
	}
	var envelope struct {
		State string         `json:"state"`
		Data  map[string]any `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil || envelope.State != string(StateOK) {
		t.Fatalf("not an ok envelope (%v): %s", err, rec.Body.String())
	}
	d := envelope.Data
	list := func(v any) []any { l, _ := v.([]any); return l }
	var checks, items, keys []any
	for _, c := range list(d["components"]) {
		m, _ := c.(map[string]any)
		if check, ok := m["check"]; ok {
			items = append(items, check)
		}
		keys = append(keys, list(m["sharedWith"])...)
	}
	for _, c := range list(d["health"]) {
		checks = append(checks, c)
		m, _ := c.(map[string]any)
		items = append(items, list(m["items"])...)
	}
	for _, subject := range []struct {
		schema  string
		carried map[string]bool
	}{
		{"AppDetail", unionOf(t, []any{d})},
		{"AppComponent", unionOf(t, list(d["components"]))},
		{"AppCheck", unionOf(t, checks)},
		{"AppCheckItem", unionOf(t, items)},
		{"AppKey", unionOf(t, keys)},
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
