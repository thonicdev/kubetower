package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/cluster"
)

// onceServer serves four pods of each of three namespaces, or as many as rows
// says, in the order of their names, honors a limit, and records every list of
// pods.
type onceServer struct {
	rows map[string]int
	// now is the gate's clock, may answers a review in place of the person's
	// groups, and listed is told of each list once it is answered.
	now    func() time.Time
	may    func(accesstest.Question) (bool, error)
	listed func()
	mu     sync.Mutex
	lists  []string
}

// everywhere is the group that may list in every namespace.
const everywhere = "everywhere"

var onceNamespaces = []string{"alpha", "bravo", "charlie"}

func (o *onceServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	say := func(v any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	}
	ns, inOne := strings.CutPrefix(r.URL.Path, "/api/v1/namespaces/")
	ns, inOne = strings.TrimSuffix(ns, "/pods"), inOne && strings.HasSuffix(ns, "/pods")
	switch {
	case r.URL.Path == "/api/v1/namespaces":
		items := []any{}
		for _, name := range onceNamespaces {
			items = append(items, map[string]any{"metadata": map[string]any{"name": name}})
		}
		say(map[string]any{"apiVersion": "v1", "kind": "NamespaceList", "metadata": map[string]any{}, "items": items})
	case r.URL.Path == "/api/v1":
		say(map[string]any{"kind": "APIResourceList", "groupVersion": "v1", "resources": []any{
			map[string]any{"name": "pods", "kind": "Pod", "namespaced": true, "verbs": []string{"list"}},
			map[string]any{"name": "nodes", "kind": "Node", "namespaced": false, "verbs": []string{"list"}}}})
	case strings.HasSuffix(r.URL.Path, "/nodes"):
		o.mu.Lock()
		o.lists = append(o.lists, r.URL.Path)
		o.mu.Unlock()
		say(map[string]any{"apiVersion": "v1", "kind": "NodeList", "metadata": map[string]any{}, "items": []any{
			map[string]any{"metadata": map[string]any{"name": "node-0"}}}})
	case r.URL.Path == "/api/v1/pods", inOne:
		items, next := []any{}, ""
		for _, name := range onceNamespaces {
			many := 4
			if n, ok := o.rows[name]; ok {
				many = n
			}
			for i := range many {
				if !inOne || name == ns {
					items = append(items, map[string]any{"metadata": map[string]any{"name": fmt.Sprintf("%s-%d", name, i), "namespace": name}})
				}
			}
		}
		if n, _ := strconv.Atoi(r.URL.Query().Get("limit")); n > 0 && n < len(items) {
			items, next = items[:n], "more"
		}
		o.mu.Lock()
		o.lists = append(o.lists, r.URL.Path)
		o.mu.Unlock()
		say(map[string]any{"apiVersion": "v1", "kind": "PodList", "metadata": map[string]any{"continue": next}, "items": items})
		if o.listed != nil {
			o.listed()
		}
	default:
		http.Error(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`, http.StatusNotFound)
	}
}

// host is one console, its gate and its held namespaces shared by everybody. A
// group is the namespaces its members may list pods in, joined by "+".
func (o *onceServer) host(t *testing.T) extension.Host {
	t.Helper()
	server := httptest.NewServer(o)
	t.Cleanup(server.Close)
	kubeconfig := filepath.Join(t.TempDir(), "kubeconfig")
	if err := os.WriteFile(kubeconfig, []byte(`apiVersion: v1
kind: Config
current-context: prod
clusters:
- name: prod
  cluster: {server: `+server.URL+`}
contexts:
- name: prod
  context: {cluster: prod, user: sa}
users:
- name: sa
  user: {token: sa-token}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	manager, err := cluster.NewManager(kubeconfig)
	if err != nil {
		t.Fatal(err)
	}
	reviews := &accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
		if q.Self {
			return true, nil
		}
		if o.may != nil {
			return o.may(q)
		}
		for _, group := range q.Groups {
			if group == everywhere {
				return true, nil
			}
			if q.Attributes.Namespace != "" && slices.Contains(strings.Split(group, "+"), q.Attributes.Namespace) {
				return true, nil
			}
		}
		return false, nil
	}}
	s, err := New(Options{Clusters: manager, InCluster: true,
		Access: access.New(access.Options{Reviews: reviews.For, InCluster: true, Now: o.now})})
	if err != nil {
		t.Fatal(err)
	}
	return s.Host()
}

func onceQuery(limit int64) extension.ListQuery {
	return extension.ListQuery{GVR: podsGVR, Limit: limit, Once: true}
}

// Two people on one console, asking in turn: each is given their own
// namespace's rows, whole, from one request to it, and never the other's.
func TestHostListOnceKeepsTwoPeopleApart(t *testing.T) {
	o := &onceServer{}
	h := o.host(t)
	for i, ns := range []string{"bravo", "charlie", "bravo", "charlie"} {
		page, err := h.List(asPerson(person(ns+"@example.com", ns)), "prod", onceQuery(5))
		if err != nil {
			t.Fatalf("%s: %v", ns, err)
		}
		if len(page.Items) != 4 || !page.Complete || page.Within != ns {
			t.Errorf("%s: %d rows, complete %v, within %q: want the four of their namespace", ns, len(page.Items), page.Complete, page.Within)
		}
		for _, item := range page.Items {
			if item.GetNamespace() != ns {
				t.Errorf("%s was shown %s/%s", ns, item.GetNamespace(), item.GetName())
			}
		}
		if want := "/api/v1/namespaces/" + ns + "/pods"; len(o.lists) != i+1 || o.lists[i] != want {
			t.Fatalf("lists %q, want one more, of %s", o.lists, want)
		}
	}
}

// Their namespace holds more than the read: a floor, still of it alone.
func TestHostListOnceSaysAFloorWithinOneNamespace(t *testing.T) {
	o := &onceServer{}
	page, err := o.host(t).List(asPerson(person("b@example.com", "bravo")), "prod", onceQuery(3))
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 3 || page.Complete || page.Note == "" || page.Within != "bravo" {
		t.Errorf("page %+v", page)
	}
}

// Several namespaces, and one request that holds the whole cluster: only their
// rows are kept and counted.
func TestHostListOnceAcrossSeveralNamespacesCountsOnlyTheirRows(t *testing.T) {
	o := &onceServer{}
	page, err := o.host(t).List(asPerson(person("ac@example.com", "alpha+charlie")), "prod", onceQuery(12))
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 8 || page.Complete || page.Uncounted || page.Within != "" || page.Note == "" {
		t.Errorf("%d rows, complete %v, within %q: want the eight of alpha and charlie", len(page.Items), page.Complete, page.Within)
	}
	if len(o.lists) != 1 || o.lists[0] != "/api/v1/pods" {
		t.Errorf("lists %q", o.lists)
	}
}

// While the read holds the whole cluster, what such a person is told is their
// own rows: it is the same page however many the others have.
func TestHostListOnceWholeDoesNotMoveWithWhatOthersHave(t *testing.T) {
	var first extension.Page
	for i, hidden := range []int{0, 1, 250, 492} {
		o := &onceServer{rows: map[string]int{"bravo": hidden}}
		page, err := o.host(t).List(asPerson(person("ac@example.com", "alpha+charlie")), "prod", onceQuery(500))
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = page
		}
		if len(page.Items) != 8 || page.Uncounted || !reflect.DeepEqual(first, page) {
			t.Errorf("%d rows in bravo: %d rows, uncounted %v, note %q: want the page given with none", hidden, len(page.Items), page.Uncounted, page.Note)
		}
	}
}

// Two people who may each list in two namespaces, over more rows than the read
// holds: neither is given a row, so nothing they are told moves with what the
// other has. Who may list everywhere keeps their floor.
func TestHostListOnceCutShortTellsNobodyWhatOthersHave(t *testing.T) {
	said := map[string]extension.Page{}
	for _, hidden := range []int{301, 400, 5000} {
		o := &onceServer{rows: map[string]int{"alpha": 200, "bravo": hidden, "charlie": 200}}
		h := o.host(t)
		for _, namespaces := range []string{"alpha+charlie", "bravo+charlie", "alpha+charlie"} {
			page, err := h.List(asPerson(person(namespaces+"@example.com", namespaces)), "prod", onceQuery(500))
			if err != nil {
				t.Fatalf("%s: %v", namespaces, err)
			}
			if len(page.Items) != 0 || !page.Uncounted || page.Complete || page.Note == "" {
				t.Errorf("%s, %d rows in bravo: %d rows, uncounted %v", namespaces, hidden, len(page.Items), page.Uncounted)
			}
			if first, ok := said[namespaces]; ok && !reflect.DeepEqual(first, page) {
				t.Errorf("%s is told %+v with %d rows in bravo, and %+v with fewer", namespaces, page, hidden, first)
			}
			said[namespaces] = page
		}
		if page, err := h.List(asPerson(person("all@example.com", everywhere)), "prod", onceQuery(500)); err != nil || len(page.Items) != 500 || page.Uncounted || page.Complete {
			t.Errorf("who may list everywhere: %d rows, %+v, %v", len(page.Items), page.Note, err)
		}
	}
}

// Their right is withdrawn between the review that finds their namespace and
// the one that keeps its rows: none is given, and never as a namespace read
// whole and empty.
func TestHostListOnceIsNotCompleteWhereTheRightWentDuringTheRead(t *testing.T) {
	var mu sync.Mutex
	at, allowed := time.Now(), true
	o := &onceServer{}
	o.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return at }
	o.may = func(q accesstest.Question) (bool, error) {
		mu.Lock()
		defer mu.Unlock()
		return allowed && q.Attributes.Namespace == "bravo", nil
	}
	o.listed = func() {
		mu.Lock()
		defer mu.Unlock()
		at, allowed = at.Add(2*time.Minute), false
	}
	page, err := o.host(t).List(asPerson(person("b@example.com", "bravo")), "prod", onceQuery(5))
	if err == nil && (page.Complete || len(page.Items) != 0) {
		t.Errorf("%d rows, complete %v: want none, and not said whole", len(page.Items), page.Complete)
	}
	if len(o.lists) != 1 || o.lists[0] != "/api/v1/namespaces/bravo/pods" {
		t.Errorf("lists %q, want bravo's read once, or the right was not withdrawn during it", o.lists)
	}
}

// A namespace whose review could not be made may be theirs too: the one that
// said yes is not read as the only one.
func TestHostListOnceDoesNotTakeOneYesForTheOnlyOne(t *testing.T) {
	o := &onceServer{may: func(q accesstest.Question) (bool, error) {
		if q.Attributes.Namespace == "charlie" {
			return false, errors.New("the review timed out")
		}
		return q.Attributes.Namespace == "alpha", nil
	}}
	page, err := o.host(t).List(asPerson(person("a@example.com", "alpha")), "prod", onceQuery(12))
	if err == nil && (page.Within != "" || page.Complete) {
		t.Errorf("within %q, complete %v: want no namespace named as the only one", page.Within, page.Complete)
	}
	if len(o.lists) != 1 || o.lists[0] != "/api/v1/pods" {
		t.Errorf("lists %q, want one across the cluster", o.lists)
	}
}

// A kind without namespaces is not looked for in one: who may not list it is
// refused.
func TestHostListOnceReadsNoClusterKindInANamespace(t *testing.T) {
	o := &onceServer{}
	_, err := o.host(t).List(asPerson(person("b@example.com", "bravo")), "prod",
		extension.ListQuery{GVR: schema.GroupVersionResource{Version: "v1", Resource: "nodes"}, Limit: 5, Once: true})
	if !errors.Is(err, extension.ErrDenied) {
		t.Errorf("err %v, want a refusal", err)
	}
	for _, path := range o.lists {
		if path != "/api/v1/nodes" {
			t.Errorf("read %s", path)
		}
	}
}

// No namespace at all: refused, with nothing read.
func TestHostListOnceRefusesWhoMayListNowhere(t *testing.T) {
	o := &onceServer{}
	_, err := o.host(t).List(asPerson(person("n@example.com", "nobody")), "prod", onceQuery(5))
	if !errors.Is(err, extension.ErrDenied) {
		t.Errorf("err %v, want a refusal", err)
	}
	if len(o.lists) != 0 {
		t.Errorf("lists %q, want none", o.lists)
	}
}
