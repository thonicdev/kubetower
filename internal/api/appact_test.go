package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// An application's Stop and Start through the contract: refused where
// Applications is off, a plan spent only on the application it was made
// for, and the act handed the plan's pin.

// appActsCounted is fakeActs counting what it is asked.
type appActsCounted struct {
	fakeActs
	previews, runs *int
	ran            *AppActRequest
}

func (a appActsCounted) PreviewApp(ctx context.Context, cluster string, req AppActRequest) (PlanFacts, error) {
	*a.previews++
	return a.fakeActs.PreviewApp(ctx, cluster, req)
}

func (a appActsCounted) RunApp(ctx context.Context, cluster string, req AppActRequest) (ActOutcome, error) {
	*a.runs++
	*a.ran = req
	return a.fakeActs.RunApp(ctx, cluster, req)
}

func appActMux(t *testing.T, apps AppsSwitch, acts Acts) *http.ServeMux {
	t.Helper()
	mux := http.NewServeMux()
	New(Deps{
		Sessions: fakeSessions{}, Profile: fakeProfile{}, Clusters: fakeClusters{},
		Settings: fakeSettings{}, Prefs: fakePrefs{}, Reads: fakeReads{},
		Acts: acts, Dock: fakeDock{}, Probe: fakeProbe{}, Apps: apps,
	}).Mount(mux)
	return mux
}

func postApp(h http.Handler, target, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, target, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-KubeTower-Request", "1")
	h.ServeHTTP(rec, request)
	return rec
}

func TestAnApplicationsStopIsRefusedWhereApplicationsIsOff(t *testing.T) {
	for name, apps := range map[string]AppsSwitch{
		"no switch":   nil,
		"off on prod": &fakeApps{on: map[string]bool{"staging": true}},
	} {
		var previews, runs int
		var ran AppActRequest
		mux := appActMux(t, apps, appActsCounted{previews: &previews, runs: &runs, ran: &ran})
		for _, path := range []string{"preview", "act"} {
			body := `{"verb":"stop"}`
			if path == "act" {
				body = `{"token":"x"}`
			}
			rec := postApp(mux, "/api/c/prod/apps/part-of/games/minigames/"+path, body)
			var p Problem
			_ = json.Unmarshal(rec.Body.Bytes(), &p)
			if rec.Code != http.StatusNotFound || p.Code != ProblemNotEnabled {
				t.Errorf("%s %s: answered %d %q, want 404 not_enabled", name, path, rec.Code, p.Code)
			}
		}
		if previews+runs != 0 {
			t.Errorf("%s: the backend was asked %d previews and %d acts", name, previews, runs)
		}
	}
}

func TestAnApplicationsPlanIsSpentOnlyOnThatApplication(t *testing.T) {
	var previews, runs int
	var ran AppActRequest
	mux := appActMux(t, appsOnProd(), appActsCounted{previews: &previews, runs: &runs, ran: &ran})
	plan := func() string {
		rec := postApp(mux, "/api/c/prod/apps/part-of/games/minigames/preview", `{"verb":"stop","namespaces":["games-db"]}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("preview answered %d: %s", rec.Code, rec.Body.String())
		}
		var p struct {
			Token string `json:"token"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &p)
		return p.Token
	}

	rec := postApp(mux, "/api/c/prod/apps/part-of/games/other/act", `{"token":`+strconv.Quote(plan())+`}`)
	if rec.Code != http.StatusConflict || runs != 0 {
		t.Errorf("a plan for minigames spent on other answered %d and acted %d times", rec.Code, runs)
	}

	rec = postApp(mux, "/api/c/prod/apps/part-of/games/minigames/act", `{"token":`+strconv.Quote(plan())+`}`)
	if rec.Code != http.StatusOK || runs != 1 {
		t.Fatalf("the act answered %d, acted %d times: %s", rec.Code, runs, rec.Body.String())
	}
	if ran.Key != (AppKey{Origin: "part-of", Namespace: "games", Name: "minigames"}) || ran.Verb != "stop" ||
		ran.Precondition != "0123456789abcdef" || len(ran.Namespaces) != 1 {
		t.Errorf("the act was handed %+v, want minigames's stop with the plan's pin and namespaces", ran)
	}
}

func TestAnApplicationsPreviewRefusesAnotherVerb(t *testing.T) {
	var previews, runs int
	var ran AppActRequest
	mux := appActMux(t, appsOnProd(), appActsCounted{previews: &previews, runs: &runs, ran: &ran})
	for _, body := range []string{`{"verb":"delete"}`, `{"verb":"stop","extra":1}`, `{"verb":"stop","namespaces":["Not_A_Label"]}`} {
		if rec := postApp(mux, "/api/c/prod/apps/part-of/games/minigames/preview", body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s answered %d, want 400", body, rec.Code)
		}
	}
}
