package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/cluster/clustertest"
	"github.com/thonicdev/kubetower/internal/extras"
	"github.com/thonicdev/kubetower/internal/identity"
)

// The Applications switch: off on a cluster that never chose, and where it
// is off, no menu entry, the page's address and its reads refused
// `not_enabled`, and nothing read on the cluster's behalf.

// countingCluster is appsCluster, counting every request it is sent.
type countingCluster struct {
	appsCluster
	asked atomic.Int64
}

func (c *countingCluster) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.asked.Add(1)
	c.appsCluster.ServeHTTP(w, r)
}

// appsConsole is a console over one cluster, prod, served by c, and the
// router a browser reaches it through.
func appsConsole(t *testing.T, c http.Handler) (*Server, http.Handler) {
	t.Helper()
	t.Setenv("KT_IN_CONTAINER", "0")
	server := serverOver(t, clustertest.Serve(t, "prod", c).Kubeconfig)
	mux := http.NewServeMux()
	server.Mount(mux)
	return server, mux
}

func turnApps(t *testing.T, s *Server, on bool) {
	t.Helper()
	if err := s.extras.SetPage("prod", extras.PageApplications, on); err != nil {
		t.Fatalf("SetPage: %v", err)
	}
}

// problemOf is the problem a response carries, or fails the test.
func problemOf(t *testing.T, rec *httptest.ResponseRecorder) api.Problem {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/problem+json") {
		t.Fatalf("answered %d %q, want a problem: %s", rec.Code, ct, rec.Body.String())
	}
	var p api.Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("the problem does not parse: %v", err)
	}
	return p
}

func getApps(h http.Handler, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

// A cluster nobody chose for is off, in the store, in what Settings reads
// and in the menu; a store opened again over the same directory keeps a
// choice made.
func TestApplicationsAreOffOnAClusterThatNeverChose(t *testing.T) {
	dir := t.TempDir()
	store := extras.New(dir, []string{"prod"}, nil)
	if store.PageOn("prod", extras.PageApplications) {
		t.Fatal("a fresh store has Applications on")
	}
	s := serverFor(t, false)
	if got := (apiApps{s}).AppsSetting(context.Background(), "prod"); got.Enabled {
		t.Errorf("Settings reads %+v on a cluster that never chose, want off", got)
	}
	if err := store.SetPage("prod", extras.PageApplications, true); err != nil {
		t.Fatalf("SetPage: %v", err)
	}
	again := extras.New(dir, []string{"prod"}, nil)
	if !again.PageOn("prod", extras.PageApplications) {
		t.Error("a choice made is gone after a restart")
	}
	if again.PageOn("staging", extras.PageApplications) {
		t.Error("turning Applications on for prod turned it on for staging")
	}
}

// Off: the menu has no Applications entry. On: it has, at its head.
func TestTheMenuHasApplicationsOnlyWhereItIsOn(t *testing.T) {
	s, _ := appsConsole(t, &countingCluster{})
	menu, f := apiClusters{s}.Nav(t.Context(), "prod")
	if f != nil {
		t.Fatalf("Nav: %+v", f)
	}
	for _, group := range menu.Groups {
		if group.Key == appsNavKey {
			t.Fatalf("Applications is off and the menu has its entry: %+v", group)
		}
	}
	turnApps(t, s, true)
	menu, f = apiClusters{s}.Nav(t.Context(), "prod")
	if f != nil {
		t.Fatalf("Nav: %+v", f)
	}
	if len(menu.Groups) == 0 || menu.Groups[0].Key != appsNavKey || !menu.Groups[0].Entry {
		t.Errorf("Applications is on and the menu's head is %+v, want its entry", menu.Groups[0])
	}
}

// Off: the page's address answers the console's shell with a 404, so a
// reload draws the page's own "Not enabled" and never a problem document;
// a cluster this console does not know likewise. On: the same shell, 200.
func TestThePagesAddressServesTheShellWithA404WhereApplicationsIsOff(t *testing.T) {
	const index = `<!doctype html><title>KubeTower</title><div id="root"></div>`
	t.Setenv("KT_IN_CONTAINER", "0")
	s := serverOver(t, clustertest.Serve(t, "prod", &countingCluster{}).Kubeconfig)
	s.ui = fstest.MapFS{
		"index.html":      &fstest.MapFile{Data: []byte(index)},
		"assets/index.js": &fstest.MapFile{Data: []byte("//")},
	}
	mux := http.NewServeMux()
	s.Mount(mux)
	for _, target := range []string{"/c/prod/apps", "/c/nowhere/apps"} {
		rec := getApps(mux, target)
		if rec.Code != http.StatusNotFound || rec.Body.String() != index ||
			!strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
			t.Errorf("GET %s while off: %d %q %s, want 404 and the shell", target, rec.Code,
				rec.Header().Get("Content-Type"), rec.Body.String())
		}
	}
	turnApps(t, s, true)
	if rec := getApps(mux, "/c/prod/apps"); rec.Code != http.StatusOK || rec.Body.String() != index {
		t.Errorf("GET /c/prod/apps while on: %d %s, want 200 and the shell", rec.Code, rec.Body.String())
	}
}

// Off: GET /api/c/prod/apps answers 404 not_enabled and nothing reaches the
// cluster. On, the same request reads it - which is what makes the zero a
// measurement.
func TestTheApplicationsAreRefusedAndNothingIsReadWhereItIsOff(t *testing.T) {
	c := &countingCluster{}
	s, mux := appsConsole(t, c)
	before := c.asked.Load()
	rec := getApps(mux, "/api/c/prod/apps")
	if rec.Code != http.StatusNotFound || problemOf(t, rec).Code != api.ProblemNotEnabled {
		t.Fatalf("GET /api/c/prod/apps while off: %d %s, want 404 not_enabled", rec.Code, rec.Body.String())
	}
	if rec := getApps(mux, "/api/c/prod/apps?namespace=shop"); rec.Code != http.StatusNotFound {
		t.Errorf("GET /api/c/prod/apps?namespace=shop while off: %d, want 404", rec.Code)
	}
	if asked := c.asked.Load() - before; asked != 0 {
		t.Fatalf("Applications is off and %d requests reached the cluster", asked)
	}
	turnApps(t, s, true)
	rec = getApps(mux, "/api/c/prod/apps")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/c/prod/apps while on: %d %s", rec.Code, rec.Body.String())
	}
	if c.asked.Load() == before {
		t.Error("Applications is on and nothing reached the cluster: the count measures nothing")
	}
}

// The switch through the API: Settings reads it, the write turns it on and
// the menu follows on its next read, with no restart.
func TestTheSwitchTakesEffectWithoutARestart(t *testing.T) {
	s, mux := appsConsole(t, &countingCluster{})
	put := httptest.NewRequest(http.MethodPut, "/api/c/prod/settings/apps", strings.NewReader(`{"enabled":true}`))
	put.Header.Set("Content-Type", "application/json")
	put.Header.Set("X-KubeTower-Request", "1")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, put)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/c/prod/settings/apps: %d %s", rec.Code, rec.Body.String())
	}
	var setting api.AppsSetting
	if err := json.Unmarshal(getApps(mux, "/api/c/prod/settings/apps").Body.Bytes(), &setting); err != nil || !setting.Enabled {
		t.Fatalf("GET after turning it on: %+v, %v", setting, err)
	}
	if !s.appsEnabled("prod") {
		t.Error("the write did not reach the store")
	}
	if rec := getApps(mux, "/api/c/prod/apps"); rec.Code != http.StatusOK {
		t.Errorf("GET /api/c/prod/apps after turning it on: %d", rec.Code)
	}
}

// appsUseServer is a server-profile console on prod whose gate allows `use`
// on applications to alice alone, and every other question.
func appsUseServer(t *testing.T) (*Server, *lockedBuffer) {
	t.Helper()
	s := serverFor(t, true)
	sink := &lockedBuffer{}
	reviews := &accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
		if q.Attributes.Group != UseGroup {
			return true, nil
		}
		return q.Attributes.Verb == "use" && q.Attributes.Resource == extras.PageApplications && q.User == alice.Name, nil
	}}
	s.gate = access.New(access.Options{Reviews: reviews.For, InCluster: true, Audit: audit.New(sink)})
	s.extras = extras.New(t.TempDir(), []string{"prod"}, nil, extras.InCluster())
	return s, sink
}

// Under the server profile only a person who may change an extension's
// per-cluster switch - `use`, here on applications - may change this one:
// frank is refused 403 and the store is untouched, alice turns it on, and
// both writes are in the audit log.
func TestOnlyWhoMayChangeAClustersExtrasMayChangeTheSwitch(t *testing.T) {
	s, sink := appsUseServer(t)
	err := (apiApps{s}).SetAppsEnabled(as(frank), "prod", true)
	if !errors.Is(err, api.ErrRefused) {
		t.Fatalf("frank turning Applications on: %v, want ErrRefused (403)", err)
	}
	if s.appsEnabled("prod") {
		t.Fatal("a refused write reached the store")
	}
	if err := (apiApps{s}).SetAppsEnabled(as(alice), "prod", true); err != nil {
		t.Fatalf("alice holds use on applications and was refused: %v", err)
	}
	if !s.appsEnabled("prod") {
		t.Error("alice's write did not reach the store")
	}
	outcomes := map[string]string{}
	for _, r := range auditRecords(t, sink) {
		if r.Act != audit.Extension || r.Phase != audit.Outcome {
			continue
		}
		if r.Cluster != "prod" || r.Resource != extras.PageApplications || r.Group != UseGroup || r.Verb != "use" ||
			r.Change != "enabled=true, was false" {
			t.Errorf("the audit record does not say who changed what where: %+v", r)
		}
		outcomes[r.Who] = r.Outcome
	}
	if outcomes[frank.Name] != audit.Refused || outcomes[alice.Name] != audit.Applied {
		t.Errorf("recorded outcomes %v, want frank refused and alice applied", outcomes)
	}
}

// Settings is told why the switch cannot be pressed: several replicas, no
// state volume, or no `use` on applications for the person asking; and
// nothing where they may press it.
func TestTheSwitchSaysWhyItCannotBePressed(t *testing.T) {
	desktop := serverFor(t, false)
	if got := (apiApps{desktop}).AppsSetting(context.Background(), "prod"); !got.Writable || got.Locked != "" {
		t.Errorf("desktop: %+v, want writable and no lock", got)
	}
	s, _ := appsUseServer(t)
	if got := (apiApps{s}).AppsSetting(as(alice), "prod"); !got.Writable || got.Locked != "" {
		t.Errorf("alice holds use: %+v, want writable and no lock", got)
	}
	if got := (apiApps{s}).AppsSetting(as(frank), "prod"); got.Writable || got.Locked != api.AppsForbidden {
		t.Errorf("frank holds no use: %+v, want locked %q", got, api.AppsForbidden)
	}
	s.setup.StateEphemeral = true
	if got := (apiApps{s}).AppsSetting(as(alice), "prod"); got.Writable || got.Locked != api.AppsEphemeral {
		t.Errorf("no state volume: %+v, want locked %q", got, api.AppsEphemeral)
	}
	s.replicated = true
	if got := (apiApps{s}).AppsSetting(as(alice), "prod"); got.Writable || got.Locked != api.AppsReplicas {
		t.Errorf("several replicas: %+v, want locked %q", got, api.AppsReplicas)
	}
}

// The write is registered where an extension's switch is, and not with
// several replicas; the read stays.
func TestTheSwitchIsWrittenOnlyWhereAnExtensionsSwitchIs(t *testing.T) {
	for _, replicated := range []bool{false, true} {
		s := serverFor(t, false)
		handler := api.New(api.Deps{Clusters: apiClusters{s}, Apps: apiApps{s}, Replicated: replicated})
		put := httptest.NewRequest(http.MethodPut, "/api/c/prod/settings/apps", strings.NewReader(`{"enabled":true}`))
		put.Header.Set("Content-Type", "application/json")
		put.Header.Set("X-KubeTower-Request", "1")
		put = put.WithContext(identity.With(put.Context(), alice))
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, put)
		if want := !replicated; (rec.Code == http.StatusOK) != want {
			t.Errorf("replicated=%v: PUT answered %d, want written=%v", replicated, rec.Code, want)
		}
		if rec := getApps(handler, "/api/c/prod/settings/apps"); rec.Code != http.StatusOK {
			t.Errorf("replicated=%v: GET answered %d", replicated, rec.Code)
		}
	}
}
