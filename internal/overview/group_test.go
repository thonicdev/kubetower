package overview

import (
	"context"
	"reflect"
	"slices"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/cluster"
)

// The page of the Workloads heading.

var gradedKinds = []GroupKind{{Slug: "pods"}, {Slug: "deployments"}, {Slug: "statefulsets"},
	{Slug: "daemonsets"}, {Slug: "jobs"}, {Slug: "cronjobs"}}

func workloadsGroup(t *testing.T, c *cluster.Client, namespaces ...string) Group {
	t.Helper()
	got, err := WorkloadsGroup(context.Background(), accesstest.Allow(), c, namespaces, gradedKinds)
	if err != nil {
		t.Fatalf("WorkloadsGroup: %v", err)
	}
	return got
}

func tileOf(t *testing.T, g Group, slug string) GroupTile {
	t.Helper()
	for _, tile := range g.Tiles {
		if tile.Slug == slug {
			return tile
		}
	}
	t.Fatalf("no tile for %s in %+v", slug, g.Tiles)
	return GroupTile{}
}

func deployment(namespace, name string, want, ready int32) *appsv1.Deployment {
	return &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name},
		Spec: appsv1.DeploymentSpec{Replicas: &want}, Status: appsv1.DeploymentStatus{ReadyReplicas: ready}}
}

// crashing is a pod in back-off, controlled by owner where it has one.
func crashing(namespace, name, kind, owner string, labels map[string]string) *corev1.Pod {
	out := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name, Labels: labels},
		Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "app"}}},
		Status: corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{{Name: "app",
			State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}}}}}}
	if kind != "" {
		yes := true
		out.OwnerReferences = []metav1.OwnerReference{{Kind: kind, Name: owner, Controller: &yes}}
	}
	return out
}

var hash = map[string]string{"pod-template-hash": "7d9f"}

func TestTheWorkloadsPageCountsWhatIsWrongByWord(t *testing.T) {
	yes := true
	got := workloadsGroup(t, client(
		deployment("shop", "down", 2, 0), deployment("shop", "short", 3, 2), deployment("shop", "fine", 1, 1),
		deployment("shop", "scaled-to-zero", 0, 0),
		&batchv1.CronJob{ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "nightly"}, Spec: batchv1.CronJobSpec{Suspend: &yes}},
	))
	d := tileOf(t, got, "deployments")
	want := []WrongCount{{Count: 2, Word: "not ready", Class: ClassBad}}
	if d.Total != 4 || !reflect.DeepEqual(d.Wrong, want) {
		t.Errorf("deployments: %+v; want 4 and %+v", d, want)
	}
	if c := tileOf(t, got, "cronjobs"); c.Total != 1 || len(c.Wrong) != 0 || c.Note != "1 suspended" {
		t.Errorf("cronjobs: %+v; want 1 suspended as a note: a suspension is a decision", c)
	}
	if s := cronJobSummary([]batchv1.CronJob{{Spec: batchv1.CronJobSpec{Suspend: &yes}}}); s.Class != ClassMuted || s.Note != "1 suspended" {
		t.Errorf("the cluster's page: %+v; want 1 suspended, in gray", s)
	}
	if len(got.Trouble) != 2 || got.Trouble[0].Name != "down" {
		t.Errorf("trouble: %+v; want the one with nothing ready first, and no row for a suspension", got.Trouble)
	}
}

func TestAListedWorkloadSaysWhyItsPodsAreDown(t *testing.T) {
	got := workloadsGroup(t, client(
		deployment("shop", "checkout-api", 1, 0),
		crashing("shop", "checkout-api-7d9f-x", "ReplicaSet", "checkout-api-7d9f", hash),
		// The same name in another namespace is not this Deployment's pod.
		crashing("billing", "checkout-api-7d9f-y", "ReplicaSet", "checkout-api-7d9f", hash),
		crashing("shop", "alone", "", "", nil),
	))
	rows := map[string]string{}
	for _, row := range got.Trouble {
		rows[row.Kind+" "+row.Namespace+"/"+row.Name] = row.Detail
	}
	want := map[string]string{
		"Deployment shop/checkout-api":    "0 of 1 replicas ready · CrashLoopBackOff",
		"Pod billing/checkout-api-7d9f-y": "CrashLoopBackOff",
		"Pod shop/alone":                  "CrashLoopBackOff",
	}
	if !reflect.DeepEqual(rows, want) {
		t.Errorf("rows: %v; want %v", rows, want)
	}
	if p := tileOf(t, got, "pods"); p.Total != 3 || len(p.Wrong) != 1 || p.Wrong[0].Count != 3 || p.Wrong[0].Word != "crash looping" {
		t.Errorf("pods: %+v; every pod is counted, folded into a row or not", p)
	}
}

func TestARefusedListTakesOnlyItsOwnTile(t *testing.T) {
	for _, slug := range []string{"pods", "deployments"} {
		got := workloadsGroup(t, refuses(slug, deployment("shop", "down", 2, 0), crashing("shop", "alone", "", "", nil)))
		for _, tile := range got.Tiles {
			if (tile.Err != nil) != (tile.Slug == slug) {
				t.Errorf("%s refused: the tile of %s has error %v", slug, tile.Slug, tile.Err)
			}
		}
		if len(got.Trouble) != 1 {
			t.Errorf("%s refused: trouble %+v; what was read is still listed", slug, got.Trouble)
		}
	}
}

func TestTheWorkloadsPageKeepsToTheNamespacesChosen(t *testing.T) {
	c := client(deployment("a", "one", 1, 0), deployment("b", "two", 1, 0), deployment("c", "three", 1, 0),
		crashing("c", "alone", "", "", nil))
	for _, tc := range []struct{ chosen, want []string }{
		{nil, []string{"alone", "one", "three", "two"}}, {[]string{"a"}, []string{"one"}}, {[]string{"a", "b"}, []string{"one", "two"}},
	} {
		var names []string
		for _, row := range workloadsGroup(t, c, tc.chosen...).Trouble {
			names = append(names, row.Name)
		}
		slices.Sort(names)
		if !slices.Equal(names, tc.want) {
			t.Errorf("in %v: %v; want %v", tc.chosen, names, tc.want)
		}
	}
}

// The pods' tile says why, the cluster's page says how many: the same pods.
func TestThePodsTileCountsThePodsTheClusterPageCounts(t *testing.T) {
	pods := []corev1.Pod{
		*crashing("shop", "a", "", "", nil), *crashing("shop", "b", "", "", nil),
		{ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "waiting"}, Status: corev1.PodStatus{Phase: corev1.PodPending}},
		{ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "done"}, Status: corev1.PodStatus{Phase: corev1.PodSucceeded}},
	}
	got := workloadsGroup(t, client(&pods[0], &pods[1], &pods[2], &pods[3]))
	wrong := 0
	for _, one := range tileOf(t, got, "pods").Wrong {
		wrong += one.Count
	}
	if s := podSummary(pods); wrong != 3 || wrong != s.Total-s.Healthy {
		t.Errorf("the tile counts %d pods in trouble, the cluster's page %d; want 3 on both", wrong, s.Total-s.Healthy)
	}
}
