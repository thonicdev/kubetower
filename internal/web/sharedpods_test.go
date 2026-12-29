package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/extras/events"
	"github.com/thonicdev/kubetower/extras/kubeadjust"
	"github.com/thonicdev/kubetower/extras/netinspect"
	"github.com/thonicdev/kubetower/extras/storage"
	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/metrics"
	"github.com/thonicdev/kubetower/internal/resources"
)

// podCluster plays an API server: its objects by list path, and how often its
// pods were listed whole.
type podCluster struct {
	url     string
	objects map[string][]any
	lists   atomic.Int32
	fail    atomic.Bool
	// unsaid is a server that does not say how many are left after a page.
	unsaid bool
}

func newPodCluster(t *testing.T, objects map[string][]any) *podCluster {
	t.Helper()
	c := &podCluster{objects: objects}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		answer := func(code int, v any) {
			w.WriteHeader(code)
			_ = json.NewEncoder(w).Encode(v)
		}
		path := r.URL.Path
		table := strings.Contains(r.Header.Get("Accept"), "as=Table")
		if path == "/api/v1/pods" && !table {
			c.lists.Add(1)
			if c.fail.Load() {
				answer(500, map[string]any{"kind": "Status", "apiVersion": "v1", "status": "Failure", "code": 500})
				return
			}
		}
		if items, ok := c.objects[path]; ok {
			if table {
				rows := []any{}
				for _, item := range items {
					rows = append(rows, map[string]any{"cells": []any{"x"}, "object": map[string]any{"kind": "PartialObjectMetadata",
						"apiVersion": "meta.k8s.io/v1", "metadata": item.(map[string]any)["metadata"]}})
				}
				answer(200, map[string]any{"kind": "Table", "apiVersion": "meta.k8s.io/v1", "metadata": map[string]any{},
					"columnDefinitions": []any{map[string]any{"name": "Name"}}, "rows": rows})
				return
			}
			from, _ := strconv.Atoi(r.URL.Query().Get("continue"))
			limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
			metadata, to := map[string]any{}, len(items)
			if limit > 0 && from+limit < to {
				to = from + limit
				metadata["continue"] = strconv.Itoa(to)
				if !c.unsaid {
					metadata["remainingItemCount"] = len(items) - to
				}
			}
			answer(200, map[string]any{"kind": "List", "apiVersion": "v1", "metadata": metadata, "items": items[from:to]})
			return
		}
		if body, ok := c.objects["="+path]; ok {
			answer(200, body[0])
			return
		}
		answer(404, map[string]any{"kind": "Status", "apiVersion": "v1", "status": "Failure", "reason": "NotFound", "code": 404})
	}))
	t.Cleanup(server.Close)
	c.url = server.URL
	return c
}

// podsNamed is a cluster holding these pods, each in the namespace shop.
func podsNamed(t *testing.T, names ...string) *podCluster {
	t.Helper()
	items := []any{}
	for _, name := range names {
		items = append(items, map[string]any{"apiVersion": "v1", "kind": "Pod",
			"metadata": map[string]any{"name": name, "namespace": "shop", "annotations": map[string]any{"left": "out"}}})
	}
	return newPodCluster(t, map[string][]any{"/api/v1/pods": items,
		"=/api/v1": {map[string]any{"kind": "APIResourceList", "groupVersion": "v1", "resources": []any{
			map[string]any{"name": "pods", "namespaced": true, "kind": "Pod", "verbs": []any{"list"}}}}}})
}

func ticking() *clock { return &clock{at: time.Now()} }

func writeKubeconfig(t *testing.T, path string, urls map[string]string) {
	t.Helper()
	body := "apiVersion: v1\nkind: Config\nusers:\n- name: sa\n  user: {token: sa-token}\n"
	clusters, contexts := "clusters:\n", "contexts:\n"
	for name, url := range urls {
		clusters += "- name: " + name + "\n  cluster: {server: " + url + "}\n"
		contexts += "- name: " + name + "\n  context: {cluster: " + name + ", user: sa}\n"
	}
	if err := os.WriteFile(path, []byte(body+clusters+contexts), 0o600); err != nil {
		t.Fatal(err)
	}
}

// sharing is a console on these clusters, by context name, whose shared pods
// and reviews both age by at.
func sharing(t *testing.T, at *clock, answer func(accesstest.Question) (bool, error), clusters map[string]*podCluster) (*Server, func(map[string]*podCluster)) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kubeconfig")
	write := func(clusters map[string]*podCluster) {
		urls := map[string]string{}
		for name, c := range clusters {
			urls[name] = c.url
		}
		writeKubeconfig(t, path, urls)
	}
	write(clusters)
	manager, err := cluster.NewManager(path)
	if err != nil {
		t.Fatal(err)
	}
	reviews := &accesstest.Reviews{Answer: answer}
	s, err := New(Options{Clusters: manager, InCluster: true, Metrics: metrics.New(metrics.Options{Clusters: manager}),
		Access: access.New(access.Options{Reviews: reviews.For, InCluster: true, Now: at.now})})
	if err != nil {
		t.Fatal(err)
	}
	s.pods = extension.NewReadCache[*sharedPods](sharedPodsEntries, sharedPodsTTL, at.now)
	return s, func(clusters map[string]*podCluster) {
		write(clusters)
		if err := manager.Reload(); err != nil {
			t.Fatal(err)
		}
	}
}

// inRoundAs is a request of the Extra page by the person in ctx, signed in
// with session.
func inRoundAs(ctx context.Context, session string) *http.Request {
	r := asPerson(ctx)
	r.Header.Set(RoundHeader, "1")
	r.AddCookie(&http.Cookie{Name: extension.SessionCookie, Value: session})
	return r
}

func podsGiven(t *testing.T, s *Server, r *http.Request, name string) ([]string, extension.Page, error) {
	t.Helper()
	var got []string
	page, err := s.Host().List(r, name, extension.ListQuery{GVR: podsGVR, Each: collect(&got)})
	return got, page, err
}

func rita() context.Context { return person("rita", "oidc:readers") }
func omar() context.Context { return person("omar", "oidc:readers") }

func wantPods(t *testing.T, s *Server, r *http.Request, name string, want ...string) {
	t.Helper()
	got, page, err := podsGiven(t, s, r, name)
	if err != nil || !page.Complete || !reflect.DeepEqual(got, want) {
		t.Errorf("pods of %s: %v, complete %v, %v; want %v", name, got, page.Complete, err, want)
	}
}

// One person's round reads the pods once, whether an extra walks them or takes
// them as a list, and each extra keeps its own limit and its own objects.
func TestARoundReadsThePodsOnce(t *testing.T) {
	prod := podsNamed(t, "a", "b", "c")
	s, _ := sharing(t, ticking(), roleBindings, map[string]*podCluster{"prod": prod})
	r := inRoundAs(rita(), "one")
	wantPods(t, s, r, "prod", "shop/a", "shop/b", "shop/c")

	page, err := s.Host().List(r, "prod", extension.ListQuery{GVR: podsGVR})
	if err != nil || len(page.Items) != 3 || !page.Complete {
		t.Fatalf("as a list: %d items, complete %v, %v", len(page.Items), page.Complete, err)
	}
	if page.Items[0].GetAnnotations() != nil {
		t.Error("a field no extra reads was kept")
	}
	page.Items[0].SetName("changed")
	page, err = s.Host().List(r, "prod", extension.ListQuery{GVR: podsGVR, Limit: 2})
	if err != nil || len(page.Items) != 2 || page.Complete || !strings.Contains(page.Note, "first 2") {
		t.Errorf("limited to 2: %d items, %+v, %v", len(page.Items), page, err)
	}
	if page.Items[0].GetName() != "a" {
		t.Error("what one extra changed reached the next one")
	}
	stop := errors.New("enough")
	if _, err := s.Host().List(r, "prod", extension.ListQuery{GVR: podsGVR, Each: func(unstructured.Unstructured) error { return stop }}); err != stop {
		t.Errorf("an error of Each came back as %v", err)
	}
	if n := prod.lists.Load(); n != 1 {
		t.Errorf("the pods were listed %d times, want once", n)
	}
}

// Without the mark, for a namespace or with a selector, the read is made anew.
func TestAReadOutsideARoundIsNeverShared(t *testing.T) {
	prod := podsNamed(t, "a")
	s, _ := sharing(t, ticking(), roleBindings, map[string]*podCluster{"prod": prod})
	r := inRoundAs(rita(), "one")
	wantPods(t, s, r, "prod", "shop/a")
	plain := inRoundAs(rita(), "one")
	plain.Header.Del(RoundHeader)
	for i := int32(2); i < 4; i++ {
		wantPods(t, s, plain, "prod", "shop/a")
		if n := prod.lists.Load(); n != i {
			t.Fatalf("%d lists, want %d: a page or its Refresh was served held pods", n, i)
		}
	}
	for _, q := range []extension.ListQuery{{GVR: podsGVR, Namespace: "shop"}, {GVR: podsGVR, LabelSelector: "a=b"},
		{GVR: podsGVR, FieldSelector: "spec.nodeName=n"}, {GVR: podsGVR, Columns: true}, {GVR: nodesGVR}} {
		if inRound(r, q) {
			t.Errorf("shared: %+v", q)
		}
	}
}

// **Two people never share an answer**, though both may list every pod; and a
// person held to one namespace is given that namespace alone, while the whole
// list is held for another.
func TestTwoPeopleNeverShareTheirPods(t *testing.T) {
	prod := podsNamed(t, "a")
	prod.objects["/api/v1/namespaces/shop/pods"] = prod.objects["/api/v1/pods"]
	s, _ := sharing(t, ticking(), roleBindings, map[string]*podCluster{"prod": prod})
	wantPods(t, s, inRoundAs(rita(), "one"), "prod", "shop/a")
	prod.objects["/api/v1/pods"] = append(prod.objects["/api/v1/pods"], map[string]any{"apiVersion": "v1", "kind": "Pod",
		"metadata": map[string]any{"name": "secret", "namespace": "billing"}})
	wantPods(t, s, inRoundAs(omar(), "two"), "prod", "shop/a", "billing/secret")
	wantPods(t, s, inRoundAs(rita(), "one"), "prod", "shop/a")
	if n := prod.lists.Load(); n != 2 {
		t.Errorf("%d lists for two people, want one each", n)
	}
	got, page, err := podsGiven(t, s, inRoundAs(shopViewer(), "three"), "prod")
	if err != nil || page.Complete || !reflect.DeepEqual(got, []string{"shop/a"}) {
		t.Errorf("a person held to shop was given %v, complete %v, %v", got, page.Complete, err)
	}
	if got, _, err := podsGiven(t, s, inRoundAs(nobody(), "four"), "prod"); len(got) > 0 {
		t.Errorf("a person who may list no pod was given %v, %v", got, err)
	}
	// Nobody to key on: read, never held.
	bare := inRoundAs(rita(), "")
	bare.Header.Del("Cookie")
	before := s.pods.Len()
	wantPods(t, s, bare, "prod", "shop/a", "billing/secret")
	if s.pods.Len() != before {
		t.Error("the pods read for a request with nobody were held")
	}
}

// **Two clusters never share an answer**, and neither do two clusters that
// had the same name one after the other.
func TestTwoClustersNeverShareTheirPods(t *testing.T) {
	prod, dev, moved := podsNamed(t, "in-prod"), podsNamed(t, "in-dev"), podsNamed(t, "in-moved")
	s, point := sharing(t, ticking(), roleBindings, map[string]*podCluster{"prod": prod, "dev": dev})
	r := inRoundAs(rita(), "one")
	wantPods(t, s, r, "prod", "shop/in-prod")
	wantPods(t, s, r, "dev", "shop/in-dev")
	wantPods(t, s, r, "prod", "shop/in-prod")

	point(map[string]*podCluster{"prod": moved, "dev": dev})
	wantPods(t, s, r, "prod", "shop/in-moved")
	wantPods(t, s, r, "prod", "shop/in-moved")
	if n := moved.lists.Load(); n != 1 {
		t.Errorf("the cluster now named prod was listed %d times, want once", n)
	}
}

// A right withdrawn is refused as soon as its review is asked again, the pods
// still held or not.
func TestARightWithdrawnIsRefusedWhileThePodsAreHeld(t *testing.T) {
	prod := podsNamed(t, "a")
	at := ticking()
	var withdrawn atomic.Bool
	s, _ := sharing(t, at, func(q accesstest.Question) (bool, error) { return q.Self || !withdrawn.Load(), nil },
		map[string]*podCluster{"prod": prod})
	r := inRoundAs(rita(), "one")
	// The review is asked first, so that it runs out before the pods do.
	if _, err := s.Host().List(r, "prod", extension.ListQuery{GVR: podsGVR, Limit: 1, LabelSelector: "a"}); err != nil {
		t.Fatal(err)
	}
	at.advance(access.TTL - sharedPodsTTL/2)
	wantPods(t, s, r, "prod", "shop/a")
	withdrawn.Store(true)
	at.advance(sharedPodsTTL/2 + time.Second)
	// Nothing, and said not to be everything: what the same read gives unshared.
	if got, page, err := podsGiven(t, s, r, "prod"); len(got) > 0 || (err == nil && page.Complete) {
		t.Errorf("after the right was withdrawn: %v, complete %v, %v", got, page.Complete, err)
	}
	if page, err := s.Host().List(r, "prod", extension.ListQuery{GVR: podsGVR}); len(page.Items) > 0 || (err == nil && page.Complete) {
		t.Errorf("after the right was withdrawn, as a list: %d items, complete %v, %v", len(page.Items), page.Complete, err)
	}
	if s.pods.Len() != 1 {
		t.Fatal("the pods were no longer held: this test proves nothing")
	}
}

// A failed read is each extra's own failure, and the next one reads again.
func TestAFailedReadOfTheSharedPodsIsNotHeld(t *testing.T) {
	prod := podsNamed(t, "a")
	s, _ := sharing(t, ticking(), roleBindings, map[string]*podCluster{"prod": prod})
	r := inRoundAs(rita(), "one")
	prod.fail.Store(true)
	if got, page, err := podsGiven(t, s, r, "prod"); err == nil {
		t.Errorf("a failed read was answered %v, %+v", got, page)
	}
	prod.fail.Store(false)
	wantPods(t, s, r, "prod", "shop/a")
}

// The read itself has its pods dropped once they expire, asked for again or not.
func TestTheReadHasItsPodsDroppedOnceExpired(t *testing.T) {
	was := sharedPodsLater
	t.Cleanup(func() { sharedPodsLater = was })
	var after time.Duration
	var drop func()
	sharedPodsLater = func(_ string, d time.Duration, f func()) *time.Timer {
		after, drop = d, f
		return nil
	}
	at := ticking()
	s, _ := sharing(t, at, roleBindings, map[string]*podCluster{"prod": podsNamed(t, "a")})
	wantPods(t, s, inRoundAs(rita(), "one"), "prod", "shop/a")
	if drop == nil || s.pods.Len() != 1 {
		t.Fatalf("%d reads held, and nothing set to drop them", s.pods.Len())
	}
	at.advance(after)
	drop()
	if s.pods.Len() != 0 {
		t.Errorf("the pods are still held %s after their read", after)
	}
}

// Held pods serve for sharedPodsTTL, and Sweep lets them go without a lookup.
func TestSharedPodsAreDroppedOnceExpired(t *testing.T) {
	prod := podsNamed(t, "a")
	at := ticking()
	s, _ := sharing(t, at, roleBindings, map[string]*podCluster{"prod": prod})
	r := inRoundAs(rita(), "one")
	wantPods(t, s, r, "prod", "shop/a")
	at.advance(sharedPodsTTL - time.Second)
	wantPods(t, s, r, "prod", "shop/a")
	if n := prod.lists.Load(); n != 1 {
		t.Fatalf("%d lists before the pods expired, want 1", n)
	}
	s.pods.Sweep()
	if s.pods.Len() != 1 {
		t.Error("pods still fresh were dropped")
	}
	at.advance(time.Second)
	s.pods.Sweep()
	if s.pods.Len() != 0 {
		t.Error("expired pods are still held")
	}
	wantPods(t, s, r, "prod", "shop/a")
	if n := prod.lists.Load(); n != 2 {
		t.Errorf("%d lists once they expired, want 2", n)
	}
}

// Past the most pods or the most bytes nothing is held: each extra reads for
// itself, with its own bounds, and the read that found out went no further than
// it had to.
func TestTooManyPodsAreNotShared(t *testing.T) {
	names := make([]string, 3*resources.PageSize)
	for i := range names {
		names[i] = "p" + strconv.Itoa(i)
	}
	rows, bytes := sharedPodsRows, sharedPodsBytes
	t.Cleanup(func() { sharedPodsRows, sharedPodsBytes = rows, bytes })
	for name, c := range map[string]struct {
		rows, bytes int
		unsaid      bool
		pages       int32 // of the read that is thrown away
		shared      bool
	}{
		"as many as are held":              {len(names), bytes, false, 3, true},
		"too many pods":                    {len(names) - 1, bytes, false, 1, false},
		"too many bytes":                   {rows, 50 * len(names), false, 1, false},
		"too many pods, the count unsaid":  {resources.PageSize, bytes, true, 2, false},
		"too many bytes, the count unsaid": {rows, 100 * resources.PageSize, true, 2, false},
	} {
		sharedPodsRows, sharedPodsBytes = c.rows, c.bytes
		prod := podsNamed(t, names...)
		prod.unsaid = c.unsaid
		s, _ := sharing(t, ticking(), roleBindings, map[string]*podCluster{"prod": prod})
		r := inRoundAs(rita(), "one")
		want := c.pages
		for range 2 {
			got, _, err := podsGiven(t, s, r, "prod")
			if err != nil || len(got) != len(names) {
				t.Fatalf("%s: %d pods, %v", name, len(got), err)
			}
			if !c.shared {
				want += 6 // its own read, in pages of its own
			}
		}
		if n := prod.lists.Load(); n != want {
			t.Errorf("%s: %d pages read, want %d", name, n, want)
		}
	}
}

// What an extra reads only beside a Prometheus, a Calico or a Cilium policy, or
// for an end older than its window: the fixture below has none.
func TestTheSharedPodsKeepWhatTheFixtureDoesNotShow(t *testing.T) {
	status := map[string]any{"state": map[string]any{"running": map[string]any{"startedAt": "a"}, "terminated": map[string]any{"finishedAt": "b"}},
		"lastState": map[string]any{"terminated": map[string]any{"startedAt": "c"}}}
	pod := map[string]any{"spec": map[string]any{"serviceAccountName": "d"},
		"status": map[string]any{"containerStatuses": []any{status}, "initContainerStatuses": []any{status}}}
	if got := podFields.keep(pod); !reflect.DeepEqual(got, any(pod)) {
		t.Errorf("kept %v of %v", got, pod)
	}
}

// passing is what an answer says of when it was made.
var passing = regexp.MustCompile(`"(generatedAt|since|now|windowReadAt)":"[^"]*",?`)

// **Each extra answers the same from the shared pods as from its own read**:
// podFields leaves out nothing one of them reads.
func TestAnExtraAnswersTheSameFromTheSharedPods(t *testing.T) {
	prod := newPodCluster(t, sharedPodsFixture(time.Now().UTC().Truncate(time.Second)))
	s, _ := sharing(t, ticking(), func(accesstest.Question) (bool, error) { return true, nil },
		map[string]*podCluster{"prod": prod})
	for key, one := range map[string]struct {
		path string
		of   func() extension.Extension
		// says is what the fixture's pods must have put in the answer.
		says []string
	}{
		"events":     {"/?window=1h", func() extension.Extension { return events.New() }, []string{`"crashLoop"`, `"oomKilled"`}},
		"kubeadjust": {"/", func() extension.Extension { return kubeadjust.New() }, []string{`"api"`, `"node-1"`}},
		"netinspect": {"/", func() extension.Extension { return netinspect.New() }, []string{`"api-0"`}},
		"storage":    {"/", func() extension.Extension { return storage.New() }, []string{`"api-0-scratch"`, `"data"`}},
	} {
		t.Run(key, func(t *testing.T) {
			ask := func(round bool) string {
				// A new one each time: what it holds itself must not answer.
				mux := http.NewServeMux()
				for _, route := range one.of().Routes(s.Host()) {
					mux.Handle(strings.TrimSpace(route.Method+" /x/{cluster}/"+key+route.Pattern), route.Handler)
				}
				r := inRoundAs(rita(), "one")
				if !round {
					r.Header.Del(RoundHeader)
				}
				ctx := r.Context()
				target := httptest.NewRequest(http.MethodGet, "/x/prod/"+key+one.path, nil).WithContext(ctx)
				target.Header = r.Header
				w := httptest.NewRecorder()
				mux.ServeHTTP(w, target)
				if w.Code != http.StatusOK {
					t.Fatalf("answered %d: %s", w.Code, w.Body)
				}
				return passing.ReplaceAllString(w.Body.String(), "")
			}
			own, shared := ask(false), ask(true)
			for _, said := range one.says {
				if !strings.Contains(own, said) {
					t.Errorf("the answer lacks %s, so it proves little:\n%.3000s", said, own)
				}
			}
			if own != shared {
				at := 0
				for at < min(len(own), len(shared)) && own[at] == shared[at] {
					at++
				}
				from := max(0, at-120)
				t.Errorf("answers part at %d:\n own    …%s\n shared …%s", at, own[from:min(len(own), at+120)], shared[from:min(len(shared), at+120)])
			}
		})
	}
}
