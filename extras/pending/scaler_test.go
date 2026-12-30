package pending

import (
	"net/http"
	"reflect"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// The texts are the ones the two autoscalers build, copied from the source
// that builds them (public, Apache-2.0):
//
//   - cluster-autoscaler, tag cluster-autoscaler-1.36.2 of
//     github.com/kubernetes/autoscaler, under cluster-autoscaler/:
//     processors/status/eventing_scale_up_processor.go (both events and how
//     reasons are counted), processors/nodegroupset/nodegroup_set_processor.go
//     (`{group 3->4 (max: 10)}`), core/scaleup/orchestrator/skippedreasons.go
//     and rejectedreasons.go (the reasons).
//   - Karpenter, tag v1.16.0 of github.com/kubernetes-sigs/karpenter, under
//     pkg/: controllers/provisioning/scheduling/events.go (both events),
//     scheduler.go and nodeclaim.go beside it (the reasons and their
//     NodePool), scheduling/taints.go. The values in brackets are written by
//     github.com/awslabs/operatorpkg, serrors/serrors.go.
//   - Karpenter's older form, `incompatible with nodepool "…"`: tag v1.0.0,
//     pkg/controllers/provisioning/scheduling/scheduler.go.
const (
	caTriggered = "pod triggered scale-up: [{pool-b 3->4 (max: 10)} {pool-c 0->2 (max: 5)}]"
	caRefused   = `pod didn't trigger scale-up: 2 max node group size reached, 1 exceeded quota: "default", resources: cpu, memory, 3 node(s) had untolerated taint {dedicated: gpu}`
	caTotal     = "pod didn't trigger scale-up: max total nodes in cluster reached"
	caNoReason  = "pod didn't trigger scale-up: "
	kpNominated = "Pod should schedule on: nodeclaim/general-7xk2p"
	kpOnNode    = "Pod should schedule on: nodeclaim/general-7xk2p, node/worker-12"
	kpRefused   = "Failed to schedule pod, all available instance types exceed limits for nodepool (NodePool=memory); " +
		"no instance type has enough resources, requirements=karpenter.sh/nodepool In [general], kubernetes.io/arch In [amd64], resources={\"cpu\":\"24\",\"pods\":\"1\"} (NodePool=general); " +
		"did not tolerate taint (taint=dedicated=gpu:NoSchedule) (NodePool=gpu)"
	kpOlder = `Failed to schedule pod, incompatible with nodepool "gpu", daemonset overhead={"cpu":"150m","pods":"4"}, did not tolerate dedicated=gpu:NoSchedule; ` +
		`incompatible with nodepool "general", daemonset overhead={"cpu":"150m","pods":"4"}, no instance type has enough resources, requirements=kubernetes.io/arch In [amd64], resources={"cpu":"24"}`
)

func n(v int) *int { return &v }

func TestWhatEachAutoscalerSaidIsRead(t *testing.T) {
	for _, c := range []struct {
		name, reason, message string
		want                  Scaler
	}{
		{"cluster-autoscaler, a node asked for", "TriggeredScaleUp", caTriggered, Scaler{State: ScalerComing, By: clusterAutoscaler, Targets: []ScalerTarget{
			{Name: "pool-b", From: n(3), To: n(4), Max: n(10)}, {Name: "pool-c", From: n(0), To: n(2), Max: n(5)},
		}}},
		{"cluster-autoscaler, refused, a comma inside a reason", "NotTriggerScaleUp", caRefused, Scaler{State: ScalerNo, By: clusterAutoscaler, Reasons: []ScalerReason{
			{Groups: 2, Text: "max node group size reached"},
			{Groups: 1, Text: `exceeded quota: "default", resources: cpu, memory`},
			{Groups: 3, Text: "node(s) had untolerated taint {dedicated: gpu}"},
		}}},
		{"cluster-autoscaler, the whole cluster is full", "NotTriggerScaleUp", caTotal, Scaler{State: ScalerNo, By: clusterAutoscaler, Reasons: []ScalerReason{{Text: "max total nodes in cluster reached"}}}},
		{"cluster-autoscaler, refused without a reason", "NotTriggerScaleUp", caNoReason, Scaler{State: ScalerNo, By: clusterAutoscaler}},
		{"Karpenter, a node claim", "Nominated", kpNominated, Scaler{State: ScalerComing, By: karpenter, Targets: []ScalerTarget{{Name: "general-7xk2p"}}}},
		{"Karpenter, a node that is there", "Nominated", kpOnNode, Scaler{State: ScalerChosen, By: karpenter, Targets: []ScalerTarget{{Name: "worker-12"}}}},
		{"Karpenter, refused by each NodePool", "FailedScheduling", kpRefused, Scaler{State: ScalerNo, By: karpenter, Reasons: []ScalerReason{
			{Pool: "memory", Text: "all available instance types exceed limits for nodepool"},
			{Pool: "general", Text: "no instance type has enough resources"},
			{Pool: "gpu", Text: "did not tolerate taint (taint=dedicated=gpu:NoSchedule)"},
		}}},
		{"Karpenter, the older text", "FailedScheduling", kpOlder, Scaler{State: ScalerNo, By: karpenter, Reasons: []ScalerReason{
			{Pool: "gpu", Text: "did not tolerate dedicated=gpu:NoSchedule"},
			{Pool: "general", Text: "no instance type has enough resources"},
		}}},
		{"Karpenter, a message cut by the cluster", "FailedScheduling", kpRefused[:len("Failed to schedule pod, all available instance types exceed limits for nodepool (NodePool=memory); no instance type has")], Scaler{State: ScalerNo, By: karpenter, Reasons: []ScalerReason{
			{Pool: "memory", Text: "all available instance types exceed limits for nodepool"}, {Text: "no instance type has"},
		}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, ok := decisionOf(c.reason, c.message)
			if !ok || !reflect.DeepEqual(got, c.want) {
				t.Errorf("%v\n got %+v\nwant %+v", ok, got, c.want)
			}
		})
	}
	// The scheduler's own refusal carries Karpenter's reason word.
	if d, ok := decisionOf("FailedScheduling", msgMixed); ok {
		t.Errorf("the scheduler's message was read as an autoscaler's: %+v", d)
	}
}

func podAnswer(t *testing.T, h *fakeHost, name string) PodView {
	t.Helper()
	rec := serve(t, h, "/pod/shop/"+name)
	if rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	return decode[PodView](t, rec)
}

func statusOf(at time.Time) *corev1.ConfigMap {
	return &corev1.ConfigMap{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"},
		ObjectMeta: metav1.ObjectMeta{Namespace: "kube-system", Name: statusMap, Annotations: map[string]string{statusUpdated: at.Format(statusUpdatedFormat)}},
	}
}

func TestThePodSaysWhatTheAutoscalerSaidLast(t *testing.T) {
	h := cluster(t)
	h.add("events",
		event("shop", "Pod", "big", "NotTriggerScaleUp", caRefused, testNow.Add(-20*time.Minute), 1),
		event("shop", "Pod", "big", "TriggeredScaleUp", caTriggered, testNow.Add(-40*time.Second), 1),
	)
	s := podAnswer(t, h, "big").Scaler
	if s == nil || s.State != ScalerComing || s.At == nil || !s.At.Equal(testNow.Add(-40*time.Second)) || len(s.Targets) != 2 {
		t.Fatalf("scaler = %+v", s)
	}
	for _, q := range h.queries {
		if q.GVR == configMapsGVR || q.GVR == nodePoolsGVR {
			t.Errorf("%s was read although the autoscaler had spoken", q.GVR.Resource)
		}
	}
}

func TestNoAutoscalerIsSaidOnlyWhereItWasRead(t *testing.T) {
	pool := unstructured.Unstructured{Object: map[string]any{"apiVersion": "karpenter.sh/v1", "kind": "NodePool", "metadata": map[string]any{"name": "general"}}}
	for _, c := range []struct {
		name  string
		set   func(*fakeHost)
		state string
		by    string
	}{
		{"none", func(*fakeHost) {}, ScalerAbsent, ""},
		{"Karpenter's kind is not installed", func(h *fakeHost) { h.missing["nodepools"] = true }, ScalerAbsent, ""},
		{"cluster-autoscaler runs", func(h *fakeHost) { h.add("configmaps", statusOf(testNow.Add(-10*time.Second))) }, ScalerSilent, clusterAutoscaler},
		{"cluster-autoscaler was removed", func(h *fakeHost) { h.add("configmaps", statusOf(testNow.Add(-48*time.Hour))) }, ScalerAbsent, ""},
		{"Karpenter runs", func(h *fakeHost) { h.add("nodepools", &pool) }, ScalerSilent, karpenter},
		{"configmaps refused", func(h *fakeHost) { h.denied["configmaps"] = true }, ScalerUnread, ""},
		{"nodepools refused", func(h *fakeHost) { h.denied["nodepools"] = true }, ScalerUnread, ""},
		{"a person of one namespace", func(h *fakeHost) { h.allowed = []string{"shop"} }, ScalerUnread, ""},
		{"events refused", func(h *fakeHost) { h.denied["events"] = true }, ScalerUnread, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := cluster(t)
			c.set(h)
			if s := podAnswer(t, h, "big").Scaler; s == nil || s.State != c.state || s.By != c.by {
				t.Errorf("scaler = %+v, want %s %q", s, c.state, c.by)
			}
		})
	}
	// A pod that waits for something else than a node says nothing of nodes.
	if s := podAnswer(t, cluster(t), "pull").Scaler; s != nil {
		t.Errorf("a placed pod: %+v", s)
	}
}
