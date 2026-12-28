package web

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/api"
)

// A page of chosen kinds: read by the functions of their headings' pages, and
// nothing else asked of the cluster.

func TestOnlyTheKindsAskedForAreReadAndGivenAFigure(t *testing.T) {
	objects := &fakeObjects{}
	s, _, _ := occupancyServer(t, false, objects, []string{"default"}, nil)
	figures, fail := apiReads{s: s}.KindFigures(context.Background(), "prod", []string{"ingresses", "secrets", "nosuchkind"}, nil)
	if fail != nil {
		t.Fatalf("KindFigures: %+v", fail)
	}
	if len(figures.Kinds) != 2 {
		t.Errorf("%d figures; want the Ingresses and the Secrets: %v", len(figures.Kinds), figures.Kinds)
	}
	services := false
	for _, one := range objects.requests() {
		services = services || strings.Contains(one.URL.Path, "/services")
		for _, other := range []string{"/pods", "/deployments", "/configmaps", "/endpointslices", "/customresourcedefinitions"} {
			if strings.Contains(one.URL.Path, other) {
				t.Errorf("%s was asked for, for no kind chosen", one.URL.Path)
			}
		}
	}
	if !services {
		t.Errorf("the Services were not read, and an Ingress's verdict needs them")
	}
}

// The lists a verdict needs are kinds of the same heading: one that is not would
// never be read with it.
func TestWhatAVerdictNeedsIsUnderTheSameHeading(t *testing.T) {
	s := projectServer(t, apiServer{})
	heading := map[string]string{}
	for key, kinds := range (apiReads{s: s}).headingKinds(context.Background(), "prod") {
		for _, kind := range kinds {
			heading[kind.Slug] = key
		}
	}
	for slug, needs := range verdictNeeds {
		for _, need := range needs {
			if heading[slug] == "" || heading[slug] != heading[need] {
				t.Errorf("%s is under %q, and %s it needs under %q", slug, heading[slug], need, heading[need])
			}
		}
	}
}

func TestAChosenKindThePersonMayNotListIsRefusedAndNeverZero(t *testing.T) {
	s, _, _ := occupancyServer(t, true, &fakeObjects{}, []string{"default"}, consoleAllowed(func(q accesstest.Question) (bool, error) {
		return q.Attributes.Resource == "configmaps", nil
	}))
	figures, fail := apiReads{s: s}.KindFigures(asAlice(), "prod", []string{"secrets", "configmaps"}, nil)
	if fail != nil {
		t.Fatalf("KindFigures: %+v", fail)
	}
	page := api.GroupPage{Kinds: figures.Kinds}
	if got := groupJSON(t, page, "secrets"); !strings.Contains(got, `"forbidden"`) || strings.Contains(got, `"total"`) {
		t.Errorf("secrets: %s; want a refusal and no figure", got)
	}
	if got := groupJSON(t, page, "configmaps"); !strings.Contains(got, `"total"`) {
		t.Errorf("configmaps: %s; want a figure", got)
	}
}

// A custom resource and a kind of the Cluster heading have a figure too.
func TestAChosenKindMayBeUnderAnyHeading(t *testing.T) {
	s := projectServer(t, customServer(nil))
	figures, fail := apiReads{s: s}.KindFigures(context.Background(), "prod", []string{"nodes", "kafkarebalances.kafka.strimzi.io"}, nil)
	if fail != nil {
		t.Fatalf("KindFigures: %+v", fail)
	}
	if _, ok := figures.Kinds["nodes"]; !ok {
		t.Error("the Nodes have no figure")
	}
	if _, ok := figures.Kinds["kafkarebalances.kafka.strimzi.io"]; !ok {
		t.Error("the custom resource has no figure")
	}
	if len(figures.Kinds) != 2 {
		t.Errorf("%d figures; want 2", len(figures.Kinds))
	}
}

// The lists a verdict needs are read for that verdict and for nothing else, and
// have no figure even when they are refused. What the tile then says is tested
// where it is judged (internal/overview).
func TestAListAVerdictNeedsIsReadForItOnly(t *testing.T) {
	figures := func(refused string, slugs ...string) (map[string]api.Value[api.GroupKind], []string) {
		t.Helper()
		objects := &fakeObjects{}
		s, _, _ := occupancyServer(t, true, objects, []string{"default"}, consoleAllowed(func(q accesstest.Question) (bool, error) {
			return q.Attributes.Resource != refused, nil
		}))
		read, fail := apiReads{s: s}.KindFigures(asAlice(), "prod", slugs, nil)
		if fail != nil {
			t.Fatalf("KindFigures: %+v", fail)
		}
		var asked []string
		for _, one := range objects.requests() {
			asked = append(asked, one.URL.Path[strings.LastIndex(one.URL.Path, "/")+1:])
		}
		return read.Kinds, asked
	}
	for slug, needs := range verdictNeeds {
		if _, asked := figures("", "secrets"); slices.ContainsFunc(needs, func(need string) bool { return slices.Contains(asked, need) }) {
			t.Errorf("%v were read, and %s was not chosen", needs, slug)
		}
		for _, need := range needs {
			if _, asked := figures("", slug); !slices.Contains(asked, need) {
				t.Errorf("%s was not read with %s: %v", need, slug, asked)
			}
			kinds, _ := figures(need, slug)
			if _, tile := kinds[need]; tile || len(kinds) != 1 {
				t.Errorf("%s refused: figures of %v; want %s only", need, kinds, slug)
			}
		}
	}
}

// The namespaces chosen hold for every kind, whichever heading reads it.
func TestTheFiguresAreThoseOfTheNamespaceChosen(t *testing.T) {
	objects := &fakeObjects{count: map[string]int{"/api/v1/namespaces/shop/secrets": 1}}
	s, _, _ := occupancyServer(t, false, objects, []string{"default", "shop"}, nil)
	figures, fail := apiReads{s: s}.KindFigures(context.Background(), "prod", []string{"secrets", "ingresses"}, []string{"shop"})
	if fail != nil {
		t.Fatalf("KindFigures: %+v", fail)
	}
	if got := groupJSON(t, api.GroupPage{Kinds: figures.Kinds}, "secrets"); !strings.Contains(got, `"total":1`) {
		t.Errorf("secrets: %s; want the one in shop", got)
	}
	asked := objects.pathsAsked()
	for _, kind := range []string{"secrets", "ingresses", "services"} {
		found := false
		for _, path := range asked {
			if !strings.HasSuffix(path, "/"+kind) {
				continue
			}
			found = true
			if !strings.Contains(path, "/namespaces/shop/") {
				t.Errorf("%s was asked for, and only shop was chosen", path)
			}
		}
		if !found {
			t.Errorf("no %s were asked for: %v", kind, asked)
		}
	}
}

func TestTheFiguresSayWhenTheyHoldOnlyWhatThePersonMayList(t *testing.T) {
	for _, tc := range []struct {
		may  func(accesstest.Question) (bool, error)
		want string
	}{
		{func(accesstest.Question) (bool, error) { return true, nil }, ""},
		{func(q accesstest.Question) (bool, error) { return q.Attributes.Namespace == "shop", nil }, groupAccessNote(access.Visible{Narrowed: true})},
	} {
		s, _, _ := occupancyServer(t, true, &fakeObjects{}, []string{"default", "shop"}, consoleAllowed(tc.may))
		figures, fail := apiReads{s: s}.KindFigures(asAlice(), "prod", []string{"secrets", "replicasets"}, nil)
		if fail != nil {
			t.Fatalf("KindFigures: %+v", fail)
		}
		if figures.AccessNote != tc.want {
			t.Errorf("access note %q; want %q", figures.AccessNote, tc.want)
		}
	}
}

// Definitions that may not be listed leave a custom resource refused, and the
// other kinds as they are.
func TestACustomResourceWhoseDefinitionIsRefusedIsRefused(t *testing.T) {
	const slug = "kafkarebalances.kafka.strimzi.io"
	objects := &fakeObjects{status: map[string]int{"/apis/apiextensions.k8s.io/v1/customresourcedefinitions": http.StatusForbidden}}
	s, _, _ := occupancyServer(t, false, objects, []string{"default"}, nil)
	figures, fail := apiReads{s: s}.KindFigures(context.Background(), "prod", []string{"secrets", slug}, nil)
	if fail != nil {
		t.Fatalf("KindFigures: %+v", fail)
	}
	page := api.GroupPage{Kinds: figures.Kinds}
	if got := groupJSON(t, page, slug); !strings.Contains(got, `"state":"forbidden"`) {
		t.Errorf("%s: %s; want it refused", slug, got)
	}
	if got := groupJSON(t, page, "secrets"); !strings.Contains(got, `"total":0`) {
		t.Errorf("secrets: %s; want their figure", got)
	}
}

// A claim that names its volume is judged by that volume.
func TestTheFigureOfTheClaimsReadsTheVolumesTheyName(t *testing.T) {
	objects := &fakeObjects{}
	s, _, _ := occupancyServer(t, false, objects, []string{"default"}, nil)
	figures, fail := apiReads{s: s}.KindFigures(context.Background(), "prod", []string{"persistentvolumeclaims"}, nil)
	if fail != nil {
		t.Fatalf("KindFigures: %+v", fail)
	}
	if len(figures.Kinds) != 1 {
		t.Errorf("figures of %v; want the claims alone", figures.Kinds)
	}
	asked := objects.pathsAsked()
	for _, kind := range []string{"/persistentvolumes", "/storageclasses"} {
		if !slices.ContainsFunc(asked, func(path string) bool { return strings.HasSuffix(path, kind) }) {
			t.Errorf("%s was not read: %v", kind, asked)
		}
	}
}
