package actions

import (
	"context"
	"testing"

	"github.com/thonicdev/kubetower/internal/edit"
)

// A Stop's write is one patch: the field, the kept value and the
// resourceVersion it was built on.
func TestAKeptValueGoesInTheSamePatchAsTheField(t *testing.T) {
	h := newHarness(t, nil, deployment("prod", "api"))
	zero := int64(0)
	if _, err := h.runner.Run(context.Background(), Request{
		Target: target("deployments", "prod", "api"), Verb: Scale, Replicas: &zero, Confirm: ConfirmToken,
		Kept: &Kept{Annotation: "kubetower.dev/stopped-replicas", Field: "spec.replicas", Value: "3", Set: "3"},
	}); err != nil {
		t.Fatalf("stop: %v", err)
	}
	writes := h.writes()
	want := `{"metadata":{"annotations":{"kubetower.dev/stopped-replicas":"3"},"resourceVersion":"12"},"spec":{"replicas":0}}`
	if len(writes) != 2 || writes[1].Body != want {
		t.Fatalf("the stop patch is %+v, want %s", writes, want)
	}
}

// A Start removes the annotation in the patch that puts the count back.
func TestAStartDropsTheKeptValueInItsPatch(t *testing.T) {
	stopped := deployment("prod", "api")
	stopped.Object["spec"].(map[string]any)["replicas"] = int64(0)
	stopped.SetAnnotations(map[string]string{"kubetower.dev/stopped-replicas": "3"})
	h := newHarness(t, nil, stopped)
	three := int64(3)
	if _, err := h.runner.Run(context.Background(), Request{
		Target: target("deployments", "prod", "api"), Verb: Scale, Replicas: &three, Confirm: ConfirmToken,
		Kept: &Kept{Annotation: "kubetower.dev/stopped-replicas", Field: "spec.replicas", Value: "0",
			Was: "3", Had: true, Drop: true},
	}); err != nil {
		t.Fatalf("start: %v", err)
	}
	writes := h.writes()
	want := `{"metadata":{"annotations":{"kubetower.dev/stopped-replicas":null},"resourceVersion":"12"},"spec":{"replicas":3}}`
	if len(writes) != 2 || writes[1].Body != want {
		t.Fatalf("the start patch is %+v, want %s", writes, want)
	}
}

// The typo guard is skipped for a Start only at the count its annotation
// holds: past the ceiling, the kept count goes back, and any other count is
// refused as typed, with nothing sent.
func TestAStartPastTheGuardWritesOnlyTheKeptCount(t *testing.T) {
	for name, c := range map[string]struct {
		was       string
		had, drop bool
		sent      bool
	}{
		"the kept count": {"1500", true, true, true},
		"another count":  {"3", true, true, false},
		// Not a Start: the annotation is left, or the plan read none.
		"the kept count, left in place": {"1500", true, false, false},
		"no annotation read":            {"1500", false, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			stopped := deployment("prod", "api")
			stopped.Object["spec"].(map[string]any)["replicas"] = int64(0)
			stopped.SetAnnotations(map[string]string{"kubetower.dev/stopped-replicas": c.was})
			h := newHarness(t, nil, stopped)
			many := int64(1500)
			_, err := h.runner.Run(context.Background(), Request{
				Target: target("deployments", "prod", "api"), Verb: Scale, Replicas: &many, Confirm: ConfirmToken,
				Kept: &Kept{Annotation: "kubetower.dev/stopped-replicas", Field: "spec.replicas", Value: "0",
					Was: c.was, Had: c.had, Drop: c.drop},
			})
			if c.sent != (err == nil) {
				t.Fatalf("a scale to 1500, %s: %v", name, err)
			}
			if !c.sent && len(h.writes()) != 0 {
				t.Errorf("a refused start sent %+v", h.writes())
			}
		})
	}
}

// An object that moved since the plan - its count, or its kept value - is
// refused as a conflict, and nothing is sent: a second Stop would otherwise
// keep the first one's zero.
func TestAKeptValueRefusesAnObjectThatMovedSinceThePlan(t *testing.T) {
	cases := map[string]Kept{
		"the count moved":     {Field: "spec.replicas", Value: "5", Set: "5"},
		"a value is kept now": {Field: "spec.replicas", Value: "3", Was: "", Had: false, Set: "3"},
	}
	for name, kept := range cases {
		t.Run(name, func(t *testing.T) {
			object := deployment("prod", "api")
			if name == "a value is kept now" {
				object.SetAnnotations(map[string]string{"kubetower.dev/stopped-replicas": "7"})
			}
			h := newHarness(t, nil, object)
			kept.Annotation = "kubetower.dev/stopped-replicas"
			zero := int64(0)
			_, err := h.runner.Run(context.Background(), Request{
				Target: target("deployments", "prod", "api"), Verb: Scale, Replicas: &zero, Confirm: ConfirmToken, Kept: &kept,
			})
			if out := refusal(t, err); out.Kind != edit.RefusedConflict {
				t.Fatalf("refused as %v (%s), want a conflict", out.Kind, out.Reason)
			}
			h.noWrites()
		})
	}
}

// Only Scale, Suspend and Resume carry a kept value.
func TestAKeptValueRidesOnlyTheVerbsThatStopAndStart(t *testing.T) {
	h := newHarness(t, nil, pod("prod", "api-1"))
	_, err := h.runner.Run(context.Background(), Request{
		Target: target("pods", "prod", "api-1"), Verb: Delete, Confirm: ConfirmToken,
		Kept: &Kept{Annotation: "kubetower.dev/stopped-replicas", Field: "spec.replicas", Value: "1", Set: "1"},
	})
	if out := refusal(t, err); out.Kind != edit.RefusedInput {
		t.Fatalf("refused as %v, want input", out.Kind)
	}
	h.noWrites()
}

// A CronJob's suspend reads with its default.
func TestKeptValueReadsTheFieldAsItIsInEffect(t *testing.T) {
	d := deployment("prod", "api")
	delete(d.Object["spec"].(map[string]any), "replicas")
	if got, _ := KeptValue("spec.replicas", d); got != "1" {
		t.Errorf("an unset replica count reads %q, want 1", got)
	}
	c := cronJob("prod", "billing")
	delete(c.Object["spec"].(map[string]any), "suspend")
	if got, _ := KeptValue("spec.suspend", c); got != "false" {
		t.Errorf("an unset suspend reads %q, want false", got)
	}
}

// A Start puts back a count the object held, past the typo guard a typed
// scale has; a typed one past it is still refused.
func TestAStartPutsBackACountPastTheTypoGuard(t *testing.T) {
	stopped := deployment("prod", "api")
	stopped.Object["spec"].(map[string]any)["replicas"] = int64(0)
	stopped.SetAnnotations(map[string]string{"kubetower.dev/stopped-replicas": "1500"})
	h := newHarness(t, nil, stopped)
	many := int64(1500)
	if _, err := h.runner.Run(context.Background(), Request{
		Target: target("deployments", "prod", "api"), Verb: Scale, Replicas: &many, Confirm: ConfirmToken,
		Kept: &Kept{Annotation: "kubetower.dev/stopped-replicas", Field: "spec.replicas", Value: "0",
			Was: "1500", Had: true, Drop: true},
	}); err != nil {
		t.Fatalf("start: %v", err)
	}
	_, err := h.runner.Run(context.Background(), Request{
		Target: target("deployments", "prod", "api"), Verb: Scale, Replicas: &many, Confirm: ConfirmToken,
	})
	if out := refusal(t, err); out.Kind != edit.RefusedInput {
		t.Fatalf("a typed 1500 refused as %v, want input", out.Kind)
	}
}
