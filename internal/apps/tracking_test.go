package apps

import (
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// listing is a self-healing Application whose status.resources lists objs.
func listing(objs ...map[string]any) unstructured.Unstructured {
	app := argoApp(map[string]any{"selfHeal": true})
	list := make([]any, 0, len(objs))
	for _, o := range objs {
		list = append(list, o)
	}
	_ = unstructured.SetNestedSlice(app.Object, list, "status", "resources")
	return app
}

// Under label tracking an object carries app.kubernetes.io/instance alone: it
// names a candidate Application, trusted only for what that Application
// lists. Beside Helm's release annotation the label is Helm's, never Argo CD's.
func TestTheInstanceLabelIsArgoCDsOnlyWhereTheApplicationListsTheObject(t *testing.T) {
	web := Step{Kind: KindDeployment, Namespace: "games", Name: "web", Field: FieldReplicas, Act: true}
	helm := Step{Kind: KindDeployment, Namespace: "games", Name: "chart", Field: FieldReplicas, Act: true}
	cron := Step{Kind: KindCronJob, Namespace: "games", Name: "backup", Field: FieldSuspend, Act: true}
	marks := map[string]map[string]string{
		"Deployment/games/web":   MarksOf(map[string]string{LabelInstance: "games"}, nil),
		"Deployment/games/chart": MarksOf(map[string]string{LabelInstance: "games"}, map[string]string{AnnotationRelease: "games"}),
		"CronJob/games/backup":   MarksOf(map[string]string{LabelInstance: "games"}, nil),
	}
	got := Managers([]Step{web, helm, cron}, marks)
	if len(got) != 1 || got[0].Kind != "Application" || got[0].Name != "games" || got[0].Namespace != "" ||
		!got[0].Listed || len(got[0].Objects) != 2 {
		t.Fatalf("Managers is %+v, want one listed candidate over web and backup", got)
	}
	m := got[0]
	webListed := map[string]any{"group": "apps", "version": "v1", "kind": "Deployment", "namespace": "games", "name": "web"}
	cases := []struct {
		name string
		app  unstructured.Unstructured
		says string
	}{
		{"listed", listing(webListed), "it would put Deployment web back"},
		{"listed, both", listing(webListed, map[string]any{"group": "batch", "kind": "CronJob", "namespace": "games", "name": "backup"}),
			"Deployment web, CronJob backup back"},
		{"another object listed", listing(map[string]any{"group": "apps", "kind": "Deployment", "namespace": "games", "name": "api"}), ""},
		{"the same name in another namespace", listing(map[string]any{"group": "apps", "kind": "Deployment", "namespace": "shop", "name": "web"}), ""},
		{"nothing listed", argoApp(map[string]any{"selfHeal": true}), ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Blocks(m, []unstructured.Unstructured{c.app})
			if (c.says == "") != (got == "") || !strings.Contains(got, c.says) {
				t.Errorf("Blocks says %q, want %q", got, c.says)
			}
			if strings.Contains(got, "CronJob") && !strings.Contains(c.says, "CronJob") {
				t.Errorf("an object the Application does not list is named: %q", got)
			}
		})
	}
	// A release with no Application of its name: a stale mark, nothing refused.
	if got := Blocks(m, nil); got != "" {
		t.Errorf("no Application says %q", got)
	}
	// Argo CD's own marks still decide alone, with no list asked.
	marks["Deployment/games/web"][LabelArgo] = "games"
	if got := Managers([]Step{web}, marks); len(got) != 1 || got[0].Listed {
		t.Errorf("an argocd.argoproj.io/instance mark is %+v, want an unlisted manager", got)
	}
}

func scaledObject(name string, ref map[string]any, annotations map[string]any) unstructured.Unstructured {
	meta := map[string]any{"name": name, "namespace": "games"}
	if annotations != nil {
		meta["annotations"] = annotations
	}
	return unstructured.Unstructured{Object: map[string]any{"apiVersion": "keda.sh/v1alpha1", "kind": "ScaledObject",
		"metadata": meta, "spec": map[string]any{"scaleTargetRef": ref, "minReplicaCount": int64(0)}}}
}

// A ScaledObject that scales a workload Stop writes puts its replicas back:
// refused, unless KEDA is paused on it with no count held.
func TestAScaledObjectRefusesStopUnlessPaused(t *testing.T) {
	web := Step{Kind: KindDeployment, Namespace: "games", Name: "web", Field: FieldReplicas, Act: true}
	db := Step{Kind: KindStatefulSet, Namespace: "games", Name: "db", Field: FieldReplicas, Act: true}
	cron := Step{Kind: KindCronJob, Namespace: "jobs", Name: "backup", Field: FieldSuspend, Act: true}
	left := Step{Kind: KindDeployment, Namespace: "idle", Name: "left", Field: FieldReplicas}
	steps := []Step{web, db, cron, left}
	if got := ScaledNamespaces(steps); len(got) != 1 || got[0] != "games" {
		t.Errorf("ScaledNamespaces is %v, want games only", got)
	}
	cases := []struct {
		name  string
		found unstructured.Unstructured
		says  string
	}{
		{"kind left to its default", scaledObject("web", map[string]any{"name": "web"}, nil), "ScaledObject games/web scales Deployment web"},
		{"a StatefulSet", scaledObject("db", map[string]any{"name": "db", "kind": "StatefulSet", "apiVersion": "apps/v1"}, nil),
			"scales StatefulSet db"},
		{"another workload", scaledObject("api", map[string]any{"name": "api"}, nil), ""},
		{"another group", scaledObject("web", map[string]any{"name": "web", "kind": "Deployment", "apiVersion": "argoproj.io/v1alpha1"}, nil), ""},
		{"paused", scaledObject("web", map[string]any{"name": "web"}, map[string]any{AnnotationKedaPaused: "true"}), ""},
		{"paused at a count", scaledObject("web", map[string]any{"name": "web"},
			map[string]any{AnnotationKedaPaused: "true", AnnotationKedaPausedReplicas: "2"}), "scales Deployment web"},
		{"paused false", scaledObject("web", map[string]any{"name": "web"}, map[string]any{AnnotationKedaPaused: "false"}), "scales Deployment web"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := Scales(steps, []unstructured.Unstructured{c.found})
			if (c.says == "") != (got == "") || !strings.Contains(got, c.says) {
				t.Errorf("Scales says %q, want %q", got, c.says)
			}
		})
	}
}
