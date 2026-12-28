package overview

import (
	"context"
	"reflect"
	"testing"

	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"

	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/cluster"
)

// The page of the Network heading.

var networkKinds = []GroupKind{{Slug: "services"}, {Slug: "ingresses"}, {Slug: "endpointslices"}}

func networkGroup(t *testing.T, c *cluster.Client, namespaces ...string) Group {
	t.Helper()
	got, err := NetworkGroup(context.Background(), accesstest.Allow(), c, namespaces, networkKinds)
	if err != nil {
		t.Fatalf("NetworkGroup: %v", err)
	}
	return got
}

func details(g Group) map[string]string {
	out := map[string]string{}
	for _, row := range g.Trouble {
		out[row.Kind+" "+row.Namespace+"/"+row.Name] = row.Detail
	}
	return out
}

func service(name string, kind corev1.ServiceType, selects bool, ports ...int32) *corev1.Service {
	out := &corev1.Service{ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: name}, Spec: corev1.ServiceSpec{Type: kind}}
	if selects {
		out.Spec.Selector = map[string]string{"app": name}
	}
	for _, port := range ports {
		out.Spec.Ports = append(out.Spec.Ports, corev1.ServicePort{Name: "http", Port: port})
	}
	return out
}

// endpoints is one slice of a Service; suffix tells its address families apart.
func endpoints(of, suffix string, ready ...bool) *discoveryv1.EndpointSlice {
	out := &discoveryv1.EndpointSlice{ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: of + suffix,
		Labels: map[string]string{discoveryv1.LabelServiceName: of}}}
	for i := range ready {
		out.Endpoints = append(out.Endpoints, discoveryv1.Endpoint{Addresses: []string{"192.0.2.1"},
			TargetRef:  &corev1.ObjectReference{Kind: "Pod", Name: of + string(rune('a'+i))},
			Conditions: discoveryv1.EndpointConditions{Ready: &ready[i]}})
	}
	return out
}

func ingress(name string, backends ...networkingv1.IngressServiceBackend) *networkingv1.Ingress {
	out := &networkingv1.Ingress{ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: name}}
	http := &networkingv1.HTTPIngressRuleValue{}
	for i := range backends {
		http.Paths = append(http.Paths, networkingv1.HTTPIngressPath{Backend: networkingv1.IngressBackend{Service: &backends[i]}})
	}
	out.Spec.Rules = []networkingv1.IngressRule{{Host: name + ".example.com", IngressRuleValue: networkingv1.IngressRuleValue{HTTP: http}}}
	return out
}

func backend(name, port string, number int32) networkingv1.IngressServiceBackend {
	return networkingv1.IngressServiceBackend{Name: name, Port: networkingv1.ServiceBackendPort{Name: port, Number: number}}
}

func TestAServiceWithNothingReadyBehindItIsWrong(t *testing.T) {
	unset := endpoints("unset", "", true)
	unset.Endpoints[0].Conditions.Ready = nil
	addressed := service("addressed", corev1.ServiceTypeLoadBalancer, true)
	addressed.Status.LoadBalancer.Ingress = []corev1.LoadBalancerIngress{{IP: "198.51.100.7"}}
	got := networkGroup(t, client(
		service("down", corev1.ServiceTypeClusterIP, true), endpoints("down", "-v4", false, false), endpoints("down", "-v6", false, false),
		service("nobody", corev1.ServiceTypeClusterIP, true),
		service("half", corev1.ServiceTypeClusterIP, true), endpoints("half", "", true, false),
		service("unset", corev1.ServiceTypeClusterIP, true), unset,
		service("by-hand", corev1.ServiceTypeClusterIP, false),
		service("elsewhere", corev1.ServiceTypeExternalName, true),
		service("pending", corev1.ServiceTypeLoadBalancer, true), endpoints("pending", "", true),
		addressed, endpoints("addressed", "", true),
	))
	want := map[string]string{
		"Service shop/down":    "No ready endpoint · 0 of 2",
		"Service shop/nobody":  "No pod selected",
		"Service shop/pending": "Load balancer pending",
	}
	if rows := details(got); !reflect.DeepEqual(rows, want) {
		t.Errorf("rows: %v; want %v", rows, want)
	}
	wrong := []WrongCount{{Count: 2, Word: wordNoEndpoint, Class: ClassBad}, {Count: 1, Word: wordNoAddress, Class: ClassWarn}}
	if s := tileOf(t, got, "services"); s.Total != 8 || !reflect.DeepEqual(s.Wrong, wrong) {
		t.Errorf("services: %+v; want 8 and %+v", s, wrong)
	}
}

func TestAnIngressThatLeadsNowhereIsWrong(t *testing.T) {
	got := networkGroup(t, client(
		service("web", corev1.ServiceTypeClusterIP, false, 80), service("away", corev1.ServiceTypeExternalName, false),
		ingress("fine", backend("web", "", 80), backend("web", "http", 0), backend("away", "", 443)),
		ingress("gone", backend("web", "", 80), backend("old", "", 80)),
		ingress("port", backend("web", "", 8081)), ingress("named", backend("web", "grpc", 0)),
		// An action of the AWS controller names no Service.
		ingress("action", backend("redirect", annotationPort, 0)),
	))
	want := map[string]string{
		"Ingress shop/gone":  "Service old not found",
		"Ingress shop/port":  "Port 8081 not on Service web",
		"Ingress shop/named": "Port grpc not on Service web",
	}
	if rows := details(got); !reflect.DeepEqual(rows, want) {
		t.Errorf("rows: %v; want %v", rows, want)
	}
	if i := tileOf(t, got, "ingresses"); i.Total != 5 || i.Note != "5 hosts" {
		t.Errorf("ingresses: %+v", i)
	}
}

// What could not be read takes its own verdicts, and the tile says which.
func TestAnUnreadListAccusesNobody(t *testing.T) {
	objects := []runtime.Object{service("nobody", corev1.ServiceTypeClusterIP, true), ingress("gone", backend("old", "", 80))}
	for refused, want := range map[string]struct {
		rows       map[string]string
		tile, note string
	}{
		"endpointslices": {map[string]string{"Ingress shop/gone": "Service old not found"}, "services", "endpoints not read"},
		"services":       {map[string]string{}, "ingresses", "Services not read"},
	} {
		got := networkGroup(t, refuses(refused, objects...))
		if rows := details(got); !reflect.DeepEqual(rows, want.rows) {
			t.Errorf("%s refused: %v; want %v", refused, rows, want.rows)
		}
		if tile := tileOf(t, got, want.tile); tile.Err != nil || tile.Total != 1 || tile.Note != want.note {
			t.Errorf("%s refused: the tile of %s is %+v", refused, want.tile, tile)
		}
		if tileOf(t, got, refused).Err == nil {
			t.Errorf("%s refused: its own tile does not say so", refused)
		}
	}
}

func route(name, condition, status, reason string, observed int64) *unstructured.Unstructured {
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": gatewayAPI.String(), "kind": "HTTPRoute",
		"metadata": map[string]any{"namespace": "media", "name": name, "generation": int64(2)},
		"status": map[string]any{"parents": []any{map[string]any{"conditions": []any{map[string]any{
			"type": condition, "status": status, "reason": reason, "observedGeneration": observed, "lastTransitionTime": "2026-01-01T00:00:00Z",
		}}}}},
	}}
}

func TestARouteItsGatewayRefusedIsWrongInTheGatewaysWords(t *testing.T) {
	unanswered := route("unanswered", "Accepted", "False", "", 2)
	unstructured.RemoveNestedField(unanswered.Object, "status")
	routes := []*unstructured.Unstructured{route("refused", "Accepted", "False", "NotAllowedByListeners", 2),
		route("backend", "ResolvedRefs", "False", "BackendNotFound", 2), route("fine", "Accepted", "True", "Accepted", 2),
		route("stale", "Accepted", "False", "NoMatchingParent", 1), unanswered}
	set := fake.NewClientset()
	set.Resources = []*metav1.APIResourceList{{GroupVersion: gatewayAPI.String(), APIResources: []metav1.APIResource{{Name: "httproutes", Namespaced: true}}}}
	kinds := map[schema.GroupVersionResource]string{gatewayAPI.WithResource("httproutes"): "HTTPRouteList"}
	objects := make([]runtime.Object, len(routes))
	for i := range routes {
		objects[i] = routes[i]
	}
	got := networkGroup(t, &cluster.Client{Context: "test", Clients: set, Dynamic: dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), kinds, objects...)})
	want := map[string]string{"HTTPRoute media/refused": "NotAllowedByListeners", "HTTPRoute media/backend": "BackendNotFound"}
	if rows := details(got); !reflect.DeepEqual(rows, want) {
		t.Errorf("rows: %v; want %v", rows, want)
	}
	for _, row := range got.Trouble {
		if row.Age == "" || row.Slug != httpRoutesSlug {
			t.Errorf("%+v; want the Gateway's own date and the list it opens", row)
		}
	}
	if tile := tileOf(t, got, httpRoutesSlug); tile.Total != 5 || len(tile.Wrong) != 2 {
		t.Errorf("routes: %+v", tile)
	}
}

// Without the Gateway API nothing is asked of it, and no tile says zero.
func TestAClusterWithoutTheGatewayAPIHasNoTileOfIt(t *testing.T) {
	dynamic := dynamicfake.NewSimpleDynamicClient(runtime.NewScheme())
	got := networkGroup(t, &cluster.Client{Context: "test", Clients: fake.NewClientset(), Dynamic: dynamic})
	if len(got.Tiles) != len(networkKinds) || len(dynamic.Actions()) != 0 {
		t.Errorf("tiles %+v, %d reads; want the menu's own kinds and none", got.Tiles, len(dynamic.Actions()))
	}
}
