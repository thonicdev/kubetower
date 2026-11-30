package fieldpath

import (
	"fmt"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// The acceptance of #232: a list of 2,000 objects with three custom columns
// stays as responsive as without. On the server that is the projection's cost
// per read: each typed object converted to its JSON tree once (what
// resources.List does when a list asks for a field), then three paths read.

func typedDeployments(n int) []appsv1.Deployment {
	out := make([]appsv1.Deployment, n)
	for i := range out {
		probe := &corev1.Probe{ProbeHandler: corev1.ProbeHandler{HTTPGet: &corev1.HTTPGetAction{Path: "/ready"}}}
		if i%3 == 0 {
			probe = nil
		}
		replicas := int32(2)
		out[i] = appsv1.Deployment{
			ObjectMeta: metav1.ObjectMeta{
				Name: fmt.Sprintf("service-%04d", i), Namespace: "team-" + fmt.Sprint(i%20),
				Labels: map[string]string{"app.kubernetes.io/name": "service", "tier": "web"},
			},
			Spec: appsv1.DeploymentSpec{
				Replicas: &replicas,
				Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{Containers: []corev1.Container{
					{
						Name: "app", Image: "registry.example/service:1.0", ImagePullPolicy: corev1.PullIfNotPresent,
						Env:            []corev1.EnvVar{{Name: "MODE", Value: "fictional"}, {Name: "LEVEL", Value: "info"}},
						ReadinessProbe: probe,
					},
					{Name: "envoy", Image: "registry.example/envoy:1.0", ImagePullPolicy: corev1.PullAlways},
				}}},
			},
		}
	}
	return out
}

var threeColumns = []string{
	"value:.spec.template.spec.containers[*].imagePullPolicy",
	"count:.spec.template.spec.containers[*].env",
	"present:.spec.template.spec.containers[*].readinessProbe",
}

func project(b testing.TB, items []appsv1.Deployment) {
	fields := make([]Field, 0, len(threeColumns))
	for _, spec := range threeColumns {
		field, err := Parse(spec)
		if err != nil {
			b.Fatal(err)
		}
		fields = append(fields, field)
	}
	now := time.Now()
	for i := range items {
		object, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&items[i])
		if err != nil {
			b.Fatal(err)
		}
		for _, field := range fields {
			if field.Cell(object, now).Text == "" {
				b.Fatal("an empty cell")
			}
		}
	}
}

func BenchmarkProjection2000x3(b *testing.B) {
	items := typedDeployments(2000)
	b.ResetTimer()
	for range b.N {
		project(b, items)
	}
}

// TestProjectionTimeCeiling holds the read under a ceiling generous enough for
// a loaded CI runner (measured at 86 to 106 ms on an i7-3630QM, one thread) and
// tight enough that a regression to a per-row compile or a JSON round trip,
// several times slower, fails it.
func TestProjectionTimeCeiling(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("a time ceiling: not under -short, nor under the race detector")
	}
	items := typedDeployments(2000)
	best := time.Hour
	for range 3 {
		start := time.Now()
		project(t, items)
		best = min(best, time.Since(start))
	}
	if ceiling := 600 * time.Millisecond; best > ceiling {
		t.Errorf("2,000 Deployments x 3 custom columns took %v at best of 3, over the %v ceiling", best, ceiling)
	}
	t.Logf("2,000 x 3: %v", best)
}
