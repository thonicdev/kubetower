package web

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/api"
)

// The pages of the Custom Resources heading and of its API groups.

// crdIn is crdJSON with a status, and metadata of its own where given.
func crdIn(group, kind, plural, metadata, status string) string {
	out := crdJSON(group, "v1", kind, plural, "Namespaced")
	out = strings.Replace(out, `"},"spec"`, `"`+metadata+`},"spec"`, 1)
	return strings.TrimSuffix(out, "}") + `,"status":{"conditions":[` + status + `]}}`
}

const established = `{"type":"NamesAccepted","status":"True","reason":"NoConflicts"},{"type":"Established","status":"True","reason":"InitialNamesAccepted"}`

func customServer(lists *atomic.Int32) apiServer {
	return apiServer{definitionLists: lists, definitions: []string{
		crdIn("cert-manager.io", "Certificate", "certificates", "", established),
		crdIn("cert-manager.io", "Issuer", "issuers", "", ""),
		// Served all the same: only a short name it asks for is another's.
		crdIn("keda.sh", "ScaledJob", "scaledjobs", "",
			`{"type":"NamesAccepted","status":"False","reason":"ShortNamesConflict","lastTransitionTime":"2026-01-01T00:00:00Z"},{"type":"Established","status":"True"}`),
		crdIn("kafka.strimzi.io", "KafkaRebalance", "kafkarebalances", "",
			`{"type":"Established","status":"False","reason":"NotAccepted"},{"type":"NamesAccepted","status":"False","reason":"KindConflict","lastTransitionTime":"2026-01-01T00:00:00Z"}`),
		// Its names are its own, and it is not served for all that.
		crdIn("example.com", "Gadget", "gadgets", "",
			`{"type":"NamesAccepted","status":"True"},{"type":"Established","status":"False","reason":"Installing","lastTransitionTime":"2026-01-01T00:00:00Z"}`),
		crdIn("example.com", "Widget", "widgets", `,"deletionTimestamp":"2026-01-02T00:00:00Z","finalizers":["x"]`, established),
	}}
}

func troubleOf(t *testing.T, page api.GroupPage) map[string]string {
	t.Helper()
	raw, err := json.Marshal(page.Trouble)
	if err != nil {
		t.Fatal(err)
	}
	var trouble struct{ Items []api.TroubleEntry }
	if err := json.Unmarshal(raw, &trouble); err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, row := range trouble.Items {
		if row.Age == "" || !strings.Contains(row.Object.Href, "customresourcedefinitions.apiextensions.k8s.io") {
			t.Errorf("%s: age %q, opens %q; want its date and its definition", row.Object.Text, row.Age, row.Object.Href)
		}
		out[row.Object.Text] = row.Detail
	}
	return out
}

func TestTheCustomResourcesPageHasTheMenusGroupsAndListsTheDefinitionsOnce(t *testing.T) {
	lists := &atomic.Int32{}
	s := projectServer(t, customServer(lists))
	menu, fail := apiClusters{s}.NavGroup(context.Background(), "prod", navKey(customNavLabel))
	if fail != nil {
		t.Fatalf("NavGroup: %+v", fail)
	}
	page, fail := apiReads{s: s}.GroupPage(context.Background(), "prod", navKey(customNavLabel), nil)
	if fail != nil {
		t.Fatalf("GroupPage: %+v", fail)
	}
	if len(menu.Groups) != 5 || len(page.Kinds) != len(menu.Groups) {
		t.Errorf("%d groups on the page, %d in the menu; want 5", len(page.Kinds), len(menu.Groups))
	}
	for _, group := range menu.Groups {
		if _, ok := page.Kinds[group.Key]; !ok {
			t.Errorf("%s is in the menu and not on the page", group.Key)
		}
	}
	for group, want := range map[string]string{
		"cert-manager.io":  `"total":2`,
		"kafka.strimzi.io": `"word":"not established"`,
		"example.com":      `"word":"being deleted"`,
		"keda.sh":          `"word":"name conflict","tone":"warn"`,
	} {
		if got := groupJSON(t, page, group); !strings.Contains(got, want) {
			t.Errorf("%s: %s; want %s", group, got, want)
		}
	}
	rows := troubleOf(t, page)
	if len(rows) != 4 || rows["gadgets.example.com"] != "Established: Installing" || rows["scaledjobs.keda.sh"] != "NamesAccepted: ShortNamesConflict" || rows["kafkarebalances.kafka.strimzi.io"] != "NamesAccepted: KindConflict" || rows["widgets.example.com"] != "Deleting" {
		t.Errorf("rows: %v", rows)
	}
	if n := lists.Load(); n != 1 {
		t.Errorf("the definitions were listed %d times; want once for the menu and the page", n)
	}
}

func TestAnAPIGroupHasAPageOfItsKinds(t *testing.T) {
	s := projectServer(t, customServer(nil))
	page, fail := apiReads{s: s}.GroupPage(context.Background(), "prod", "cert-manager.io", nil)
	if fail != nil {
		t.Fatalf("GroupPage: %+v", fail)
	}
	if rows := troubleOf(t, page); len(page.Kinds) != 2 || len(rows) != 0 {
		t.Errorf("kinds %v, rows %v; want the group's two, and none of another group's", page.Kinds, rows)
	}
	page, _ = apiReads{s: s}.GroupPage(context.Background(), "prod", "kafka.strimzi.io", nil)
	if rows := troubleOf(t, page); len(rows) != 1 || rows["kafkarebalances.kafka.strimzi.io"] == "" {
		t.Errorf("rows: %v", rows)
	}
	if _, fail := (apiReads{s: s}).GroupPage(context.Background(), "prod", "nobody.example.com", nil); fail == nil || fail.State != api.StateAbsent {
		t.Errorf("a group the cluster does not have: %+v", fail)
	}
}

// The menu names the kinds; the state of a definition is for who may list them.
func TestTheStateOfADefinitionIsNotToldToWhoMayNotListThem(t *testing.T) {
	s := projectServer(t, customServer(nil))
	s.gate = (&accesstest.Reviews{Answer: consoleAllowed(func(q accesstest.Question) (bool, error) {
		return q.Attributes.Resource != "customresourcedefinitions", nil
	})}).Gate()
	for _, group := range []string{navKey(customNavLabel), "kafka.strimzi.io"} {
		page, fail := apiReads{s: s}.GroupPage(asAlice(), "prod", group, nil)
		if fail != nil {
			t.Fatalf("%s: %+v", group, fail)
		}
		if rows := troubleOf(t, page); len(page.Kinds) == 0 || len(rows) != 0 || !page.Partial {
			t.Errorf("%s: %d kinds, rows %v, partial %v; want the kinds, no state, and that it may hold more", group, len(page.Kinds), rows, page.Partial)
		}
		for slug := range page.Kinds {
			if got := groupJSON(t, page, slug); strings.Contains(got, "established") || strings.Contains(got, "deleted") {
				t.Errorf("%s: %s", slug, got)
			}
		}
	}
}
