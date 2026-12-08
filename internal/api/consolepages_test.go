package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// recordingConsolePages answers with err and records what it was asked.
type recordingConsolePages struct {
	err   error
	calls *[]string
}

func (recordingConsolePages) Available() bool { return true }

func (r recordingConsolePages) OpenConsolePage(path string) error {
	*r.calls = append(*r.calls, "page "+path)
	return r.err
}

func consolePagesAPI(pages ConsolePages, inCluster, replicated bool) *API {
	return New(Deps{
		Sessions: fakeSessions{}, Profile: fakeProfile{}, Clusters: fakeClusters{},
		Settings: fakeSettings{}, Prefs: fakePrefs{}, Reads: fakeReads{},
		Acts: fakeActs{}, Dock: fakeDock{}, Probe: fakeProbe{},
		ConsolePages: pages, InCluster: inCluster, Replicated: replicated,
	})
}

// No route draws a forward's UI in a window any more (#460): a flow UI opens
// in the browser.
func TestNoForwardOpensInAWindow(t *testing.T) {
	a := consolePagesAPI(fakeConsolePages{}, false, false)
	_, pattern := a.mux.Handler(httptest.NewRequest(http.MethodPost, "/api/forwards/fwd-1/window", nil))
	if pattern == "POST /api/forwards/{id}/window" {
		t.Errorf("the forward window route is still registered")
	}
}

func TestAConsolePageIsRegisteredOnTheDesktopAndItsPathChecked(t *testing.T) {
	for _, c := range []struct {
		name                  string
		pages                 ConsolePages
		inCluster, replicated bool
		want                  bool
	}{
		{"desktop", fakeConsolePages{}, false, false, true},
		{"server profile", fakeConsolePages{}, true, false, false},
		{"several replicas", fakeConsolePages{}, false, true, false},
		{"no native window", nil, false, false, false},
	} {
		a := consolePagesAPI(c.pages, c.inCluster, c.replicated)
		_, pattern := a.mux.Handler(httptest.NewRequest(http.MethodPost, "/api/window", nil))
		if got := pattern == "POST /api/window"; got != c.want {
			t.Errorf("%s: registered = %v (pattern %q), want %v", c.name, got, pattern, c.want)
		}
	}

	var calls []string
	a := consolePagesAPI(recordingConsolePages{calls: &calls}, false, false)
	send := func(a *API, marked bool, body string) int {
		req := httptest.NewRequest(http.MethodPost, "/api/window", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if marked {
			req.Header.Set(requestMarker, "1")
		}
		rec := httptest.NewRecorder()
		a.mux.ServeHTTP(rec, req)
		return rec.Code
	}
	page := `{"path":"/w/c/kind/x/cnpg/clusters/db/pg/table?db=a&schema=b&table=c"}`
	if code := send(a, false, page); code != http.StatusForbidden {
		t.Errorf("without %s: %d, want 403", requestMarker, code)
	}
	for _, body := range []string{`{}`, `{"path":""}`, `{"path":"/` + strings.Repeat("a", 1024) + `"}`, `{"path":"/w/","url":"x"}`} {
		if code := send(a, true, body); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", body, code)
		}
	}
	if len(calls) != 0 {
		t.Errorf("a refused request reached the pages: %v", calls)
	}
	if code := send(a, true, page); code != http.StatusNoContent {
		t.Errorf("a page: %d, want 204", code)
	}
	if len(calls) != 1 || calls[0] != "page /w/c/kind/x/cnpg/clusters/db/pg/table?db=a&schema=b&table=c" {
		t.Errorf("asked %v", calls)
	}

	for _, c := range []struct {
		err  error
		want int
	}{
		{fmt.Errorf("%w: not in the desktop window", ErrConflict), http.StatusConflict},
		{fmt.Errorf("%w: not a page that opens signed in", ErrInvalid), http.StatusBadRequest},
	} {
		refusing := consolePagesAPI(recordingConsolePages{err: c.err, calls: &calls}, false, false)
		if code := send(refusing, true, page); code != c.want {
			t.Errorf("%v: %d, want %d", c.err, code, c.want)
		}
	}
}
