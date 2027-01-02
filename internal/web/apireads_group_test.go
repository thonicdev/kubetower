package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/overview"
)

func groupJSON(t *testing.T, page api.GroupPage, slug string) string {
	t.Helper()
	kind, ok := page.Kinds[slug]
	if !ok {
		t.Fatalf("no answer for %s", slug)
	}
	raw, err := json.Marshal(kind)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// Refused, failed and empty are three answers, and none of them is another's.
func TestAGroupPageTellsRefusedFailedAndEmptyApart(t *testing.T) {
	objects := &fakeObjects{
		count:  map[string]int{"/apis/apps/v1/replicasets": 1},
		status: map[string]int{"/apis/apps/v1/daemonsets": http.StatusForbidden, "/apis/batch/v1/jobs": http.StatusInternalServerError},
	}
	s, _, _ := occupancyServer(t, false, objects, []string{"default"}, nil)
	page, fail := apiReads{s: s}.GroupPage(context.Background(), "prod", "workloads", nil)
	if fail != nil {
		t.Fatalf("GroupPage: %+v", fail)
	}
	for slug, want := range map[string]string{
		"daemonsets": `"state":"forbidden"`, "replicasets": `"total":1`, "replicationcontrollers": `"total":0,"more":false,"wrong":[]`,
	} {
		if got := groupJSON(t, page, slug); !strings.Contains(got, want) {
			t.Errorf("%s: %s; want %s", slug, got, want)
		}
	}
	if got := groupJSON(t, page, "jobs"); strings.Contains(got, `"total"`) || strings.Contains(got, "forbidden") {
		t.Errorf("jobs: %s; a failed list has no figure and is not a refusal", got)
	}
	for _, r := range objects.requests() {
		if strings.HasSuffix(r.URL.Path, "/replicasets") && !strings.Contains(r.Header.Get("Accept"), "PartialObjectMetadataList") {
			t.Errorf("replicasets were asked with %q; a count reads metadata only", r.Header.Get("Accept"))
		}
	}
}

// A person who may not list a kind is not answered from the console's list.
func TestAGroupPageIsReviewedForThePerson(t *testing.T) {
	objects := &fakeObjects{count: map[string]int{"/apis/apps/v1/replicasets": 1}}
	s, _, _ := occupancyServer(t, true, objects, []string{"default"}, consoleAllowed(func(accesstest.Question) (bool, error) { return false, nil }))
	for _, chosen := range [][]string{nil, {"default"}, {"default", "shop"}} {
		page, fail := apiReads{s: s}.GroupPage(asAlice(), "prod", "workloads", chosen)
		if fail != nil {
			t.Fatalf("GroupPage: %+v", fail)
		}
		for slug := range page.Kinds {
			if got := groupJSON(t, page, slug); strings.Contains(got, `"total"`) {
				t.Errorf("in %v, %s: %s; the person may list none", chosen, slug, got)
			}
		}
		// The API server here answers metadata only: a kind read whole is not refused, it fails.
		for _, slug := range []string{"replicasets", "replicationcontrollers"} {
			if got := groupJSON(t, page, slug); !strings.Contains(got, `"state":"forbidden"`) {
				t.Errorf("in %v, %s: %s; want it refused", chosen, slug, got)
			}
		}
		if !page.Partial {
			t.Errorf("in %v: nothing was read and the list is not partial", chosen)
		}
	}
}

func TestAGroupPageSaysItHoldsOnlyWhatThePersonMayList(t *testing.T) {
	objects := &fakeObjects{count: map[string]int{"/apis/apps/v1/namespaces/default/replicasets": 1}}
	s, _, _ := occupancyServer(t, true, objects, []string{"default", "shop"}, consoleAllowed(func(q accesstest.Question) (bool, error) {
		return q.Attributes.Namespace == "default", nil
	}))
	page, fail := apiReads{s: s}.GroupPage(asAlice(), "prod", "workloads", nil)
	if fail != nil {
		t.Fatalf("GroupPage: %+v", fail)
	}
	if got := groupJSON(t, page, "replicasets"); !strings.Contains(got, `"total":1`) {
		t.Errorf("replicasets: %s; one is in the namespace alice may list", got)
	}
	if page.AccessNote == "" || strings.Contains(page.AccessNote, "events") || strings.Contains(page.AccessNote, "node") {
		t.Errorf("access note %q; want one, about counts only", page.AccessNote)
	}
}

func TestAHeadingWithNoPageIsAbsentAndReadsNothing(t *testing.T) {
	objects := &fakeObjects{}
	s, _, _ := occupancyServer(t, false, objects, []string{"default"}, nil)
	_, fail := apiReads{s: s}.GroupPage(context.Background(), "prod", "cluster", nil)
	if fail == nil || fail.State != api.StateAbsent {
		t.Errorf("cluster: %s; want absent", fmt.Sprint(fail))
	}
	if n := len(objects.requests()); n != 0 {
		t.Errorf("%d requests for a heading with no page", n)
	}
}

// Every kind the menu draws under the heading is on its page, those discovery
// adds included: one left out would be a tile that was never read.
func TestAGroupPageHoldsEveryKindOfItsHeading(t *testing.T) {
	s := projectServer(t, apiServer{revisions: true, gatewayAPI: true})
	menu, _ := readMenu(t, s)
	for label, added := range map[string]string{
		"Workloads": "controllerrevisions.apps", "Network": "httproutes.gateway.networking.k8s.io",
		"Configuration": "horizontalpodautoscalers", "Access Control": "rolebindings",
	} {
		heading := menuHeading(menu, label)
		if heading == nil {
			t.Fatalf("no %s heading", label)
		}
		page, fail := apiReads{s: s}.GroupPage(context.Background(), "prod", heading.Key, nil)
		if fail != nil {
			t.Fatalf("GroupPage: %+v", fail)
		}
		found := false
		for _, item := range heading.Items {
			slug := item.Href[strings.LastIndex(item.Href, "/")+1:]
			found = found || slug == added
			if _, ok := page.Kinds[slug]; !ok {
				t.Errorf("%s is in the menu and not on the page", slug)
			}
		}
		if !found {
			t.Errorf("the menu has no %s: %+v", added, heading.Items)
		}
	}
}

// What a count and a review say about themselves reaches the answer.
func TestAGroupPageCarriesWhatItsReadingSays(t *testing.T) {
	bounded := groupPageOf("prod", overview.Group{Tiles: []overview.GroupTile{{Slug: "replicasets", Total: 500, More: true}}})
	if got := groupJSON(t, bounded, "replicasets"); !strings.Contains(got, `"total":500,"more":true`) || bounded.AccessNote != "" {
		t.Errorf("%s, note %q; want at least 500, and no note", got, bounded.AccessNote)
	}
	unread := groupPageOf("prod", overview.Group{Tiles: []overview.GroupTile{{Slug: "ingresses", Total: 3, Unread: "Services not read"}}})
	if got := groupJSON(t, unread, "ingresses"); !strings.Contains(got, `"unread":"Services not read"`) {
		t.Errorf("%s; want the list that was not read said", got)
	}
	for _, seen := range []access.Visible{{Narrowed: true}, {Unreviewed: true}} {
		if groupPageOf("prod", overview.Group{Access: seen}).AccessNote == "" {
			t.Errorf("%+v: the page does not say it", seen)
		}
	}
}

// Names kept since a reading that failed since cannot say "nowhere".
func TestAGroupPageRefusesNothingOnOldNamespaces(t *testing.T) {
	s, _, _ := occupancyServer(t, true, &fakeObjects{}, []string{"default"}, consoleAllowed(func(accesstest.Question) (bool, error) { return false, nil }))
	held := s.namespaces.held["prod"]
	held.failed = true
	s.namespaces.held["prod"] = held
	page, fail := apiReads{s: s}.GroupPage(asAlice(), "prod", "workloads", nil)
	if fail != nil {
		t.Fatalf("GroupPage: %+v", fail)
	}
	if got := groupJSON(t, page, "replicasets"); strings.Contains(got, `"forbidden"`) || strings.Contains(got, `"total"`) {
		t.Errorf("replicasets: %s; want neither a refusal nor a count", got)
	}
}

// The Network page reads its Services whole, to judge them: a page that only
// counts asks for their metadata.
func TestTheNetworkPageIsReadByItsOwnReading(t *testing.T) {
	objects := &fakeObjects{}
	s, _, _ := occupancyServer(t, false, objects, []string{"default"}, nil)
	if _, fail := (apiReads{s: s}).GroupPage(context.Background(), "prod", "network", nil); fail != nil {
		t.Fatalf("GroupPage: %+v", fail)
	}
	whole := map[string]bool{}
	for _, r := range objects.requests() {
		whole[r.URL.Path] = !strings.Contains(r.Header.Get("Accept"), "PartialObjectMetadataList")
	}
	for path, want := range map[string]bool{
		"/api/v1/services": true, "/apis/discovery.k8s.io/v1/endpointslices": true, "/apis/networking.k8s.io/v1/ingresses": true,
		"/apis/networking.k8s.io/v1/networkpolicies": false,
	} {
		if got, asked := whole[path]; !asked || got != want {
			t.Errorf("%s: asked %v, whole %v; want whole %v", path, asked, got, want)
		}
	}
}

// Each of these headings is answered by its own reading: what the page judges is
// read whole, and everything else as metadata.
func TestTheOtherHeadingsAreReadByTheirOwnReadings(t *testing.T) {
	const rbac = "/apis/rbac.authorization.k8s.io/v1/"
	for group, want := range map[string]map[string]bool{
		"configuration": {
			"/api/v1/resourcequotas": true, "/apis/autoscaling/v2/horizontalpodautoscalers": true, "/apis/policy/v1/poddisruptionbudgets": true,
			"/api/v1/secrets": false, "/api/v1/configmaps": false,
		},
		"storage": {
			"/api/v1/persistentvolumeclaims": true, "/api/v1/persistentvolumes": true, "/apis/storage.k8s.io/v1/storageclasses": true,
		},
		"access-control": {rbac + "rolebindings": true, rbac + "clusterrolebindings": true, rbac + "roles": false, "/api/v1/serviceaccounts": false},
	} {
		objects := &fakeObjects{}
		s, _, _ := occupancyServer(t, false, objects, []string{"default"}, nil)
		if _, fail := (apiReads{s: s}).GroupPage(context.Background(), "prod", group, nil); fail != nil {
			t.Fatalf("GroupPage %s: %+v", group, fail)
		}
		whole := map[string]bool{}
		for _, r := range objects.requests() {
			whole[r.URL.Path] = !strings.Contains(r.Header.Get("Accept"), "PartialObjectMetadataList")
		}
		for path, want := range want {
			if got, asked := whole[path]; !asked || got != want {
				t.Errorf("%s, %s: asked %v, whole %v; want whole %v", group, path, asked, got, want)
			}
		}
	}
}

// The console ships no HTTPRoutes: a row's object is under the kind's full name.
func TestTheRowOfAKindTheConsoleDoesNotShipOpensItsObject(t *testing.T) {
	const slug = "httproutes.gateway.networking.k8s.io"
	rows := troubleEntries("prod", []overview.Trouble{{Kind: "HTTPRoute", Slug: slug, Namespace: "media", Name: "upload"}})
	if got, want := rows[0].Object.Href, "/c/prod/"+slug+"?namespace=media&search=upload&open=upload"; got != want {
		t.Errorf("the row opens %q; want %q", got, want)
	}
}

// The page counts by the tone: a row that is no fault must say that it is not.
func TestARowThatIsNoFaultSaysSoByItsTone(t *testing.T) {
	rows := troubleEntries("prod", []overview.Trouble{{Kind: "Service", Name: "a", Class: overview.ClassBad}, {Kind: "Service", Name: "b", Class: overview.ClassMuted}})
	if rows[0].Tone != "bad" || rows[1].Tone != "muted" {
		t.Errorf("tones %q and %q; want bad and muted", rows[0].Tone, rows[1].Tone)
	}
}
