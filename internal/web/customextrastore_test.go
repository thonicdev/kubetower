package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/extras/custom"
	"github.com/thonicdev/kubetower/internal/identity"
)

const customBoard = `{
  "id": "up-board", "name": "Up board", "version": "1.0.0", "contract": 1,
  "sources": {
    "prometheus": [{"id": "up", "query": "sum by (job) (up)"}],
    "kinds": [{"id": "cms", "version": "v1", "resource": "configmaps"}]
  },
  "views": [
    {"id": "jobs", "title": "Jobs up", "widget": "table", "source": "up"},
    {"id": "maps", "title": "Config", "widget": "objects", "source": "cms", "labelSelector": "app=web"}
  ]
}`

func customStore(t *testing.T) *custom.Store {
	t.Helper()
	s := custom.Open(t.TempDir(), t.Logf)
	if _, err := s.Install([]byte(customBoard)); err != nil {
		t.Fatal(err)
	}
	return s
}

// upSeries answers every instant query with one series per job.
type upSeries struct{ asked []string }

func (u *upSeries) Query(_ context.Context, cluster, promQL string) ([]byte, error) {
	u.asked = append(u.asked, cluster+" "+promQL)
	return []byte(`{"status":"success","warnings":["slow store"],"data":{"resultType":"vector","result":[{"metric":{"job":"api"},"value":[1000,"1"]}]}}`), nil
}

func (u *upSeries) QueryRange(context.Context, string, string, time.Time, time.Time, time.Duration) ([]byte, error) {
	return nil, nil
}

func TestTheMenuListsTheActiveCustomExtras(t *testing.T) {
	store := customStore(t)
	s := &Server{customStore: store}
	links := s.customExtraLinks("prod", "")
	if len(links) != 1 || links[0].Label != "Up board" || links[0].Href != "/c/prod/x/custom/up-board" {
		t.Fatalf("links %+v", links)
	}
	if _, err := store.Enable("up-board", false); err != nil {
		t.Fatal(err)
	}
	if links := s.customExtraLinks("prod", ""); len(links) != 0 {
		t.Errorf("a disabled extra in the menu: %+v", links)
	}
	if _, err := store.Enable("up-board", true); err != nil {
		t.Fatal(err)
	}
	server := &Server{customStore: store, inCluster: true}
	if links := server.customExtraLinks("prod", ""); len(links) != 0 || server.customStoreAPI() != nil {
		t.Errorf("under the server profile: %+v, api %v", links, server.customStoreAPI())
	}
	if (&Server{}).customStoreAPI() != nil {
		t.Error("no store answers a non-nil API")
	}
}

func customThrough(t *testing.T, s *Server, inCluster bool, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	api.New(api.Deps{CustomExtraStore: s.customStoreAPI(), InCluster: inCluster}).Mount(mux)
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("X-KubeTower-Request", "1")
	request.Header.Set("Content-Type", "application/json")
	request = request.WithContext(identity.With(request.Context(), identity.Who{Name: "anna", Method: "password"}))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, request)
	return rec
}

func TestACustomViewIsDrawnAndRecordedUnderThePerson(t *testing.T) {
	var records bytes.Buffer
	series := &upSeries{}
	s := &Server{customStore: customStore(t), series: series,
		gate: access.New(access.Options{Reviews: (&accesstest.Reviews{}).For, Audit: audit.New(&records)})}

	rec := customThrough(t, s, false, http.MethodGet, "/api/c/prod/extras/custom/up-board/views/jobs", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET view: %d %s", rec.Code, rec.Body.String())
	}
	var got struct {
		State string         `json:"state"`
		Data  api.CustomView `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.State != "ok" || len(got.Data.Series) != 1 ||
		got.Data.Series[0].Labels["job"] != "api" || !slices.Equal(got.Data.Warnings, []string{"slow store"}) {
		t.Fatalf("the view %s (%v)", rec.Body.String(), err)
	}
	if len(series.asked) != 1 || series.asked[0] != "prod sum by (job) (up)" {
		t.Errorf("asked %q", series.asked)
	}
	var r audit.Record
	if err := json.Unmarshal(records.Bytes(), &r); err != nil {
		t.Fatalf("the record %q: %v", records.String(), err)
	}
	if r.Act != audit.Custom || r.Phase != audit.Once || r.Who != "anna" || r.Extension != "up-board" ||
		r.ExtraVersion != "1.0.0" || r.Verb != custom.VerbQuery || r.Name != "up" || r.Cluster != "prod" {
		t.Errorf("the record %+v", r)
	}

	// Disabled, nothing is drawn or sent, and the view is absent.
	if _, err := s.customStore.Enable("up-board", false); err != nil {
		t.Fatal(err)
	}
	rec = customThrough(t, s, false, http.MethodGet, "/api/c/prod/extras/custom/up-board/views/jobs", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"state":"absent"`) || len(series.asked) != 1 {
		t.Errorf("a disabled extra's view: %d %s, asked %d", rec.Code, rec.Body.String(), len(series.asked))
	}
}

func TestTheCustomExtrasAreListedTurnedOffAndRemoved(t *testing.T) {
	s := &Server{customStore: customStore(t)}
	rec := customThrough(t, s, false, http.MethodGet, "/api/extras/custom", "")
	var list api.CustomExtraList
	if err := json.Unmarshal(rec.Body.Bytes(), &list); rec.Code != http.StatusOK || err != nil || len(list.Items) != 1 {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.String())
	}
	one := list.Items[0]
	if one.Name != "Up board" || one.State != "active" || one.Manifest == nil || len(one.Manifest.Views) != 2 ||
		len(one.SHA256) != 64 {
		t.Errorf("listed %+v", one)
	}

	rec = customThrough(t, s, false, http.MethodPut, "/api/extras/custom/up-board/enabled", `{"enabled":false}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"state":"disabled"`) {
		t.Errorf("turned off: %d %s", rec.Code, rec.Body.String())
	}
	if rec = customThrough(t, s, false, http.MethodDelete, "/api/extras/custom/up-board/2.0.0", ""); rec.Code != http.StatusNotFound {
		t.Errorf("a version not installed removed: %d %s", rec.Code, rec.Body.String())
	}
	if rec = customThrough(t, s, false, http.MethodDelete, "/api/extras/custom/up-board/1.0.0", ""); rec.Code != http.StatusNoContent {
		t.Errorf("removed: %d %s", rec.Code, rec.Body.String())
	}
	if all := s.customStore.Load(); len(all) != 0 {
		t.Errorf("still installed: %+v", all)
	}
	if rec = customThrough(t, s, false, http.MethodPut, "/api/extras/custom/up-board/enabled", `{"enabled":true}`); rec.Code != http.StatusNotFound {
		t.Errorf("turned on once removed: %d %s", rec.Code, rec.Body.String())
	}
}

func TestNoCustomExtraAddressExistsUnderTheServerProfile(t *testing.T) {
	s := &Server{customStore: customStore(t), inCluster: true}
	for _, c := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/extras/custom", ""},
		{http.MethodPost, "/api/extras/custom/up-board/install", `{"version":"1.0.0","sha256":"x"}`},
		{http.MethodPut, "/api/extras/custom/up-board/enabled", `{"enabled":false}`},
		{http.MethodDelete, "/api/extras/custom/up-board/1.0.0", ""},
		{http.MethodGet, "/api/c/prod/extras/custom/up-board/views/jobs", ""},
		{http.MethodPost, "/api/c/prod/extras/custom/preview?query=up", "{}"},
	} {
		if rec := customThrough(t, s, true, c.method, c.path, c.body); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s under the server profile: %d", c.method, c.path, rec.Code)
		}
	}
	if all := s.customStore.Load(); len(all) != 1 || all[0].State != custom.StateActive {
		t.Errorf("the store changed: %+v", all)
	}
}

func TestACustomListIsReadWithThePersonsRights(t *testing.T) {
	gvr := schema.GroupVersionResource{Version: "v1", Resource: "configmaps"}
	object := func(ns, name, app string) *unstructured.Unstructured {
		u := &unstructured.Unstructured{}
		u.SetAPIVersion("v1")
		u.SetKind("ConfigMap")
		u.SetNamespace(ns)
		u.SetName(name)
		u.SetLabels(map[string]string{"app": app})
		return u
	}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{gvr: "ConfigMapList"},
		object("shop", "web-a", "web"), object("shop", "db", "db"), object("bank", "web-b", "web"))
	client := &cluster.Client{Context: "prod", Dynamic: dyn}
	reviews := &accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
		return q.Attributes.Namespace == "" || q.Attributes.Namespace == "shop", nil
	}}
	gate := access.New(access.Options{Reviews: reviews.For, InCluster: true, Audit: audit.New(nopSink{})})
	ctx := identity.With(context.Background(), identity.Who{Name: "anna", Method: "sso"})

	objects, more, err := listCustomObjects(ctx, gate, client, custom.Kind{ID: "cms", Version: "v1", Resource: "configmaps"},
		"app=web", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(objects) != 2 || more {
		t.Fatalf("listed %d, more %v: %v", len(objects), more, objects)
	}
	for _, q := range reviews.Asked() {
		if q.Self || q.User != "anna" || q.Attributes.Resource != "configmaps" || q.Attributes.Verb != "list" {
			t.Errorf("reviewed %+v, not anna's list of configmaps", q)
		}
	}

	// Asked about every namespace and refused: narrowed to where anna may list.
	// A new gate: the first one holds its answers for a minute.
	reviews = &accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) { return q.Attributes.Namespace == "shop", nil }}
	gate = access.New(access.Options{Reviews: reviews.For, InCluster: true, Audit: audit.New(nopSink{})})
	objects, more, err = listCustomObjects(ctx, gate, client, custom.Kind{ID: "cms", Version: "v1", Resource: "configmaps"},
		"app=web", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(objects) != 1 || !more {
		t.Fatalf("narrowed: %d objects, more %v", len(objects), more)
	}
	// Its record says narrowed: the rows of shop are drawn, so not denied.
	if got := reviewCustomList(ctx, gate, "prod", custom.Kind{ID: "cms", Version: "v1", Resource: "configmaps"}); got != custom.DecisionNarrowed {
		t.Errorf("narrowed to shop: recorded decision %q, want %q", got, custom.DecisionNarrowed)
	}
	// Refused in the one namespace it names: denied, and nothing is read.
	bank := custom.Kind{ID: "cms", Version: "v1", Resource: "configmaps", Namespace: "bank"}
	if got := reviewCustomList(ctx, gate, "prod", bank); got != string(access.Denied) {
		t.Errorf("refused in bank: recorded decision %q, want %q", got, access.Denied)
	}
	if objects, _, err := listCustomObjects(ctx, gate, client, bank, "app=web", 10); err == nil || len(objects) != 0 {
		t.Errorf("refused in bank: %d objects, %v; want none and the refusal", len(objects), err)
	}

	// The review the read's record carries: the person's answer, never a
	// bare "allowed".
	for name, c := range map[string]struct {
		allow func(accesstest.Question) (bool, error)
		want  access.Decision
	}{
		"allowed":      {func(accesstest.Question) (bool, error) { return true, nil }, access.Allowed},
		"denied":       {func(accesstest.Question) (bool, error) { return false, nil }, custom.DecisionNarrowed},
		"unreviewable": {func(accesstest.Question) (bool, error) { return false, errors.New("no answer") }, access.Unreviewable},
	} {
		gate := access.New(access.Options{Reviews: (&accesstest.Reviews{Answer: c.allow}).For, InCluster: true, Audit: audit.New(nopSink{})})
		if got := reviewCustomList(ctx, gate, "prod", custom.Kind{ID: "cms", Version: "v1", Resource: "configmaps"}); got != string(c.want) {
			t.Errorf("%s: recorded decision %q, want %q", name, got, c.want)
		}
	}

	// Cut at the limit.
	gate = access.New(access.Options{Reviews: (&accesstest.Reviews{}).For, InCluster: true, Audit: audit.New(nopSink{})})
	if objects, more, err = listCustomObjects(ctx, gate, client, custom.Kind{ID: "cms", Version: "v1", Resource: "configmaps"},
		"", 2); err != nil || len(objects) != 2 || !more {
		t.Errorf("cut: %d objects, more %v, %v", len(objects), more, err)
	}
}

func TestAProposalIsReviewedThenInstalledOrDiscardedThroughTheAPI(t *testing.T) {
	store := custom.Open(t.TempDir(), t.Logf)
	s := &Server{customStore: store}
	p, err := store.Propose([]byte(customBoard), custom.OriginClaude)
	if err != nil {
		t.Fatal(err)
	}
	rec := customThrough(t, s, false, http.MethodGet, "/api/extras/custom", "")
	var list api.CustomExtraList
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Items) != 1 {
		t.Fatalf("list: %s", rec.Body.String())
	}
	if one := list.Items[0]; one.State != "review" || one.Origin != "claude" || one.Name != "Up board" ||
		one.Manifest == nil || one.ProposedAt == nil {
		t.Errorf("the proposal listed %+v", one)
	}
	if links := s.customExtraLinks("prod", ""); len(links) != 0 {
		t.Errorf("a proposal in the menu: %+v", links)
	}

	// Another content than the one reviewed is not installed.
	other := strings.Repeat("0", 64)
	if rec = customThrough(t, s, false, http.MethodPost, "/api/extras/custom/up-board/install",
		`{"version":"1.0.0","sha256":"`+other+`"}`); rec.Code != http.StatusNotFound {
		t.Errorf("another sha256: %d %s", rec.Code, rec.Body.String())
	}
	rec = customThrough(t, s, false, http.MethodPost, "/api/extras/custom/up-board/install",
		`{"version":"1.0.0","sha256":"`+p.SHA256+`"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"state":"active"`) ||
		!strings.Contains(rec.Body.String(), `"origin":"claude"`) {
		t.Fatalf("installed: %d %s", rec.Code, rec.Body.String())
	}
	if all := store.Load(); len(all) != 1 || all[0].State != custom.StateActive {
		t.Errorf("after install: %+v", all)
	}

	// An update proposed beside it: listed with what it changes, then discarded.
	update := strings.Replace(customBoard, `"version": "1.0.0"`, `"version": "1.1.0"`, 1)
	update = strings.Replace(update, `"kinds": [{"id": "cms", "version": "v1", "resource": "configmaps"}]`,
		`"kinds": [{"id": "cms", "version": "v1", "resource": "configmaps"}, {"id": "pods", "version": "v1", "resource": "pods"}]`, 1)
	if _, err := store.Propose([]byte(update), custom.OriginFile); err != nil {
		t.Fatal(err)
	}
	rec = customThrough(t, s, false, http.MethodGet, "/api/extras/custom", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Items) != 2 {
		t.Fatalf("list: %s", rec.Body.String())
	}
	if pr := list.Items[1]; pr.Updates != "1.0.0" || pr.Diff == nil || len(pr.Diff.AddedKinds) != 1 || pr.Diff.AddedKinds[0].ID != "pods" {
		t.Errorf("the update proposed %+v", pr)
	}
	if rec = customThrough(t, s, false, http.MethodDelete, "/api/extras/custom/up-board/1.1.0", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("discard: %d %s", rec.Code, rec.Body.String())
	}
	if all := store.Load(); len(all) != 1 || all[0].Version != "1.0.0" || all[0].State != custom.StateActive {
		t.Errorf("after discarding: %+v", all)
	}
}

// unreadableStore is a store whose state file cannot be read: an extra was
// installed, then the file was damaged.
func unreadableStore(t *testing.T) *custom.Store {
	t.Helper()
	dir := t.TempDir()
	if _, err := custom.Open(dir, t.Logf).Install([]byte(customBoard)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, custom.FileName), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := custom.Open(dir, t.Logf)
	if !errors.Is(s.Unreadable(), custom.ErrStateUnreadable) {
		t.Fatalf("the damaged state file reads as %v", s.Unreadable())
	}
	return s
}

// A state file that cannot be read is said by the list and by a view, never
// taken for nothing installed: the list answers 500 with the reason, a view
// is unreadable with it, and the menu has no entry to follow.
func TestAnUnreadableStateFileIsSaidNeverAnEmptyList(t *testing.T) {
	series := &upSeries{}
	s := &Server{customStore: unreadableStore(t), series: series,
		gate: access.New(access.Options{Reviews: (&accesstest.Reviews{}).For, Audit: audit.New(&bytes.Buffer{})})}

	rec := customThrough(t, s, false, http.MethodGet, "/api/extras/custom", "")
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "cannot be read") ||
		strings.Contains(rec.Body.String(), `"items"`) {
		t.Fatalf("GET list: %d %s", rec.Code, rec.Body.String())
	}

	rec = customThrough(t, s, false, http.MethodGet, "/api/c/prod/extras/custom/up-board/views/jobs", "")
	var got struct {
		State  string `json:"state"`
		Reason struct {
			Message string `json:"message"`
		} `json:"reason"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.State != "unreadable" ||
		!strings.Contains(got.Reason.Message, "cannot be read") {
		t.Fatalf("GET view: %d %s (%v)", rec.Code, rec.Body.String(), err)
	}
	if len(series.asked) != 0 {
		t.Errorf("a query was sent: %q", series.asked)
	}
	if links := s.customExtraLinks("prod", ""); len(links) != 0 {
		t.Errorf("menu entries from an unreadable state file: %+v", links)
	}
}
