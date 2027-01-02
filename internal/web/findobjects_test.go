package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/identity"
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
	// arrived, when set, is called while a list is being answered.
	arrived func()
}

// read is how many resources were listed so far, other than the namespaces.
func (f *namesServer) read() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	seen := map[string]bool{}
	for _, one := range f.asked {
		if one != "namespaces" {
			seen[one] = true
		}
	}
	return len(seen)
}

func (f *namesServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	resource := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	f.mu.Lock()
	f.accepts = append(f.accepts, r.Header.Get("Accept"))
	f.asked = append(f.asked, resource)
	f.mu.Unlock()
	if f.arrived != nil {
		f.arrived()
	}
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
	kind := `"kind":"PartialObjectMetadataList","apiVersion":"meta.k8s.io/v1"`
	if resource == "namespaces" && r.Header.Get("Accept") != resources.MetadataOnly {
		// The console's own list of them, read whole.
		kind = `"kind":"NamespaceList","apiVersion":"v1"`
	}
	_, _ = fmt.Fprintf(w, `{%s,"metadata":{"continue":%q},"items":[%s]}`, kind,
		next, strings.Join(items, ","))
}

func findServer(t *testing.T, inCluster bool, objects *namesServer, decide func(accesstest.Question) (bool, error)) apiClusters {
	t.Helper()
	c, _ := findServerAt(t, inCluster, objects, decide)
	return c
}

// findServerAt is findServer, and its kubeconfig's path.
func findServerAt(t *testing.T, inCluster bool, objects *namesServer, decide func(accesstest.Question) (bool, error)) (apiClusters, string) {
	t.Helper()
	remote := httptest.NewServer(objects)
	t.Cleanup(remote.Close)
	path := kubeconfigTo(t, remote.URL)
	manager, err := cluster.NewManager(path)
	if err != nil {
		t.Fatal(err)
	}
	reviews := &accesstest.Reviews{Answer: decide}
	s, err := New(Options{Clusters: manager, InCluster: inCluster,
		Access: access.New(access.Options{Reviews: reviews.For, InCluster: inCluster})})
	if err != nil {
		t.Fatal(err)
	}
	return apiClusters{s}, path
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

// A review that could not be made keeps a namespace's objects back. The kind is
// said, without a word of what was kept back, and what was read is answered.
func TestASearchSaysAReviewItCouldNotMake(t *testing.T) {
	objects := &namesServer{objects: map[string][]string{
		"pods":     {"pay/ledger-mine", "shop/ledger-shop"},
		"services": {"pay/ledger-svc"},
	}}
	c := findServer(t, true, objects, consoleAllowed(func(q accesstest.Question) (bool, error) {
		if q.Attributes.Namespace == "shop" {
			return false, errors.New("the authorizer did not answer")
		}
		return q.Attributes.Namespace == "pay", nil
	}))
	found, fail := c.FindObjects(asAlice(), "prod", "ledger")
	if fail != nil {
		t.Fatalf("%+v", fail)
	}
	if got := namesOf(found); got != "services:pay/ledger-svc pods:pay/ledger-mine" && got != "pods:pay/ledger-mine services:pay/ledger-svc" {
		t.Errorf("found %q; want what could be reviewed", got)
	}
	said := false
	for _, one := range found.NotRead {
		if strings.Contains(fmt.Sprintf("%+v", one), "shop") {
			t.Errorf("the kind not read whole names what was kept back: %+v", one)
		}
		if one.Kind == "pods" {
			said = one.Partial && one.State == api.StateUnreadable && one.Reason.Code == api.CodeAccessUnreviewable
		}
		if one.Kind == "services" {
			t.Errorf("services were read whole and are said not to be: %+v", one)
		}
	}
	if !said {
		t.Errorf("not read: %+v; want pods, in part", found.NotRead)
	}
}

// A kind the person may list in no namespace is refused, as Nodes is, and not
// searched in vain; one they may list where none is, is searched.
func TestASearchSaysAKindThePersonMayListNowhere(t *testing.T) {
	objects := &namesServer{objects: map[string][]string{
		"namespaces": {"/pay", "/vault"},
		"pods":       {"vault/ledger-hidden"},
		"services":   {"vault/ledger-hidden"},
	}}
	// Slow enough that a question asked beside the reads would come before the
	// last of them.
	objects.arrived = func() { time.Sleep(20 * time.Millisecond) }
	var early atomic.Bool
	c := findServer(t, true, objects, consoleAllowed(func(q accesstest.Question) (bool, error) {
		if q.Attributes.Namespace == "pay" && q.Attributes.Resource == "pods" && objects.read() < len(findKinds)-2 {
			// Every kind but the two cluster-scoped ones, which are refused.
			early.Store(true)
		}
		return q.Attributes.Namespace == "pay" && q.Attributes.Resource != "pods", nil
	}))
	found, fail := c.FindObjects(asAlice(), "prod", "ledger")
	if fail != nil {
		t.Fatalf("%+v", fail)
	}
	if len(found.Items) != 0 || found.More {
		t.Errorf("found %+v, more %v; want nothing", found.Items, found.More)
	}
	if early.Load() {
		t.Error("whether pods may be listed anywhere was asked while kinds were still being read")
	}
	states := map[string]api.State{}
	for _, one := range found.NotRead {
		states[one.Kind] = one.State
		if strings.Contains(fmt.Sprintf("%+v", one), "vault") {
			t.Errorf("a refusal names a namespace: %+v", one)
		}
	}
	if states["pods"] != api.StateForbidden {
		t.Errorf("not read: %+v; want pods refused", found.NotRead)
	}
	if _, ok := states["services"]; ok {
		t.Errorf("not read: %+v; services may be listed in pay", found.NotRead)
	}
}

// Asking where a person may list costs a review per namespace. It has a second,
// whatever the namespaces and however slow the reviews.
func TestASearchDoesNotWaitLongForWhatIsRefusedEverywhere(t *testing.T) {
	var everywhere []string
	for i := range 80 {
		everywhere = append(everywhere, fmt.Sprintf("/ns-%02d", i))
	}
	c := findServer(t, true, &namesServer{objects: map[string][]string{"namespaces": everywhere}},
		consoleAllowed(func(q accesstest.Question) (bool, error) {
			if q.Attributes.Namespace != "" {
				time.Sleep(100 * time.Millisecond)
			}
			return false, nil
		}))
	start := time.Now()
	if _, fail := c.FindObjects(asAlice(), "prod", "ledger"); fail != nil {
		t.Fatalf("%+v", fail)
	}
	if took := time.Since(start); took > 4*time.Second {
		t.Errorf("the search took %s", took)
	}
}

// Every kind short of a namespace is still a search that found things.
func TestASearchWithNoKindReadWholeKeepsItsMatches(t *testing.T) {
	objects := &namesServer{objects: map[string][]string{}}
	for _, kind := range findKinds {
		objects.objects[kind] = []string{"pay/ledger-mine", "shop/ledger-shop"}
	}
	found, fail := findServer(t, true, objects, consoleAllowed(func(q accesstest.Question) (bool, error) {
		if q.Attributes.Namespace == "shop" {
			return false, errors.New("the authorizer did not answer")
		}
		return q.Attributes.Namespace == "pay", nil
	})).FindObjects(asAlice(), "prod", "ledger")
	if fail != nil {
		t.Fatalf("%+v, want the matches that were read", fail)
	}
	if len(found.NotRead) != len(findKinds) || len(found.Items) != len(findKinds)-2 {
		t.Errorf("%d items and %d kinds not read whole; want %d and all %d",
			len(found.Items), len(found.NotRead), len(findKinds)-2, len(findKinds))
	}
}

func TestASearchReadsAFewKindsAtATime(t *testing.T) {
	var now, most atomic.Int32
	objects := &namesServer{arrived: func() {
		n := now.Add(1)
		for old := most.Load(); n > old && !most.CompareAndSwap(old, n); old = most.Load() {
		}
		time.Sleep(50 * time.Millisecond)
		now.Add(-1)
	}}
	if _, fail := findServer(t, false, objects, nil).FindObjects(context.Background(), "prod", "ledger"); fail != nil {
		t.Fatalf("%+v", fail)
	}
	if got := most.Load(); got < 2 || got > 4 {
		t.Errorf("%d kinds were read at once, want several and at most 4", got)
	}
}

// The next letter reads nothing again, another person reads for themselves, and
// a disconnected cluster is read again.
func TestTheNextLetterReadsNothingAgain(t *testing.T) {
	objects := &namesServer{objects: map[string][]string{"deployments": {"pay/ledger-api", "shop/ledger-web"}}}
	c := findServer(t, true, objects, consoleAllowed(func(accesstest.Question) (bool, error) { return true, nil }))
	asked := func() int {
		objects.mu.Lock()
		defer objects.mu.Unlock()
		return len(objects.asked)
	}
	find := func(ctx context.Context, name string) string {
		t.Helper()
		found, fail := c.FindObjects(ctx, "prod", name)
		if fail != nil {
			t.Fatalf("%+v", fail)
		}
		return namesOf(found)
	}
	const both = "deployments:pay/ledger-api deployments:shop/ledger-web"
	if got := find(asAlice(), "le"); got != both {
		t.Fatal(got)
	}
	first := asked()
	if got := find(asAlice(), "ledger-w"); got != "deployments:shop/ledger-web" || asked() != first {
		t.Errorf("%q after %d requests, want the same %d", got, asked(), first)
	}
	bob := identity.With(context.Background(), identity.Who{Name: "bob", Method: identity.SSO})
	if got := find(bob, "le"); got != both || asked() != 2*first {
		t.Errorf("%q after %d requests, want Bob's own %d more", got, asked(), first)
	}
	c.s.forgetCluster("prod")
	if got := find(asAlice(), "le"); got != both || asked() != 3*first {
		t.Errorf("%q after %d requests, want %d: the cluster was disconnected", got, asked(), 3*first)
	}
}

// pointAt rewrites c's kubeconfig so that its context names another server.
func pointAt(t *testing.T, c apiClusters, path, server string) {
	t.Helper()
	client, err := c.s.clusters.Client("prod")
	if err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(old), client.Config.Host, server, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
}

// namesIn is a server with one object of each kind, named after the kind.
func namesIn(namespace string) *namesServer {
	f := &namesServer{objects: map[string][]string{}}
	for _, kind := range findKinds {
		f.objects[kind] = []string{namespace + "/" + kind}
	}
	return f
}

// The names kept are the server's that answered them, not the context's: once
// the kubeconfig names another one, they answer nothing.
func TestAnEditedKubeconfigIsSearchedAgain(t *testing.T) {
	next := httptest.NewServer(namesIn("new"))
	t.Cleanup(next.Close)
	c, path := findServerAt(t, false, namesIn("old"), nil)
	if found, fail := c.FindObjects(context.Background(), "prod", "deployments"); fail != nil || namesOf(found) != "deployments:old/deployments" {
		t.Fatalf("%q, %+v", namesOf(found), fail)
	}
	pointAt(t, c, path, next.URL)
	if changed, err := c.s.clusters.ReloadIfChanged(); !changed || err != nil {
		t.Fatalf("changed %v, %v", changed, err)
	}
	if found, fail := c.FindObjects(context.Background(), "prod", "deployments"); fail != nil || namesOf(found) != "deployments:new/deployments" {
		t.Errorf("%q, %+v; want the new server's", namesOf(found), fail)
	}
}

// Connected again in the middle of a search, to another server: the search
// reads nothing more of the old one and says why, and the next has the new one's
// names alone.
func TestASearchStopsWhereItsClusterIsConnectedAgain(t *testing.T) {
	next := httptest.NewServer(namesIn("new"))
	t.Cleanup(next.Close)
	old := namesIn("old")
	arrived, release := make(chan struct{}, 2*len(findKinds)), make(chan struct{})
	old.arrived = func() { arrived <- struct{}{}; <-release }
	c, path := findServerAt(t, false, old, nil)
	ended := make(chan *api.Failure)
	go func() {
		_, fail := c.FindObjects(context.Background(), "prod", "s")
		ended <- fail
	}()
	for range findInFlight {
		<-arrived
	}
	pointAt(t, c, path, next.URL)
	if err := c.s.clusters.Connect("prod"); err != nil {
		t.Fatal(err)
	}
	fail := <-ended
	close(release)
	if fail == nil || fail.Reason.Code != api.CodeUnclassified || fail.Reason.Message != errConnectionChanged.Error() {
		t.Errorf("%+v, want the change of connection and not a cluster that does not answer", fail)
	}
	found, fail := c.FindObjects(context.Background(), "prod", "s")
	if fail != nil || len(found.Items) != len(findKinds) || strings.Contains(namesOf(found), "old/") {
		t.Errorf("%q, %+v; want the %d of the new server", namesOf(found), fail, len(findKinds))
	}
	if n := len(arrived); n != 0 {
		t.Errorf("%d more lists were asked of the old server", n)
	}
}

// What the search had already found was the old server's too: none of it is
// shown beside the kinds it did not read.
func TestASearchShowsNothingOfTheConnectionBefore(t *testing.T) {
	next := httptest.NewServer(namesIn("new"))
	t.Cleanup(next.Close)
	old := namesIn("old")
	var lists atomic.Int32
	arrived, release := make(chan struct{}, 2*len(findKinds)), make(chan struct{})
	old.arrived = func() {
		if lists.Add(1) > 1 {
			arrived <- struct{}{}
			<-release
		}
	}
	c, path := findServerAt(t, false, old, nil)
	type answer struct {
		found api.Found
		fail  *api.Failure
	}
	ended := make(chan answer)
	go func() {
		found, fail := c.FindObjects(context.Background(), "prod", "s")
		ended <- answer{found, fail}
	}()
	// As many again as at once: the first one was read whole.
	for range findInFlight {
		<-arrived
	}
	pointAt(t, c, path, next.URL)
	if err := c.s.clusters.Connect("prod"); err != nil {
		t.Fatal(err)
	}
	got := <-ended
	close(release)
	if got.fail == nil || got.fail.Reason.Message != errConnectionChanged.Error() || len(got.found.Items) != 0 {
		t.Errorf("%q, %+v; want nothing of the old server, and why", namesOf(got.found), got.fail)
	}
}

// A search that has ended starts no kind it had not begun: what it was reading
// is read on for the next one, which adds no more than the four at a time.
func TestAnEndedSearchReadsNoOtherKind(t *testing.T) {
	var now, most atomic.Int32
	release := make(chan struct{})
	objects := namesIn("pay")
	objects.arrived = func() {
		n := now.Add(1)
		for old := most.Load(); n > old && !most.CompareAndSwap(old, n); old = most.Load() {
		}
		<-release
		time.Sleep(10 * time.Millisecond)
		now.Add(-1)
	}
	c := findServer(t, false, objects, nil)
	for range 3 {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		_, _ = c.FindObjects(ctx, "prod", "s")
		cancel()
	}
	time.Sleep(100 * time.Millisecond)
	if n := objects.read(); n != findInFlight {
		t.Errorf("%d kinds were asked for by searches that ended on the first %d", n, findInFlight)
	}
	close(release)
	found, fail := c.FindObjects(context.Background(), "prod", "s")
	if fail != nil || len(found.Items) != len(findKinds) {
		t.Errorf("%d items, %+v; want %d", len(found.Items), fail, len(findKinds))
	}
	objects.mu.Lock()
	defer objects.mu.Unlock()
	if len(objects.asked) != len(findKinds) || most.Load() > findInFlight {
		t.Errorf("%d lists, %d at once; want %d, and %d at most", len(objects.asked), most.Load(), len(findKinds), findInFlight)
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
