package overview

import (
	"context"
	"fmt"
	"strconv"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/resources"
)

// httpRoutesSlug is the one kind of the Gateway API anything is graded in.
const httpRoutesSlug = "httproutes.gateway.networking.k8s.io"

// NetworkGroup reads the page of the menu's Network heading: a count of every
// kind, and from the configuration alone, never by calling anything, the
// Services with nothing behind them, the load balancers without an address, and
// the Ingresses and HTTPRoutes that lead nowhere. The Gateway API's kinds are
// among kinds only where the cluster serves them.
func NetworkGroup(ctx context.Context, gate *access.Gate, client *cluster.Client, scope resources.Scope, kinds []GroupKind) (Group, error) {
	if client == nil || client.Clients == nil {
		return Group{}, fmt.Errorf("no client for this cluster")
	}
	r := resources.ReaderFor(gate, client)
	namespaces, namespace := scope.Chosen, ""
	if len(namespaces) == 1 {
		namespace = namespaces[0]
	}
	out := Group{Collected: time.Now(), Tiles: make([]GroupTile, len(kinds))}

	var (
		services  []corev1.Service
		slices    []discoveryv1.EndpointSlice
		ingresses []networkingv1.Ingress
		routes    []unstructured.Unstructured
		seen      = make([]access.Visible, len(kinds))
		at        = make(map[string]int, len(kinds))
	)
	tasks := make([]task, 0, len(kinds))
	for i, kind := range kinds {
		tile, visible := &out.Tiles[i], &seen[i]
		tile.Slug = kind.Slug
		at[kind.Slug] = i
		var read func()
		switch kind.Slug {
		case "services":
			read = func() {
				services, *visible, tile.Err = resources.Listed(ctx, r, resources.InNamespace("", "v1", "services", namespace), all(),
					r.Clients.CoreV1().Services(namespace).List, func(l *corev1.ServiceList) []corev1.Service { return l.Items })
			}
		case "endpointslices":
			read = func() {
				slices, *visible, tile.Err = resources.Listed(ctx, r, resources.InNamespace("discovery.k8s.io", "v1", "endpointslices", namespace), all(),
					r.Clients.DiscoveryV1().EndpointSlices(namespace).List, func(l *discoveryv1.EndpointSliceList) []discoveryv1.EndpointSlice { return l.Items })
			}
		case "ingresses":
			read = func() {
				ingresses, *visible, tile.Err = resources.Listed(ctx, r, resources.InNamespace("networking.k8s.io", "v1", "ingresses", namespace), all(),
					r.Clients.NetworkingV1().Ingresses(namespace).List, func(l *networkingv1.IngressList) []networkingv1.Ingress { return l.Items })
			}
		case httpRoutesSlug:
			read = func() {
				at := kind.Question.Attrs
				routes, *visible, tile.Err = resources.Listed(ctx, r, resources.InNamespace(at.Group, at.Version, at.Resource, namespace), all(),
					client.Dynamic.Resource(schema.GroupVersionResource{Group: at.Group, Version: at.Version, Resource: at.Resource}).Namespace(namespace).List,
					func(l *unstructured.UnstructuredList) []unstructured.Unstructured { return l.Items })
			}
		default:
			read = func() {
				tile.Total, tile.More, *visible, tile.Err = resources.CountObjects(ctx, r, kind.Question, scope)
			}
		}
		tasks = append(tasks, guard(&tile.Err, "the list of "+kind.Slug, read))
	}
	gather(tasks...)
	if len(namespaces) > 1 {
		services = within(services, namespaces, func(s *corev1.Service) string { return s.Namespace })
		slices = within(slices, namespaces, func(s *discoveryv1.EndpointSlice) string { return s.Namespace })
		ingresses = within(ingresses, namespaces, func(i *networkingv1.Ingress) string { return i.Namespace })
		routes = within(routes, namespaces, func(u *unstructured.Unstructured) string { return u.GetNamespace() })
	}
	// The EndpointSlices have no row of their own, and the Services' verdicts
	// come from them.
	out.settle(ctx, r, scope, kinds, seen, map[string]int{
		"services": len(services), "endpointslices": len(slices), "ingresses": len(ingresses), httpRoutesSlug: len(routes),
	}, nil)

	// known is a list that can be believed when it holds nothing for an object:
	// read, and for the namespace of that object.
	known := func(slug string, holds map[string]bool) func(namespace string) bool {
		i, asked := at[slug]
		return func(namespace string) bool {
			return asked && out.Tiles[i].Err == nil && (!seen[i].Filtered() || holds[namespace])
		}
	}
	answered := func(slug string, fill func(*GroupTile) []Trouble) {
		if i, ok := at[slug]; ok && out.Tiles[i].Err == nil {
			out.Trouble = append(out.Trouble, fill(&out.Tiles[i])...)
		}
	}
	answered("endpointslices", func(t *GroupTile) []Trouble {
		t.Total = len(slices)
		return nil
	})
	answered("services", func(t *GroupTile) []Trouble {
		held := map[string]bool{}
		for i := range slices {
			held[slices[i].Namespace] = true
		}
		found := serviceTrouble(services, slices, known("endpointslices", held), stoppedOnPurpose(ctx, r, namespace))
		t.Total, t.Wrong, t.Note = len(services), byWord(faults(found), networkWord), serviceNote(services)
		if i, ok := at["endpointslices"]; !ok || out.Tiles[i].Err != nil {
			t.Unread = "endpoints not read"
		}
		return found
	})
	answered("ingresses", func(t *GroupTile) []Trouble {
		held := map[string]bool{}
		for i := range services {
			held[services[i].Namespace] = true
		}
		found := ingressTrouble(ingresses, services, known("services", held))
		t.Total, t.Wrong, t.Note = len(ingresses), byWord(found, networkWord), ingressNote(ingresses)
		if i, ok := at["services"]; !ok || out.Tiles[i].Err != nil {
			t.Unread = "Services not read"
		}
		return found
	})
	answered(httpRoutesSlug, func(t *GroupTile) []Trouble {
		found := routeTrouble(routes, out.Collected)
		t.Total, t.Wrong = len(routes), byWord(found, networkWord)
		return found
	})
	sortTrouble(out.Trouble)
	return out, nil
}

// The words a tile counts by. A row's own words are its Detail.
const (
	wordNoEndpoint  = "no endpoint"
	wordNoAddress   = "no address"
	wordNoBackend   = "no backend"
	wordNotAccepted = "not accepted"
	wordStopped     = "stopped"
)

func networkWord(row Trouble) string { return row.Word }

// faults leaves out the rows that are said and are nobody's fault.
func faults(rows []Trouble) []Trouble {
	out := make([]Trouble, 0, len(rows))
	for _, row := range rows {
		if row.Class != ClassMuted {
			out = append(out, row)
		}
	}
	return out
}

// workload is what a Service's selector is held against.
type workload struct {
	labels  labels.Set
	running bool
}

// stoppedOnPurpose tells a Service whose Deployments and StatefulSets are all
// asked for no replica. They are read at the first question, so not at all where
// every Service has a pod behind it. One of the two lists not read whole for the
// Service's namespace may hold the workload that should be running, and then the
// Service is not said to be stopped.
func stoppedOnPurpose(ctx context.Context, r resources.Reader, namespace string) func(*corev1.Service) bool {
	var (
		asked                 bool
		in                    = map[string][]workload{}
		deploymentsOf, setsOf func(namespace string) bool
	)
	read := func() {
		var (
			deployments   []appsv1.Deployment
			sets          []appsv1.StatefulSet
			seen, seenSet access.Visible
			err, errSet   error
		)
		gather(
			guard(&err, "the Deployments behind the Services", func() { deployments, seen, err = listDeployments(ctx, r, namespace) }),
			guard(&errSet, "the StatefulSets behind the Services", func() { sets, seenSet, errSet = listStatefulSets(ctx, r, namespace) }),
		)
		add := func(held map[string]bool, namespace string, labels map[string]string, replicas *int32) {
			held[namespace] = true
			// Unset is one replica, by the API's own default.
			in[namespace] = append(in[namespace], workload{labels, replicas == nil || *replicas > 0})
		}
		whole := func(err error, seen access.Visible, held map[string]bool) func(string) bool {
			return func(namespace string) bool { return err == nil && (!seen.Filtered() || held[namespace]) }
		}
		held, heldSet := map[string]bool{}, map[string]bool{}
		for i := range deployments {
			add(held, deployments[i].Namespace, deployments[i].Spec.Template.Labels, deployments[i].Spec.Replicas)
		}
		for i := range sets {
			add(heldSet, sets[i].Namespace, sets[i].Spec.Template.Labels, sets[i].Spec.Replicas)
		}
		deploymentsOf, setsOf = whole(err, seen, held), whole(errSet, seenSet, heldSet)
	}
	return func(s *corev1.Service) bool {
		if !asked {
			asked = true
			read()
		}
		if !deploymentsOf(s.Namespace) || !setsOf(s.Namespace) {
			return false
		}
		selector, stopped := labels.SelectorFromSet(s.Spec.Selector), false
		for _, one := range in[s.Namespace] {
			if !selector.Matches(one.labels) {
				continue
			}
			if one.running {
				return false
			}
			stopped = true
		}
		return stopped
	}
}

// serviceTrouble is the Services that select pods and have none ready, and the
// load balancers still without an address. One with no selector is fed by hand
// and an ExternalName by a DNS name: neither is wrong for having no endpoint.
// One whose workloads were stopped on purpose is said, and is no fault.
func serviceTrouble(services []corev1.Service, endpoints []discoveryv1.EndpointSlice, known func(namespace string) bool, stopped func(*corev1.Service) bool) []Trouble {
	type name struct{ namespace, service string }
	ready := map[name]map[string]bool{}
	for i := range endpoints {
		of := name{endpoints[i].Namespace, endpoints[i].Labels[discoveryv1.LabelServiceName]}
		if ready[of] == nil {
			ready[of] = map[string]bool{}
		}
		for _, one := range endpoints[i].Endpoints {
			// A pod is in one slice per address family.
			pod := ""
			if one.TargetRef != nil {
				pod = one.TargetRef.Kind + "/" + one.TargetRef.Name
			} else if len(one.Addresses) > 0 {
				pod = one.Addresses[0]
			}
			// An unset condition is ready, by the API's own definition.
			ready[of][pod] = ready[of][pod] || one.Conditions.Ready == nil || *one.Conditions.Ready
		}
	}
	var out []Trouble
	for i := range services {
		s := &services[i]
		row := Trouble{Kind: "Service", Namespace: s.Namespace, Name: s.Name}
		if s.Spec.Type != corev1.ServiceTypeExternalName && len(s.Spec.Selector) > 0 && known(s.Namespace) {
			behind, up := ready[name{s.Namespace, s.Name}], 0
			for _, ok := range behind {
				if ok {
					up++
				}
			}
			if up == 0 {
				row.Word, row.Class = wordNoEndpoint, ClassBad
				row.Detail = "No pod selected"
				if len(behind) > 0 {
					row.Detail = fmt.Sprintf("No ready endpoint · 0 of %d", len(behind))
				} else if stopped(s) {
					row.Word, row.Class, row.Detail = wordStopped, ClassMuted, "Stopped"
				}
				out = append(out, row)
				continue
			}
		}
		if s.Spec.Type == corev1.ServiceTypeLoadBalancer && len(s.Status.LoadBalancer.Ingress) == 0 {
			row.Word, row.Class, row.Detail = wordNoAddress, ClassWarn, "Load balancer pending"
			out = append(out, row)
		}
	}
	return out
}

// serviceNote is how the Services divide.
func serviceNote(services []corev1.Service) string {
	balancers := 0
	for i := range services {
		if services[i].Spec.Type == corev1.ServiceTypeLoadBalancer {
			balancers++
		}
	}
	switch balancers {
	case 0:
		return ""
	case 1:
		return "1 load balancer"
	}
	return fmt.Sprintf("%d load balancers", balancers)
}

// annotationPort is the port name the AWS load balancer controller reads as "an
// action written in an annotation": its backend is no Service.
const annotationPort = "use-annotation"

// ingressTrouble is the Ingresses with a backend whose Service or port does not
// exist, one row each, saying the first.
func ingressTrouble(ingresses []networkingv1.Ingress, services []corev1.Service, known func(namespace string) bool) []Trouble {
	byName := make(map[string]*corev1.Service, len(services))
	for i := range services {
		byName[services[i].Namespace+"/"+services[i].Name] = &services[i]
	}
	var out []Trouble
	for i := range ingresses {
		in := &ingresses[i]
		if !known(in.Namespace) {
			continue
		}
		for _, backend := range ingressBackends(in) {
			why := backendMissing(backend, byName[in.Namespace+"/"+backend.Name])
			if why == "" {
				continue
			}
			out = append(out, Trouble{Kind: "Ingress", Namespace: in.Namespace, Name: in.Name, Detail: why, Word: wordNoBackend, Class: ClassBad})
			break
		}
	}
	return out
}

// ingressBackends are the Services an Ingress sends to. A backend that is
// another kind of object is its controller's to judge.
func ingressBackends(in *networkingv1.Ingress) []networkingv1.IngressServiceBackend {
	var out []networkingv1.IngressServiceBackend
	add := func(backend *networkingv1.IngressBackend) {
		if backend != nil && backend.Service != nil && backend.Service.Port.Name != annotationPort {
			out = append(out, *backend.Service)
		}
	}
	add(in.Spec.DefaultBackend)
	for _, rule := range in.Spec.Rules {
		if rule.HTTP == nil {
			continue
		}
		for i := range rule.HTTP.Paths {
			add(&rule.HTTP.Paths[i].Backend)
		}
	}
	return out
}

func backendMissing(backend networkingv1.IngressServiceBackend, service *corev1.Service) string {
	if service == nil {
		return "Service " + backend.Name + " not found"
	}
	// An ExternalName Service needs no port of its own.
	if service.Spec.Type == corev1.ServiceTypeExternalName {
		return ""
	}
	for _, port := range service.Spec.Ports {
		if (backend.Port.Name != "" && port.Name == backend.Port.Name) || (backend.Port.Name == "" && port.Port == backend.Port.Number) {
			return ""
		}
	}
	asked := backend.Port.Name
	if asked == "" {
		asked = strconv.Itoa(int(backend.Port.Number))
	}
	return "Port " + asked + " not on Service " + service.Name
}

func ingressNote(ingresses []networkingv1.Ingress) string {
	hosts := map[string]bool{}
	for i := range ingresses {
		for _, rule := range ingresses[i].Spec.Rules {
			if rule.Host != "" {
				hosts[rule.Host] = true
			}
		}
	}
	switch len(hosts) {
	case 0:
		return ""
	case 1:
		return "1 host"
	}
	return fmt.Sprintf("%d hosts", len(hosts))
}

// routeTrouble is the HTTPRoutes a Gateway refused, or whose backend it could
// not resolve, in the reason the Gateway gave. A route no Gateway has answered
// about says nothing, and neither does an answer about an older version of it.
func routeTrouble(routes []unstructured.Unstructured, now time.Time) []Trouble {
	var out []Trouble
	for i := range routes {
		route := &routes[i]
		parents, _, _ := unstructured.NestedSlice(route.Object, "status", "parents")
		if row, refused := refusedRoute(route, parents); refused {
			since := row.Since
			row.Since = time.Time{}
			out = append(out, dated(row, since, now))
		}
	}
	return out
}

func refusedRoute(route *unstructured.Unstructured, parents []any) (Trouble, bool) {
	for _, want := range []struct{ condition, word string }{{"Accepted", wordNotAccepted}, {"ResolvedRefs", wordNoBackend}} {
		for _, parent := range parents {
			fields, _ := parent.(map[string]any)
			conditions, _, _ := unstructured.NestedSlice(fields, "conditions")
			for _, one := range conditions {
				condition, _ := one.(map[string]any)
				kind, _, _ := unstructured.NestedString(condition, "type")
				status, _, _ := unstructured.NestedString(condition, "status")
				observed, dated, _ := unstructured.NestedInt64(condition, "observedGeneration")
				if kind != want.condition || status != string(metav1.ConditionFalse) || (dated && observed < route.GetGeneration()) {
					continue
				}
				reason, _, _ := unstructured.NestedString(condition, "reason")
				at, _, _ := unstructured.NestedString(condition, "lastTransitionTime")
				since, _ := time.Parse(time.RFC3339, at)
				return Trouble{Kind: "HTTPRoute", Slug: httpRoutesSlug, Namespace: route.GetNamespace(), Name: route.GetName(),
					Detail: reason, Word: want.word, Class: ClassBad, Since: since}, true
			}
		}
	}
	return Trouble{}, false
}
