package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/apps"
	"github.com/thonicdev/kubetower/internal/cluster/clustertest"
	"github.com/thonicdev/kubetower/internal/metrics"
)

// appsCluster serves one part-of application, shop: a Deployment wanting two
// pods with one ready, and its two pods. Every other list is empty.
type appsCluster struct{}

func (c appsCluster) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	shop := map[string]string{apps.LabelPartOf: "shop"}
	list := func(kind, version string, items any) {
		_ = json.NewEncoder(w).Encode(map[string]any{"kind": kind, "apiVersion": version,
			"metadata": map[string]any{}, "items": items})
	}
	switch {
	case r.Method != http.MethodGet:
		http.Error(w, "read only", http.StatusMethodNotAllowed)
	case strings.HasSuffix(r.URL.Path, "/deployments"):
		list("DeploymentList", "apps/v1", []appsv1.Deployment{{
			ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "shop", Labels: shop,
				CreationTimestamp: metav1.NewTime(time.Now().Add(-400 * time.Hour))},
			Spec: appsv1.DeploymentSpec{Replicas: ptr.To(int32(2)), Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "web"}}}},
			// Its rollout done: one pod short with nothing to account for it.
			Status: appsv1.DeploymentStatus{Replicas: 2, UpdatedReplicas: 2, ReadyReplicas: 1},
		}})
	case strings.HasSuffix(r.URL.Path, "/replicasets"):
		// Its one rollout, three days ago.
		list("ReplicaSetList", "apps/v1", []appsv1.ReplicaSet{{ObjectMeta: metav1.ObjectMeta{Name: "web-5d8b", Namespace: "shop",
			CreationTimestamp: metav1.NewTime(time.Now().Add(-72 * time.Hour)),
			Annotations:       map[string]string{"deployment.kubernetes.io/revision": "1"},
			OwnerReferences: []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "Deployment",
				Name: "web", UID: "d", Controller: ptr.To(true)}}}}})
	case strings.HasSuffix(r.URL.Path, "/pods"):
		var pods []corev1.Pod
		for _, name := range []string{"web-5d8b-a", "web-5d8b-b"} {
			// Made by that rollout: the one not ready has been so for days.
			pods = append(pods, corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "shop",
				CreationTimestamp: metav1.NewTime(time.Now().Add(-72 * time.Hour)),
				Labels:            map[string]string{"app": "web", "pod-template-hash": "5d8b"},
				OwnerReferences: []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "ReplicaSet",
					Name: "web-5d8b", UID: "u", Controller: ptr.To(true)}}}})
		}
		list("PodList", "v1", pods)
	case strings.HasSuffix(r.URL.Path, "/secrets"):
		list("PartialObjectMetadataList", "meta.k8s.io/v1", []any{})
	case strings.HasSuffix(r.URL.Path, "/ingresses"):
		list("IngressList", "networking.k8s.io/v1", []any{})
	default:
		list("List", "v1", []any{})
	}
}

// podsUsing is metrics-server answering a figure for each of shop's pods.
type podsUsing struct{ fail bool }

func (u podsUsing) PodUsage(_ context.Context, _, namespace string) (map[string]metrics.Usage, error) {
	if u.fail {
		return nil, errors.New("no metrics backend")
	}
	// Keyed as metrics-server's answer is: the pod's name within one
	// namespace, "<namespace>/<name>" across all.
	key := func(pod string) string { return "shop/" + pod }
	if namespace != "" {
		key = func(pod string) string { return pod }
	}
	return map[string]metrics.Usage{
		key("web-5d8b-a"): {CPUMillicores: 200, MemoryBytes: 256 << 20},
		key("web-5d8b-b"): {CPUMillicores: 50, MemoryBytes: 256 << 20},
		key("other"):      {CPUMillicores: 900, MemoryBytes: 1 << 30},
	}, nil
}

func (podsUsing) NodeUsage(context.Context, string) (map[string]metrics.Usage, error) {
	return nil, errors.New("not used")
}

func (podsUsing) ContainerUsage(context.Context, string, string) (map[string]metrics.Usage, error) {
	return nil, errors.New("not used")
}

func appsServer(t *testing.T, c appsCluster, usage Usage) *Server {
	t.Helper()
	t.Setenv("KT_IN_CONTAINER", "0")
	served := clustertest.Serve(t, "prod", c)
	server := serverOver(t, served.Kubeconfig)
	server.usage = usage
	return server
}

func TestTheApplicationsAreReadWithTheirHealthAndUsage(t *testing.T) {
	for _, namespaces := range [][]string{nil, {"shop"}} {
		server := appsServer(t, appsCluster{}, podsUsing{})
		got, fail := apiReads{server}.Applications(context.Background(), "prod", namespaces)
		if fail != nil {
			t.Fatalf("%v: the list failed: %+v", namespaces, fail.Reason)
		}
		if len(got.Apps) != 1 {
			t.Fatalf("%v: applications = %+v, want shop alone", namespaces, got.Apps)
		}
		a := got.Apps[0]
		if a.Name != "shop" || a.Origin != "part-of" || a.Health != "degraded" || a.Workloads != 1 ||
			a.Ready != 1 || a.Desired != 2 || a.DeployedAge != "3d" || a.DeployedBy != "Deployment/web" {
			t.Errorf("%v: shop = %+v, want part-of, degraded, 1 workload, 1/2, deployed 3d by its Deployment", namespaces, a)
		}
		// Its two pods' figures, never the third pod's, which is not its own.
		if a.CPU != "250m" || a.Memory != "512 MiB" {
			t.Errorf("%v: usage = %q %q, want 250m and 512 MiB", namespaces, a.CPU, a.Memory)
		}
		if len(got.Unread) != 0 || got.AccessNote != "" {
			t.Errorf("%v: unread %+v, note %q, want every kind read whole", namespaces, got.Unread, got.AccessNote)
		}
	}
}

// No metrics backend: the usage is absent, never a zero.
func TestAnApplicationNothingMeasuredHasNoUsage(t *testing.T) {
	server := appsServer(t, appsCluster{}, podsUsing{fail: true})
	got, fail := apiReads{server}.Applications(context.Background(), "prod", nil)
	if fail != nil || len(got.Apps) != 1 {
		t.Fatalf("the list = %+v, %+v", got, fail)
	}
	if a := got.Apps[0]; a.CPU != "" || a.Memory != "" {
		t.Errorf("usage = %q %q, want none", a.CPU, a.Memory)
	}
}

// A kind too large, or too wide to narrow, across every namespace names
// itself for the choose-namespace answer; every kind read names nothing.
func TestAKindTooLargeAcrossTheClusterIsNamed(t *testing.T) {
	read := []apps.KindRead{{Kind: apps.KindDeployment, State: apps.Read}, {Kind: apps.KindPod, State: apps.Denied}}
	if got := chooseNamespace(read); got != "" {
		t.Errorf("every kind read or refused: %q, want nothing", got)
	}
	wide := append(read, apps.KindRead{Kind: apps.KindSecret, State: apps.ChooseNamespace},
		apps.KindRead{Kind: apps.KindPod, State: apps.ChooseNamespace})
	if got := chooseNamespace(wide); got != "Secret and Pod" {
		t.Errorf("chooseNamespace = %q, want the two kinds named", got)
	}
}

// A kind read for the card only never asks for a namespace: it costs the
// date, not the list.
func TestASignalKindTooLargeDoesNotAskForANamespace(t *testing.T) {
	kinds := []apps.KindRead{{Kind: apps.KindDeployment, State: apps.Read},
		{Kind: apps.KindReplicaSet, State: apps.ChooseNamespace}, {Kind: apps.KindJob, State: apps.ChooseNamespace},
		{Kind: apps.KindControllerRevision, State: apps.ChooseNamespace}}
	if got := chooseNamespace(kinds); got != "" {
		t.Errorf("chooseNamespace = %q, want nothing", got)
	}
}

// Not one kind of workload read: the list fails, never "no application".
// Every one refused is the person's denial.
func TestNoWorkloadReadIsTheListsFailure(t *testing.T) {
	var denied, mixed []apps.KindRead
	for _, k := range []string{apps.KindDeployment, apps.KindStatefulSet, apps.KindDaemonSet, apps.KindCronJob, apps.KindPod} {
		denied = append(denied, apps.KindRead{Kind: k, State: apps.Denied})
		mixed = append(mixed, apps.KindRead{Kind: k, State: apps.Failed})
	}
	denied = append(denied, apps.KindRead{Kind: apps.KindService, State: apps.Read})
	fail := noWorkloadRead(denied)
	if fail == nil || fail.State != api.StateUnreadable || fail.Reason.Code != api.CodeReadDenied {
		t.Fatalf("every workload kind denied = %+v, want unreadable, read denied", fail)
	}
	if fail := noWorkloadRead(mixed); fail == nil || fail.State != api.StateUnreadable {
		t.Errorf("every workload kind failed = %+v, want unreadable", fail)
	}
	one := append([]apps.KindRead{}, denied...)
	one[4].State = apps.Read
	if fail := noWorkloadRead(one); fail != nil {
		t.Errorf("one kind read = %+v, want the list drawn", fail)
	}
}
