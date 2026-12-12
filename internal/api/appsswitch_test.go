package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// readsCounted is fakeReads counting the applications reads it is asked.
type readsCounted struct {
	fakeReads
	asked *int
}

func (r readsCounted) Applications(ctx context.Context, cluster string, namespaces []string) (AppReading, *Failure) {
	*r.asked++
	return r.fakeReads.Applications(ctx, cluster, namespaces)
}

// Where Applications is off - no switch at all, or a switch off for this
// cluster - the list answers 404 not_enabled and the reader is never asked.
func TestApplicationsOffAnswerNotEnabledAndReadNothing(t *testing.T) {
	for name, apps := range map[string]AppsSwitch{
		"no switch":       nil,
		"off on prod":     &fakeApps{on: map[string]bool{"staging": true}},
		"never turned on": &fakeApps{},
	} {
		asked := 0
		mux := http.NewServeMux()
		New(Deps{Clusters: fakeClusters{}, Reads: readsCounted{asked: &asked}, Apps: apps}).Mount(mux)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/c/prod/apps", nil))
		var p Problem
		_ = json.Unmarshal(rec.Body.Bytes(), &p)
		if rec.Code != http.StatusNotFound || p.Code != ProblemNotEnabled {
			t.Errorf("%s: answered %d %q, want 404 not_enabled: %s", name, rec.Code, p.Code, rec.Body.String())
		}
		if asked != 0 {
			t.Errorf("%s: the reader was asked %d times", name, asked)
		}
	}
}
