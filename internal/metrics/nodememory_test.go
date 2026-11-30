package metrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// A node's memory through Prometheus (#256): node-exporter's MemTotal -
// MemAvailable where it covers the node, the containers' working set where it
// does not, metrics-server's before either.

// exporterProm answers each query by the first needle it contains, in order, and
// records every query asked.
type exporterProm struct {
	mu      sync.Mutex
	asked   []string
	answers [][2]string
}

func (p *exporterProm) start(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == endpointHealth {
			w.Write([]byte("Prometheus is Healthy."))
			return
		}
		query := r.URL.Query().Get("query")
		p.mu.Lock()
		p.asked = append(p.asked, query)
		p.mu.Unlock()
		for _, a := range p.answers {
			if strings.Contains(query, a[0]) {
				w.Write([]byte(a[1]))
				return
			}
		}
		w.Write([]byte(`{"status":"success","data":{"resultType":"vector","result":[]}}`))
	}))
	t.Cleanup(server.Close)
	return server
}

func (p *exporterProm) queries() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.asked...)
}

func vector(series ...string) string {
	return `{"status":"success","data":{"resultType":"vector","result":[` + strings.Join(series, ",") + `]}}`
}

// cadvisor is the containers' figures for nodes a, b and c: 1 GiB each.
var cadvisor = [][2]string{
	{"container_cpu_usage_seconds_total", vector(
		`{"metric":{"node":"node-a"},"value":[1755400000,"0.5"]}`,
		`{"metric":{"node":"node-b"},"value":[1755400000,"0.5"]}`,
		`{"metric":{"node":"node-c"},"value":[1755400000,"0.5"]}`)},
	{"container_memory_working_set_bytes", vector(
		`{"metric":{"node":"node-a"},"value":[1755400000,"1073741824"]}`,
		`{"metric":{"node":"node-b"},"value":[1755400000,"1073741824"]}`,
		`{"metric":{"node":"node-c"},"value":[1755400000,"1073741824"]}`)},
}

func nodeAt(name string, addresses ...string) *corev1.Node {
	n := &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: name}}
	for _, a := range addresses {
		n.Status.Addresses = append(n.Status.Addresses, corev1.NodeAddress{Type: corev1.NodeInternalIP, Address: a})
	}
	return n
}

// nodeUsageThroughProm reads NodeUsage with no metrics-server, Prometheus
// answering answers after cadvisor's.
func nodeUsageThroughProm(t *testing.T, answers [][2]string, objects ...runtime.Object) (map[string]Usage, *exporterProm) {
	t.Helper()
	prom := &exporterProm{answers: append(append([][2]string{}, answers...), cadvisor...)}
	server := prom.start(t)
	objects = append(objects, promService("monitoring", "prometheus", map[string]string{"app": "prometheus"}, "web", 9090))
	h := newHarness(t, objects...)
	h.tunnels.addr = strings.TrimPrefix(server.URL, "http://")
	usage, err := h.metrics.NodeUsage(context.Background(), testCluster)
	if err != nil {
		t.Fatal(err)
	}
	return usage, prom
}

const gib = int64(1) << 30

func wantMemory(t *testing.T, usage map[string]Usage, node string, bytes int64, from string) {
	t.Helper()
	got := usage[node]
	if got.MemoryBytes != bytes || got.MemoryFrom != from {
		t.Errorf("%s: %d bytes from %q, want %d from %q", node, got.MemoryBytes, got.MemoryFrom, bytes, from)
	}
	if got.CPUMillicores != 500 {
		t.Errorf("%s: CPU %dm, want the containers' 500m", node, got.CPUMillicores)
	}
}

func TestANodesMemoryIsNodeExportersJoinedByUnameAndTheContainersWhereItIsNot(t *testing.T) {
	usage, prom := nodeUsageThroughProm(t, [][2]string{
		{"node_memory_MemTotal_bytes", vector(
			`{"metric":{"instance":"10.0.0.1:9100"},"value":[1755400000,"6442450944"]}`,
			`{"metric":{"instance":"10.0.0.2:9100"},"value":[1755400000,"4294967296"]}`,
			// An exporter on no node of this cluster: left out.
			`{"metric":{"instance":"10.9.9.9:9100"},"value":[1755400000,"9663676416"]}`,
			// node-d is listed, but cadvisor has no row for it: no row is
			// made for it, which would read 0m of CPU.
			`{"metric":{"instance":"10.0.0.4:9100"},"value":[1755400000,"2147483648"]}`)},
		{"node_uname_info", vector(
			`{"metric":{"instance":"10.0.0.1:9100","nodename":"node-a"},"value":[1755400000,"1"]}`,
			`{"metric":{"instance":"10.0.0.2:9100","nodename":"node-b"},"value":[1755400000,"1"]}`)},
	}, nodeAt("node-a", "10.0.0.1"), nodeAt("node-b", "10.0.0.2"), nodeAt("node-c", "10.0.0.3"), nodeAt("node-d", "10.0.0.4"))
	wantMemory(t, usage, "node-a", 6*gib, MemoryFromNodeExporter)
	wantMemory(t, usage, "node-b", 4*gib, MemoryFromNodeExporter)
	// node-c runs no exporter: its containers' sum, said as such.
	wantMemory(t, usage, "node-c", gib, MemoryFromContainers)
	if len(usage) != 3 {
		t.Errorf("%d rows, want 3: %v", len(usage), usage)
	}
	// Two scrapes of one exporter count once: each query averages by instance.
	for _, q := range prom.queries() {
		if strings.Contains(q, "node_memory_MemTotal_bytes") && !strings.Contains(q, "avg by (instance)") {
			t.Errorf("the node-exporter query does not count one exporter once: %s", q)
		}
	}
}

// Without node_uname_info, an instance is a node by its host: an address of
// the node's, or the node's name, with the port stripped (IPv6 too).
func TestWithoutUnameAnInstanceIsANodeByItsAddressOrName(t *testing.T) {
	usage, _ := nodeUsageThroughProm(t, [][2]string{
		{"node_memory_MemTotal_bytes", vector(
			`{"metric":{"instance":"10.0.0.1:9100"},"value":[1755400000,"6442450944"]}`,
			`{"metric":{"instance":"node-b:9100"},"value":[1755400000,"4294967296"]}`,
			`{"metric":{"instance":"[fd00::3]:9100"},"value":[1755400000,"3221225472"]}`)},
	}, nodeAt("node-a", "10.0.0.1"), nodeAt("node-b", "10.0.0.2"), nodeAt("node-c", "fd00::3"))
	wantMemory(t, usage, "node-a", 6*gib, MemoryFromNodeExporter)
	wantMemory(t, usage, "node-b", 4*gib, MemoryFromNodeExporter)
	wantMemory(t, usage, "node-c", 3*gib, MemoryFromNodeExporter)
}

// No node-exporter at all, or one without MemAvailable (the subtraction then
// has no series): every node keeps its containers' sum, never 100 %.
func TestWithoutNodeExporterEveryNodeKeepsItsContainersSum(t *testing.T) {
	usage, prom := nodeUsageThroughProm(t, nil, nodeAt("node-a", "10.0.0.1"), nodeAt("node-b", "10.0.0.2"), nodeAt("node-c", "10.0.0.3"))
	for _, n := range []string{"node-a", "node-b", "node-c"} {
		wantMemory(t, usage, n, gib, MemoryFromContainers)
	}
	asked := false
	for _, q := range prom.queries() {
		if strings.Contains(q, "node_memory_MemAvailable_bytes") {
			asked = true
		}
	}
	if !asked {
		t.Error("node-exporter was not asked")
	}
}

// No node listed (the list empty or refused): an instance is a node only by
// node_uname_info's nodename, kept when the containers have a row for it.
func TestWithNoNodeListedUnameStillNamesTheNode(t *testing.T) {
	usage, _ := nodeUsageThroughProm(t, [][2]string{
		{"node_memory_MemTotal_bytes", vector(
			`{"metric":{"instance":"10.0.0.1:9100"},"value":[1755400000,"6442450944"]}`,
			`{"metric":{"instance":"10.0.0.2:9100"},"value":[1755400000,"4294967296"]}`)},
		{"node_uname_info", vector(
			`{"metric":{"instance":"10.0.0.1:9100","nodename":"node-a"},"value":[1755400000,"1"]}`)},
	})
	wantMemory(t, usage, "node-a", 6*gib, MemoryFromNodeExporter)
	wantMemory(t, usage, "node-b", gib, MemoryFromContainers)
}

// metrics-server answering: its figure, said as such, and Prometheus is not
// asked for anything.
func TestMetricsServerKeepsPriorityOverNodeExporter(t *testing.T) {
	prom := &exporterProm{answers: cadvisor}
	server := prom.start(t)
	h := newHarness(t, promService("monitoring", "prometheus", map[string]string{"app": "prometheus"}, "web", 9090), nodeAt("ip-10-0-1-2", "10.0.1.2"))
	h.tunnels.addr = strings.TrimPrefix(server.URL, "http://")
	h.answer(rawAnswers{metricsAPIPath + "/nodes": {body: []byte(nodeUsageJSON)}})
	usage, err := h.metrics.NodeUsage(context.Background(), testCluster)
	if err != nil {
		t.Fatal(err)
	}
	if got := usage["ip-10-0-1-2"]; got.MemoryBytes != 3*gib || got.MemoryFrom != MemoryFromMetricsServer {
		t.Errorf("node usage %+v", got)
	}
	if q := prom.queries(); len(q) != 0 {
		t.Errorf("Prometheus was asked %v", q)
	}
}

// A pod's memory is its containers' working set, whatever node-exporter says,
// and names no source of a node's.
func TestAPodsMemoryStaysTheWorkingSet(t *testing.T) {
	prom := &exporterProm{answers: [][2]string{
		{"node_memory_MemTotal_bytes", vector(`{"metric":{"instance":"10.0.0.1:9100"},"value":[1755400000,"6442450944"]}`)},
		{"container_cpu_usage_seconds_total", vector(`{"metric":{"namespace":"default","pod":"web-0"},"value":[1755400000,"0.015"]}`)},
		{"container_memory_working_set_bytes", vector(`{"metric":{"namespace":"default","pod":"web-0"},"value":[1755400000,"125829120"]}`)},
	}}
	server := prom.start(t)
	h := newHarness(t, promService("monitoring", "prometheus", map[string]string{"app": "prometheus"}, "web", 9090))
	h.tunnels.addr = strings.TrimPrefix(server.URL, "http://")
	usage, err := h.metrics.PodUsage(context.Background(), testCluster, "default")
	if err != nil {
		t.Fatal(err)
	}
	if got := usage["web-0"]; got.MemoryBytes != 120<<20 || got.MemoryFrom != "" {
		t.Errorf("pod usage %+v", got)
	}
	for _, q := range prom.queries() {
		if strings.Contains(q, "node_memory") {
			t.Errorf("a pod read asked node-exporter: %s", q)
		}
	}
}
