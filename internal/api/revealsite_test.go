package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// revealsCounting counts every reveal, Helm's two and the env value's, so a
// refusal can be shown to come before anything is read or recorded.
type revealsCounting struct {
	fakeReads
	asked *int
}

func (c revealsCounting) RevealEnv(ctx context.Context, q EnvQuery) (EnvValue, *Failure) {
	*c.asked++
	return c.fakeReads.RevealEnv(ctx, q)
}

func (c revealsCounting) RevealHelmValues(ctx context.Context, q HelmRevealQuery) (HelmValues, *Failure) {
	*c.asked++
	return c.fakeReads.RevealHelmValues(ctx, q)
}

func (c revealsCounting) RevealHelmNotes(ctx context.Context, q HelmRevealQuery) (HelmNotes, *Failure) {
	*c.asked++
	return c.fakeReads.RevealHelmNotes(ctx, q)
}

var revealAddresses = []string{
	"/api/c/prod/helm/default/ingress/values?revision=41",
	"/api/c/prod/helm/default/ingress/notes?revision=41",
	"/api/c/prod/env?kind=secrets&namespace=shop&name=db&key=PASSWORD&container=api",
}

func revealFrom(t *testing.T, path string, headers map[string]string) (int, int) {
	t.Helper()
	asked := 0
	mux := http.NewServeMux()
	New(Deps{
		Sessions: fakeSessions{}, Profile: fakeProfile{}, Clusters: fakeClusters{},
		Settings: fakeSettings{}, Prefs: fakePrefs{}, Reads: revealsCounting{asked: &asked},
		Acts: fakeActs{}, Dock: fakeDock{}, Probe: fakeProbe{},
	}).Mount(mux)
	req := httptest.NewRequest(http.MethodGet, "http://console.test"+path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec.Code, asked
}

// A reveal is recorded in the signed-in person's audit trail, and the Lax
// session cookie rides a top-level GET from any page: a reveal another site
// started is refused before anything is read or recorded. The console's own
// page, a typed address and a browser that says nothing are served.
func TestARevealAnotherSiteStartedIsRefused(t *testing.T) {
	for _, path := range revealAddresses {
		for name, headers := range map[string]map[string]string{
			"cross-site":     {"Sec-Fetch-Site": "cross-site"},
			"same-site":      {"Sec-Fetch-Site": "same-site"},
			"foreign origin": {"Origin": "https://elsewhere.example"},
		} {
			code, asked := revealFrom(t, path, headers)
			if code != http.StatusForbidden || asked != 0 {
				t.Errorf("%s from %s answered %d and read %d times; want 403 and no read", path, name, code, asked)
			}
		}
		for name, headers := range map[string]map[string]string{
			"same-origin":   {"Sec-Fetch-Site": "same-origin", "Origin": "http://console.test"},
			"typed address": {"Sec-Fetch-Site": "none"},
			"no metadata":   {},
		} {
			code, asked := revealFrom(t, path, headers)
			if code != http.StatusOK || asked != 1 {
				t.Errorf("%s from %s answered %d and read %d times; want 200 and one read", path, name, code, asked)
			}
		}
	}
}
