package apps

import (
	"context"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/thonicdev/kubetower/internal/access/accesstest"
)

var t0 = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// scaled is a Deployment wanting want pods with ready of them ready.
func scaled(ns, name string, labels map[string]string, want, ready int32) *appsv1.Deployment {
	d := deploy(ns, name, labels, nil, kv("app="+name), corev1.PodSpec{})
	d.Spec.Replicas = ptr.To(want)
	d.Status.ReadyReplicas = ready
	d.CreationTimestamp = metav1.NewTime(t0)
	return d
}

func scaledSts(ns, name string, labels map[string]string, want, ready int32) *appsv1.StatefulSet {
	s := sts(ns, name, labels, kv("app="+name))
	s.Spec.Replicas = ptr.To(want)
	s.Status.ReadyReplicas = ready
	s.CreationTimestamp = metav1.NewTime(t0)
	return s
}

func readyPod(p *corev1.Pod, ready bool) *corev1.Pod {
	state := corev1.ConditionFalse
	if ready {
		state = corev1.ConditionTrue
	}
	p.Status.Phase = corev1.PodRunning
	p.Status.Conditions = []corev1.PodCondition{{Type: corev1.PodReady, Status: state}}
	return p
}

func statusByName(t *testing.T, apps []App) map[string]Status {
	t.Helper()
	out := map[string]Status{}
	for _, a := range apps {
		out[a.Name] = a.Status
	}
	return out
}

func TestEveryWorkloadReadyIsHealthy(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	ds := &appsv1.DaemonSet{ObjectMeta: om("shop", "agent", shop, nil),
		Spec:   appsv1.DaemonSetSpec{Template: podTemplate(kv("app=agent"), corev1.PodSpec{})},
		Status: appsv1.DaemonSetStatus{DesiredNumberScheduled: 3, NumberReady: 3}}
	got := statusByName(t, grouped(t, scaled("shop", "web", shop, 2, 2), scaledSts("shop", "db", shop, 1, 1), ds,
		cron("shop", "nightly", shop, corev1.PodSpec{})))["shop"]
	if got.Health != Healthy || got.Workloads != 4 || got.Ready != 6 || got.Desired != 6 || len(got.Unread) != 0 {
		t.Errorf("status = %+v, want healthy, 4 workloads, 6/6, nothing unread", got)
	}
}

func TestAWorkloadShortOfReadyPodsIsDegraded(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	got := statusByName(t, grouped(t, scaled("shop", "web", shop, 3, 2), scaledSts("shop", "db", shop, 1, 1)))["shop"]
	if got.Health != Degraded || got.Ready != 3 || got.Desired != 4 {
		t.Errorf("status = %+v, want degraded 3/4", got)
	}
}

// A bare pod not ready is degraded; one that finished wants nothing.
func TestABarePodNotReadyIsDegraded(t *testing.T) {
	notReady := readyPod(&corev1.Pod{ObjectMeta: om("tools", "debug", nil, nil)}, false)
	done := &corev1.Pod{ObjectMeta: om("batch", "once", nil, nil), Status: corev1.PodStatus{Phase: corev1.PodSucceeded}}
	got := statusByName(t, grouped(t, notReady, done))
	if s := got["tools"]; s.Health != Degraded || s.Ready != 0 || s.Desired != 1 {
		t.Errorf("tools = %+v, want degraded 0/1", s)
	}
	if s := got["batch"]; s.Health != Healthy || s.Desired != 0 {
		t.Errorf("batch = %+v, want healthy 0/0", s)
	}
}

func TestEveryDeploymentAndStatefulSetAtZeroIsStopped(t *testing.T) {
	game := kv(LabelPartOf + "=valheim")
	ds := &appsv1.DaemonSet{ObjectMeta: om("games", "exporter", game, nil),
		Spec:   appsv1.DaemonSetSpec{Template: podTemplate(kv("app=exporter"), corev1.PodSpec{})},
		Status: appsv1.DaemonSetStatus{DesiredNumberScheduled: 1, NumberReady: 1}}
	got := statusByName(t, grouped(t, scaled("games", "server", game, 0, 0), scaledSts("games", "world", game, 0, 0), ds))
	if s := got["valheim"]; s.Health != Stopped {
		t.Errorf("valheim = %+v, want stopped: a DaemonSet is left running", s)
	}
	half := kv(LabelPartOf + "=half")
	got = statusByName(t, grouped(t, scaled("games", "a", half, 0, 0), scaled("games", "b", half, 1, 1)))
	if s := got["half"]; s.Health != Healthy {
		t.Errorf("half = %+v, want healthy: one Deployment still runs", s)
	}
	only := &appsv1.DaemonSet{ObjectMeta: om("node", "agent", nil, nil),
		Spec: appsv1.DaemonSetSpec{Template: podTemplate(nil, corev1.PodSpec{})}}
	got = statusByName(t, grouped(t, only))
	if s := got["node"]; s.Health == Stopped {
		t.Errorf("node = %+v: an application with nothing to scale is never stopped", s)
	}
}

// A kind the health is read from that was not read leaves the health
// unknown, never healthy; one that was degraded stays degraded.
func TestAnUnreadKindLeavesTheHealthUnknown(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	objects := objectsOf(t, scaled("shop", "web", shop, 1, 1), scaled("bad", "api", nil, 2, 0))
	got := statusByName(t, group(objects, map[string]bool{KindPod: true, KindIngress: true}))
	s := got["shop"]
	if s.Health != Unknown || len(s.Unread) != 1 || s.Unread[0].Kind != KindPod || !s.EntryUnread {
		t.Errorf("shop = %+v, want unknown, Pods unread, the entry point unread", s)
	}
	if s := got["bad"]; s.Health != Degraded || len(s.Unread) != 1 {
		t.Errorf("bad = %+v, want degraded with the Pods unread beside it", s)
	}
	// A stopped application is not stopped where its Deployments went unread.
	objects = objectsOf(t, scaledSts("games", "world", kv(LabelPartOf+"=valheim"), 0, 0))
	got = statusByName(t, group(objects, map[string]bool{KindDeployment: true}))
	if s := got["valheim"]; s.Health != Unknown {
		t.Errorf("valheim = %+v, want unknown: a Deployment of it may run", s)
	}
}

// The pods of a Deployment the person may not list stand for it: how many
// are ready is seen, how many it wants is not.
func TestPodsStandingForAnUnreadDeploymentAreUnknown(t *testing.T) {
	pod := readyPod(controlled("shop", "web-5d8b-a", "ReplicaSet", "web-5d8b", kv("pod-template-hash=5d8b"), corev1.PodSpec{}), true)
	got := statusByName(t, group(objectsOf(t, pod), map[string]bool{KindDeployment: true}))["shop"]
	if got.Health != Unknown || got.Workloads != 1 || len(got.Pods) != 1 {
		t.Errorf("status = %+v, want unknown, one workload, its pod", got)
	}
	var named bool
	for _, p := range got.Unread {
		named = named || (p.Kind == KindDeployment && p.Name == "web")
	}
	if !named {
		t.Errorf("unread = %+v, want Deployment web named", got.Unread)
	}
}

// An operator's pods stand for their controller, which wants the pods that
// have not finished.
func TestPodsOfAnOperatorCountAsTheirController(t *testing.T) {
	got := statusByName(t, grouped(t,
		readyPod(controlled("db", "pg-1", "Cluster", "pg", nil, corev1.PodSpec{}), true),
		readyPod(controlled("db", "pg-2", "Cluster", "pg", nil, corev1.PodSpec{}), false),
	))["db"]
	if got.Health != Degraded || got.Workloads != 1 || got.Ready != 1 || got.Desired != 2 {
		t.Errorf("status = %+v, want degraded, one workload, 1/2", got)
	}
}

func TestThePodsOfAWorkloadAreItsOwn(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	got := statusByName(t, grouped(t,
		scaled("shop", "web", shop, 2, 2),
		controlled("shop", "web-5d8b-a", "ReplicaSet", "web-5d8b", kv("pod-template-hash=5d8b"), corev1.PodSpec{}),
		controlled("shop", "web-5d8b-b", "ReplicaSet", "web-5d8b", kv("pod-template-hash=5d8b"), corev1.PodSpec{}),
		cron("shop", "nightly", shop, corev1.PodSpec{}),
		controlled("shop", "nightly-29000000-a", "Job", "nightly-29000000", nil, corev1.PodSpec{}),
		controlled("other", "x-1", "ReplicaSet", "x-1a", kv("pod-template-hash=1a"), corev1.PodSpec{}),
	))["shop"]
	want := "shop/nightly-29000000-a shop/web-5d8b-a shop/web-5d8b-b"
	if strings.Join(got.Pods, " ") != want {
		t.Errorf("pods = %v, want %s", got.Pods, want)
	}
}

// An Ingress host comes before a LoadBalancer's address; https where its TLS
// names the host.
func TestTheEntryPointIsAnIngressHostBeforeALoadBalancer(t *testing.T) {
	game := kv(LabelPartOf + "=minecraft")
	lb := svc("games", "mc", game, kv("app=server"))
	lb.Spec.Type = corev1.ServiceTypeLoadBalancer
	lb.Spec.Ports = []corev1.ServicePort{{Port: 25565}}
	lb.Status.LoadBalancer.Ingress = []corev1.LoadBalancerIngress{{IP: "10.0.40.11"}}
	got := statusByName(t, grouped(t, scaled("games", "server", game, 1, 1), lb))["minecraft"]
	if got.Entry == nil || got.Entry.Text != "10.0.40.11:25565" || got.Entry.Href != "" || got.Entry.Kind != KindService {
		t.Errorf("entry = %+v, want the LoadBalancer's address and port, no link", got.Entry)
	}

	in := ingress("games", "map", "mc", "")
	in.Labels = game
	in.Spec.Rules[0].Host = "map.home.lan"
	in.Spec.TLS = []networkingv1.IngressTLS{{Hosts: []string{"map.home.lan"}, SecretName: "tls"}}
	got = statusByName(t, grouped(t, scaled("games", "server", game, 1, 1), lb, in))["minecraft"]
	if got.Entry == nil || got.Entry.Text != "map.home.lan" || got.Entry.Href != "https://map.home.lan" {
		t.Errorf("entry = %+v, want the Ingress host over https", got.Entry)
	}

	wild := ingress("games", "wild", "mc", "")
	wild.Labels = game
	wild.Spec.Rules[0].Host = "*.home.lan"
	got = statusByName(t, grouped(t, scaled("games", "server", game, 1, 1), wild))["minecraft"]
	if got.Entry == nil || got.Entry.Href != "" {
		t.Errorf("entry = %+v, want a wildcard host shown and opening nothing", got.Entry)
	}
}

func TestTheLastDeploymentIsTheNewestRollout(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	web := scaled("shop", "web", shop, 1, 1)
	web.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing,
		LastUpdateTime: metav1.NewTime(t0.Add(48 * time.Hour))}}
	db := scaledSts("shop", "db", shop, 1, 1)
	db.CreationTimestamp = metav1.NewTime(t0.Add(24 * time.Hour))
	// The older one first: the newest wins whatever the order.
	got := statusByName(t, grouped(t, db, web))["shop"]
	if !got.Deployed.Equal(t0.Add(48*time.Hour)) || got.DeployedBy != "Deployment/web" {
		t.Errorf("deployed = %v by %q, want the Deployment's rollout", got.Deployed, got.DeployedBy)
	}
}

// Discover names, on an application's unread kind, what became of its read.
func TestAnUnreadKindCarriesItsState(t *testing.T) {
	reviews := &accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
		return q.Attributes.Resource != "pods", nil
	}}
	client, _ := clientOf(&secretsAPI{}, fixtureCluster()...)
	got, err := Discover(context.Background(), reviews.Gate(), client,
		Options{ClusterNamespaces: []string{"default", "games", "tools"}})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	for _, a := range got.Apps {
		if len(a.Status.Unread) != 1 || a.Status.Unread[0].State != Denied || a.Status.Health == Healthy {
			t.Errorf("%s = %+v, want the Pods denied, never healthy", a.Name, a.Status)
		}
	}
}

// Two namespaces' reads are one: a Helm release over both is one
// application, and a kind is read only where both read it.
func TestMergeJoinsAnApplicationReadInTwoNamespaces(t *testing.T) {
	release := kv(AnnotationRelease+"=shop", AnnotationReleaseNS+"=shop")
	web := scaled("shop", "web", nil, 2, 2)
	web.Annotations = release
	db := scaledSts("shop-db", "db", nil, 1, 0)
	db.Annotations = release
	a := Discovery{Namespace: "shop", Apps: group(objectsOf(t, web), nil), Kinds: []KindRead{{Kind: KindPod, State: Read}}}
	b := Discovery{Namespace: "shop-db", Apps: group(objectsOf(t, db), nil),
		Kinds: []KindRead{{Kind: KindPod, State: Denied}}}
	got := Merge([]Discovery{a, b})
	if len(got.Apps) != 1 {
		t.Fatalf("apps = %+v, want one", appKeys(got.Apps))
	}
	s := got.Apps[0].Status
	if s.Health != Degraded || s.Workloads != 2 || s.Ready != 2 || s.Desired != 3 ||
		strings.Join(got.Apps[0].Namespaces, ",") != "shop,shop-db" {
		t.Errorf("merged = %+v in %v, want degraded 2/3 over both namespaces", s, got.Apps[0].Namespaces)
	}
	if len(got.Kinds) != 1 || got.Kinds[0].State != Denied || got.Namespace != "shop,shop-db" {
		t.Errorf("kinds = %+v namespace %q, want the Pods denied, both namespaces", got.Kinds, got.Namespace)
	}
}
