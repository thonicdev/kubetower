package web

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/resources"
)

// namesServer answers every list as metadata: the `namespace/name` pairs of
// the resource its path ends with. refused answers a 403.
type namesServer struct {
	mu      sync.Mutex
	objects map[string][]string
	refused map[string]bool
	accepts []string
	asked   []string
	endless bool
}

func (f *namesServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	resource := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	f.mu.Lock()
	f.accepts = append(f.accepts, r.Header.Get("Accept"))
	f.asked = append(f.asked, resource)
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if f.refused[resource] {
		w.WriteHeader(http.StatusForbidden)
		_, _ = fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Forbidden","code":403,"message":"refused by the fake"}`)
		return
	}
	var items []string
	for _, one := range f.objects[resource] {
		ns, name, _ := strings.Cut(one, "/")
		items = append(items, fmt.Sprintf(`{"metadata":{"namespace":%q,"name":%q}}`, ns, name))
	}
	next := ""
	if f.endless && resource == "pods" {
		next = "more"
		for len(items) < resources.PageSize {
			items = append(items, `{"metadata":{"namespace":"a","name":"filler"}}`)
		}
	}
	_, _ = fmt.Fprintf(w, `{"kind":"PartialObjectMetadataList","apiVersion":"meta.k8s.io/v1","metadata":{"continue":%q},"items":[%s]}`,
		next, strings.Join(items, ","))
}

func findServer(t *testing.T, inCluster bool, objects *namesServer, decide func(accesstest.Question) (bool, error)) apiClusters {
	t.Helper()
	remote := httptest.NewServer(objects)
	t.Cleanup(remote.Close)
	manager, err := cluster.NewManager(kubeconfigTo(t, remote.URL))
	if err != nil {
		t.Fatal(err)
	}
	reviews := &accesstest.Reviews{Answer: decide}
	s, err := New(Options{Clusters: manager, InCluster: inCluster,
		Access: access.New(access.Options{Reviews: reviews.For, InCluster: inCluster})})
	if err != nil {
		t.Fatal(err)
	}
	return apiClusters{s}
}

func namesOf(found api.Found) string {
	var out []string
	for _, item := range found.Items {
		out = append(out, item.Kind+":"+item.Namespace+"/"+item.Ref.Text)
	}
	return strings.Join(out, " ")
}

func TestAnObjectIsFoundByAPartOfItsNameTheNearestFirst(t *testing.T) {
	objects := &namesServer{objects: map[string][]string{
		"pods":        {"pay/ledger-api-0", "pay/other", "pay/old-ledger"},
		"deployments": {"pay/ledger-api"},
		"services":    {"pay/ledger"},
		"configmaps":  {"pay/ledger-config"},
		"secrets":     {"pay/ledger-secret"},
	}}
	found, fail := findServer(t, false, objects, nil).FindObjects(context.Background(), "prod", "LEDGER")
	if fail != nil {
		t.Fatalf("%+v", fail)
	}
	want := "services:pay/ledger deployments:pay/ledger-api pods:pay/ledger-api-0 configmaps:pay/ledger-config pods:pay/old-ledger"
	if got := namesOf(found); got != want || found.More || len(found.NotRead) != 0 {
		t.Errorf("found %s (more %v, not read %v)\nwant  %s", got, found.More, found.NotRead, want)
	}
	if href := found.Items[1].Ref.Href; href != "/c/prod/deployments?namespace=pay&search=ledger-api&open=ledger-api" {
		t.Errorf("the match opens %s", href)
	}
	for i, accept := range objects.accepts {
		if accept != resources.MetadataOnly {
			t.Errorf("%s was read as %q, not as metadata", objects.asked[i], accept)
		}
	}
	if len(objects.asked) != len(findKinds) {
		t.Errorf("one search made %d lists, want one per kind (%d): %v", len(objects.asked), len(findKinds), objects.asked)
	}
}

// What a person may not list is not named, and `more` does not give away that
// there was any.
func TestASearchNeverNamesOrCountsWhatThePersonMayNotList(t *testing.T) {
	hidden := make([]string, findShown+20)
	for i := range hidden {
		hidden[i] = fmt.Sprintf("vault/ledger-%d", i)
	}
	objects := &namesServer{objects: map[string][]string{
		"pods":  append(hidden, "pay/ledger-mine"),
		"nodes": {"/ledger-node"},
	}}
	c := findServer(t, true, objects, consoleAllowed(func(q accesstest.Question) (bool, error) {
		return q.Attributes.Namespace == "pay", nil
	}))
	found, fail := c.FindObjects(asAlice(), "prod", "ledger")
	if fail != nil {
		t.Fatalf("%+v", fail)
	}
	if got := namesOf(found); got != "pods:pay/ledger-mine" || found.More {
		t.Errorf("found %q, more %v; want alice's one pod and no hint of the others", got, found.More)
	}
	for _, one := range found.NotRead {
		if strings.Contains(fmt.Sprintf("%+v", one), "ledger") {
			t.Errorf("a kind that was not read names an object: %+v", one)
		}
	}
}

func TestASearchSaysWhatItLeftOut(t *testing.T) {
	many := make([]string, findShown+1)
	for i := range many {
		many[i] = fmt.Sprintf("pay/ledger-%03d", i)
	}
	objects := &namesServer{objects: map[string][]string{"services": many}, refused: map[string]bool{"configmaps": true}, endless: true}
	found, fail := findServer(t, false, objects, nil).FindObjects(context.Background(), "prod", "ledger")
	if fail != nil {
		t.Fatalf("%+v", fail)
	}
	if len(found.Items) != findShown || !found.More {
		t.Errorf("%d items, more %v; want %d and more", len(found.Items), found.More, findShown)
	}
	states := map[string]api.State{}
	for _, one := range found.NotRead {
		states[one.Kind] = one.State
	}
	if len(states) != 2 || states["configmaps"] != api.StateForbidden || states["pods"] == "" {
		t.Errorf("not read: %+v; want configmaps refused and pods past the bound", found.NotRead)
	}
	pages := 0
	for _, resource := range objects.asked {
		if resource == "pods" {
			pages++
		}
	}
	if pages != resources.NamesRead/resources.PageSize {
		t.Errorf("an endless list of pods was read for %d pages, want %d", pages, resources.NamesRead/resources.PageSize)
	}
}

func TestASearchThatReadNothingFailed(t *testing.T) {
	refused := map[string]bool{}
	for _, kind := range findKinds {
		refused[kind] = true
	}
	_, fail := findServer(t, false, &namesServer{refused: refused}, nil).FindObjects(context.Background(), "prod", "ledger")
	if fail == nil || fail.State != api.StateForbidden {
		t.Errorf("%+v, want a refusal and not an empty answer", fail)
	}
}

func kubeconfigTo(t *testing.T, server string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config")
	config := `{"apiVersion":"v1","kind":"Config","current-context":"prod",
"clusters":[{"name":"remote","cluster":{"server":"` + server + `"}}],
"contexts":[{"name":"prod","context":{"cluster":"remote","user":"none"}}],
"users":[{"name":"none","user":{"token":"none"}}]}`
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
