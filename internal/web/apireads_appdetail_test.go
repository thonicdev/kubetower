package web

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/apps"
	"github.com/thonicdev/kubetower/internal/cluster/clustertest"
	"github.com/thonicdev/kubetower/internal/identity"
)

// The page of one application, read from a cluster of this test's own.

// pageCluster serves one part-of application named "team/shop": a
// Deployment of two ready pods behind a LoadBalancer, an Ingress whose TLS
// Secret a cert-manager Certificate writes, an HTTPRoute, a NetworkPolicy and
// its chart's label. CloudNativePG is not installed: its clusters answer 404.
// failing names the Certificate not ready.
type pageCluster struct{ failing bool }

const pageApp = "team/shop"

func (c pageCluster) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	claim := map[string]string{apps.LabelPartOf: pageApp, apps.LabelChart: "shop-1.4.2"}
	list := func(kind, version string, items any) {
		_ = json.NewEncoder(w).Encode(map[string]any{"kind": kind, "apiVersion": version,
			"metadata": map[string]any{}, "items": items})
	}
	path := r.URL.Path
	switch {
	case r.Method != http.MethodGet:
		http.Error(w, "read only", http.StatusMethodNotAllowed)
	case strings.HasSuffix(path, "/deployments"):
		list("DeploymentList", "apps/v1", []appsv1.Deployment{{
			ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "shop", Labels: claim},
			Spec: appsv1.DeploymentSpec{Replicas: ptr.To(int32(2)), Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "web"}},
				Spec: corev1.PodSpec{Containers: []corev1.Container{{Name: "web", Image: "ghcr.io/shop/web:1.4"}},
					Volumes: []corev1.Volume{{Name: "creds", VolumeSource: corev1.VolumeSource{
						Secret: &corev1.SecretVolumeSource{SecretName: "web-creds"}}}}}}},
			Status: appsv1.DeploymentStatus{Replicas: 2, ReadyReplicas: 2, UpdatedReplicas: 2},
		}})
	case strings.HasSuffix(path, "/pods"):
		var pods []corev1.Pod
		for _, name := range []string{"web-5d8b-a", "web-5d8b-b"} {
			pods = append(pods, corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "shop",
				Labels: map[string]string{"app": "web", "pod-template-hash": "5d8b"},
				OwnerReferences: []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "ReplicaSet",
					Name: "web-5d8b", UID: "u", Controller: ptr.To(true)}}}})
		}
		list("PodList", "v1", pods)
	case strings.HasSuffix(path, "/services"):
		svc := corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "shop"},
			Spec: corev1.ServiceSpec{Type: corev1.ServiceTypeLoadBalancer, Selector: map[string]string{"app": "web"},
				Ports: []corev1.ServicePort{{Port: 443}}}}
		svc.Status.LoadBalancer.Ingress = []corev1.LoadBalancerIngress{{IP: "10.0.40.11"}}
		list("ServiceList", "v1", []corev1.Service{svc})
	case strings.HasSuffix(path, "/ingresses"):
		list("IngressList", "networking.k8s.io/v1", []networkingv1.Ingress{{
			ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "shop"},
			Spec: networkingv1.IngressSpec{
				TLS: []networkingv1.IngressTLS{{Hosts: []string{"shop.example.com"}, SecretName: "web-tls"}},
				Rules: []networkingv1.IngressRule{{Host: "shop.example.com", IngressRuleValue: networkingv1.IngressRuleValue{
					HTTP: &networkingv1.HTTPIngressRuleValue{Paths: []networkingv1.HTTPIngressPath{{Path: "/",
						Backend: networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{Name: "web"}}}}}}}}}}})
	case strings.HasSuffix(path, "/persistentvolumeclaims"):
		claimed := corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Name: "data", Namespace: "shop", Labels: claim}}
		claimed.Status.Phase = corev1.ClaimBound
		claimed.Status.Capacity = corev1.ResourceList{corev1.ResourceStorage: resource.MustParse("20Gi")}
		list("PersistentVolumeClaimList", "v1", []corev1.PersistentVolumeClaim{claimed})
	case strings.HasSuffix(path, "/secrets"):
		// Metadata only, as the grouping asks: never a value.
		list("PartialObjectMetadataList", "meta.k8s.io/v1", []metav1.PartialObjectMetadata{
			{TypeMeta: metav1.TypeMeta{Kind: "PartialObjectMetadata", APIVersion: "meta.k8s.io/v1"},
				ObjectMeta: metav1.ObjectMeta{Name: "web-creds", Namespace: "shop"}},
			{TypeMeta: metav1.TypeMeta{Kind: "PartialObjectMetadata", APIVersion: "meta.k8s.io/v1"},
				ObjectMeta: metav1.ObjectMeta{Name: "web-tls", Namespace: "shop"}}})
	case strings.HasSuffix(path, "/networkpolicies"):
		list("NetworkPolicyList", "networking.k8s.io/v1", []networkingv1.NetworkPolicy{{
			ObjectMeta: metav1.ObjectMeta{Name: "web-only", Namespace: "shop"},
			Spec:       networkingv1.NetworkPolicySpec{PodSelector: metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}}}}})
	case strings.HasSuffix(path, "/httproutes"):
		list("HTTPRouteList", "gateway.networking.k8s.io/v1", []any{map[string]any{
			"apiVersion": "gateway.networking.k8s.io/v1", "kind": "HTTPRoute",
			"metadata": map[string]any{"name": "web", "namespace": "shop"},
			"spec": map[string]any{"hostnames": []any{"api.shop.example.com"},
				"rules": []any{map[string]any{"backendRefs": []any{map[string]any{"name": "web", "port": 443}}}}},
		}})
	case strings.HasSuffix(path, "/certificates"):
		ready := "True"
		if c.failing {
			ready = "False"
		}
		list("CertificateList", "cert-manager.io/v1", []any{map[string]any{
			"apiVersion": "cert-manager.io/v1", "kind": "Certificate",
			"metadata": map[string]any{"name": "web", "namespace": "shop"},
			"spec":     map[string]any{"secretName": "web-tls"},
			"status": map[string]any{"conditions": []any{
				map[string]any{"type": "Ready", "status": ready, "reason": "Issued"}}},
		}})
	case strings.Contains(path, "/postgresql.cnpg.io/"):
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(metav1.Status{TypeMeta: metav1.TypeMeta{Kind: "Status", APIVersion: "v1"},
			Status: metav1.StatusFailure, Code: http.StatusNotFound, Reason: metav1.StatusReasonNotFound,
			Message: "the server could not find the requested resource"})
	default:
		list("List", "v1", []any{})
	}
}

func pageServer(t *testing.T, c http.Handler) (*Server, http.Handler) {
	t.Helper()
	t.Setenv("KT_IN_CONTAINER", "0")
	server := serverOver(t, clustertest.Serve(t, "prod", c).Kubeconfig)
	server.usage = podsUsing{}
	mux := http.NewServeMux()
	server.Mount(mux)
	turnApps(t, server, true)
	return server, mux
}

var pageQuery = api.AppQuery{Cluster: "prod", Key: api.AppKey{Origin: "part-of", Namespace: "shop", Name: pageApp}}

func componentNamed(t *testing.T, d api.AppDetail, kind, name string) api.AppComponent {
	t.Helper()
	for _, c := range d.Components {
		if c.Kind == kind && c.Name == name {
			return c
		}
	}
	t.Fatalf("no %s %s among %+v", kind, name, d.Components)
	return api.AppComponent{}
}

func healthPart(t *testing.T, d api.AppDetail, part string) api.AppCheck {
	t.Helper()
	for _, c := range d.Health {
		if c.Part == part {
			return c
		}
	}
	t.Fatalf("no %s part in %+v", part, d.Health)
	return api.AppCheck{}
}

// Every component, each with the kind its page is addressed by; the four
// health parts; every entry point; its chart and images; and its pods' use,
// summed. A Secret is its name.
func TestTheApplicationPageIsReadWhole(t *testing.T) {
	s, _ := pageServer(t, pageCluster{})
	got, fail := apiReads{s}.Application(context.Background(), pageQuery)
	if fail != nil {
		t.Fatalf("the page failed: %+v", fail.Reason)
	}
	var lines []string
	for _, c := range got.Components {
		lines = append(lines, c.Kind+" "+c.Namespace+"/"+c.Name+" "+c.Resource+" "+c.Via)
	}
	want := []string{
		"Deployment shop/web deployments claim",
		"Service shop/web services selector",
		"Ingress shop/web ingresses selector",
		"PersistentVolumeClaim shop/data persistentvolumeclaims claim",
		"Secret shop/web-creds secrets reference",
		"Secret shop/web-tls secrets reference",
		"NetworkPolicy shop/web-only networkpolicies selector",
		"HTTPRoute shop/web httproutes.gateway.networking.k8s.io selector",
		"Certificate shop/web certificates.cert-manager.io reference",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("components:\n  %s\nwant:\n  %s", strings.Join(lines, "\n  "), strings.Join(want, "\n  "))
	}
	web := componentNamed(t, got, "Deployment", "web")
	if web.Ready == nil || *web.Ready != 2 || *web.Desired != 2 || strings.Join(web.Images, ",") != "ghcr.io/shop/web:1.4" ||
		web.Chart != "shop-1.4.2" || web.Check == nil || web.Check.State != "ok" {
		t.Errorf("web = %+v, want 2/2, its image, its chart and its rollout done", web)
	}
	if c := componentNamed(t, got, "PersistentVolumeClaim", "data"); c.State != "Bound · 20Gi" {
		t.Errorf("the claim = %+v", c)
	}
	if c := componentNamed(t, got, "Secret", "web-creds"); c.State != "" || c.Images != nil || c.Check != nil || c.Hosts != nil {
		t.Errorf("a Secret carries more than its name: %+v", c)
	}

	if got.App.Health != "healthy" || got.App.CPU != "250m" || got.App.Memory != "512 MiB" {
		t.Errorf("the card = %+v, want healthy, 250m and 512 MiB", got.App)
	}
	for part, items := range map[string]string{
		"pods": "Deployment/web ok 2/2", "rollouts": "Deployment/web ok", "certificates": "Certificate/web ok Ready",
		"databases": "",
	} {
		c := healthPart(t, got, part)
		var have []string
		for _, i := range c.Items {
			have = append(have, strings.TrimSpace(i.Kind+"/"+i.Name+" "+i.State+" "+i.Text))
		}
		if strings.Join(have, ";") != items || len(c.Unread) != 0 {
			t.Errorf("%s = %+v, want %q and nothing unread", part, c, items)
		}
	}
	if healthPart(t, got, "pods").Health != "healthy" {
		t.Errorf("the pods' part carries no health: %+v", healthPart(t, got, "pods"))
	}
	var entries []string
	for _, e := range got.Entries {
		entries = append(entries, e.Kind+" "+e.Text+" "+e.Href)
	}
	wantEntries := []string{
		"Ingress shop.example.com https://shop.example.com",
		"HTTPRoute api.shop.example.com https://api.shop.example.com",
		"Service 10.0.40.11:443 ",
	}
	if strings.Join(entries, "\n") != strings.Join(wantEntries, "\n") {
		t.Errorf("entries:\n  %s\nwant:\n  %s", strings.Join(entries, "\n  "), strings.Join(wantEntries, "\n  "))
	}
	if len(got.Unread) != 0 {
		t.Errorf("unread = %+v: a kind the cluster does not serve is read and empty", got.Unread)
	}
}

// A Certificate not ready is the certificates' part failing.
func TestAFailingCertificateFailsItsPart(t *testing.T) {
	s, _ := pageServer(t, pageCluster{failing: true})
	got, fail := apiReads{s}.Application(context.Background(), pageQuery)
	if fail != nil {
		t.Fatalf("the page failed: %+v", fail.Reason)
	}
	c := healthPart(t, got, "certificates")
	if len(c.Items) != 1 || c.Items[0].State != "failing" || c.Items[0].Text != "Not ready: Issued" {
		t.Errorf("certificates = %+v, want web failing", c)
	}
}

// Under the server profile a person who may not list Certificates or pods:
// the page is drawn, each part those feed is unreadable and names why, and
// the kinds are named in unread - never a part silently empty.
func TestAPartThePersonMayNotReadIsUnreadable(t *testing.T) {
	s, _ := pageServer(t, pageCluster{})
	reviews := &accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
		return q.Attributes.Resource != "certificates" && q.Attributes.Resource != "pods", nil
	}}
	s.gate = access.New(access.Options{Reviews: reviews.For, InCluster: true})
	ctx := identity.With(context.Background(), identity.Who{Name: "frank@example.com", Method: identity.SSO})
	got, fail := apiReads{s}.Application(ctx, pageQuery)
	if fail != nil {
		t.Fatalf("the page failed: %+v", fail.Reason)
	}
	unread := map[string]string{}
	for _, u := range got.Unread {
		unread[u.Kind] = u.State
	}
	if unread["Certificate"] != "denied" || unread["Pod"] != "denied" {
		t.Errorf("unread = %+v, want Certificate and Pod denied", got.Unread)
	}
	for _, part := range []string{"certificates", "databases", "pods"} {
		c := healthPart(t, got, part)
		if len(c.Unread) == 0 {
			t.Errorf("%s = %+v, want unreadable", part, c)
		}
	}
	if c := healthPart(t, got, "rollouts"); len(c.Unread) != 0 || len(c.Items) != 1 {
		t.Errorf("rollouts = %+v, want read", c)
	}
	if got.App.Health != "unknown" {
		t.Errorf("health = %q with the pods unread, want unknown", got.App.Health)
	}
	asked := false
	for _, q := range reviews.Asked() {
		if q.User == "frank@example.com" && q.Attributes.Resource == "certificates" {
			asked = true
		}
	}
	if !asked {
		t.Error("the Certificates were not reviewed for the person")
	}
}

// Not found is absent where every workload kind was read, and unreadable
// where one was not: its workloads may be the ones withheld.
func TestAnApplicationNotFoundIsAbsentOnlyWhereEverythingWasRead(t *testing.T) {
	s, _ := pageServer(t, pageCluster{})
	missing := pageQuery
	missing.Key.Name = "nobody"
	if _, fail := (apiReads{s}).Application(context.Background(), missing); fail == nil ||
		fail.State != api.StateAbsent || fail.Reason.Code != api.CodeNoSuchObject {
		t.Errorf("an application nobody deployed = %+v, want absent, no_such_object", fail)
	}
	reviews := &accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
		return q.Attributes.Resource != "statefulsets", nil
	}}
	s.gate = access.New(access.Options{Reviews: reviews.For, InCluster: true})
	ctx := identity.With(context.Background(), identity.Who{Name: "frank@example.com", Method: identity.SSO})
	if _, fail := (apiReads{s}).Application(ctx, missing); fail == nil || fail.State != api.StateUnreadable {
		t.Errorf("not found with StatefulSets withheld = %+v, want unreadable", fail)
	}
}

// Through the console's own router: the name with its `/` reaches the reader
// whole, and the answer is the page.
func TestTheApplicationPageIsServedAtItsAddress(t *testing.T) {
	_, mux := pageServer(t, pageCluster{})
	rec := getApps(mux, "/api/c/prod/apps/part-of/shop/team%2Fshop")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET: %d %s", rec.Code, rec.Body.String())
	}
	var envelope struct {
		State string        `json:"state"`
		Data  api.AppDetail `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil || envelope.State != "ok" || envelope.Data.App.Name != pageApp {
		t.Errorf("the page = %s, want team/shop's", rec.Body.String())
	}
}

// Off: the page's read answers 404 not_enabled and nothing reaches the
// cluster; its address serves the shell with a 404, so a reload draws "Not
// enabled". On, both are served, which is what makes the zero a measurement.
func TestTheApplicationPageIsRefusedAndReadsNothingWhereApplicationsIsOff(t *testing.T) {
	const index = `<!doctype html><title>KubeTower</title><div id="root"></div>`
	c := &countingCluster{}
	t.Setenv("KT_IN_CONTAINER", "0")
	s := serverOver(t, clustertest.Serve(t, "prod", c).Kubeconfig)
	s.ui = fstest.MapFS{
		"index.html":      &fstest.MapFile{Data: []byte(index)},
		"assets/index.js": &fstest.MapFile{Data: []byte("//")},
	}
	mux := http.NewServeMux()
	s.Mount(mux)
	const read, page = "/api/c/prod/apps/part-of/shop/team%2Fshop", "/c/prod/apps/part-of/shop/team%2Fshop"

	before := c.asked.Load()
	rec := getApps(mux, read)
	if rec.Code != http.StatusNotFound || problemOf(t, rec).Code != api.ProblemNotEnabled {
		t.Fatalf("GET %s while off: %d %s, want 404 not_enabled", read, rec.Code, rec.Body.String())
	}
	if asked := c.asked.Load() - before; asked != 0 {
		t.Fatalf("Applications is off and %d requests reached the cluster", asked)
	}
	for _, target := range []string{page, "/c/nowhere/apps/part-of/shop/shop"} {
		rec := getApps(mux, target)
		if rec.Code != http.StatusNotFound || rec.Body.String() != index {
			t.Errorf("GET %s while off: %d %s, want 404 and the shell", target, rec.Code, rec.Body.String())
		}
	}

	turnApps(t, s, true)
	if rec := getApps(mux, page); rec.Code != http.StatusOK || rec.Body.String() != index {
		t.Errorf("GET %s while on: %d, want 200 and the shell", page, rec.Code)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/c/prod/apps/part-of/shop/shop", nil))
	if c.asked.Load() == before {
		t.Errorf("Applications is on and nothing reached the cluster (%d): the count measures nothing", rec.Code)
	}
}
