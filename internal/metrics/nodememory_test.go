package metrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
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

// kubeNodeInfo is kube-state-metrics' kube_node_info for each node=ip pair.
func kubeNodeInfo(pairs ...string) [2]string {
	var series []string
	for _, pair := range pairs {
		node, ip, _ := strings.Cut(pair, "=")
		series = append(series, `{"metric":{"node":"`+node+`","internal_ip":"`+ip+`"},"value":[1755400000,"1"]}`)
	}
	return [2]string{"kube_node_info", vector(series...)}
}

// nodeUsageThroughProm reads NodeUsage with no metrics-server, Prometheus
// answering answers after cadvisor's. No Node object is in the cluster: the
// join is Prometheus's own, never a read of the cluster.
func nodeUsageThroughProm(t *testing.T, answers [][2]string) (map[string]Usage, *exporterProm) {
	t.Helper()
	prom := &exporterProm{answers: append(append([][2]string{}, answers...), cadvisor...)}
	server := prom.start(t)
	h := newHarness(t, promService("monitoring", "prometheus", map[string]string{"app": "prometheus"}, "web", 9090))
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
			// node-d is in kube_node_info, but cadvisor has no row for it:
			// no row is made for it, which would read 0m of CPU.
			`{"metric":{"instance":"10.0.0.4:9100"},"value":[1755400000,"2147483648"]}`)},
		{"node_uname_info", vector(
			`{"metric":{"instance":"10.0.0.1:9100","nodename":"node-a"},"value":[1755400000,"1"]}`,
			`{"metric":{"instance":"10.0.0.2:9100","nodename":"node-b"},"value":[1755400000,"1"]}`,
			`{"metric":{"instance":"10.0.0.4:9100","nodename":"node-d"},"value":[1755400000,"1"]}`)},
		kubeNodeInfo("node-d=10.0.0.4"),
	})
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

// Without node_uname_info, an instance is a node by its host, the port
// stripped (IPv6 too): its internal address by kube_node_info, or its name.
func TestWithoutUnameAnInstanceIsANodeByItsAddressOrName(t *testing.T) {
	usage, _ := nodeUsageThroughProm(t, [][2]string{
		{"node_memory_MemTotal_bytes", vector(
			`{"metric":{"instance":"10.0.0.1:9100"},"value":[1755400000,"6442450944"]}`,
			`{"metric":{"instance":"node-b:9100"},"value":[1755400000,"4294967296"]}`,
			`{"metric":{"instance":"[fd00::3]:9100"},"value":[1755400000,"3221225472"]}`)},
		kubeNodeInfo("node-a=10.0.0.1", "node-b=10.0.0.2", "node-c=fd00::3"),
	})
	wantMemory(t, usage, "node-a", 6*gib, MemoryFromNodeExporter)
	wantMemory(t, usage, "node-b", 4*gib, MemoryFromNodeExporter)
	wantMemory(t, usage, "node-c", 3*gib, MemoryFromNodeExporter)
}

// No node-exporter at all, or one without MemAvailable (the subtraction then
// has no series): every node keeps its containers' sum, never 100 %.
func TestWithoutNodeExporterEveryNodeKeepsItsContainersSum(t *testing.T) {
	usage, prom := nodeUsageThroughProm(t, [][2]string{kubeNodeInfo("node-a=10.0.0.1", "node-b=10.0.0.2", "node-c=10.0.0.3")})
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

// Without kube_node_info, an instance named by an address only is no known
// node: its node keeps the containers' sum. node_uname_info still names one.
func TestWithoutKubeNodeInfoAnAddressNamesNoNode(t *testing.T) {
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
	h := newHarness(t, promService("monitoring", "prometheus", map[string]string{"app": "prometheus"}, "web", 9090))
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

// cadvisorFor is the containers' figures for the nodes named: 1 GiB each.
func cadvisorFor(nodes ...string) [][2]string {
	var cpu, memory []string
	for _, node := range nodes {
		cpu = append(cpu, `{"metric":{"node":"`+node+`"},"value":[1755400000,"0.5"]}`)
		memory = append(memory, `{"metric":{"node":"`+node+`"},"value":[1755400000,"1073741824"]}`)
	}
	return [][2]string{
		{"container_cpu_usage_seconds_total", vector(cpu...)},
		{"container_memory_working_set_bytes", vector(memory...)},
	}
}

// exporterAt is one node_memory series: instance holding bytes.
func exporterAt(instance, bytes string) string {
	return `{"metric":{"instance":"` + instance + `"},"value":[1755400000,"` + bytes + `"]}`
}

// nodeInfo is one kube_node_info series.
func nodeInfo(node, internal string) string {
	return `{"metric":{"node":"` + node + `","internal_ip":"` + internal + `"},"value":[1755400000,"1"]}`
}

const failed = `{"status":"error","errorType":"timeout","error":"query timed out"}`

// A Prometheus error is not a missing exporter: the containers' sum stands,
// said as standing for an error.
func TestAPrometheusErrorIsNotAMissingExporter(t *testing.T) {
	usage, _ := nodeUsageThroughProm(t, [][2]string{{"node_memory_MemTotal_bytes", failed}})
	for _, n := range []string{"node-a", "node-b", "node-c"} {
		wantMemory(t, usage, n, gib, MemoryFromContainersPromError)
	}
	// A join query failing: the nodes another join names keep the exporter's
	// figure, the others the containers' sum for an error.
	usage, _ = nodeUsageThroughProm(t, [][2]string{
		{"node_memory_MemTotal_bytes", vector(exporterAt("10.0.0.1:9100", "6442450944"), exporterAt("10.0.0.2:9100", "4294967296"))},
		{"node_uname_info", failed},
		kubeNodeInfo("node-a=10.0.0.1"),
	})
	wantMemory(t, usage, "node-a", 6*gib, MemoryFromNodeExporter)
	wantMemory(t, usage, "node-b", gib, MemoryFromContainersPromError)
	usage, _ = nodeUsageThroughProm(t, [][2]string{
		{"node_memory_MemTotal_bytes", vector(exporterAt("10.0.0.1:9100", "6442450944"))},
		{"kube_node_info", failed},
	})
	wantMemory(t, usage, "node-a", gib, MemoryFromContainersPromError)
}

// Several instances joined to one node: the largest figure, whatever order
// Prometheus answered in. Read many times, so a map's order would show.
func TestSeveralInstancesOfOneNodeKeepTheLargest(t *testing.T) {
	answers := [][2]string{
		{"node_memory_MemTotal_bytes", vector(
			exporterAt("10.0.0.1:9100", "4294967296"),
			exporterAt("node-a:9100", "6442450944"),
			exporterAt("node-a.example.internal:9100", "5368709120"))},
		kubeNodeInfo("node-a=10.0.0.1"),
	}
	for range 20 {
		usage, _ := nodeUsageThroughProm(t, answers)
		wantMemory(t, usage, "node-a", 6*gib, MemoryFromNodeExporter)
	}
}

// A node's name wins over another node's address, and a figure of 0 is no
// figure.
func TestANodesNameWinsOverAnAddressAndZeroIsNoFigure(t *testing.T) {
	answers := append([][2]string{
		{"node_memory_MemTotal_bytes", vector(
			exporterAt("10.0.0.2:9100", "6442450944"),
			exporterAt("10.0.0.3:9100", "0"))},
		{"kube_node_info", vector(nodeInfo("node-b", "10.0.0.2"), nodeInfo("node-c", "10.0.0.3"))},
	}, cadvisorFor("10.0.0.2", "node-b", "node-c")...)
	usage, _ := nodeUsageThroughProm(t, answers)
	wantMemory(t, usage, "10.0.0.2", 6*gib, MemoryFromNodeExporter)
	wantMemory(t, usage, "node-b", gib, MemoryFromContainers)
	wantMemory(t, usage, "node-c", gib, MemoryFromContainers)
}

// The join by a short name where one side only is a bare name, either way; an
// FQDN never joins another FQDN that shares its first label, and an address or
// a short name two nodes claim names neither, even where one of the two nodes
// has no row.
func TestAnInstanceIsANodeByItsShortNameAgainstABareName(t *testing.T) {
	answers := append([][2]string{
		{"node_memory_MemTotal_bytes", vector(
			exporterAt("node-b:9100", "4294967296"),
			exporterAt("10.0.0.3:9100", "3221225472"),
			exporterAt("web:9100", "2147483648"),
			exporterAt("node-e.zone2.example:9100", "6442450944"),
			exporterAt("10.0.0.9:9100", "5368709120"),
			exporterAt("10.0.0.7:9100", "7516192768"))},
		{"node_uname_info", vector(
			`{"metric":{"instance":"10.0.0.3:9100","nodename":"node-c.example.internal"},"value":[1755400000,"1"]}`)},
		{"kube_node_info", vector(
			nodeInfo("web.zone1.example", "10.0.0.9"),
			nodeInfo("web.zone2.example", "10.0.0.9"),
			nodeInfo("node-f", "10.0.0.7"),
			// node-g has no row (no cadvisor figure), and claims node-f's address.
			nodeInfo("node-g", "10.0.0.7"))},
	}, cadvisorFor("node-b.example.internal", "node-c", "web.zone1.example", "web.zone2.example", "node-e.zone1.example", "node-f")...)
	usage, _ := nodeUsageThroughProm(t, answers)
	// A bare instance against an FQDN node, an FQDN nodename against a bare node.
	wantMemory(t, usage, "node-b.example.internal", 4*gib, MemoryFromNodeExporter)
	wantMemory(t, usage, "node-c", 3*gib, MemoryFromNodeExporter)
	// Two FQDNs sharing `node-e`: neither joins the other.
	wantMemory(t, usage, "node-e.zone1.example", gib, MemoryFromContainers)
	// `web` is two nodes' short name, 10.0.0.9 two nodes' address.
	wantMemory(t, usage, "web.zone1.example", gib, MemoryFromContainers)
	wantMemory(t, usage, "web.zone2.example", gib, MemoryFromContainers)
	// 10.0.0.7 is node-f's and node-g's: node-g having no row does not make it
	// node-f's.
	wantMemory(t, usage, "node-f", gib, MemoryFromContainers)
}

// A short name counts every node kube_node_info reports as a claimant, a node
// with no row included (#304): an exporter calling itself `node-a` is not the
// known node-a.zone1.example when node-a.zone2.example also claims `node-a`,
// nor `node-b` the known node-b.zone1.example when a bare node-b exists.
func TestAShortNameCountsTheClaimOfANodeWithNoRow(t *testing.T) {
	uname := func(instance, nodename string) string {
		return `{"metric":{"instance":"` + instance + `","nodename":"` + nodename + `"},"value":[1755400000,"1"]}`
	}
	answers := append([][2]string{
		{"node_memory_MemTotal_bytes", vector(
			exporterAt("10.0.1.1:9100", "4294967296"),
			exporterAt("10.0.1.2:9100", "5368709120"),
			exporterAt("10.0.1.3:9100", "6442450944"))},
		{"node_uname_info", vector(
			uname("10.0.1.1:9100", "node-a"),
			uname("10.0.1.2:9100", "node-b"),
			uname("10.0.1.3:9100", "node-c"))},
		{"kube_node_info", vector(
			nodeInfo("node-a.zone1.example", "10.0.2.1"),
			// No row (no cadvisor figure) for either: both still claim.
			nodeInfo("node-a.zone2.example", "10.0.2.2"),
			nodeInfo("node-b.zone1.example", "10.0.2.3"),
			nodeInfo("node-b", "10.0.2.4"),
			nodeInfo("node-c.zone1.example", "10.0.2.5"))},
	}, cadvisorFor("node-a.zone1.example", "node-b.zone1.example", "node-c.zone1.example")...)
	usage, _ := nodeUsageThroughProm(t, answers)
	wantMemory(t, usage, "node-a.zone1.example", gib, MemoryFromContainers)
	wantMemory(t, usage, "node-b.zone1.example", gib, MemoryFromContainers)
	// The one claimant of `node-c` is joined as before.
	wantMemory(t, usage, "node-c.zone1.example", 6*gib, MemoryFromNodeExporter)
}

// The mirror case (#304): an exporter whose name is itself a node with no row
// is that node, never the known bare node sharing its short name.
func TestAnFQDNThatIsANodeWithNoRowIsNotTheBareNode(t *testing.T) {
	answers := append([][2]string{
		{"node_memory_MemTotal_bytes", vector(
			exporterAt("10.0.3.1:9100", "5368709120"),
			exporterAt("node-b.zone2.example:9100", "4294967296"),
			exporterAt("node-c.zone1.example:9100", "6442450944"))},
		{"node_uname_info", vector(
			`{"metric":{"instance":"10.0.3.1:9100","nodename":"node-a.zone2.example"},"value":[1755400000,"1"]}`)},
		{"kube_node_info", vector(
			nodeInfo("node-a", "10.0.4.1"),
			// No row (no cadvisor figure): each is its own node.
			nodeInfo("node-a.zone2.example", "10.0.4.2"),
			nodeInfo("node-b", "10.0.4.3"),
			nodeInfo("node-b.zone2.example", "10.0.4.4"),
			nodeInfo("node-c", "10.0.4.5"))},
	}, cadvisorFor("node-a", "node-b", "node-c")...)
	usage, _ := nodeUsageThroughProm(t, answers)
	// By nodename, and by the instance's host.
	wantMemory(t, usage, "node-a", gib, MemoryFromContainers)
	wantMemory(t, usage, "node-b", gib, MemoryFromContainers)
	// An FQDN that is no node still joins the bare node it names.
	wantMemory(t, usage, "node-c", 6*gib, MemoryFromNodeExporter)
}
