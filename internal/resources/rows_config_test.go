package resources

import (
	"testing"
	"time"

	autoscalingv2 "k8s.io/api/autoscaling/v2"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// An autoscaler at its maximum names the metric past its target, whatever the
// metric is and whichever of its three figures it is given in.
func TestAnAutoscalerAtItsMaximumNamesTheMetricPastItsTarget(t *testing.T) {
	percent := func(n int32) *int32 { return &n }
	amount := func(s string) *resource.Quantity { q := resource.MustParse(s); return &q }
	named := func(name string) autoscalingv2.MetricIdentifier { return autoscalingv2.MetricIdentifier{Name: name} }
	type figures struct {
		target  autoscalingv2.MetricTarget
		current autoscalingv2.MetricValueStatus
	}
	average := func(target, current string) figures {
		return figures{autoscalingv2.MetricTarget{AverageValue: amount(target)}, autoscalingv2.MetricValueStatus{AverageValue: amount(current)}}
	}
	value := func(target, current string) figures {
		return figures{autoscalingv2.MetricTarget{Value: amount(target)}, autoscalingv2.MetricValueStatus{Value: amount(current)}}
	}
	inPercent := func(target, current int32) figures {
		return figures{autoscalingv2.MetricTarget{AverageUtilization: percent(target)}, autoscalingv2.MetricValueStatus{AverageUtilization: percent(current)}}
	}
	type metric struct {
		spec   autoscalingv2.MetricSpec
		status autoscalingv2.MetricStatus
	}
	ofResource := func(name corev1.ResourceName, f figures) metric {
		return metric{
			autoscalingv2.MetricSpec{Type: autoscalingv2.ResourceMetricSourceType, Resource: &autoscalingv2.ResourceMetricSource{Name: name, Target: f.target}},
			autoscalingv2.MetricStatus{Type: autoscalingv2.ResourceMetricSourceType, Resource: &autoscalingv2.ResourceMetricStatus{Name: name, Current: f.current}},
		}
	}
	ofContainer := func(container string, f figures) metric {
		return metric{
			autoscalingv2.MetricSpec{Type: autoscalingv2.ContainerResourceMetricSourceType,
				ContainerResource: &autoscalingv2.ContainerResourceMetricSource{Name: "cpu", Container: container, Target: f.target}},
			autoscalingv2.MetricStatus{Type: autoscalingv2.ContainerResourceMetricSourceType,
				ContainerResource: &autoscalingv2.ContainerResourceMetricStatus{Name: "cpu", Container: container, Current: f.current}},
		}
	}
	ofPods := func(name string, f figures) metric {
		return metric{
			autoscalingv2.MetricSpec{Type: autoscalingv2.PodsMetricSourceType, Pods: &autoscalingv2.PodsMetricSource{Metric: named(name), Target: f.target}},
			autoscalingv2.MetricStatus{Type: autoscalingv2.PodsMetricSourceType, Pods: &autoscalingv2.PodsMetricStatus{Metric: named(name), Current: f.current}},
		}
	}
	ofObject := func(name string, f figures) metric {
		return metric{
			autoscalingv2.MetricSpec{Type: autoscalingv2.ObjectMetricSourceType, Object: &autoscalingv2.ObjectMetricSource{Metric: named(name), Target: f.target}},
			autoscalingv2.MetricStatus{Type: autoscalingv2.ObjectMetricSourceType, Object: &autoscalingv2.ObjectMetricStatus{Metric: named(name), Current: f.current}},
		}
	}
	ofExternal := func(name string, f figures) metric {
		return metric{
			autoscalingv2.MetricSpec{Type: autoscalingv2.ExternalMetricSourceType, External: &autoscalingv2.ExternalMetricSource{Metric: named(name), Target: f.target}},
			autoscalingv2.MetricStatus{Type: autoscalingv2.ExternalMetricSourceType, External: &autoscalingv2.ExternalMetricStatus{Metric: named(name), Current: f.current}},
		}
	}
	since := metav1.NewTime(time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC))
	for name, tc := range map[string]struct {
		metrics []metric
		want    string
	}{
		"a resource by its average value":     {[]metric{ofResource("memory", average("256Mi", "300Mi"))}, "memory 300 of 256 MiB"},
		"a container's resource":              {[]metric{ofContainer("app", inPercent(70, 94))}, "CPU/app 94 of 70 %"},
		"a metric of the pods":                {[]metric{ofPods("requests_per_second", average("50", "80"))}, "requests_per_second 80 of 50"},
		"a metric of an object, by its value": {[]metric{ofObject("queue_length", value("30", "45"))}, "queue_length 45 of 30"},
		"an external metric":                  {[]metric{ofExternal("messages", value("100", "250"))}, "messages 250 of 100"},
		"the second, past its target alone":   {[]metric{ofResource("cpu", inPercent(70, 40)), ofPods("requests_per_second", average("50", "80"))}, "requests_per_second 80 of 50"},
		"none past its target": {[]metric{ofResource("memory", average("256Mi", "256Mi")), ofContainer("app", inPercent(70, 40)),
			ofPods("requests_per_second", average("50", "20")), ofObject("queue_length", value("30", "30")), ofExternal("messages", value("100", "99"))}, ""},
	} {
		h := &autoscalingv2.HorizontalPodAutoscaler{Status: autoscalingv2.HorizontalPodAutoscalerStatus{
			Conditions: []autoscalingv2.HorizontalPodAutoscalerCondition{
				{Type: autoscalingv2.ScalingLimited, Status: corev1.ConditionTrue, Reason: "TooManyReplicas", LastTransitionTime: since}}}}
		for _, m := range tc.metrics {
			h.Spec.Metrics = append(h.Spec.Metrics, m.spec)
			h.Status.CurrentMetrics = append(h.Status.CurrentMetrics, m.status)
		}
		over, at, limited := HPAAtMaximum(h)
		if over != tc.want || !limited || !at.Equal(since.Time) {
			t.Errorf("%s: %q since %v, limited %v; want %q since %v", name, over, at, limited, tc.want, since)
		}
	}
}
