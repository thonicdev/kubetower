package apps

import (
	"context"
	"errors"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	k8stesting "k8s.io/client-go/testing"
	"k8s.io/utils/ptr"

	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/cluster"
)

// The page of one application: what each member is, each workload's
// rollout, and the kinds read for the page alone.

func custom(kind, ns, name string, labels map[string]string, fields map[string]any) *unstructured.Unstructured {
	u := &unstructured.Unstructured{Object: map[string]any{}}
	for k, v := range fields {
		u.Object[k] = v
	}
	u.SetKind(kind)
	u.SetNamespace(ns)
	u.SetName(name)
	u.SetLabels(labels)
	return u
}

func route(ns, name string, hosts []any, services ...string) *unstructured.Unstructured {
	var refs []any
	for _, s := range services {
		refs = append(refs, map[string]any{"name": s, "port": int64(80)})
	}
	u := custom(KindHTTPRoute, ns, name, nil, map[string]any{"spec": map[string]any{
		"hostnames": hosts,
		"rules":     []any{map[string]any{"backendRefs": refs}},
	}})
	u.SetAPIVersion("gateway.networking.k8s.io/v1")
	return u
}

func certificate(ns, name, secret, ready, reason string) *unstructured.Unstructured {
	status := map[string]any{}
	if ready != "" {
		status["conditions"] = []any{map[string]any{"type": "Ready", "status": ready, "reason": reason}}
	}
	u := custom(KindCertificate, ns, name, nil, map[string]any{
		"spec": map[string]any{"secretName": secret}, "status": status})
	u.SetAPIVersion("cert-manager.io/v1")
	return u
}

func database(ns, name string, labels map[string]string, instances, ready int64, phase string) *unstructured.Unstructured {
	u := custom(KindDatabase, ns, name, labels, map[string]any{
		"spec":   map[string]any{"instances": instances},
		"status": map[string]any{"readyInstances": ready, "phase": phase}})
	u.SetAPIVersion("postgresql.cnpg.io/v1")
	return u
}

func policy(ns, name string, selector map[string]string, types ...networkingv1.PolicyType) *networkingv1.NetworkPolicy {
	return &networkingv1.NetworkPolicy{ObjectMeta: om(ns, name, nil, nil), Spec: networkingv1.NetworkPolicySpec{
		PodSelector: metav1.LabelSelector{MatchLabels: selector}, PolicyTypes: types}}
}

func memberOf(t *testing.T, apps []App, app, kind, name string) Member {
	t.Helper()
	for _, a := range apps {
		if a.Name != app {
			continue
		}
		for _, m := range a.Members {
			if m.Kind == kind && m.Name == name {
				return m
			}
		}
	}
	t.Fatalf("%s has no %s %s: %v", app, kind, name, layout(apps))
	return Member{}
}

func appNamed(t *testing.T, apps []App, name string) App {
	t.Helper()
	for _, a := range apps {
		if a.Name == name {
			return a
		}
	}
	t.Fatalf("no application %s in %v", name, appKeys(apps))
	return App{}
}

// An HTTPRoute joins the applications of the Services it sends to, a
// NetworkPolicy those of the pods it selects (an empty selector selects every
// pod of its namespace), a Certificate those of the Secret it writes.
func TestThePagesKindsJoinWhatTheyServe(t *testing.T) {
	shop, blog := kv(LabelPartOf+"=shop"), kv(LabelPartOf+"=blog")
	got := grouped(t,
		deploy("web", "shop", shop, nil, kv("app=shop"), corev1.PodSpec{}),
		deploy("web", "blog", blog, nil, kv("app=blog"), corev1.PodSpec{}),
		svc("web", "shop", nil, kv("app=shop")),
		ingress("web", "shop", "shop", "shop-tls"),
		route("web", "shop-route", []any{"shop.example.com"}, "shop"),
		route("web", "nowhere", []any{"x.example.com"}, "missing"),
		policy("web", "shop-only", kv("app=shop"), networkingv1.PolicyTypeIngress, networkingv1.PolicyTypeEgress),
		policy("web", "default-deny", nil),
		certificate("web", "shop-cert", "shop-tls", "True", "Ready"),
		certificate("web", "stray", "nobody-uses", "True", "Ready"),
	)
	sameLines(t, "the page's kinds", layout(got), []string{
		"part-of:blog@web Deployment web/blog claim",
		"part-of:blog@web NetworkPolicy web/default-deny selector shared-with part-of:shop@web",
		"part-of:shop@web Certificate web/shop-cert reference",
		"part-of:shop@web Deployment web/shop claim",
		"part-of:shop@web HTTPRoute web/shop-route selector",
		"part-of:shop@web Ingress web/shop selector",
		"part-of:shop@web NetworkPolicy web/default-deny selector shared-with part-of:blog@web",
		"part-of:shop@web NetworkPolicy web/shop-only selector",
		"part-of:shop@web Service web/shop selector",
	})
	if f := memberOf(t, got, "shop", KindNetworkPolicy, "shop-only").Facts; f.State != "Ingress, Egress" {
		t.Errorf("shop-only's state = %q, want both directions", f.State)
	}
	if f := memberOf(t, got, "shop", KindNetworkPolicy, "default-deny").Facts; f.State != "Ingress" {
		t.Errorf("a policy naming no type = %q, want Ingress, as the API server reads it", f.State)
	}
	if f := memberOf(t, got, "shop", KindHTTPRoute, "shop-route").Facts; len(f.Hosts) != 1 || f.Hosts[0] != "shop.example.com" {
		t.Errorf("the route's hosts = %v", f.Hosts)
	}
}

// A Secret claimed by an application takes its Certificate with it, even
// where no workload mounts it.
func TestACertificateFollowsTheSecretItWrites(t *testing.T) {
	got := grouped(t,
		deploy("web", "shop", kv(LabelPartOf+"=shop"), nil, kv("app=shop"), corev1.PodSpec{}),
		secret("web", "shop-tls", kv(LabelPartOf+"=shop"), nil),
		certificate("web", "shop-cert", "shop-tls", "False", "Failed"),
	)
	m := memberOf(t, got, "shop", KindCertificate, "shop-cert")
	if m.Via != ViaReference || m.Facts.Check == nil || m.Facts.Check.State != CheckFailing ||
		m.Facts.Check.Text != "Not ready: Failed" {
		t.Errorf("shop-cert = %+v, %+v, want a reference, failing with its reason", m, m.Facts.Check)
	}
	certs := appNamed(t, got, "shop").Status.Certificates
	if len(certs) != 1 || certs[0].Name != "shop-cert" || certs[0].State != CheckFailing {
		t.Errorf("shop's certificates = %+v, want shop-cert failing", certs)
	}
}

// A Certificate whose Secret is not there yet - still being issued, or not
// read - follows the workloads that mount it.
func TestACertificateFollowsTheWorkloadsOfASecretNotYetWritten(t *testing.T) {
	mounts := corev1.PodSpec{Volumes: []corev1.Volume{{Name: "tls",
		VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: "shop-tls"}}}}}
	got := grouped(t,
		deploy("web", "shop", kv(LabelPartOf+"=shop"), nil, kv("app=shop"), mounts),
		certificate("web", "shop-cert", "shop-tls", "", ""),
	)
	m := memberOf(t, got, "shop", KindCertificate, "shop-cert")
	if m.Via != ViaReference || m.Facts.Check == nil || m.Facts.Check.State != CheckProgressing {
		t.Errorf("shop-cert = %+v, %+v, want a reference, being issued", m, m.Facts.Check)
	}
}

// A Certificate's readiness: Ready True is ok, False failing, no condition
// yet is being issued.
func TestACertificateIsReadFromItsReadyCondition(t *testing.T) {
	for _, c := range []struct {
		ready, reason string
		want          CheckState
		text          string
	}{
		{"True", "Ready", CheckOK, "Ready"},
		{"False", "DoesNotExist", CheckFailing, "Not ready: DoesNotExist"},
		{"", "", CheckProgressing, "Issuing"},
	} {
		got := fromCertificate(certificate("web", "c", "s", c.ready, c.reason)).check
		if got.State != c.want || got.Text != c.text {
			t.Errorf("Ready=%q: %+v, want %s %q", c.ready, got, c.want, c.text)
		}
	}
}

// A database cluster read is given to the object its pods stand for: one
// member, in exactly the applications its pods are placed in, with the
// cluster's own reading. One with no pod is placed by its own claim.
func TestADatabaseClusterIsTheOneItsPodsStandFor(t *testing.T) {
	shop := kv(LabelPartOf + "=shop")
	got := grouped(t,
		controlled("shop", "pg-1", "Cluster", "pg", shop, corev1.PodSpec{}),
		controlled("shop", "pg-2", "Cluster", "pg", shop, corev1.PodSpec{}),
		database("shop", "pg", nil, 3, 2, "Waiting for the instances to become active"),
		database("shop", "orphan", shop, 1, 0, ""),
		database("other", "unclaimed", nil, 1, 1, healthyPhase),
	)
	sameLines(t, "database clusters", layout(got), []string{
		"part-of:shop@shop Cluster shop/orphan claim",
		"part-of:shop@shop Cluster shop/pg claim",
	})
	dbs := appNamed(t, got, "shop").Status.Databases
	if len(dbs) != 2 || dbs[0].Name != "orphan" || dbs[0].State != CheckProgressing ||
		dbs[1].Name != "pg" || dbs[1].State != CheckProgressing || !strings.HasPrefix(dbs[1].Text, "2/3") {
		t.Errorf("shop's databases = %+v, want orphan being created and pg progressing 2/3", dbs)
	}
	if f := memberOf(t, got, "shop", KindDatabase, "pg").Facts; !f.Counted || f.Check == nil || f.Check.Name != "pg" {
		t.Errorf("pg's facts = %+v, want its pods counted and its own reading", f)
	}
}

// A database cluster's state: every instance ready in the healthy phase is
// ok; fewer ready, failing; nothing written by the operator yet, being
// created; anything else on its way.
func TestADatabaseClusterIsReadFromItsInstancesAndPhase(t *testing.T) {
	for _, c := range []struct {
		instances, ready int64
		phase            string
		want             CheckState
	}{
		{3, 3, healthyPhase, CheckOK},
		{3, 3, "Upgrading cluster", CheckProgressing},
		{3, 1, "", CheckFailing},
		{3, 1, healthyPhase, CheckFailing},
		{3, 1, "Setting up primary", CheckProgressing},
		{3, 0, "Failed to create primary", CheckFailing},
		{3, 0, "", CheckProgressing},
		{1, 0, "", CheckProgressing},
	} {
		got := fromDatabase(database("db", "pg", nil, c.instances, c.ready, c.phase)).database
		if got.State != c.want {
			t.Errorf("%d/%d %q = %s, want %s", c.ready, c.instances, c.phase, got.State, c.want)
		}
	}
}

// A workload's rollout: done, under way, or stuck past its deadline.
func TestEachWorkloadsRolloutIsRead(t *testing.T) {
	done := scaled("web", "done", nil, 2, 2)
	done.Status.UpdatedReplicas, done.Status.Replicas = 2, 2
	moving := scaled("web", "moving", nil, 3, 3)
	moving.Status.UpdatedReplicas, moving.Status.Replicas = 1, 3
	old := scaled("web", "old", nil, 2, 2)
	old.Status.UpdatedReplicas, old.Status.Replicas = 2, 3
	stuck := scaled("web", "stuck", nil, 2, 1)
	stuck.Status.Conditions = []appsv1.DeploymentCondition{{Type: appsv1.DeploymentProgressing,
		Status: corev1.ConditionFalse, Reason: "ProgressDeadlineExceeded"}}
	unseen := scaled("web", "unseen", nil, 1, 1)
	unseen.Generation, unseen.Status.ObservedGeneration = 4, 3
	unseen.Status.UpdatedReplicas = 1
	for d, want := range map[*appsv1.Deployment]CheckState{
		done: CheckOK, moving: CheckProgressing, old: CheckProgressing, stuck: CheckFailing, unseen: CheckProgressing,
	} {
		if got := deploymentRollout(d); got.State != want {
			t.Errorf("Deployment %s = %+v, want %s", d.Name, got, want)
		}
	}
	if got := deploymentRollout(moving); got.Text != "1/3 updated" {
		t.Errorf("moving's text = %q", got.Text)
	}

	set := scaledSts("db", "pg", nil, 3, 3)
	set.Status.UpdatedReplicas = 1
	if got := statefulSetRollout(set); got.State != CheckProgressing {
		t.Errorf("StatefulSet 1/3 updated = %+v, want progressing", got)
	}
	set.Spec.UpdateStrategy.Type = appsv1.OnDeleteStatefulSetStrategyType
	if got := statefulSetRollout(set); got.State != CheckOK {
		t.Errorf("StatefulSet replaced by hand = %+v, want ok", got)
	}
	ds := &appsv1.DaemonSet{ObjectMeta: om("kube", "agent", nil, nil),
		Status: appsv1.DaemonSetStatus{DesiredNumberScheduled: 4, UpdatedNumberScheduled: 2}}
	if got := daemonSetRollout(ds); got.State != CheckProgressing || got.Text != "2/4 updated" {
		t.Errorf("DaemonSet 2/4 updated = %+v", got)
	}
	ds.Status.UpdatedNumberScheduled = 4
	if got := daemonSetRollout(ds); got.State != CheckOK {
		t.Errorf("DaemonSet updated everywhere = %+v, want ok", got)
	}

	app := appNamed(t, grouped(t, func() *appsv1.Deployment { stuck.Labels = kv(LabelPartOf + "=web"); return stuck }()), "web")
	if len(app.Status.Rollouts) != 1 || app.Status.Rollouts[0].State != CheckFailing {
		t.Errorf("the application's rollouts = %+v, want the stuck one", app.Status.Rollouts)
	}
}

// What each member is: a workload's images, pods and chart; a Service's
// type; a claim's phase and size; a CronJob's schedule.
func TestEachMemberSaysWhatItIs(t *testing.T) {
	labels := kv(LabelPartOf+"=shop", LabelChart+"=shop-1.4.2")
	d := scaled("shop", "api", labels, 2, 1)
	d.Spec.Template.Spec.Containers = []corev1.Container{{Name: "api", Image: "ghcr.io/shop/api:1.4"},
		{Name: "proxy", Image: "envoy:1.30"}, {Name: "again", Image: "envoy:1.30"}}
	lb := svc("shop", "api", nil, kv("app=api"))
	lb.Spec.Type = corev1.ServiceTypeLoadBalancer
	claim := pvc("shop", "data", kv(LabelPartOf+"=shop"))
	claim.Status.Phase = corev1.ClaimBound
	claim.Status.Capacity = corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("20Gi")}
	job := cron("shop", "backup", kv(LabelPartOf+"=shop"), corev1.PodSpec{})
	job.Spec.Suspend = ptr.To(true)
	got := grouped(t, d, lb, claim, job)

	api := memberOf(t, got, "shop", KindDeployment, "api").Facts
	if strings.Join(api.Images, " ") != "ghcr.io/shop/api:1.4 envoy:1.30" || api.Chart != "shop-1.4.2" ||
		!api.Counted || api.Ready != 1 || api.Desired != 2 {
		t.Errorf("api = %+v, want its two images once each, its chart and 1/2", api)
	}
	if f := memberOf(t, got, "shop", KindService, "api").Facts; f.State != "LoadBalancer" {
		t.Errorf("the Service = %+v, want its type", f)
	}
	if f := memberOf(t, got, "shop", KindPVC, "data").Facts; f.State != "Bound · 20Gi" {
		t.Errorf("the claim = %+v, want its phase and size", f)
	}
	if f := memberOf(t, got, "shop", KindCronJob, "backup").Facts; f.State != "0 3 * * * · suspended" {
		t.Errorf("the CronJob = %+v, want its schedule, suspended", f)
	}
}

// An HTTPRoute's hostnames are entry points, after an Ingress's and before
// a LoadBalancer's; a wildcard opens nothing.
func TestAnHTTPRoutesHostnamesAreEntryPoints(t *testing.T) {
	lb := svc("web", "shop", kv(LabelPartOf+"=shop"), kv("app=shop"))
	lb.Spec.Type = corev1.ServiceTypeLoadBalancer
	lb.Spec.Ports = []corev1.ServicePort{{Port: 443}}
	lb.Status.LoadBalancer.Ingress = []corev1.LoadBalancerIngress{{IP: "10.0.40.11"}}
	got := grouped(t,
		deploy("web", "shop", kv(LabelPartOf+"=shop"), nil, kv("app=shop"), corev1.PodSpec{}),
		lb,
		route("web", "shop", []any{"shop.example.com", "*.shop.example.com"}, "shop"),
	)
	s := appNamed(t, got, "shop").Status
	var lines []string
	for _, e := range s.Entries {
		lines = append(lines, e.Kind+" "+e.Text+" "+e.Href)
	}
	want := []string{
		"HTTPRoute *.shop.example.com ",
		"HTTPRoute shop.example.com https://shop.example.com",
		"Service 10.0.40.11:443 ",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("entries:\n%s\nwant:\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	if s.Entry == nil || s.Entry.Kind != KindHTTPRoute || s.Entry.Href != "" {
		t.Errorf("the first entry = %+v, want the route's", s.Entry)
	}
}

// Two namespaces' readings of one application keep both halves' checks and
// entry points.
func TestMergeKeepsTheChecksOfBothNamespaces(t *testing.T) {
	release := kv(AnnotationRelease+"=shop", AnnotationReleaseNS+"=shop")
	a := deploy("shop", "api", nil, release, kv("app=api"), corev1.PodSpec{})
	a.Spec.Replicas = ptr.To(int32(1))
	b := deploy("shop-db", "proxy", nil, release, kv("app=proxy"), corev1.PodSpec{})
	b.Spec.Replicas = ptr.To(int32(1))
	b.Status.UpdatedReplicas = 1
	one := Discovery{Namespace: "shop", Apps: grouped(t, a, certificate("shop", "c", "tls", "True", ""))}
	two := Discovery{Namespace: "shop-db", Apps: grouped(t, b,
		controlled("shop-db", "pg-1", "Cluster", "pg", nil, corev1.PodSpec{}),
		database("shop-db", "pg", nil, 1, 1, healthyPhase))}
	merged := Merge([]Discovery{one, two})
	app, ok := merged.Find(Key{Origin: Helm, Name: "shop", Namespace: "shop"})
	if !ok {
		t.Fatalf("no shop in %v", appKeys(merged.Apps))
	}
	if len(app.Status.Rollouts) != 2 || app.Status.Rollouts[0].Name != "api" || app.Status.Rollouts[1].Name != "proxy" {
		t.Errorf("rollouts = %+v, want both namespaces'", app.Status.Rollouts)
	}
	if _, ok := merged.Find(Key{Origin: Helm, Name: "shop", Namespace: "elsewhere"}); ok {
		t.Error("Find answered an application of another namespace")
	}
}

// detailClient is a cluster holding objects, with a dynamic client serving
// custom, or failing every custom list with customErr.
func detailClient(t *testing.T, objects []runtime.Object, custom []runtime.Object, customErr error) *cluster.Client {
	t.Helper()
	client, _ := clientOf(&secretsAPI{}, objects...)
	s := runtime.NewScheme()
	lists := map[schema.GroupVersionResource]string{
		HTTPRouteResource: "HTTPRouteList", HTTPRouteVersions[1]: "HTTPRouteList",
		CertificateResource: "CertificateList", DatabaseResource: "ClusterList",
	}
	dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(s, lists, custom...)
	if customErr != nil {
		dyn.PrependReactor("list", "*", func(k8stesting.Action) (bool, runtime.Object, error) { return true, nil, customErr })
	}
	client.Dynamic = dyn
	return client
}

func onePage() []runtime.Object {
	return []runtime.Object{
		deploy("shop", "web", kv(LabelPartOf+"=shop"), nil, kv("app=web"), corev1.PodSpec{}),
		svc("shop", "web", nil, kv("app=web")),
		policy("shop", "web", kv("app=web")),
	}
}

// With Detail, the page's four kinds are read and grouped; without, none is
// asked for, so the list costs what it did.
func TestDetailReadsThePagesKinds(t *testing.T) {
	customs := []runtime.Object{route("shop", "web", []any{"shop.example.com"}, "web")}
	client := detailClient(t, onePage(), customs, nil)
	got, err := Discover(context.Background(), accesstest.Allow(), client, Options{Namespace: "shop", Detail: true})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	states := kindStates(got)
	for _, kind := range DetailKinds {
		if states[kind].State != Read {
			t.Errorf("%s = %+v, want read", kind, states[kind])
		}
	}
	sameLines(t, "the page", layout(got.Apps), []string{
		"part-of:shop@shop Deployment shop/web claim",
		"part-of:shop@shop HTTPRoute shop/web selector",
		"part-of:shop@shop NetworkPolicy shop/web selector",
		"part-of:shop@shop Service shop/web selector",
	})

	list, err := Discover(context.Background(), accesstest.Allow(), client, Options{Namespace: "shop"})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	for _, kind := range DetailKinds {
		if _, asked := kindStates(list)[kind]; asked {
			t.Errorf("the list read %s", kind)
		}
	}
}

// A kind the cluster does not serve (its CRD not installed) is read and
// empty; a kind the person may not list is denied, and a failed read failed:
// never empty.
func TestAPagesKindIsEmptyUnservedDeniedOrFailed(t *testing.T) {
	notServed := errors.New("the server could not find the requested resource")
	client := detailClient(t, onePage(), nil, &notFoundErr{notServed})
	got, err := Discover(context.Background(), accesstest.Allow(), client, Options{Namespace: "shop", Detail: true})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	for _, kind := range []string{KindHTTPRoute, KindCertificate, KindDatabase} {
		if s := kindStates(got)[kind]; s.State != Read {
			t.Errorf("%s not served = %+v, want read and empty", kind, s)
		}
	}

	reviews := &accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
		return q.Attributes.Resource != "certificates" && q.Attributes.Resource != "networkpolicies", nil
	}}
	got, err = Discover(context.Background(), reviews.Gate(), detailClient(t, onePage(), nil, nil),
		Options{Namespace: "shop", Detail: true})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	states := kindStates(got)
	if states[KindCertificate].State != Denied || states[KindNetworkPolicy].State != Denied {
		t.Errorf("certificates %+v, policies %+v, want both denied", states[KindCertificate], states[KindNetworkPolicy])
	}
	if states[KindHTTPRoute].State != Read {
		t.Errorf("routes = %+v, want read", states[KindHTTPRoute])
	}

	got, err = Discover(context.Background(), accesstest.Allow(), detailClient(t, onePage(), nil, errors.New("etcd timed out")),
		Options{Namespace: "shop", Detail: true})
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if s := kindStates(got)[KindDatabase]; s.State != Failed || !strings.Contains(s.Note, "etcd timed out") {
		t.Errorf("a failed read = %+v, want failed with its sentence", s)
	}
}

// notFoundErr is the API server's 404 for a resource it does not serve.
type notFoundErr struct{ error }

func (notFoundErr) Status() metav1.Status {
	return metav1.Status{Status: metav1.StatusFailure, Code: 404, Reason: metav1.StatusReasonNotFound}
}

// A rollout held on purpose is not on its way: a paused Deployment, and a
// StatefulSet whose pods above its partition are updated. Short of the
// partition it is still rolling.
func TestARolloutHeldOnPurposeIsNotProgressing(t *testing.T) {
	paused := scaled("web", "paused", nil, 3, 3)
	paused.Spec.Paused = true
	paused.Status.UpdatedReplicas = 1
	if got := deploymentRollout(paused); got.State != CheckOK || got.Text != "paused" {
		t.Errorf("paused Deployment = %+v, want ok, paused", got)
	}
	set := scaledSts("db", "pg", nil, 5, 5)
	set.Spec.UpdateStrategy = appsv1.StatefulSetUpdateStrategy{Type: appsv1.RollingUpdateStatefulSetStrategyType,
		RollingUpdate: &appsv1.RollingUpdateStatefulSetStrategy{Partition: ptr.To(int32(3))}}
	set.Status.UpdatedReplicas = 2
	if got := statefulSetRollout(set); got.State != CheckOK || got.Text != "partition 3" {
		t.Errorf("StatefulSet held at its partition = %+v, want ok, partition 3", got)
	}
	set.Status.UpdatedReplicas = 1
	if got := statefulSetRollout(set); got.State != CheckProgressing || got.Text != "1/2 updated" {
		t.Errorf("StatefulSet short of its partition = %+v, want progressing 1/2 updated", got)
	}
}

// The page groups exactly as the list does. Its own kinds join the
// applications the list draws and never make, rename or re-origin one: a
// NetworkPolicy a Helm release web installed, beside workloads labelled
// instance web, leaves the application instance/shop/web; a policy or a
// Certificate whose own claim names no application the list draws makes
// none.
func TestThePagesKindsNeverNameAnApplication(t *testing.T) {
	web := deploy("shop", "web", kv(LabelInstance+"=web"), nil, kv("app=web"), corev1.PodSpec{})
	helmed := policy("shop", "web-allow", kv("app=web"))
	helmed.Labels = kv(LabelInstance + "=web")
	helmed.Annotations = map[string]string{AnnotationRelease: "web", AnnotationReleaseNS: "shop"}
	ghost := policy("shop", "ghost-deny", kv("app=ghost"))
	ghost.Labels = kv(LabelPartOf + "=ghost")
	cert := certificate("shop", "ghost-cert", "ghost-tls", "True", "Ready")
	cert.SetLabels(kv(LabelPartOf + "=ghost"))
	route := custom(KindHTTPRoute, "shop", "lost", kv(LabelPartOf+"=ghost"), map[string]any{"spec": map[string]any{}})

	listed := grouped(t, web)
	paged := grouped(t, web, helmed, ghost, cert, route)
	keys := func(apps []App) []string {
		var out []string
		for _, a := range apps {
			out = append(out, string(a.Origin)+"/"+a.Namespace+"/"+a.Name)
		}
		return out
	}
	sameLines(t, "the list's applications", keys(listed), []string{"instance/shop/web"})
	sameLines(t, "the page's applications", keys(paged), []string{"instance/shop/web"})
	if m := memberOf(t, paged, "web", KindNetworkPolicy, "web-allow"); m.Via != ViaClaim {
		t.Errorf("web-allow = %+v, want joined to instance/shop/web by its claim", m)
	}
}

// HTTPRoutes are read at v1, or at v1beta1 where the cluster serves only
// that (the Gateway API before 1.0). Neither served: none. v1 not served
// and v1beta1 failing: the kind is not read, never empty.
func TestHTTPRoutesAreReadAtTheFirstVersionServed(t *testing.T) {
	beta := HTTPRouteVersions[1]
	old := route("shop", "web", []any{"shop.example.com"}, "web")
	old.SetAPIVersion("gateway.networking.k8s.io/v1beta1")
	discover := func(betaErr error) Discovery {
		t.Helper()
		client, _ := clientOf(&secretsAPI{}, onePage()...)
		lists := map[schema.GroupVersionResource]string{HTTPRouteResource: "HTTPRouteList", beta: "HTTPRouteList",
			CertificateResource: "CertificateList", DatabaseResource: "ClusterList"}
		dyn := dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), lists, old)
		dyn.PrependReactor("list", "httproutes", func(a k8stesting.Action) (bool, runtime.Object, error) {
			switch {
			case a.GetResource().Version == "v1":
				return true, nil, &notFoundErr{errors.New("the server could not find the requested resource")}
			case betaErr != nil:
				return true, nil, betaErr
			}
			return false, nil, nil
		})
		client.Dynamic = dyn
		got, err := Discover(context.Background(), accesstest.Allow(), client, Options{Namespace: "shop", Detail: true})
		if err != nil {
			t.Fatalf("Discover: %v", err)
		}
		return got
	}

	got := discover(nil)
	if s := kindStates(got)[KindHTTPRoute]; s.State != Read {
		t.Errorf("routes at v1beta1 = %+v, want read", s)
	}
	if m := memberOf(t, got.Apps, "shop", KindHTTPRoute, "web"); len(m.Facts.Hosts) != 1 || m.Facts.Hosts[0] != "shop.example.com" {
		t.Errorf("the v1beta1 route = %+v, want shop.example.com", m)
	}

	got = discover(errors.New("conversion webhook unavailable"))
	if s := kindStates(got)[KindHTTPRoute]; s.State != Failed || !strings.Contains(s.Note, "conversion webhook") {
		t.Errorf("v1beta1 failing = %+v, want failed with its sentence", s)
	}
}
