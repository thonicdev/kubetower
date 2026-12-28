package resources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
)

// replicaSets is an API server holding some ReplicaSets per namespace. It pages
// them as Kubernetes does, by namespace then by name.
type replicaSets struct {
	held map[string]int

	mu    sync.Mutex
	paths []string
}

func (f *replicaSets) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.paths = append(f.paths, r.URL.Path)
	f.mu.Unlock()
	_, in, one := strings.Cut(r.URL.Path, "/namespaces/")
	in = strings.TrimSuffix(in, "/replicasets")
	var names []string
	for namespace, n := range f.held {
		for i := 0; i < n && (!one || namespace == in); i++ {
			names = append(names, fmt.Sprintf("%s/rs-%04d", namespace, i))
		}
	}
	slices.Sort(names)
	next := ""
	if limit, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && len(names) > limit {
		names, next = names[:limit], "more"
	}
	items := []any{}
	for _, name := range names {
		namespace, name, _ := strings.Cut(name, "/")
		items = append(items, map[string]any{"metadata": map[string]any{"namespace": namespace, "name": name}})
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"kind": "PartialObjectMetadataList", "apiVersion": "meta.k8s.io/v1",
		"metadata": map[string]any{"continue": next}, "items": items})
}

// countReplicaSets counts for a person who may list in the namespaces named; "" is everywhere.
func countReplicaSets(t *testing.T, held *replicaSets, scope Scope, may ...string) (int, bool, access.Visible, error) {
	t.Helper()
	server := httptest.NewServer(held)
	t.Cleanup(server.Close)
	clients, err := kubernetes.NewForConfig(&rest.Config{Host: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	gate := (&accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
		return slices.Contains(may, "") || slices.Contains(may, q.Attributes.Namespace), nil
	}}).Gate()
	return CountObjects(context.Background(), Reader{Clients: clients, Gate: gate, Cluster: "prod"},
		InNamespace("apps", "v1", "replicasets", ""), scope)
}

func allOf(names ...string) func() []string { return func() []string { return names } }

// The bound is on what is read, so the namespaces are chosen before it: the
// first page of this cluster holds only aaa's.
func TestACountIsMadeInTheNamespacesItIsAbout(t *testing.T) {
	all := allOf("aaa", "shop", "web")
	for _, tc := range []struct {
		name     string
		scope    Scope
		may      []string
		want     int
		more     bool
		narrowed bool
	}{
		{"everywhere", Scope{All: all}, []string{""}, 500, true, false},
		{"one", Scope{Chosen: []string{"shop"}, All: all}, []string{""}, 30, false, false},
		{"several", Scope{Chosen: []string{"shop", "web"}, All: all}, []string{""}, 35, false, false},
		{"several, one past the bound", Scope{Chosen: []string{"aaa", "web"}, All: all}, []string{""}, 505, true, false},
		{"none chosen, one allowed", Scope{All: all}, []string{"shop"}, 30, false, true},
		{"several chosen, one allowed", Scope{Chosen: []string{"shop", "web"}, All: all}, []string{"web", "aaa"}, 5, false, true},
	} {
		held := &replicaSets{held: map[string]int{"aaa": 600, "shop": 30, "web": 5}}
		total, more, seen, err := countReplicaSets(t, held, tc.scope, tc.may...)
		if err != nil || total != tc.want || more != tc.more || seen.Narrowed != tc.narrowed {
			t.Errorf("%s: %d, more %v, narrowed %v, %v; want %d, %v, %v",
				tc.name, total, more, seen.Narrowed, err, tc.want, tc.more, tc.narrowed)
		}
	}
}

func TestACountThePersonMayMakeNowhereIsRefusedAndReadsNothing(t *testing.T) {
	for _, chosen := range [][]string{nil, {"shop"}, {"shop", "web"}} {
		held := &replicaSets{held: map[string]int{"shop": 3, "web": 4}}
		_, _, _, err := countReplicaSets(t, held, Scope{Chosen: chosen, All: allOf("shop", "web")}, "elsewhere")
		var refused *access.Refused
		if !errors.As(err, &refused) || refused.Answer.Decision != access.Denied {
			t.Errorf("in %v: %v; want the refusal", chosen, err)
		}
		// One reason per question: about every namespace only where every one was asked.
		where := map[int]string{0: "in any namespace", 1: "in namespace shop", 2: "in the namespaces chosen"}[len(chosen)]
		if err != nil && !strings.HasSuffix(err.Error(), where) {
			t.Errorf("in %v: %q; want it to end with %q", chosen, err, where)
		}
		if len(held.paths) != 0 {
			t.Errorf("in %v: read %v for a person who may list none", chosen, held.paths)
		}
	}
}

// Not known is an error: a zero would say there is nothing.
func TestACountThatCannotTellIsNoZero(t *testing.T) {
	held := &replicaSets{held: map[string]int{"zz": 3}}
	if total, _, _, err := countReplicaSets(t, held, Scope{}, "zz"); err == nil {
		t.Errorf("the namespaces are not known: counted %d", total)
	}
	many := make([]string, 0, access.NarrowedReads+1)
	for i := range access.NarrowedReads {
		many = append(many, fmt.Sprintf("ns-%02d", i))
	}
	if total, _, _, err := countReplicaSets(t, held, Scope{Chosen: append(many, "zz")}, ""); err == nil {
		t.Errorf("the namespace that holds them was not read: counted %d", total)
	}
	if n := len(held.paths); n != access.NarrowedReads {
		t.Errorf("%d lists, want the bound of %d", n, access.NarrowedReads)
	}
}

// A kind with no namespace is one question, whatever namespaces are chosen.
func TestACountOfAKindWithNoNamespaceAsksForNone(t *testing.T) {
	for _, chosen := range [][]string{nil, {"shop"}, {"shop", "web"}} {
		for _, tc := range []struct {
			may  string
			want int
		}{{"", 7}, {"shop", 0}} {
			held := &replicaSets{held: map[string]int{"": 7}}
			server := httptest.NewServer(held)
			clients, err := kubernetes.NewForConfig(&rest.Config{Host: server.URL})
			if err != nil {
				t.Fatal(err)
			}
			reviews := &accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
				return q.Attributes.Namespace == tc.may, nil
			}}
			total, _, _, err := CountObjects(context.Background(), Reader{Clients: clients, Gate: reviews.Gate(), Cluster: "prod"},
				ClusterScoped("networking.k8s.io", "v1", "ingressclasses"), Scope{Chosen: chosen, All: allOf("shop", "web")})
			server.Close()
			if total != tc.want || (err != nil) != (tc.may != "") || (err != nil && len(held.paths) != 0) {
				t.Errorf("in %v, may %q: %d, %v, read %v; want %d", chosen, tc.may, total, err, held.paths, tc.want)
			}
			for _, q := range reviews.Asked() {
				if q.Attributes.Namespace != "" {
					t.Errorf("in %v: asked in %q", chosen, q.Attributes.Namespace)
				}
			}
		}
	}
}
