package kafka

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// Health is what the operator says of a Kafka cluster.
type Health string

const (
	HealthReady    Health = "ready"
	HealthNotReady Health = "notReady"
	// HealthPaused: its reconciliation is paused, so its status is of before.
	HealthPaused Health = "paused"
	// HealthUnknown: the operator has written no condition yet.
	HealthUnknown Health = "unknown"
)

// Listener is one of the cluster's listeners, as its spec declares it.
type Listener struct {
	Name string `json:"name"`
	Port int    `json:"port"`
	Type string `json:"type"`
	TLS  bool   `json:"tls"`
	// Auth is the authentication it asks for, empty for none.
	Auth string `json:"auth,omitempty"`
	// Refused is why no credentials are sent to it (refusedFor).
	Refused string `json:"refused,omitempty"`
	// authorities are the certificates its status publishes to check it with.
	authorities []string
}

// Pool is one KafkaNodePool.
type Pool struct {
	Name     string   `json:"name"`
	Roles    []string `json:"roles"`
	Replicas int      `json:"replicas"`
	// nodeIDs are its nodes, at most maxNamedBrokers of them; cut is whether
	// it has more.
	nodeIDs []int
	cut     bool
}

// Summary is one Kafka cluster, from the operator's resources alone.
type Summary struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Health    Health `json:"health"`
	// Reason is the operator's, for a cluster that is not ready.
	Reason string `json:"reason,omitempty"`
	// Warnings are the operator's Warning conditions.
	Warnings  []string   `json:"warnings"`
	Version   string     `json:"version,omitempty"`
	Listeners []Listener `json:"listeners"`
	Pools     []Pool     `json:"pools"`
	// Brokers and Controllers count the declared nodes of each role; nil when
	// the node pools could not be read.
	Brokers     *int `json:"brokers"`
	Controllers *int `json:"controllers"`
	// Cut names the lists above that hold only their first entries.
	Cut []string `json:"cut,omitempty"`
}

func key(namespace, name string) string { return namespace + "/" + name }

func str(o map[string]any, path ...string) string {
	s, _, _ := unstructured.NestedString(o, path...)
	return s
}

// number reads an integer a JSON decoder may have made an int64 or a float64.
func number(v any) int {
	switch n := v.(type) {
	case int64:
		return int(n)
	case float64:
		return int(n)
	}
	return 0
}

func objects(o map[string]any, path ...string) []map[string]any {
	raw, _, _ := unstructured.NestedFieldNoCopy(o, path...)
	list, _ := raw.([]any)
	out := make([]map[string]any, 0, len(list))
	for _, v := range list {
		if m, ok := v.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func summarise(o *unstructured.Unstructured, pools []Pool, poolsRead bool) Summary {
	s := Summary{Namespace: o.GetNamespace(), Name: o.GetName(), Health: HealthUnknown,
		Warnings: []string{}, Pools: pools, Version: str(o.Object, "status", "kafkaVersion")}
	s.Listeners, s.Cut = listenersOf(o.Object)
	if s.Version == "" {
		s.Version = str(o.Object, "spec", "kafka", "version")
	}
	s.Version = short(s.Version)
	if s.Pools == nil {
		s.Pools = []Pool{}
	}
	paused, warnings := false, 0
	for _, c := range objects(o.Object, "status", "conditions") {
		on, message := str(c, "status") == "True", upTo(maxMessage, str(c, "message"))
		switch {
		case !on:
		case str(c, "type") == "Ready":
			s.Health = HealthReady
		case str(c, "type") == "NotReady":
			s.Health, s.Reason = HealthNotReady, message
		case str(c, "type") == "ReconciliationPaused":
			paused = true
		case str(c, "type") == "Warning" && message != "":
			if warnings++; warnings <= maxWarnings {
				s.Warnings = append(s.Warnings, message)
			}
		}
	}
	if warnings > maxWarnings {
		s.Cut = append(s.Cut, "warnings")
	}
	if paused {
		s.Health = HealthPaused
	}
	if poolsRead {
		brokers, controllers := 0, 0
		for _, p := range pools {
			if slices.Contains(p.Roles, "broker") {
				brokers += p.Replicas
			}
			if slices.Contains(p.Roles, "controller") {
				controllers += p.Replicas
			}
		}
		s.Brokers, s.Controllers = &brokers, &controllers
	}
	return s
}

// listenersOf is the listeners of a Kafka, and which lists of them were cut.
func listenersOf(o map[string]any) (out []Listener, cut []string) {
	published := map[string][]string{}
	many := false
	for _, l := range first(maxListeners, objects(o, "status", "listeners")) {
		certs, _, _ := unstructured.NestedStringSlice(l, "certificates")
		published[str(l, "name")] = first(maxCertificates, certs)
		many = many || len(certs) > maxCertificates
	}
	declared := objects(o, "spec", "kafka", "listeners")
	if len(declared) > maxListeners {
		cut = append(cut, "listeners")
	}
	if many {
		cut = append(cut, "certificates")
	}
	out = []Listener{}
	for _, l := range first(maxListeners, declared) {
		tls, _ := l["tls"].(bool)
		name := str(l, "name")
		x := Listener{Name: short(name), Port: number(l["port"]), Type: short(str(l, "type")), TLS: tls,
			Auth: short(str(l, "authentication", "type")), authorities: published[name]}
		x.Refused = refusedFor(x)
		out = append(out, x)
	}
	return out, cut
}

func first[T any](n int, list []T) []T { return list[:min(n, len(list))] }

func poolOf(o *unstructured.Unstructured) Pool {
	roles, _, _ := unstructured.NestedStringSlice(o.Object, "spec", "roles")
	raw, _, _ := unstructured.NestedFieldNoCopy(o.Object, "spec", "replicas")
	p := Pool{Name: o.GetName(), Roles: []string{}, Replicas: number(raw)}
	for _, role := range []string{"controller", "broker"} {
		if slices.Contains(roles, role) {
			p.Roles = append(p.Roles, role)
		}
	}
	raw, _, _ = unstructured.NestedFieldNoCopy(o.Object, "status", "nodeIds")
	ids, _ := raw.([]any)
	p.cut = len(ids) > maxNamedBrokers
	for _, id := range first(maxNamedBrokers, ids) {
		p.nodeIDs = append(p.nodeIDs, number(id))
	}
	sort.Ints(p.nodeIDs)
	return p
}

// Pod is one node of a Kafka cluster, broker or controller.
type Pod struct {
	Name string `json:"name"`
	// ID is its Kafka node id, which Strimzi ends the pod's name with.
	ID         int    `json:"id"`
	Pool       string `json:"pool"`
	Broker     bool   `json:"broker"`
	Controller bool   `json:"controller"`
	Ready      bool   `json:"ready"`
	Node       string `json:"node,omitempty"`
}

// podOf reads a pod Strimzi made for cluster; ok is false for any other. Its
// name is <cluster>-<pool>-<node id>: a pod that only carries the labels is
// not taken for a broker.
func podOf(o *unstructured.Unstructured, cluster string) (Pod, bool) {
	labels := o.GetLabels()
	pool := labels[labelPool]
	digits, named := strings.CutPrefix(o.GetName(), cluster+"-"+pool+"-")
	id, err := strconv.ParseUint(digits, 10, 31)
	if labels[labelCluster] != cluster || pool == "" || !named || err != nil {
		return Pod{}, false
	}
	p := Pod{Name: o.GetName(), ID: int(id), Pool: pool, Broker: labels[labelBroker] == "true",
		Controller: labels[labelController] == "true", Node: str(o.Object, "spec", "nodeName")}
	for _, c := range objects(o.Object, "status", "conditions") {
		if str(c, "type") == "Ready" {
			p.Ready = str(c, "status") == "True"
		}
	}
	return p, true
}
