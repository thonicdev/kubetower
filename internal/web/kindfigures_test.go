package web

import (
	"context"
	"slices"
	"strings"
	"testing"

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
	if got := groupJSON(t, api.GroupPage{Kinds: figures.Kinds}, "kafkarebalances.kafka.strimzi.io"); !strings.Contains(got, "not established") {
		t.Errorf("the custom resource: %s; want its definition said not established", got)
	}
	if len(figures.Kinds) != 2 {
		t.Errorf("%d figures; want 2", len(figures.Kinds))
	}
}

// The lists a verdict needs are read for that verdict and for nothing else, and
// one that is refused is said on the tile, not taken for an empty one.
func TestAListAVerdictNeedsIsReadForItOnlyAndSaidWhenRefused(t *testing.T) {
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
			if slug == "persistentvolumeclaims" {
				// Said where a claim is pending, and there is none here.
				continue
			}
			if got := groupJSON(t, api.GroupPage{Kinds: kinds}, slug); !strings.Contains(got, `"unread":"`) {
				t.Errorf("%s refused: %s is %s; want it said", need, slug, got)
			}
		}
	}
}
