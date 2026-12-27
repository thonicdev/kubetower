package actions

import (
	"context"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func stoppedAt(object *unstructured.Unstructured, replicas int64, kept string) *unstructured.Unstructured {
	object.Object["spec"].(map[string]any)["replicas"] = replicas
	object.SetAnnotations(map[string]string{StoppedAnnotation: kept})
	return object
}

// The count is offered on an object at zero that keeps one a Scale would take,
// and on nothing else.
func TestAStoppedObjectOffersTheCountItRan(t *testing.T) {
	for name, c := range map[string]struct {
		replicas int64
		kept     string
		want     int64 // 0 is nothing offered
	}{
		"stopped at three":      {0, "3", 3},
		"scaled up again since": {2, "3", 0},
		"at zero before too":    {0, "0", 0},
		"not a count":           {0, "false", 0},
		"negative":              {0, "-3", 0},
		"past the ceiling":      {0, "1001", 0},
		"empty":                 {0, "", 0},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nil, stoppedAt(deployment("prod", "api"), c.replicas, c.kept))
			recap, err := h.runner.Preview(context.Background(), Request{Target: target("deployments", "prod", "api"), Verb: Scale})
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case c.want == 0 && recap.Stopped != nil:
				t.Errorf("offered %d, want nothing", *recap.Stopped)
			case c.want != 0 && (recap.Stopped == nil || *recap.Stopped != c.want):
				t.Errorf("offered %v, want %d", recap.Stopped, c.want)
			}
		})
	}
}

// A StatefulSet was stopped as a Deployment was, and is offered its count too.
func TestAStoppedStatefulSetOffersTheCountItRan(t *testing.T) {
	set := stoppedAt(deployment("prod", "ledger-db"), 0, "3")
	set.SetKind("StatefulSet")
	h := newHarness(t, nil, set)
	recap, err := h.runner.Preview(context.Background(), Request{Target: target("statefulsets", "prod", "ledger-db"), Verb: Scale})
	if err != nil {
		t.Fatal(err)
	}
	if recap.Stopped == nil || *recap.Stopped != 3 {
		t.Errorf("offered %v, want 3", recap.Stopped)
	}
}

// Kubernetes copies a Deployment's annotations to its ReplicaSets and does not
// take them back: an old revision at zero keeps the count long after its
// Deployment was started again, and one click would run that revision.
func TestAReplicaSetIsNeverOfferedACount(t *testing.T) {
	old := stoppedAt(deployment("prod", "api-7d9f8b6c4"), 0, "3")
	old.SetKind("ReplicaSet")
	h := newHarness(t, nil, old)
	recap, err := h.runner.Preview(context.Background(), Request{Target: target("replicasets", "prod", "api-7d9f8b6c4"), Verb: Scale})
	if err != nil {
		t.Fatal(err)
	}
	if recap.Stopped != nil {
		t.Errorf("offered %d on a ReplicaSet, want nothing", *recap.Stopped)
	}
}

// Starting the object again removes the kept value in the same patch; scaling
// to zero, suspending, or acting on an object that keeps nothing leaves the
// metadata alone.
func TestStartingAgainRemovesTheKeptValue(t *testing.T) {
	three, zero := int64(3), int64(0)
	kept := cronJob("prod", "billing")
	kept.SetAnnotations(map[string]string{StoppedAnnotation: "false"})
	for name, c := range map[string]struct {
		object   *unstructured.Unstructured
		kind     string
		verb     Verb
		replicas *int64
		want     string
	}{
		"scaled up": {stoppedAt(deployment("prod", "api"), 0, "3"), "deployments", Scale, &three,
			`{"metadata":{"annotations":{"kubetower.dev/stopped-replicas":null}},"spec":{"replicas":3}}`},
		"scaled to zero": {stoppedAt(deployment("prod", "api"), 2, "3"), "deployments", Scale, &zero,
			`{"spec":{"replicas":0}}`},
		"nothing kept": {deployment("prod", "api"), "deployments", Scale, &three,
			`{"spec":{"replicas":3}}`},
		"resumed": {kept.DeepCopy(), "cronjobs", Resume, nil,
			`{"metadata":{"annotations":{"kubetower.dev/stopped-replicas":null}},"spec":{"suspend":false}}`},
		"suspended": {kept.DeepCopy(), "cronjobs", Suspend, nil,
			`{"spec":{"suspend":true}}`},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nil, c.object)
			if _, err := h.runner.Run(context.Background(), Request{
				Target: target(c.kind, "prod", c.object.GetName()), Verb: c.verb, Replicas: c.replicas, Confirm: ConfirmToken,
			}); err != nil {
				t.Fatal(err)
			}
			// The dry run and the write carry the same body.
			writes := h.writes()
			if len(writes) != 2 || writes[0].Body != c.want || writes[1].Body != c.want {
				t.Errorf("sent %+v, want twice %s", writes, c.want)
			}
		})
	}
}

// The plan says the kept value goes with the change, where the act removes it.
func TestThePlanSaysTheKeptValueGoes(t *testing.T) {
	three, zero := int64(3), int64(0)
	kept := cronJob("prod", "billing")
	kept.SetAnnotations(map[string]string{StoppedAnnotation: "false"})
	for name, c := range map[string]struct {
		object   *unstructured.Unstructured
		kind     string
		verb     Verb
		replicas *int64
		want     string
	}{
		"a scale, no count yet": {stoppedAt(deployment("prod", "api"), 0, "3"), "deployments", Scale, nil,
			"Above 0, also removes the annotation kubetower.dev/stopped-replicas."},
		"a scale up": {stoppedAt(deployment("prod", "api"), 0, "3"), "deployments", Scale, &three,
			"Also removes the annotation kubetower.dev/stopped-replicas."},
		"a scale to zero": {stoppedAt(deployment("prod", "api"), 2, "3"), "deployments", Scale, &zero, ""},
		"nothing kept":    {deployment("prod", "api"), "deployments", Scale, &three, ""},
		"a resume": {kept.DeepCopy(), "cronjobs", Resume, nil,
			"Also removes the annotation kubetower.dev/stopped-replicas."},
		"a suspend": {kept.DeepCopy(), "cronjobs", Suspend, nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t, nil, c.object)
			recap, err := h.runner.Preview(context.Background(), Request{
				Target: target(c.kind, "prod", c.object.GetName()), Verb: c.verb, Replicas: c.replicas,
			})
			if err != nil {
				t.Fatal(err)
			}
			if recap.Note != c.want {
				t.Errorf("the note is %q, want %q", recap.Note, c.want)
			}
		})
	}
}
