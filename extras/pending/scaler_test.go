package pending

import (
	"net/http"
	"reflect"
	"strings"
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
//   - The same files at tag v1.4.0, where the NodePool comes first.
//   - The same files at tag v1.0.0, where the reason also ends the request
//     that it is about: nodeclaim.go, Add and FailureReason.
const (
	caTriggered = "pod triggered scale-up: [{pool-b 3->4 (max: 10)} {pool-c 0->2 (max: 5)}]"
	caRefused   = `pod didn't trigger scale-up: 2 max node group size reached, 1 exceeded quota: "default", resources: cpu, memory, 3 node(s) had untolerated taint {dedicated: gpu}`
	caTotal     = "pod didn't trigger scale-up: max total nodes in cluster reached"
	caNoReason  = "pod didn't trigger scale-up: "
	kpNominated = "Pod should schedule on: nodeclaim/general-7xk2p"
	kpOnNode    = "Pod should schedule on: nodeclaim/general-7xk2p, node/worker-12"
	// v1.16.0: the reason, then the NodePool.
	kpRefused = "Failed to schedule pod, all available instance types exceed limits for nodepool (NodePool=memory); " +
		"node limits have been exhausted for nodepool (NodePool=batch); " +
		"no instance type has enough resources, requirements=karpenter.sh/nodepool In [general], kubernetes.io/arch In [amd64], resources={\"cpu\":\"24\",\"pods\":\"1\"} (NodePool=general); " +
		"no instance type has enough resources, requirements=karpenter.sh/nodepool In [arm], resources=min={\"cpu\":\"2M\",\"pods\":\"2\"}, max={\"cpu\":\"2M\",\"pods\":\"5\"} (CPU request >= 1 Million, m vs M typo?) (NodePool=arm); " +
		"did not tolerate taint (taint=dedicated=gpu:NoSchedule); did not tolerate taint (taint=team=ml:NoExecute) (NodePool=gpu)"
	// v1.4.0: the NodePool, then the reason, then the request.
	kp14 = `Failed to schedule pod, all available instance types exceed limits for nodepool "memory"; ` +
		`incompatible with nodepool "gpu", daemonset overhead={"cpu":"150m","pods":"4"}, did not tolerate dedicated=gpu:NoSchedule; did not tolerate team=ml:NoExecute; ` +
		`incompatible with nodepool "general", daemonset overhead={"cpu":"150m","pods":"4"}, no instance type has enough resources, requirements=karpenter.sh/nodepool In [general], kubernetes.io/arch In [amd64], resources={"cpu":"2M","pods":"5"} (CPU request >= 1 Million, m vs M typo?); ` +
		`all available instance types exceed limits for nodepool "batch"; ` +
		`compatible with nodepool "reserved" but failed to add pod while adhering to reservation fallback policy, one or more instance types with compatible reserved offerings are available, but could not be reserved`
	// v1.0.0: the request comes before the reason.
	kp10 = `Failed to schedule pod, all available instance types exceed limits for nodepool: "memory"; ` +
		`incompatible with nodepool "gpu", daemonset overhead={"cpu":"150m","pods":"4"}, did not tolerate dedicated=gpu:NoSchedule; ` +
		`incompatible with nodepool "general", daemonset overhead={"cpu":"150m","pods":"4"}, no instance type satisfied resources {"cpu":"24150m","memory":"64Gi","pods":"5"} and requirements ` +
		`karpenter.k8s.aws/instance-category In [c m r], karpenter.k8s.aws/instance-generation Exists >4, karpenter.sh/capacity-type In [on-demand spot], karpenter.sh/nodepool In [general], kubernetes.io/arch In [amd64], kubernetes.io/os In [linux], node.kubernetes.io/instance-type In [c5.2xlarge c5.4xlarge c5.9xlarge c5.large c5.xlarge and 312 others], topology.kubernetes.io/zone In [eu-example-1a eu-example-1b eu-example-1c] ` +
		`(no instance type has enough resources (CPU request >= 1 Million, m vs M typo?)); ` +
		`incompatible with nodepool "arm", daemonset overhead={}, incompatible requirements, key kubernetes.io/arch, kubernetes.io/arch In [amd64] not in kubernetes.io/arch In [arm64]; key team, team In [web] not in team In [ml]; ` +
		`all available instance types exceed limits for nodepool: "batch"`
	kp10MinValues = `Failed to schedule pod, pod didn’t schedule because NodePool "general" couldn’t meet minValues requirements, validating minValues, minValues requirement is not met for "node.kubernetes.io/instance-type"`
	// One no version writes: a NodePool said another way, after one that is known.
	kpUnknown = `incompatible with nodepool "gpu", daemonset overhead={}, did not tolerate dedicated=gpu:NoSchedule; nodepool "memory" is full`
)

const overLimits = "all available instance types exceed limits for nodepool"

func n(v int) *int { return &v }

func refusedBy(reasons ...ScalerReason) Scaler {
	return Scaler{State: ScalerNo, By: karpenter, Reasons: reasons}
}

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
		{"Karpenter 1.16, refused by each NodePool", "FailedScheduling", kpRefused, refusedBy(
			ScalerReason{Pool: "memory", Text: overLimits},
			ScalerReason{Pool: "batch", Text: "node limits have been exhausted for nodepool"},
			ScalerReason{Pool: "general", Text: "no instance type has enough resources"},
			ScalerReason{Pool: "arm", Text: "no instance type has enough resources (CPU request >= 1 Million, m vs M typo?)"},
			ScalerReason{Pool: "gpu", Text: "did not tolerate taint (taint=dedicated=gpu:NoSchedule); did not tolerate taint (taint=team=ml:NoExecute)"},
		)},
		{"Karpenter 1.4", "FailedScheduling", kp14, refusedBy(
			ScalerReason{Pool: "memory", Text: overLimits},
			ScalerReason{Pool: "gpu", Text: "did not tolerate dedicated=gpu:NoSchedule; did not tolerate team=ml:NoExecute"},
			ScalerReason{Pool: "general", Text: "no instance type has enough resources (CPU request >= 1 Million, m vs M typo?)"},
			ScalerReason{Pool: "batch", Text: overLimits},
			ScalerReason{Pool: "reserved", Text: "failed to add pod while adhering to reservation fallback policy, one or more instance types with compatible reserved offerings are available, but could not be reserved"},
		)},
		{"Karpenter 1.0", "FailedScheduling", kp10, refusedBy(
			ScalerReason{Pool: "memory", Text: overLimits},
			ScalerReason{Pool: "gpu", Text: "did not tolerate dedicated=gpu:NoSchedule"},
			ScalerReason{Pool: "general", Text: "no instance type has enough resources (CPU request >= 1 Million, m vs M typo?)"},
			ScalerReason{Pool: "arm", Text: "incompatible requirements, key kubernetes.io/arch, kubernetes.io/arch In [amd64] not in kubernetes.io/arch In [arm64]; key team, team In [web] not in team In [ml]"},
			ScalerReason{Pool: "batch", Text: overLimits},
		)},
		{"Karpenter 1.0, too few kinds of instance", "FailedScheduling", kp10MinValues, refusedBy(
			ScalerReason{Pool: "general", Text: `couldn’t meet minValues requirements, validating minValues, minValues requirement is not met for "node.kubernetes.io/instance-type"`},
		)},
		{"Karpenter, a text that is not known", "FailedScheduling", failedPrefix + kpUnknown, refusedBy(ScalerReason{Text: kpUnknown})},
		{"Karpenter, the older text after an unknown one", "FailedScheduling", failedPrefix + `something new; all available instance types exceed limits for nodepool "memory"`, refusedBy(
			ScalerReason{Text: `something new; all available instance types exceed limits for nodepool "memory"`},
		)},
		{"Karpenter, two reasons before one NodePool", "FailedScheduling", failedPrefix + "something new; did it again (NodePool=gpu)", refusedBy(ScalerReason{Text: "something new; did it again (NodePool=gpu)"})},
		{"Karpenter, a long reason is whole", "FailedScheduling", failedPrefix + strings.Repeat("long ", 100) + "(NodePool=gpu)", refusedBy(ScalerReason{Pool: "gpu", Text: strings.TrimSpace(strings.Repeat("long ", 100))})},
		{"Karpenter, a message cut by the cluster", "FailedScheduling", kpRefused[:len("Failed to schedule pod, all available instance types exceed limits for nodepool (NodePool=memory); node limits have")], refusedBy(
			ScalerReason{Pool: "memory", Text: overLimits}, ScalerReason{Text: "node limits have"},
		)},
		{"messages the recorder combined", "NotTriggerScaleUp", combinedPrefix + caTotal, Scaler{State: ScalerNo, By: clusterAutoscaler, Reasons: []ScalerReason{{Text: "max total nodes in cluster reached"}}}},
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

// The recorder combines the messages of a pod that has many: the last refusal
// is then behind its prefix, and is still the last word.
func TestARefusalTheRecorderCombinedIsTheLastWord(t *testing.T) {
	h := cluster(t)
	h.add("events",
		event("shop", "Pod", "big", "NotTriggerScaleUp", combinedPrefix+caRefused, testNow.Add(-70*time.Second), 7), // last seen a minute later
		event("shop", "Pod", "big", "TriggeredScaleUp", caTriggered, testNow.Add(-40*time.Minute), 1),
	)
	s := podAnswer(t, h, "big").Scaler
	if s == nil || s.State != ScalerNo || len(s.Reasons) != 3 || !s.At.Equal(testNow.Add(-10*time.Second)) {
		t.Fatalf("scaler = %+v", s)
	}
}

// The events come by their first time: one that began earlier may be the last.
func TestTheLastWordIsByItsTimeAndNotByItsPlace(t *testing.T) {
	early, late := testNow.Add(-time.Hour), testNow.Add(-time.Minute)
	s, ok := scalerOf([]Event{
		{Reason: "NotTriggerScaleUp", whole: caRefused, First: early, Last: late},
		{Reason: "TriggeredScaleUp", whole: caTriggered, First: early.Add(time.Minute), Last: early.Add(time.Minute)},
	})
	if !ok || s.State != ScalerNo || !s.At.Equal(late) {
		t.Fatalf("%v %+v", ok, s)
	}
}

func TestEventsLeftOutMayHoldTheLastWord(t *testing.T) {
	h := cluster(t)
	h.add("events", event("shop", "Pod", "big", "TriggeredScaleUp", caTriggered, testNow.Add(-time.Minute), 1))
	for range MaxEvents {
		h.add("events", event("shop", "Pod", "big", "Other", "something", testNow.Add(-time.Hour), 1))
	}
	if s := podAnswer(t, h, "big").Scaler; s == nil || s.State != ScalerUnread {
		t.Fatalf("scaler = %+v", s)
	}
}

func TestAPodThatWaitsForItsVolumeAloneAsksForNoAutoscaler(t *testing.T) {
	v := &PodView{Row: &Row{Categories: []Category{CatVolumes}}, EventsRead: Section{State: "read"}}
	if s, err := (Pending{}).scaler(nil, nil, "demo", v); s != nil || err != nil {
		t.Errorf("%+v %v", s, err)
	}
	at := testNow
	v.Events = []Event{{Reason: "TriggeredScaleUp", whole: caTriggered, Last: at}}
	if s, _ := (Pending{}).scaler(nil, nil, "demo", v); s == nil || s.State != ScalerComing {
		t.Errorf("what was said of it is lost: %+v", s)
	}
}

func TestWhichAutoscalerRunsIsNeverGuessed(t *testing.T) {
	pool := unstructured.Unstructured{Object: map[string]any{"apiVersion": "karpenter.sh/v1", "kind": "NodePool", "metadata": map[string]any{"name": "general"}}}
	for _, c := range []struct {
		name  string
		set   func(*fakeHost)
		state string
		by    string
	}{
		{"none was seen", func(*fakeHost) {}, ScalerAbsent, ""},
		{"Karpenter's kind is not installed", func(h *fakeHost) { h.missing["nodepools"] = true }, ScalerAbsent, ""},
		{"Karpenter before 1.0", func(h *fakeHost) { h.missing["nodepools/v1"] = true; h.add("nodepools", &pool) }, ScalerSilent, karpenter},
		{"Karpenter before 1.0, refused", func(h *fakeHost) { h.missing["nodepools/v1"] = true; h.denied["nodepools"] = true }, ScalerUnread, ""},
		{"cluster-autoscaler runs", func(h *fakeHost) { h.add("configmaps", statusOf(testNow.Add(-10*time.Second))) }, ScalerSilent, clusterAutoscaler},
		{"cluster-autoscaler left its status behind", func(h *fakeHost) { h.add("configmaps", statusOf(testNow.Add(-48*time.Hour))) }, ScalerAbsent, ""},
		{"a status with a date that cannot be read", func(h *fakeHost) {
			m := statusOf(testNow)
			m.Annotations[statusUpdated] = "yesterday"
			h.add("configmaps", m)
		}, ScalerUnread, ""},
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
