package kafka

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func many(n int, one func(i int) any) []any {
	out := make([]any, n)
	for i := range out {
		out[i] = one(i)
	}
	return out
}

// Whoever writes a node pool's status chooses how many nodes it names. Each
// broker of the answer has a message, so they are counted first.
func TestTheNodesOfAPoolAreBounded(t *testing.T) {
	g := openRig(t, 3)
	pool := g.host.objects["kafkanodepools"][0]
	pool["status"] = map[string]any{"nodeIds": many(maxNamedBrokers, func(i int) any { return int64(i) })}
	if s := readBrokers(t, g.host); s.BrokersCut || len(s.Brokers) != maxNamedBrokers {
		t.Errorf("%d brokers, cut %v", len(s.Brokers), s.BrokersCut)
	}
	pool["status"] = map[string]any{"nodeIds": many(maxNamedBrokers+1, func(i int) any { return int64(i) })}
	if s := readBrokers(t, g.host); !s.BrokersCut || len(s.Brokers) != maxNamedBrokers {
		t.Errorf("one node more: %d brokers, cut %v", len(s.Brokers), s.BrokersCut)
	}
	// Ids of brokers that are not there come first: the three that are stay.
	pool["status"] = map[string]any{"nodeIds": many(170_000, func(i int) any { return int64(9_000_000 + i) })}
	for i := range 4 {
		more := map[string]any{"spec": pool["spec"], "status": pool["status"], "metadata": map[string]any{
			"namespace": "shop", "name": fmt.Sprint("more", i), "labels": map[string]any{labelCluster: "demo"}}}
		g.host.objects["kafkanodepools"] = append(g.host.objects["kafkanodepools"], more)
	}
	var s State
	_, allocated := heapDuring(func() { s = readBrokers(t, g.host) })
	if !s.BrokersCut || len(s.Brokers) != maxNamedBrokers || !slices.Equal(ids(s.Brokers)[:3], []int{0, 1, 2}) || s.Brokers[0].Unread != nil {
		t.Errorf("%d brokers, cut %v, the first %+v", len(s.Brokers), s.BrokersCut, s.Brokers[0])
	}
	if allocated > 32<<20 {
		t.Errorf("%d MiB were allocated", allocated>>20)
	}
}

// The lists of a Kafka are its writer's too. What is left out is said.
func TestTheListsOfAKafkaAreBounded(t *testing.T) {
	long := strings.Repeat("x", 5000)
	doc := func(listeners, certificates, warnings int) *fakeHost {
		h := strimzi(1, []string{""})
		h.objects["kafkas"][0] = kafkaDoc("shop", "demo",
			many(listeners, func(i int) any { return listener(fmt.Sprint("l", i, long), 9092, true, long) }),
			map[string]any{"kafkaVersion": long,
				"listeners": []any{map[string]any{"name": "l0" + long, "certificates": many(certificates, func(int) any { return "x" })}},
				"conditions": many(warnings, func(int) any {
					return map[string]any{"type": "Warning", "status": "True", "message": long}
				})})
		h.objects["kafkanodepools"][0]["spec"] = map[string]any{"roles": many(10_000, func(int) any { return "broker" })}
		return h
	}
	read := func(h *fakeHost) Summary {
		return decode[Cluster](t, serve(h, http.MethodGet, demo, "")).Cluster
	}
	if s := read(doc(maxListeners, maxCertificates, maxWarnings)); len(s.Cut) != 0 || len(s.Listeners) != maxListeners || len(s.Warnings) != maxWarnings {
		t.Errorf("%d listeners, %d warnings, cut %v", len(s.Listeners), len(s.Warnings), s.Cut)
	}
	h := doc(maxListeners+1, maxCertificates+1, maxWarnings+1)
	s := read(h)
	if !slices.Equal(s.Cut, []string{"listeners", "certificates", "warnings"}) || len(s.Listeners) != maxListeners || len(s.Warnings) != maxWarnings {
		t.Errorf("%d listeners, %d warnings, cut %v", len(s.Listeners), len(s.Warnings), s.Cut)
	}
	if read, _ := listenersOf(h.objects["kafkas"][0]); len(read[0].authorities) != maxCertificates {
		t.Errorf("%d certificates", len(read[0].authorities))
	}
	l := s.Listeners[0]
	if len(s.Version) != 249 || len(l.Name) != 249 || len(l.Auth) != 249 || len(s.Warnings[0]) != maxMessage {
		t.Errorf("lengths: version %d, name %d, auth %d, warning %d", len(s.Version), len(l.Name), len(l.Auth), len(s.Warnings[0]))
	}
	if !slices.Equal(s.Pools[0].Roles, []string{"broker"}) {
		t.Errorf("%d roles", len(s.Pools[0].Roles))
	}
}

// Every cluster of the list has its share of the answer, so that one cannot
// keep the others from being sent.
func TestTheListOfClustersIsBounded(t *testing.T) {
	odd := strings.Repeat("\x01", 5000) // six bytes each once sent
	full := func(n int) map[string]any {
		return kafkaDoc("shop", "full", many(n, func(int) any { return listener(odd, 1, true, odd) }), map[string]any{"kafkaVersion": odd,
			"conditions": append(many(n, func(int) any { return map[string]any{"type": "Warning", "status": "True", "message": odd} }),
				map[string]any{"type": "NotReady", "status": "True", "message": odd})})
	}
	h := strimzi(1, []string{""})
	for range maxClusters - 1 {
		h.objects["kafkas"] = append(h.objects["kafkas"], full(100))
	}
	var o Overview
	_, allocated := heapDuring(func() { o = decode[Overview](t, serve(h, http.MethodGet, "/", "")) })
	if len(o.Clusters) != maxClusters {
		t.Fatalf("%d clusters", len(o.Clusters))
	}
	if c := o.Clusters[0]; c.Name != "full" || len(c.Reason) != maxMessage || len(c.Listeners)+len(c.Warnings)+len(c.Pools) != 0 || len(c.Cut) != 3 {
		t.Errorf("%d listeners, %d warnings, cut %v", len(c.Listeners), len(c.Warnings), c.Cut)
	}
	if c := o.Clusters[maxClusters-1]; c.Name != "demo" || len(c.Listeners) != 1 || len(c.Pools) != 1 || len(c.Cut) != 0 {
		t.Errorf("the sound one: %+v", c)
	}
	if allocated > 400<<20 {
		t.Errorf("%d MiB were allocated", allocated>>20)
	}
	t.Logf("%d MiB allocated", allocated>>20)
}
