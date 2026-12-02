package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

// The custom columns a list read projects are bounded at the door, as the
// contract's maxItems says: a 17th `field` (or `extra`) is a 400 and the
// backend is never asked; 16 reach it whole.
func TestAListReadTakesAtMostSixteenColumns(t *testing.T) {
	var asked ListQuery
	mux := http.NewServeMux()
	New(Deps{
		Sessions: fakeSessions{}, Profile: fakeProfile{}, Clusters: fakeClusters{},
		Settings: fakeSettings{}, Prefs: fakePrefs{}, Reads: capturingReads{asked: &asked},
		Acts: fakeActs{}, Dock: fakeDock{}, Probe: fakeProbe{},
		AllowOrigin: func(*http.Request, string) bool { return true },
	}).Mount(mux)

	query := func(parameter string, n int) string {
		values := url.Values{}
		for i := range n {
			values.Add(parameter, "value:.metadata.labels.l"+strconv.Itoa(i))
		}
		return "/api/c/prod/r/pods?" + values.Encode()
	}
	for _, parameter := range []string{"field", "extra"} {
		asked = ListQuery{}
		recorder := httptest.NewRecorder()
		mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, query(parameter, 17), nil))
		if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "too many columns") {
			t.Errorf("17 %s answered %d %s, want 400", parameter, recorder.Code, recorder.Body.String())
		}
		if asked.Cluster != "" {
			t.Errorf("17 %s reached the backend", parameter)
		}
	}
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, query("field", 16), nil))
	if recorder.Code != http.StatusOK || len(asked.Fields) != 16 {
		t.Errorf("16 fields answered %d with %d asked, want 200 and all 16", recorder.Code, len(asked.Fields))
	}
}
