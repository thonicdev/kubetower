package resources

import (
	"slices"
	"strings"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// searchedRows is the names a list of kind keeps for what was typed, built the
// way List builds it: the real row of each object, matched with what it
// carries.
func searchedRows(t *testing.T, kind, query string, objects ...metav1.Object) []string {
	t.Helper()
	descriptor, ok := Lookup(kind)
	if !ok {
		t.Fatalf("no kind %q", kind)
	}
	listed := make([]object, 0, len(objects))
	for _, o := range objects {
		listed = append(listed, object{meta: o, row: func(now time.Time, _ *Usage) []Cell { return rowOf(t, o, now) }})
	}
	var names []string
	for _, row := range build(listed, NewMatcher(query, descriptor.Columns), nil, "", nil, time.Now(), nil) {
		names = append(names, row.Name)
	}
	return names
}

// rowOf is the kind's own row function, so a match can only come from what the
// list would really draw or from what the object carries.
func rowOf(t *testing.T, o metav1.Object, now time.Time) []Cell {
	switch o := o.(type) {
	case *corev1.Pod:
		return podRow(o, now, nil)
	case *corev1.Node:
		return nodeRow(o, now, nil)
	case *corev1.Service:
		return serviceRow(o, now)
	case *networkingv1.Ingress:
		return ingressRow(o, now)
	case *corev1.Endpoints:
		return endpointsRow(o, now)
	case *discoveryv1.EndpointSlice:
		return endpointSliceRow(o, now)
	case *appsv1.Deployment:
		return deploymentRow(o, now)
	case *appsv1.StatefulSet:
		return statefulSetRow(o, now)
	case *appsv1.DaemonSet:
		return daemonSetRow(o, now)
	case *appsv1.ReplicaSet:
		return replicaSetRow(o, now)
	case *corev1.ReplicationController:
		return replicationControllerRow(o, now)
	case *batchv1.Job:
		return jobRow(o, now)
	case *batchv1.CronJob:
		return cronJobRow(o, now)
	}
	t.Fatalf("no row for %T", o)
	return nil
}

func inShop(name string) metav1.ObjectMeta {
	return metav1.ObjectMeta{Name: name, Namespace: "shop"}
}

func expectRows(t *testing.T, kind, query string, want []string, objects ...metav1.Object) {
	t.Helper()
	got := searchedRows(t, kind, query, objects...)
	if !slices.Equal(got, want) {
		t.Errorf("%s, %q kept %v, want %v", kind, query, got, want)
	}
}

func addressedPod(name string, ips ...string) *corev1.Pod {
	p := &corev1.Pod{ObjectMeta: inShop(name)}
	for _, ip := range ips {
		p.Status.PodIPs = append(p.Status.PodIPs, corev1.PodIP{IP: ip})
	}
	if len(ips) > 0 {
		p.Status.PodIP = ips[0]
	}
	return p
}

// An address is compared, not contained: 10.0.1.7 is not 10.0.1.70, nor
// 110.0.1.7, nor 10.0.1.7's prefix of anything.
func TestAnAddressFindsOnlyThatAddress(t *testing.T) {
	pods := []metav1.Object{addressedPod("seven", "10.0.1.7"), addressedPod("seventy", "10.0.1.70"), addressedPod("other", "110.0.1.7")}
	expectRows(t, "pods", "10.0.1.7", []string{"seven"}, pods...)
	expectRows(t, "pods", "10.0.1.70", []string{"seventy"}, pods...)
	expectRows(t, "pods", " 10.0.1.7 ", []string{"seven"}, pods...)
}

// A range in CIDR notation finds every address inside it, IPv4 and IPv6, and
// host bits past the mask do not narrow it.
func TestARangeFindsEveryAddressInsideIt(t *testing.T) {
	pods := []metav1.Object{
		addressedPod("a", "10.0.1.7"), addressedPod("b", "10.0.2.9"), addressedPod("c", "10.1.0.1"),
		addressedPod("v6", "fd00:10::7"), addressedPod("v6-out", "fd01::7"),
	}
	expectRows(t, "pods", "10.0.0.0/16", []string{"a", "b"}, pods...)
	expectRows(t, "pods", "10.0.1.0/24", []string{"a"}, pods...)
	expectRows(t, "pods", "10.0.1.99/16", []string{"a", "b"}, pods...)
	expectRows(t, "pods", "fd00::/16", []string{"v6"}, pods...)
	expectRows(t, "pods", "0.0.0.0/0", []string{"a", "b", "c"}, pods...)
}

// IPv6 is compared as an address, so any spelling of it finds it and its
// prefix does not.
func TestAnIPv6AddressIsComparedAsAnAddress(t *testing.T) {
	pods := []metav1.Object{addressedPod("dual", "10.0.1.7", "fd00:10:0:0::7"), addressedPod("near", "fd00:10::70")}
	expectRows(t, "pods", "fd00:10::7", []string{"dual"}, pods...)
	expectRows(t, "pods", "FD00:0010:0000:0000:0000:0000:0000:0007", []string{"dual"}, pods...)
	expectRows(t, "pods", "::ffff:10.0.1.7", []string{"dual"}, pods...)
	expectRows(t, "pods", "fd00:10::7%eth0", []string{"dual"}, pods...)
	expectRows(t, "pods", "::ffff:10.0.0.0/112", []string{"dual"}, pods...)
	mapped := []metav1.Object{addressedPod("mapped", "::ffff:10.0.4.4")}
	expectRows(t, "pods", "10.0.4.4", []string{"mapped"}, mapped...)
	expectRows(t, "pods", "10.0.4.0/24", []string{"mapped"}, mapped...)
}

// A pod is found by every address it has, each family's, and by the single
// legacy field when only that one is set.
func TestAPodIsFoundByEachOfItsAddresses(t *testing.T) {
	legacy := &corev1.Pod{ObjectMeta: inShop("legacy")}
	legacy.Status.PodIP = "10.0.3.3"
	pods := []metav1.Object{addressedPod("dual", "10.0.1.7", "fd00::7"), legacy, addressedPod("pending")}
	expectRows(t, "pods", "fd00::7", []string{"dual"}, pods...)
	expectRows(t, "pods", "10.0.1.7", []string{"dual"}, pods...)
	expectRows(t, "pods", "10.0.3.3", []string{"legacy"}, pods...)
}

// A node is found by its internal and its external address; its hostname is
// not an address.
func TestANodeIsFoundByItsInternalAndExternalAddress(t *testing.T) {
	node := &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "worker-1"}}
	node.Status.Addresses = []corev1.NodeAddress{
		{Type: corev1.NodeHostName, Address: "10.9.9.9"},
		{Type: corev1.NodeInternalIP, Address: "10.0.1.7"},
		{Type: corev1.NodeExternalIP, Address: "203.0.113.7"},
	}
	expectRows(t, "nodes", "10.0.1.7", []string{"worker-1"}, node)
	expectRows(t, "nodes", "203.0.113.7", []string{"worker-1"}, node)
	expectRows(t, "nodes", "203.0.113.0/24", []string{"worker-1"}, node)
	expectRows(t, "nodes", "10.9.9.9", nil, node)
	expectRows(t, "nodes", "10.0.1.70", nil, node)
}

// A service is found by each family's cluster address, every external
// address (past the two its cell draws) and its load balancer's.
func TestAServiceIsFoundByEveryAddressItHas(t *testing.T) {
	svc := &corev1.Service{ObjectMeta: inShop("api")}
	svc.Spec.ClusterIP = "10.96.0.10"
	svc.Spec.ClusterIPs = []string{"10.96.0.10", "fd00:96::10"}
	svc.Spec.ExternalIPs = []string{"192.0.2.1", "192.0.2.2", "192.0.2.3"}
	svc.Status.LoadBalancer.Ingress = []corev1.LoadBalancerIngress{{IP: "198.51.100.4"}, {Hostname: "lb.example.com"}}
	for _, query := range []string{"10.96.0.10", "fd00:96::10", "192.0.2.3", "198.51.100.4", "198.51.100.0/24"} {
		expectRows(t, "services", query, []string{"api"}, svc)
	}
	expectRows(t, "services", "10.96.0.1", nil, svc)
}

// An ingress is found by the address its controller published.
func TestAnIngressIsFoundByItsPublishedAddress(t *testing.T) {
	ing := &networkingv1.Ingress{ObjectMeta: inShop("web")}
	ing.Status.LoadBalancer.Ingress = []networkingv1.IngressLoadBalancerIngress{{IP: "203.0.113.20"}, {IP: "2001:db8::20"}}
	expectRows(t, "ingresses", "203.0.113.20", []string{"web"}, ing)
	expectRows(t, "ingresses", "2001:db8::20", []string{"web"}, ing)
	expectRows(t, "ingresses", "203.0.113.2", nil, ing)
}

// Endpoints are found by a ready address past the three the cell draws, and by
// a not-ready one, which the cell does not draw at all.
func TestEndpointsAreFoundByReadyAndNotReadyAddresses(t *testing.T) {
	ep := &corev1.Endpoints{ObjectMeta: inShop("api")}
	ep.Subsets = []corev1.EndpointSubset{{
		Addresses: []corev1.EndpointAddress{
			{IP: "10.0.1.1"}, {IP: "10.0.1.2"}, {IP: "10.0.1.3"}, {IP: "10.0.1.4"},
		},
		NotReadyAddresses: []corev1.EndpointAddress{{IP: "10.0.1.9"}},
	}}
	expectRows(t, "endpoints", "10.0.1.4", []string{"api"}, ep)
	expectRows(t, "endpoints", "10.0.1.9", []string{"api"}, ep)
	expectRows(t, "endpoints", "10.0.1.40", nil, ep)
}

// An EndpointSlice is found by its endpoints' addresses, which no column draws.
func TestAnEndpointSliceIsFoundByItsAddresses(t *testing.T) {
	slice := &discoveryv1.EndpointSlice{ObjectMeta: inShop("api-x7k2"), AddressType: discoveryv1.AddressTypeIPv6}
	slice.Endpoints = []discoveryv1.Endpoint{{Addresses: []string{"fd00::1"}}, {Addresses: []string{"fd00::2"}}}
	expectRows(t, "endpointslices", "fd00::2", []string{"api-x7k2"}, slice)
	expectRows(t, "endpointslices", "fd00::/64", []string{"api-x7k2"}, slice)
	expectRows(t, "endpointslices", "fd00::20", nil, slice)
}

// An address is compared to the object's addresses and nothing else: a
// tooltip, a name or a label holding it says something about another object.
func TestAnAddressIsNotFoundThroughATooltipOrALabel(t *testing.T) {
	p := addressedPod("api", "10.0.2.2")
	p.Labels = map[string]string{"pinned-to": "10.0.1.7"}
	hinted := object{meta: p, row: func(now time.Time, _ *Usage) []Cell {
		cells := podRow(p, now, nil)
		cells[0].Hint = "node worker-1, 10.0.1.7"
		return cells
	}}
	descriptor, _ := Lookup("pods")
	rows := build([]object{hinted}, NewMatcher("10.0.1.7", descriptor.Columns), nil, "", nil, time.Now(), nil)
	if len(rows) != 0 {
		t.Errorf("the pod at 10.0.2.2 was found by 10.0.1.7 through its tooltip or a label")
	}
	// The same words still search a tooltip and a label when they are not an
	// address.
	rows = build([]object{hinted}, NewMatcher("worker-1", descriptor.Columns), nil, "", nil, time.Now(), nil)
	if len(rows) != 1 {
		t.Errorf("a word in a tooltip is no longer searched")
	}
}

// On a kind that has no addresses, an address is searched as words, as it was:
// nothing those lists found before is lost.
func TestOnAKindWithoutAddressesAnAddressIsWords(t *testing.T) {
	descriptor, _ := Lookup("configmaps")
	cm := object{
		meta: &corev1.ConfigMap{ObjectMeta: inShop("routes")},
		row: func(time.Time, *Usage) []Cell {
			return []Cell{{Text: "routes"}, {Text: "shop"}, {Text: "1"}, {Text: "gw 10.0.1.70"}}
		},
	}
	rows := build([]object{cm}, NewMatcher("10.0.1.7", descriptor.Columns), nil, "", nil, time.Now(), nil)
	if len(rows) != 1 {
		t.Errorf("a config map list lost its substring search for an address")
	}
}

func runs(images ...string) corev1.PodSpec {
	s := corev1.PodSpec{InitContainers: []corev1.Container{{Name: "init", Image: "docker.io/library/busybox:1.37"}}}
	for _, image := range images {
		s.Containers = append(s.Containers, corev1.Container{Name: "c", Image: image})
	}
	return s
}

func templateOf(images ...string) corev1.PodTemplateSpec {
	return corev1.PodTemplateSpec{Spec: runs(images...)}
}

// An image is found in full, registry included, in an init container and in a
// container past the two a cell draws, on every kind that runs a pod.
func TestAnImageIsFoundOnEveryKindThatRunsOne(t *testing.T) {
	images := []string{"ghcr.io/acme/api:1.2", "ghcr.io/acme/sidecar:3", "registry.example.com:5000/team/third:9"}

	podOf := &corev1.Pod{ObjectMeta: inShop("api-1"), Spec: runs(images...)}
	deployment := &appsv1.Deployment{ObjectMeta: inShop("api")}
	deployment.Spec.Template = templateOf(images...)
	statefulSet := &appsv1.StatefulSet{ObjectMeta: inShop("db")}
	statefulSet.Spec.Template = templateOf(images...)
	daemonSet := &appsv1.DaemonSet{ObjectMeta: inShop("agent")}
	daemonSet.Spec.Template = templateOf(images...)
	replicaSet := &appsv1.ReplicaSet{ObjectMeta: inShop("api-7d9f")}
	replicaSet.Spec.Template = templateOf(images...)
	tmpl := templateOf(images...)
	controller := &corev1.ReplicationController{ObjectMeta: inShop("legacy")}
	controller.Spec.Template = &tmpl
	job := &batchv1.Job{ObjectMeta: inShop("migrate")}
	job.Spec.Template = templateOf(images...)
	cronJob := &batchv1.CronJob{ObjectMeta: inShop("nightly")}
	cronJob.Spec.JobTemplate.Spec.Template = templateOf(images...)

	cases := []struct {
		kind   string
		object metav1.Object
	}{
		{"pods", podOf}, {"deployments", deployment}, {"statefulsets", statefulSet},
		{"daemonsets", daemonSet}, {"replicasets", replicaSet}, {"replicationcontrollers", controller},
		{"jobs", job}, {"cronjobs", cronJob},
	}
	for _, c := range cases {
		name := c.object.GetName()
		for _, query := range []string{
			"ghcr.io/acme/api:1.2",                   // the registry, which the cell drops
			"registry.example.com:5000/team/third:9", // the third container, past the cap
			"docker.io/library/busybox",              // an init container
			"GHCR.IO/ACME/SIDECAR",                   // case-insensitively, as the box is
		} {
			expectRows(t, c.kind, query, []string{name}, c.object)
		}
		expectRows(t, c.kind, "quay.io/acme/api", nil, c.object)
	}
}

// An empty box reads nothing off the object: carried is not built for a list
// nobody searched.
func TestAnEmptyBoxReadsNothingOffTheObject(t *testing.T) {
	m := NewMatcher("", nil)
	if got := m.carriedBy(addressedPod("a", "10.0.1.7")); got.addressed || len(got.addresses) != 0 {
		t.Errorf("an empty box read %+v off the object", got)
	}
}

// A service written before dual-stack carries only spec.clusterIP, with no
// clusterIPs list: that address still finds it.
func TestAServiceWithOnlyAClusterIPIsFoundByIt(t *testing.T) {
	svc := &corev1.Service{ObjectMeta: inShop("legacy")}
	svc.Spec.ClusterIP = "10.96.0.11"
	expectRows(t, "services", "10.96.0.11", []string{"legacy"}, svc)
	expectRows(t, "services", "10.96.0.0/16", []string{"legacy"}, svc)
}

// An image run only by an ephemeral container (a debug session) finds its pod.
func TestAnEphemeralContainersImageFindsItsPod(t *testing.T) {
	p := &corev1.Pod{ObjectMeta: inShop("api-1"), Spec: runs("ghcr.io/acme/api:1.2")}
	p.Spec.EphemeralContainers = []corev1.EphemeralContainer{{
		EphemeralContainerCommon: corev1.EphemeralContainerCommon{Name: "debugger", Image: "docker.io/nicolaka/netshoot:v0.13"},
	}}
	expectRows(t, "pods", "nicolaka/netshoot", []string{"api-1"}, p)
}

// An image is found however it is written: with or without its registry, its
// `library/` and its default tag, both ways round (#627).
func TestAnImageIsFoundHoweverItsReferenceIsWritten(t *testing.T) {
	short := &corev1.Pod{ObjectMeta: inShop("short"), Spec: runs("nginx:1.27")}
	full := &corev1.Pod{ObjectMeta: inShop("full"), Spec: runs("docker.io/library/nginx:1.27")}
	latest := &corev1.Pod{ObjectMeta: inShop("latest"), Spec: runs("nginx")}
	other := &corev1.Pod{ObjectMeta: inShop("other"), Spec: runs("nginx:1.26", "ghcr.io/acme/web:1.27")}
	hub := &corev1.Pod{ObjectMeta: inShop("hub"), Spec: runs("index.docker.io/bitnami/redis:7")}
	pods := []metav1.Object{short, full, latest, other, hub}
	for _, query := range []string{"nginx:1.27", "library/nginx:1.27", "docker.io/library/nginx:1.27", "DOCKER.IO/library/nginx:1.27"} {
		expectRows(t, "pods", query, []string{"short", "full"}, pods...)
	}
	expectRows(t, "pods", "nginx:latest", []string{"latest"}, pods...)
	expectRows(t, "pods", "docker.io/library/nginx", []string{"short", "full", "latest", "other"}, pods...)
	expectRows(t, "pods", "docker.io/bitnami/redis:7", []string{"hub"}, pods...)
	expectRows(t, "pods", "bitnami/redis:7", []string{"hub"}, pods...)

	deployment := &appsv1.Deployment{ObjectMeta: inShop("web")}
	deployment.Spec.Template = templateOf("nginx:1.27")
	expectRows(t, "deployments", "docker.io/library/nginx:1.27", []string{"web"}, deployment)
}

// A pod is found by the digest it runs, which its status writes and its spec
// does not carry, in any of the forms a runtime writes it (#627).
func TestAPodIsFoundByTheDigestItRuns(t *testing.T) {
	const digest = "sha256:0d5d6dd3c5d5e7c0b8d0f2c5a1e4b9f6c3a2d1e0f9a8b7c6d5e4f3a2b1c0d9e8"
	pullable := &corev1.Pod{ObjectMeta: inShop("pullable"), Spec: runs("nginx:1.27")}
	pullable.Status.ContainerStatuses = []corev1.ContainerStatus{{Name: "c", ImageID: "docker-pullable://nginx@" + digest}}
	initOnly := &corev1.Pod{ObjectMeta: inShop("init"), Spec: runs("ghcr.io/acme/api:1")}
	initOnly.Status.InitContainerStatuses = []corev1.ContainerStatus{{Name: "init", ImageID: "docker.io/library/busybox@" + digest}}
	other := &corev1.Pod{ObjectMeta: inShop("other"), Spec: runs("nginx:1.27")}
	pods := []metav1.Object{pullable, initOnly, other}
	expectRows(t, "pods", digest, []string{"pullable", "init"}, pods...)
	expectRows(t, "pods", "docker.io/library/nginx@"+digest, []string{"pullable"}, pods...)
	expectRows(t, "pods", "nginx@"+digest, []string{"pullable"}, pods...)
	// The tag from the spec and the digest from the status, typed together.
	expectRows(t, "pods", "nginx:1.27@"+digest, []string{"pullable"}, pods...)
	expectRows(t, "pods", "docker.io/library/nginx:1.27@"+digest, []string{"pullable"}, pods...)
	expectRows(t, "pods", "nginx:1.26@"+digest, nil, pods...)
	expectRows(t, "pods", "redis@"+digest, nil, pods...)
	// Its start, as a runtime's listing shortens it.
	expectRows(t, "pods", digest[len("sha256:"):len("sha256:")+12], []string{"pullable", "init"}, pods...)

	debugged := &corev1.Pod{ObjectMeta: inShop("debugged"), Spec: runs("ghcr.io/acme/api:1")}
	debugged.Status.EphemeralContainerStatuses = []corev1.ContainerStatus{{Name: "debugger", ImageID: "docker.io/nicolaka/netshoot@" + digest}}
	expectRows(t, "pods", digest, []string{"debugged"}, debugged, other)
}

// A word that is not a digest is not compared with the digest a pod runs:
// 64 hexadecimal characters, `sha256` and a registry no row draws would
// otherwise let `db` or `docker` find nearly every pod. Each word finds the
// pod exactly as it does with no status at all.
func TestAWordIsNotFoundThroughTheDigestAPodRuns(t *testing.T) {
	const imageID = "docker.io/library/postgres@sha256:42db0ad5fed1abc0d5d6dd3c5d5e7c0b8d0f2c5a1e4b9f6c3a2d1e0f9a8b7c6d"
	bare := &corev1.Pod{ObjectMeta: inShop("api-1"), Spec: runs("ghcr.io/acme/api:1")}
	running := bare.DeepCopy()
	running.Status.ContainerStatuses = []corev1.ContainerStatus{{Name: "c", ImageID: imageID}}
	for _, word := range []string{"db", "docker", "sha", "256", "io", "42", "ad", "fed", "abc", "postgres", "library/postgres", "42db0ad5fed"} {
		want := searchedRows(t, "pods", word, bare)
		if got := searchedRows(t, "pods", word, running); len(got) != len(want) {
			t.Errorf("%q found %v with the pod's status, %v without it", word, got, want)
		}
	}
	if ref, digest := digestOf("42db0ad5fed"); digest != "" || ref != "" {
		t.Errorf("an 11-digit hexadecimal word was read as a digest")
	}
}

// After an `@`, only what reads as a digest is compared with the one a pod
// runs: `sha256:` and a hexadecimal digit, or 12 of them. One character is in
// nearly every digest, so anything shorter finds a pod as it does with no
// status at all.
func TestWhatFollowsAnAtIsADigestOnlyWhenItReadsAsOne(t *testing.T) {
	const start = "42db0ad5fed1"
	const imageID = "docker.io/library/nginx@sha256:" + start + "abc0d5d6dd3c5d5e7c0b8d0f2c5a1e4b9f6c3a2d1e0f9a8b7c6d"
	bare := &corev1.Pod{ObjectMeta: inShop("web-1"), Spec: runs("nginx:1.27")}
	pinned := &corev1.Pod{ObjectMeta: inShop("pinned"), Spec: runs("nginx@sha256:1d" + strings.Repeat("0", 62))}
	running := bare.DeepCopy()
	running.Status.ContainerStatuses = []corev1.ContainerStatus{{Name: "c", ImageID: imageID}}
	for _, query := range []string{"@d", "@1", "nginx@1", "nginx@d", "x@ab", "nginx@", "@s", "@sha256", "nginx@sha256:", "nginx@" + start[:11], "nginx@latest", "@docker.io/library"} {
		want := searchedRows(t, "pods", query, bare, pinned)
		if got := searchedRows(t, "pods", query, running, pinned); !slices.Equal(got, want) {
			t.Errorf("%q found %v with the pod's status, %v without it", query, got, want)
		}
	}
	for _, query := range []string{"nginx@sha256:" + start, "nginx@sha256:4", "nginx@" + start, "@" + start, "@sha256:" + start[:3], "NGINX@SHA256:42DB"} {
		expectRows(t, "pods", query, []string{"web-1"}, running, pinned)
	}
	expectRows(t, "pods", "redis@"+start, nil, running, pinned)
}

func TestImageReferenceIsWrittenOutInFull(t *testing.T) {
	for raw, want := range map[string]string{
		"nginx":                              "docker.io/library/nginx:latest",
		"nginx:1.27":                         "docker.io/library/nginx:1.27",
		"bitnami/redis":                      "docker.io/bitnami/redis:latest",
		"index.docker.io/library/nginx:1":    "docker.io/library/nginx:1",
		"localhost/app":                      "localhost/app:latest",
		"localhost:5000/app:2":               "localhost:5000/app:2",
		"registry.example.com:5000/team/x:9": "registry.example.com:5000/team/x:9",
		"ghcr.io/acme/api@sha256:ab":         "ghcr.io/acme/api@sha256:ab",
		"docker-pullable://nginx@sha256:ab":  "docker.io/library/nginx@sha256:ab",
		"Nginx:1.27":                         "docker.io/library/nginx:1.27",
		"app=web":                            "",
		"a b":                                "",
		"nginx:":                             "",
		"/nginx":                             "",
		"nginx@":                             "",
	} {
		if got := imageReference(raw, true); got != want {
			t.Errorf("imageReference(%q) = %q, want %q", raw, got, want)
		}
	}
	if got := imageReference("library/nginx", false); got != "docker.io/library/nginx" {
		t.Errorf("a searched reference was given a tag: %q", got)
	}
}

// The start of an address finds an object by any address it carries, a
// second one or one no column draws, and is still searched as words (#628).
func TestThePartOfAnAddressFindsEveryAddressStartingWithIt(t *testing.T) {
	second := addressedPod("second", "10.0.0.5", "10.244.1.9")
	elsewhere := addressedPod("elsewhere", "10.244.10.3")
	other := addressedPod("other", "10.0.0.6")
	pods := []metav1.Object{second, elsewhere, other}
	expectRows(t, "pods", "10.244.1.", []string{"second"}, pods...)
	expectRows(t, "pods", "10.244.1", []string{"second", "elsewhere"}, pods...)
	expectRows(t, "pods", "10.244.1.9", []string{"second"}, pods...)

	v6 := addressedPod("v6", "10.0.0.7", "fd00:10:0:0::7")
	expectRows(t, "pods", "fd00:10:", []string{"v6"}, v6, other)
	expectRows(t, "pods", "fd00:10:0:", []string{"v6"}, v6, other)
	// Written long by the API, found by its shortest form too.
	long := addressedPod("long", "fd00:0010:0000:0000:0000:0000:0000:0007")
	expectRows(t, "pods", "fd00:10:", []string{"long"}, long, other)

	slice := &discoveryv1.EndpointSlice{ObjectMeta: inShop("api-x7k2"), AddressType: discoveryv1.AddressTypeIPv4}
	slice.Endpoints = []discoveryv1.Endpoint{{Addresses: []string{"10.244.2.4"}}, {Addresses: []string{"10.244.1.8"}}}
	away := &discoveryv1.EndpointSlice{ObjectMeta: inShop("db-p2q1"), AddressType: discoveryv1.AddressTypeIPv4}
	away.Endpoints = []discoveryv1.Endpoint{{Addresses: []string{"10.244.3.1"}}}
	expectRows(t, "endpointslices", "10.244.1.", []string{"api-x7k2"}, slice, away)
	// The start of an address, not any part of it: `244.1.` is inside
	// `10.244.1.8` and starts none of the slice's addresses.
	expectRows(t, "endpointslices", "244.1.", nil, slice, away)

	// A node's external address, which its row does not draw.
	node := &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "edge-1"}}
	node.Status.Addresses = []corev1.NodeAddress{
		{Type: corev1.NodeInternalIP, Address: "10.0.4.4"}, {Type: corev1.NodeExternalIP, Address: "203.0.113.20"},
	}
	expectRows(t, "nodes", "203.0.113.", []string{"edge-1"}, node)

	// A bare number stays a word, matched as before and not against addresses.
	for _, word := range []string{"244", "10", "web.1", "a:b-c", "", "fd00:1g"} {
		if partialAddress(word) {
			t.Errorf("%q was read as the start of an address", word)
		}
	}
}
