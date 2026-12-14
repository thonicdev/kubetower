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

// **The server profile**: not one address of custom extras answers - the
// contract, the validator, the proposals, the skill, the list, an install,
// the switch, a removal or a view - and the generated extra handed to them
// is kept by nobody.
func TestNoAddressTakesTheGeneratedExtraUnderTheServerProfile(t *testing.T) {
	store := generatedStore(t)
	s := &Server{customStore: store, inCluster: true}
	raw := string(generatedExtra(t))
	mux := http.NewServeMux()
	api.New(api.Deps{CustomExtras: customapi.New(store), CustomExtraStore: s.customStoreAPI(), InCluster: true}).Mount(mux)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/extras/custom/schema", ""},
		{http.MethodPost, "/api/extras/custom/validate", raw},
		{http.MethodPost, "/api/extras/custom/proposals", raw},
		{http.MethodGet, "/api/extras/custom/skill", ""},
		{http.MethodGet, "/api/extras/custom", ""},
		{http.MethodPost, "/api/extras/custom/apiserver-requests/install", `{"version":"1.0.0","sha256":"x"}`},
		{http.MethodPut, "/api/extras/custom/apiserver-requests/enabled", `{"enabled":false}`},
		{http.MethodDelete, "/api/extras/custom/apiserver-requests/1.0.0", ""},
		{http.MethodGet, "/api/c/prod/extras/custom/apiserver-requests/views/total", ""},
	} {
		if rec := serveCustom(t, mux, c.method, c.path, c.body); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s under the server profile: %d %s", c.method, c.path, rec.Code, rec.Body.String())
		}
	}
	if all := store.Load(); len(all) != 1 || all[0].State != custom.StateActive || all[0].ProposedAt != nil {
		t.Errorf("the store changed: %+v", all)
	}
	if links := s.customExtraLinks("prod", ""); len(links) != 0 {
		t.Errorf("a menu entry under the server profile: %+v", links)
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
