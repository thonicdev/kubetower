package web

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/extras/custom"
	"github.com/thonicdev/kubetower/internal/extras/custom/customapi"
	"github.com/thonicdev/kubetower/internal/identity"
)

// The generated custom extra (internal/extras/custom/generated_test.go): the
// manifest the recorded run of `kubetower mcp` proposed.
func generatedExtra(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "extras", "custom", "testdata", "generated-extra.json"))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// generatedStore holds the generated extra, proposed by Claude and accepted
// by the person.
func generatedStore(t *testing.T) *custom.Store {
	t.Helper()
	raw := generatedExtra(t)
	s := custom.Open(t.TempDir(), t.Logf)
	p, err := s.Propose(raw, custom.OriginClaude)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Accept(p.ID, p.Version, custom.Hash(raw)); err != nil {
		t.Fatal(err)
	}
	return s
}

// promReads is a Prometheus that answers both read endpoints and remembers
// which was asked.
type promReads struct{ asked []string }

func (p *promReads) Query(_ context.Context, cluster, promQL string) ([]byte, error) {
	p.asked = append(p.asked, "query "+promQL)
	return []byte(`{"status":"success","data":{"resultType":"vector","result":[{"metric":{},"value":[1000,"4.67"]}]}}`), nil
}

func (p *promReads) QueryRange(_ context.Context, cluster, promQL string, start, end time.Time, step time.Duration) ([]byte, error) {
	p.asked = append(p.asked, "query_range "+promQL)
	return []byte(`{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"verb":"GET"},"values":[[1000,"1"],[1060,"2"]]}]}}`), nil
}

// **A cluster marked read-only** draws every view of the generated extra
// through the console's Prometheus, and each query is one record of the
// gate's audit log, under the person, with the extra's id and version.
func TestTheGeneratedExtraIsDrawnOnAReadOnlyClusterOneRecordAQuery(t *testing.T) {
	var records bytes.Buffer
	series := &promReads{}
	s := &Server{customStore: generatedStore(t), series: series,
		readOnly: func(string) bool { return true },
		gate:     access.New(access.Options{Reviews: (&accesstest.Reviews{}).For, Audit: audit.New(&records)})}

	views := []string{"total", "errors", "by-verb", "by-code", "top"}
	for _, view := range views {
		rec := customThrough(t, s, false, http.MethodGet, "/api/c/kind-kubetower/extras/custom/apiserver-requests/views/"+view, "")
		var got struct {
			State string         `json:"state"`
			Data  api.CustomView `json:"data"`
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.State != "ok" || len(got.Data.Series) == 0 {
			t.Errorf("view %s on a read-only cluster: %d %s", view, rec.Code, rec.Body.String())
		}
	}
	if len(series.asked) != len(views) {
		t.Fatalf("asked Prometheus %d times for %d views: %q", len(series.asked), len(views), series.asked)
	}

	var got []audit.Record
	lines := bufio.NewScanner(&records)
	for lines.Scan() {
		var r audit.Record
		if err := json.Unmarshal(lines.Bytes(), &r); err != nil {
			t.Fatalf("a record %q: %v", lines.Text(), err)
		}
		got = append(got, r)
	}
	if len(got) != len(views) {
		t.Fatalf("%d records for %d queries:\n%s", len(got), len(views), records.String())
	}
	for i, r := range got {
		verb := custom.VerbQuery
		if views[i] == "by-verb" || views[i] == "by-code" {
			verb = custom.VerbQueryRange
		}
		if r.Act != audit.Custom || r.Phase != audit.Once || r.Who != "anna" || r.Extension != "apiserver-requests" ||
			r.ExtraVersion != "1.0.0" || r.Verb != verb || r.Resource != custom.PrometheusResource ||
			r.Cluster != "kind-kubetower" || r.Decision != string(access.Allowed) {
			t.Errorf("record %d: %+v", i, r)
		}
	}
}

// generatedVersion is the generated extra at version, under another name:
// an update that reads nothing more.
func generatedVersion(t *testing.T, version string) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(generatedExtra(t), &m); err != nil {
		t.Fatal(err)
	}
	m["version"], m["name"] = version, "API server requests "+version
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// **The server profile**: not one address of custom extras answers - the
// contract, the validator, the skill, the list, a view, an install of the
// proposal waiting with the sha256 the person reviewed, a new proposal, the
// switch or a removal - and the store is left as it was. The same requests on
// the desktop succeed, each with its own answer, so every row would fail if
// its route were registered under the server profile.
func TestNoAddressTakesTheGeneratedExtraUnderTheServerProfile(t *testing.T) {
	next, later := generatedVersion(t, "1.1.0"), generatedVersion(t, "1.2.0")
	install := `{"version":"1.1.0","sha256":"` + custom.Hash(next) + `"}`
	rows := []struct {
		method, path, body string
		desktop            int
	}{
		{http.MethodGet, "/api/extras/custom/schema", "", http.StatusOK},
		{http.MethodPost, "/api/extras/custom/validate", string(generatedExtra(t)), http.StatusOK},
		{http.MethodGet, "/api/extras/custom/skill", "", http.StatusOK},
		{http.MethodGet, "/api/extras/custom", "", http.StatusOK},
		{http.MethodGet, "/api/c/prod/extras/custom/apiserver-requests/views/total", "", http.StatusOK},
		{http.MethodPost, "/api/extras/custom/apiserver-requests/install", install, http.StatusOK},
		{http.MethodPost, "/api/extras/custom/proposals", string(later), http.StatusOK},
		{http.MethodPut, "/api/extras/custom/apiserver-requests/enabled", `{"enabled":false}`, http.StatusOK},
		{http.MethodDelete, "/api/extras/custom/apiserver-requests/1.1.0", "", http.StatusNoContent},
	}
	for _, server := range []bool{false, true} {
		store := generatedStore(t)
		if _, err := store.Propose(next, custom.OriginClaude); err != nil {
			t.Fatal(err)
		}
		s := &Server{customStore: store, inCluster: server, series: &promReads{},
			gate: access.New(access.Options{Reviews: (&accesstest.Reviews{}).For, Audit: audit.New(&bytes.Buffer{})})}
		mux := http.NewServeMux()
		api.New(api.Deps{CustomExtras: customapi.New(store), CustomExtraStore: s.customStoreAPI(), InCluster: server}).Mount(mux)
		for _, c := range rows {
			want := c.desktop
			if server {
				want = http.StatusNotFound
			}
			if rec := serveCustom(t, mux, c.method, c.path, c.body); rec.Code != want {
				t.Errorf("%s %s, server profile %v: %d %s, want %d", c.method, c.path, server, rec.Code, rec.Body.String(), want)
			}
		}
		if !server {
			continue
		}
		all := store.Load()
		if len(all) != 2 || all[0].State != custom.StateActive || all[0].Version != "1.0.0" ||
			all[1].State != custom.StateReview || all[1].Version != "1.1.0" {
			t.Errorf("the store changed under the server profile: %+v", all)
		}
		if links := s.customExtraLinks("prod", ""); len(links) != 0 {
			t.Errorf("a menu entry under the server profile: %+v", links)
		}
	}
}

func serveCustom(t *testing.T, mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("X-KubeTower-Request", "1")
	request.Header.Set("Content-Type", "application/json")
	request = request.WithContext(identity.With(request.Context(), identity.Who{Name: "anna", Method: "password"}))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, request)
	return rec
}
