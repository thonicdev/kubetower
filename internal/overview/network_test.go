package overview

import (
	"context"
	"errors"
	"reflect"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	dynamicfake "k8s.io/client-go/dynamic/fake"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/access/accesstest"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/resources"
)

// The page of the Network heading.

var networkKinds = []GroupKind{{Slug: "services"}, {Slug: "ingresses"}, {Slug: "endpointslices"}}

// networkKindsAsked is the same kinds with the question each is reviewed with.
var networkKindsAsked = []GroupKind{
	{Slug: "services", Question: resources.InNamespace("", "v1", "services", "")},
	{Slug: "endpointslices", Question: resources.InNamespace("discovery.k8s.io", "v1", "endpointslices", "")},
	{Slug: "ingresses", Question: resources.InNamespace("networking.k8s.io", "v1", "ingresses", "")},
}

var gatewayAPI = schema.GroupVersion{Group: "gateway.networking.k8s.io", Version: "v1"}

// networkGroup reads the page, with HTTPRoutes where the client can read them.
func networkGroup(t *testing.T, c *cluster.Client, namespaces ...string) Group {
	t.Helper()
	kinds := networkKinds
	if c.Dynamic != nil {
		kinds = append(kinds[:len(kinds):len(kinds)], GroupKind{Slug: httpRoutesSlug, Question: resources.InNamespace(gatewayAPI.Group, gatewayAPI.Version, "httproutes", "")})
	}
	got, err := NetworkGroup(context.Background(), accesstest.Allow(), c, resources.Scope{Chosen: namespaces}, kinds)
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
		if tile := tileOf(t, got, want.tile); tile.Err != nil || tile.Total != 1 || tile.Unread != want.note {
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
	kinds := map[schema.GroupVersionResource]string{gatewayAPI.WithResource("httproutes"): "HTTPRouteList"}
	objects := make([]runtime.Object, len(routes))
	for i := range routes {
		objects[i] = routes[i]
	}
	got := networkGroup(t, &cluster.Client{Context: "test", Clients: fake.NewClientset(), Dynamic: dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(), kinds, objects...)})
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

// A list narrowed to nothing is not an empty one, here as on the Workloads page.
func TestANetworkKindThePersonMayListNowhereIsRefusedAndNotZero(t *testing.T) {
	kinds := []GroupKind{
		{Slug: "services", Question: resources.InNamespace("", "v1", "services", "")},
		{Slug: "endpointslices", Question: resources.InNamespace("discovery.k8s.io", "v1", "endpointslices", "")},
		{Slug: "ingresses", Question: resources.InNamespace("networking.k8s.io", "v1", "ingresses", "")},
		{Slug: httpRoutesSlug, Question: resources.InNamespace(gatewayAPI.Group, gatewayAPI.Version, "httproutes", "")},
	}
	read := func(may string, chosen ...string) Group {
		t.Helper()
		c := client(service("api", corev1.ServiceTypeClusterIP, true, 80),
			ingress("front", networkingv1.IngressServiceBackend{Name: "gone", Port: networkingv1.ServiceBackendPort{Number: 80}}))
		c.Dynamic = dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
			map[schema.GroupVersionResource]string{gatewayAPI.WithResource("httproutes"): "HTTPRouteList"},
			route("web", "Accepted", "False", "NoMatchingParent", 0))
		gate := (&accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
			return q.Attributes.Namespace == may, nil
		}}).Gate()
		got, err := NetworkGroup(context.Background(), gate, c,
			resources.Scope{Chosen: chosen, All: func() []string { return []string{"shop", "web"} }}, kinds)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	for _, chosen := range [][]string{nil, {"shop"}, {"shop", "web"}} {
		got := read("elsewhere", chosen...)
		for _, tile := range got.Tiles {
			var refused *access.Refused
			if !errors.As(tile.Err, &refused) {
				t.Errorf("in %v, %s: total %d, error %v; want the refusal", chosen, tile.Slug, tile.Total, tile.Err)
			}
		}
		if !got.Partial || len(got.Trouble) != 0 {
			t.Errorf("in %v: partial %v, trouble %+v", chosen, got.Partial, got.Trouble)
		}
	}
	// Where the person may look and there is nothing, zero is the answer.
	for _, tile := range read("web").Tiles {
		if tile.Err != nil || tile.Total != 0 {
			t.Errorf("%s where there is none: %+v", tile.Slug, tile)
		}
	}
}

// movedTo is an object in another namespace.
func movedTo[T metav1.Object](namespace string, object T) T {
	object.SetNamespace(namespace)
	return object
}

// A list narrowed to some namespaces accuses nobody in the others: the person
// who may not list a Service's endpoints there is not told that it has none.
func TestAListNarrowedToSomeNamespacesAccusesNobodyInTheOthers(t *testing.T) {
	for narrowed, want := range map[string]map[string]string{
		"endpointslices": {"Service shop/down": "No pod selected", "Ingress shop/lost": "Service gone not found", "Ingress web/lost": "Service gone not found"},
		"services":       {"Service shop/down": "No pod selected", "Ingress shop/lost": "Service gone not found"},
	} {
		gate := (&accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
			return q.Attributes.Resource != narrowed || q.Attributes.Namespace == "shop", nil
		}}).Gate()
		got, err := NetworkGroup(context.Background(), gate, client(
			service("up", corev1.ServiceTypeClusterIP, true, 80), endpoints("up", "", true), service("down", corev1.ServiceTypeClusterIP, true, 80),
			movedTo("web", service("up", corev1.ServiceTypeClusterIP, true, 80)), movedTo("web", endpoints("up", "", true)),
			ingress("lost", backend("gone", "", 80)), movedTo("web", ingress("lost", backend("gone", "", 80))),
		), resources.Scope{All: func() []string { return []string{"shop", "web"} }}, networkKindsAsked)
		if err != nil {
			t.Fatal(err)
		}
		if rows := details(got); !reflect.DeepEqual(rows, want) {
			t.Errorf("%s of shop only: %v; want %v", narrowed, rows, want)
		}
	}
}

// Several namespaces are read as every one, and kept to those chosen.
func TestThePageOfSeveralNamespacesHoldsNothingOfTheOthers(t *testing.T) {
	c := client()
	objects := []runtime.Object{}
	routes := []runtime.Object{}
	for _, namespace := range []string{"shop", "web", "other"} {
		pending := movedTo(namespace, service("edge", corev1.ServiceTypeLoadBalancer, true, 80))
		objects = append(objects, pending, movedTo(namespace, endpoints("edge", "", true)), movedTo(namespace, ingress("lost", backend("gone", "", 80))))
		routes = append(routes, movedTo(namespace, route("refused", "Accepted", "False", "NotAllowedByListeners", 2)))
	}
	c.Clients = fake.NewClientset(objects...)
	c.Dynamic = dynamicfake.NewSimpleDynamicClientWithCustomListKinds(runtime.NewScheme(),
		map[schema.GroupVersionResource]string{gatewayAPI.WithResource("httproutes"): "HTTPRouteList"}, routes...)
	got := networkGroup(t, c, "shop", "web")
	want := map[string]string{}
	for _, namespace := range []string{"shop", "web"} {
		want["Service "+namespace+"/edge"] = "Load balancer pending"
		want["Ingress "+namespace+"/lost"] = "Service gone not found"
		want["HTTPRoute "+namespace+"/refused"] = "NotAllowedByListeners"
	}
	if rows := details(got); !reflect.DeepEqual(rows, want) {
		t.Errorf("rows: %v; want %v", rows, want)
	}
	for _, slug := range []string{"services", "endpointslices", "ingresses", httpRoutesSlug} {
		if tile := tileOf(t, got, slug); tile.Err != nil || tile.Total != 2 {
			t.Errorf("%s: %+v; want the 2 of the namespaces chosen", slug, tile)
		}
	}
}

func TestAnIngressHasOneRowAndItsDefaultBackendIsLookedAt(t *testing.T) {
	fallback := ingress("fallback", backend("web", "", 80))
	fallback.Spec.DefaultBackend = &networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{Name: "old", Port: networkingv1.ServiceBackendPort{Number: 80}}}
	got := networkGroup(t, client(service("web", corev1.ServiceTypeClusterIP, false, 80), fallback,
		ingress("twice", backend("one", "", 80), backend("two", "", 80))))
	want := map[string]string{"Ingress shop/fallback": "Service old not found", "Ingress shop/twice": "Service one not found"}
	if rows := details(got); !reflect.DeepEqual(rows, want) || len(got.Trouble) != 2 {
		t.Errorf("rows: %v (%d); want %v, one each", rows, len(got.Trouble), want)
	}
}

func TestTheServicesSayHowManyAreLoadBalancers(t *testing.T) {
	for want, balancers := range map[string]int{"": 0, "1 load balancer": 1, "2 load balancers": 2} {
		objects := []runtime.Object{service("web", corev1.ServiceTypeClusterIP, false)}
		for i := range balancers {
			objects = append(objects, service("edge-"+string(rune('a'+i)), corev1.ServiceTypeLoadBalancer, false))
		}
		if note := tileOf(t, networkGroup(t, client(objects...)), "services").Note; note != want {
			t.Errorf("%d load balancers: %q; want %q", balancers, note, want)
		}
	}
}

func labelled(app string) corev1.PodTemplateSpec {
	return corev1.PodTemplateSpec{ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": app, "tier": "any"}}}
}

func deploymentOf(name, app string, replicas *int32) *appsv1.Deployment {
	return &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: name}, Spec: appsv1.DeploymentSpec{Replicas: replicas, Template: labelled(app)}}
}

func statefulSetOf(name, app string, replicas *int32) *appsv1.StatefulSet {
	return &appsv1.StatefulSet{ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: name}, Spec: appsv1.StatefulSetSpec{Replicas: replicas, Template: labelled(app)}}
}

func TestAServiceWhoseWorkloadsAreAllAtZeroIsStoppedAndNoFault(t *testing.T) {
	const nobody, stopped = "No pod selected", "Stopped"
	for name, tc := range map[string]struct {
		behind []runtime.Object
		want   string
	}{
		"a Deployment at zero":       {[]runtime.Object{deploymentOf("web", "web", i32(0))}, stopped},
		"a StatefulSet at zero":      {[]runtime.Object{statefulSetOf("web", "web", i32(0))}, stopped},
		"both at zero":               {[]runtime.Object{deploymentOf("web", "web", i32(0)), statefulSetOf("web", "web", i32(0))}, stopped},
		"one at zero and one not":    {[]runtime.Object{deploymentOf("web", "web", i32(0)), deploymentOf("web-2", "web", i32(1))}, nobody},
		"a StatefulSet that is not":  {[]runtime.Object{deploymentOf("web", "web", i32(0)), statefulSetOf("web", "web", i32(2))}, nobody},
		"replicas left unset":        {[]runtime.Object{deploymentOf("web", "web", nil)}, nobody},
		"no workload":                {nil, nobody},
		"another's workload at zero": {[]runtime.Object{deploymentOf("api", "api", i32(0))}, nobody},
		"at zero elsewhere":          {[]runtime.Object{movedTo("web", deploymentOf("web", "web", i32(0)))}, nobody},
	} {
		got := networkGroup(t, client(append(tc.behind, service("web", corev1.ServiceTypeLoadBalancer, true, 80))...))
		if rows := details(got); !reflect.DeepEqual(rows, map[string]string{"Service shop/web": tc.want}) {
			t.Errorf("%s: %v; want %q", name, rows, tc.want)
			continue
		}
		class, wrong := ClassBad, 1
		if tc.want == stopped {
			class, wrong = ClassMuted, 0
		}
		if tile := tileOf(t, got, "services"); got.Trouble[0].Class != class || len(tile.Wrong) != wrong {
			t.Errorf("%s: %q, and the tile counts %+v", name, got.Trouble[0].Class, tile.Wrong)
		}
	}
}

// A workload that could not be seen may be the one that should be running.
func TestAServiceIsNotSaidStoppedOnListsNotReadWhole(t *testing.T) {
	// What is seen is at zero, so only the list that is not read can hold more.
	for unread, seen := range map[string]runtime.Object{
		"deployments": statefulSetOf("web", "web", i32(0)), "statefulsets": deploymentOf("web", "web", i32(0)),
	} {
		objects := []runtime.Object{service("web", corev1.ServiceTypeClusterIP, true, 80), seen}
		if rows := details(networkGroup(t, refuses(unread, objects...))); rows["Service shop/web"] != "No pod selected" {
			t.Errorf("%s not read: %v", unread, rows)
		}
		gate := (&accesstest.Reviews{Answer: func(q accesstest.Question) (bool, error) {
			return q.Attributes.Resource != unread || q.Attributes.Namespace == "web", nil
		}}).Gate()
		got, err := NetworkGroup(context.Background(), gate, client(objects...),
			resources.Scope{All: func() []string { return []string{"shop", "web"} }}, networkKindsAsked)
		if err != nil {
			t.Fatal(err)
		}
		if rows := details(got); rows["Service shop/web"] != "No pod selected" {
			t.Errorf("%s listed elsewhere only: %v", unread, rows)
		}
	}
}

// The API server answers 500 at a time: the workload that runs may be on the
// second page, and the second page may never come.
func TestAServiceIsNotSaidStoppedOnTheFirstPageOfALongList(t *testing.T) {
	first := &appsv1.DeploymentList{ListMeta: metav1.ListMeta{Continue: "more"}}
	for range resources.PageSize {
		first.Items = append(first.Items, *deploymentOf("web", "web", i32(0)))
	}
	for name, tc := range map[string]struct {
		second *appsv1.DeploymentList
		err    error
		want   string
	}{
		"one runs on the second page": {&appsv1.DeploymentList{Items: []appsv1.Deployment{*deploymentOf("web-2", "web", i32(1))}}, nil, "No pod selected"},
		"none runs":                   {&appsv1.DeploymentList{Items: []appsv1.Deployment{*deploymentOf("web-2", "web", i32(0))}}, nil, "Stopped"},
		"the second page fails":       {nil, errors.New("timed out"), "No pod selected"},
	} {
		set, pages := fake.NewClientset(service("web", corev1.ServiceTypeClusterIP, true, 80)), 0
		set.PrependReactor("list", "deployments", func(k8stesting.Action) (bool, runtime.Object, error) {
			if pages++; pages == 1 {
				return true, first.DeepCopy(), nil
			}
			return true, tc.second, tc.err
		})
		if rows := details(networkGroup(t, &cluster.Client{Context: "test", Clients: set})); rows["Service shop/web"] != tc.want || pages != 2 {
			t.Errorf("%s: %v after %d pages; want %q after 2", name, rows, pages, tc.want)
		}
	}
}

func TestTheWorkloadsAreReadOnlyForAServiceWithNoPod(t *testing.T) {
	lists := func(objects ...runtime.Object) int {
		set, asked := fake.NewClientset(objects...), 0
		for _, kind := range []string{"deployments", "statefulsets"} {
			set.PrependReactor("list", kind, func(k8stesting.Action) (bool, runtime.Object, error) {
				asked++
				return false, nil, nil
			})
		}
		networkGroup(t, &cluster.Client{Context: "test", Clients: set})
		return asked
	}
	fine := []runtime.Object{service("up", corev1.ServiceTypeClusterIP, true), endpoints("up", "", true),
		service("down", corev1.ServiceTypeClusterIP, true), endpoints("down", "", false),
		service("by-hand", corev1.ServiceTypeClusterIP, false), service("elsewhere", corev1.ServiceTypeExternalName, true)}
	if asked := lists(fine...); asked != 0 {
		t.Errorf("every Service that selects has a pod: %d lists of workloads read", asked)
	}
	if asked := lists(append(fine, service("one", corev1.ServiceTypeClusterIP, true), service("two", corev1.ServiceTypeClusterIP, true))...); asked != 2 {
		t.Errorf("two Services with no pod: %d lists read; want each of the two once", asked)
	}
}
