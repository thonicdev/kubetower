package apps

import (
	"math"
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func scalable(kind, name, value string, kept ...string) Scalable {
	s := Scalable{Kind: kind, Namespace: "games", Name: name, Value: value}
	if len(kept) > 0 {
		s.Kept, s.Has = kept[0], true
	}
	return s
}

func stepNamed(t *testing.T, steps []Step, name string) Step {
	t.Helper()
	for _, s := range steps {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no step %s among %+v", name, steps)
	return Step{}
}

// Stop: every count to zero and every CronJob suspended, keeping what each
// held - zero and suspended included, so Start puts back exactly that.
func TestStopKeepsWhatEachObjectHeld(t *testing.T) {
	steps := Plan(Stop, []Scalable{
		scalable(KindDeployment, "web", "3"),
		scalable(KindStatefulSet, "db", "0"),
		scalable(KindCronJob, "backup", "false"),
		scalable(KindCronJob, "report", "true"),
	}, nil)
	for name, want := range map[string]struct{ keep, after string }{
		"web": {"3", "0"}, "db": {"0", "0"}, "backup": {"false", WordSuspended}, "report": {"true", WordSuspended},
	} {
		s := stepNamed(t, steps, name)
		if !s.Act || s.Keep != want.keep || s.After != want.after {
			t.Errorf("%s: act %v keep %q after %q; want act, %q, %q", name, s.Act, s.Keep, s.After, want.keep, want.after)
		}
	}
	if s := stepNamed(t, steps, "web"); s.Replicas != 0 || !s.Changes() {
		t.Errorf("web writes %d replicas, changes %v", s.Replicas, s.Changes())
	}
	if s := stepNamed(t, steps, "db"); s.Changes() {
		t.Error("a StatefulSet already at 0 counts as a change, so Stop would be offered on a stopped application")
	}
	if s := stepNamed(t, steps, "backup"); !s.Suspend {
		t.Error("the CronJob is not suspended")
	}
}

// An object Stop already took down keeps its kept value: Stop again never
// writes over it, and never with zero.
func TestStopNeverWritesOverAKeptValue(t *testing.T) {
	steps := Plan(Stop, []Scalable{
		scalable(KindDeployment, "stopped", "0", "3"),
		scalable(KindDeployment, "scaled-up-since", "2", "3"),
	}, nil)
	if s := stepNamed(t, steps, "stopped"); s.Act || s.After != WordStopped {
		t.Errorf("a stopped Deployment is %+v, want left stopped", s)
	}
	if s := stepNamed(t, steps, "scaled-up-since"); !s.Act || s.Keep != "" {
		t.Errorf("a Deployment scaled up since a stop is %+v: it goes to 0 and keeps the 3 it kept", s)
	}
}

// Start: exactly what was kept, and the annotation removed.
func TestStartPutsBackWhatWasKept(t *testing.T) {
	steps := Plan(Start, []Scalable{
		scalable(KindDeployment, "web", "0", "3"),
		scalable(KindCronJob, "backup", "true", "false"),
		scalable(KindCronJob, "report", "true", "true"),
	}, nil)
	if s := stepNamed(t, steps, "web"); !s.Act || !s.Drop || s.Replicas != 3 || s.After != "3" {
		t.Errorf("web is %+v, want 3 and the annotation dropped", s)
	}
	if s := stepNamed(t, steps, "backup"); !s.Act || s.Suspend || s.After != WordActive {
		t.Errorf("backup is %+v, want active", s)
	}
	if s := stepNamed(t, steps, "report"); !s.Act || !s.Suspend || !s.Drop {
		t.Errorf("report, suspended before the stop, is %+v: it stays suspended, annotation dropped", s)
	}
	if !Offered(Start, steps) {
		t.Error("Start is not offered")
	}
}

// Start refuses an object it does not know what to start at.
func TestStartRefusesWhatItCannotRead(t *testing.T) {
	steps := Plan(Start, []Scalable{
		scalable(KindDeployment, "none", "0"),
		scalable(KindDeployment, "garbled", "0", "three"),
		scalable(KindDeployment, "negative", "0", "-1"),
		scalable(KindCronJob, "odd", "true", "maybe"),
		scalable(KindDeployment, "running", "2"),
	}, nil)
	for _, name := range []string{"none", "garbled", "negative", "odd"} {
		if s := stepNamed(t, steps, name); !s.Refused || s.Act || s.Why == "" {
			t.Errorf("%s is %+v, want refused with a reason", name, s)
		}
	}
	if s := stepNamed(t, steps, "running"); s.Act || s.Refused {
		t.Errorf("a running Deployment with nothing kept is %+v, want left", s)
	}
	if Offered(Start, steps) {
		t.Error("Start is offered with nothing to write")
	}
}

// Left running, with the reason: owned, shared, and the kinds Stop does not
// scale.
func TestStopLeavesRunningWhatItMustNotScale(t *testing.T) {
	owned := scalable(KindDeployment, "operand", "2")
	owned.Owner = "Grafana grafana"
	shared := scalable(KindDeployment, "proxy", "1")
	shared.SharedWith = []Key{{Origin: PartOf, Namespace: "games", Name: "other"}}
	steps := Plan(Stop, []Scalable{owned, shared}, []Member{
		{Kind: KindDaemonSet, Namespace: "games", Name: "exporter"},
		{Kind: KindPod, Namespace: "games", Name: "bare"},
		{Kind: KindDatabase, Namespace: "games", Name: "pg"},
		{Kind: KindService, Namespace: "games", Name: "svc"},
	})
	for _, name := range []string{"operand", "proxy", "exporter", "bare", "pg"} {
		if s := stepNamed(t, steps, name); s.Act || s.After != WordLeftRunning || s.Why == "" {
			t.Errorf("%s is %+v, want left running with a reason", name, s)
		}
	}
	for _, s := range steps {
		if s.Name == "svc" {
			t.Error("a Service is listed")
		}
	}
	if Offered(Stop, steps) {
		t.Error("Stop is offered with nothing it may stop")
	}
}

func argoApp(automated map[string]any, ignore ...map[string]any) unstructured.Unstructured {
	spec := map[string]any{}
	if automated != nil {
		spec["syncPolicy"] = map[string]any{"automated": automated,
			"syncOptions": []any{"CreateNamespace=true", "RespectIgnoreDifferences=true"}}
	}
	if len(ignore) > 0 {
		list := []any{}
		for _, i := range ignore {
			list = append(list, i)
		}
		spec["ignoreDifferences"] = list
	}
	return unstructured.Unstructured{Object: map[string]any{"apiVersion": "argoproj.io/v1alpha1", "kind": "Application",
		"metadata": map[string]any{"name": "games", "namespace": "argocd"}, "spec": spec}}
}

// withOptions replaces an Application's syncOptions.
func withOptions(app unstructured.Unstructured, options ...string) unstructured.Unstructured {
	_ = unstructured.SetNestedStringSlice(app.Object, options, "spec", "syncPolicy", "syncOptions")
	return app
}

// What would undo a Stop refuses it; what would not does not.
func TestBlocksIsWhatADeliveryToolWouldUndo(t *testing.T) {
	web := Step{Kind: KindDeployment, Namespace: "games", Name: "web", Field: FieldReplicas, Act: true}
	cron := Step{Kind: KindCronJob, Namespace: "games", Name: "backup", Field: FieldSuspend, Act: true}
	argo := Manager{Kind: "Application", Namespace: "argocd", Name: "games", Objects: []Step{web, cron}}
	replicas := map[string]any{"group": "apps", "kind": "Deployment", "jsonPointers": []any{"/spec/replicas"}}
	suspend := map[string]any{"group": "batch", "kind": "CronJob", "jqPathExpressions": []any{".spec.suspend"}}
	other := map[string]any{"group": "apps", "kind": "Deployment", "name": "api", "jsonPointers": []any{"/spec/replicas"}}
	cases := []struct {
		name  string
		found unstructured.Unstructured
		says  string
	}{
		{"selfHeal", argoApp(map[string]any{"selfHeal": true}), "selfHeal: it would put Deployment web, CronJob backup back"},
		{"automated without selfHeal", argoApp(map[string]any{"prune": true}), ""},
		{"automated turned off", argoApp(map[string]any{"selfHeal": true, "enabled": false}), ""},
		{"manual sync", argoApp(nil), ""},
		{"both fields ignored", argoApp(map[string]any{"selfHeal": true}, replicas, suspend), ""},
		{"one field ignored", argoApp(map[string]any{"selfHeal": true}, replicas), "CronJob backup back"},
		{"another object ignored", argoApp(map[string]any{"selfHeal": true}, other, suspend), "Deployment web back"},
		{"ignored but written back by the next sync", func() unstructured.Unstructured {
			app := argoApp(map[string]any{"selfHeal": true}, replicas, suspend)
			_ = unstructured.SetNestedStringSlice(app.Object, []string{"CreateNamespace=true"}, "spec", "syncPolicy", "syncOptions")
			return app
		}(), "Deployment web, CronJob backup back"},
		// Argo CD honours the exact string only: another case or inner
		// spaces is an option it ignores, so the next sync writes back.
		{"the option in lower case", withOptions(argoApp(map[string]any{"selfHeal": true}, replicas, suspend),
			"respectignoredifferences=true"), "Deployment web, CronJob backup back"},
		{"the option with inner spaces", withOptions(argoApp(map[string]any{"selfHeal": true}, replicas, suspend),
			"RespectIgnoreDifferences = true"), "Deployment web, CronJob backup back"},
		{"the option with outer spaces", withOptions(argoApp(map[string]any{"selfHeal": true}, replicas, suspend),
			" RespectIgnoreDifferences=true "), "Deployment web, CronJob backup back"},
		{"another group ignored", argoApp(map[string]any{"selfHeal": true},
			map[string]any{"group": "batch", "kind": "Deployment", "jsonPointers": []any{"/spec/replicas"}}, suspend),
			"Deployment web back"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Blocks(argo, []unstructured.Unstructured{c.found})
			if (c.says == "") != (got == "") || !strings.Contains(got, c.says) {
				t.Errorf("Blocks says %q, want %q", got, c.says)
			}
		})
	}

	flux := Manager{Kind: "Kustomization", Namespace: "flux-system", Name: "games", Objects: []Step{web}}
	kustomization := func(suspend bool) unstructured.Unstructured {
		return unstructured.Unstructured{Object: map[string]any{"kind": "Kustomization",
			"metadata": map[string]any{"name": "games", "namespace": "flux-system"}, "spec": map[string]any{"suspend": suspend}}}
	}
	if got := Blocks(flux, []unstructured.Unstructured{kustomization(false)}); !strings.Contains(got, "not suspended") {
		t.Errorf("a Kustomization that is not suspended says %q", got)
	}
	if got := Blocks(flux, []unstructured.Unstructured{kustomization(true)}); got != "" {
		t.Errorf("a suspended Kustomization says %q", got)
	}
}

// A tracking annotation copied from another object does not make Argo CD
// manage this one; the instance label does.
func TestManagersReadTheMarksOfWhatIsWritten(t *testing.T) {
	web := Step{Kind: KindDeployment, Namespace: "games", Name: "web", Act: true}
	copied := Step{Kind: KindDeployment, Namespace: "games", Name: "copy", Act: true}
	left := Step{Kind: KindDeployment, Namespace: "games", Name: "left"}
	marks := map[string]map[string]string{
		"Deployment/games/web":  {AnnotationTracking: "argocd_games:apps/Deployment:games/web"},
		"Deployment/games/copy": {AnnotationTracking: "games:apps/Deployment:games/web"},
		"Deployment/games/left": {LabelArgo: "games"},
	}
	got := Managers([]Step{web, copied, left}, marks)
	if len(got) != 1 || got[0].Name != "games" || got[0].Namespace != "argocd" || len(got[0].Objects) != 1 {
		t.Errorf("Managers is %+v, want argocd/games over web only", got)
	}
}

// Under label tracking, a tracking annotation copied from another object does
// not hide the instance label that names the real manager.
func TestACopiedTrackingAnnotationDoesNotHideTheInstanceLabel(t *testing.T) {
	web := Step{Kind: KindDeployment, Namespace: "games", Name: "web", Act: true}
	marks := map[string]map[string]string{
		"Deployment/games/web": {AnnotationTracking: "other:apps/Deployment:games/api", LabelArgo: "games"},
	}
	got := Managers([]Step{web}, marks)
	if len(got) != 1 || got[0].Name != "games" {
		t.Errorf("Managers is %+v, want the Application the label names", got)
	}
}

// A kept count is put back as it is, past the scale's typo guard too: the
// guard is for a typed count, and Stop keeps whatever ran (a manifest's
// 1500, a count kept by 0.8.0), up to the last spec.replicas can hold. One it
// cannot hold, or not written as a count is, is unreadable.
func TestStartPutsBackAKeptCountPastTheTypedCeiling(t *testing.T) {
	steps := Plan(Start, []Scalable{
		scalable(KindDeployment, "huge", "0", "200000"),
		scalable(KindDeployment, "ceiling", "0", "1000"),
		scalable(KindDeployment, "web", "0", "3"),
		scalable(KindDeployment, "last", "0", "2147483647"),
		scalable(KindDeployment, "past", "0", "3000000000"),
		scalable(KindDeployment, "first past", "0", "2147483648"),
		scalable(KindDeployment, "signed", "0", "+5"),
		scalable(KindDeployment, "padded", "0", "05"),
		scalable(KindDeployment, "spaced", "0", " 5"),
	}, nil)
	for name, want := range map[string]int64{"last": math.MaxInt32, "huge": 200000, "ceiling": 1000, "web": 3} {
		if s := stepNamed(t, steps, name); !s.Act || s.Refused || s.Replicas != want {
			t.Errorf("%s is %+v, want started at %d", name, s, want)
		}
	}
	for _, name := range []string{"past", "first past", "signed", "padded", "spaced"} {
		if s := stepNamed(t, steps, name); !s.Refused || s.Act || s.After != WordUnreadable {
			t.Errorf("%s is %+v, want refused as unreadable", name, s)
		}
	}
	// Stop keeps a running 1500 as it is, and Start then puts it back.
	stop := stepNamed(t, Plan(Stop, []Scalable{scalable(KindDeployment, "big", "1500")}, nil), "big")
	if !stop.Act || stop.Keep != "1500" {
		t.Errorf("Stop of 1500 is %+v, want it kept", stop)
	}
}

// The reason for an unreadable kept value names what is wrong, the
// annotation, and its repair: not the field, which may be right already.
func TestAnUnreadableKeptValueNamesTheAnnotation(t *testing.T) {
	for _, c := range []struct {
		s    Scalable
		want string
	}{
		{scalable(KindDeployment, "web", "5", "3000000000"), `annotation kubetower.dev/stopped-replicas holds "3000000000", ` +
			"which is not a value of spec.replicas: correct or remove it in the manifest editor"},
		{scalable(KindCronJob, "nightly", "false", "maybe"), `annotation kubetower.dev/stopped-replicas holds "maybe", ` +
			"which is not a value of spec.suspend: correct or remove it in the manifest editor"},
		// Already off: removing it would have Start refuse again.
		{scalable(KindDeployment, "off", "0", "three"), `annotation kubetower.dev/stopped-replicas holds "three", ` +
			"which is not a value of spec.replicas: correct it in the manifest editor"},
		{scalable(KindCronJob, "suspended", "true", "maybe"), `annotation kubetower.dev/stopped-replicas holds "maybe", ` +
			"which is not a value of spec.suspend: correct it in the manifest editor"},
	} {
		for _, sw := range []Switch{Stop, Start} {
			if s := stepNamed(t, Plan(sw, []Scalable{c.s}, nil), c.s.Name); !s.Refused || s.Why != c.want {
				t.Errorf("%s of %s kept %q: refused %v, %q, want %q", sw, c.s.Name, c.s.Kept, s.Refused, s.Why, c.want)
			}
		}
		// The repair named holds: with the annotation removed, Start refuses
		// exactly where only correcting it is offered.
		removed := stepNamed(t, Plan(Start, []Scalable{scalable(c.s.Kind, c.s.Name, c.s.Value)}, nil), c.s.Name)
		if offered := strings.Contains(c.want, "remove"); removed.Refused == offered {
			t.Errorf("%s with the annotation removed: refused %v, and removing it is offered %v", c.s.Name, removed.Refused, offered)
		}
	}
}
