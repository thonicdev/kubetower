package kafka

import (
	"context"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"sync"

	"github.com/thonicdev/kubetower/extension"
)

// Broker is one broker, as the pods and the brokers themselves say.
type Broker struct {
	ID    int    `json:"id"`
	Pod   string `json:"pod,omitempty"`
	Rack  string `json:"rack,omitempty"`
	Ready bool   `json:"ready"`
	// Registered is whether the cluster counts it among its brokers.
	Registered bool `json:"registered"`
	Leaders    int  `json:"leaders"`
	Replicas   int  `json:"replicas"`
	// Disk is nil when the broker did not say; Unread is then why.
	Disk   *Disk    `json:"disk"`
	Unread *problem `json:"unread,omitempty"`
}

// Declared is the KafkaTopic that declares a topic.
type Declared struct {
	Name  string `json:"name"`
	Ready bool   `json:"ready"`
}

// Topic is one row of the topics.
type Topic struct {
	Name       string `json:"name"`
	Internal   bool   `json:"internal"`
	Partitions int    `json:"partitions"`
	Replicas   int    `json:"replicas"`
	// Under counts the partitions with a replica out of sync, Offline those
	// without a leader.
	Under   int `json:"under"`
	Offline int `json:"offline"`
	// Bytes is one copy of the topic, Disk all of them. nil when a broker that
	// holds part of it did not say.
	Bytes    *int64    `json:"bytes"`
	Disk     *int64    `json:"disk"`
	Declared *Declared `json:"declared,omitempty"`
}

// State is POST /clusters/{namespace}/{name}/brokers.
type State struct {
	Via        Via      `json:"via"`
	ClusterID  string   `json:"clusterId,omitempty"`
	Controller *int     `json:"controller"`
	Brokers    []Broker `json:"brokers"`
	Topics     []Topic  `json:"topics"`
	// TopicCount is every topic, Topics at most maxTopics of them.
	TopicCount int    `json:"topicCount"`
	Declared   Source `json:"declared"`
}

func (Kafka) brokers(h extension.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		out, p := readState(r, h)
		answer(w, out, p)
	})
}

// sizes adds up what the brokers say their replicas weigh.
type sizes struct {
	mu sync.Mutex
	// leaders is the leader of each partition, by topic.
	leaders map[string]map[int]int
	one     map[string]int64
	all     map[string]int64
	disks   map[int]Disk
}

func sizesOf(m metadata) *sizes {
	s := &sizes{leaders: map[string]map[int]int{}, one: map[string]int64{}, all: map[string]int64{}, disks: map[int]Disk{}}
	for _, t := range m.topics {
		s.leaders[t.name] = map[int]int{}
		for _, p := range t.partitions {
			s.leaders[t.name][p.id] = p.leader
		}
	}
	return s
}

// read asks one broker, and keeps what it said only once it said it all.
func (s *sizes) read(ctx context.Context, id int, b broker) error {
	type part struct {
		topic string
		id    int
		bytes int64
	}
	var parts []part
	disk, err := readLogDirs(ctx, b, nil, func(topic string, partition int, bytes int64) {
		parts = append(parts, part{topic, partition, bytes})
	})
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.disks[id] = disk
	for _, p := range parts {
		s.all[p.topic] += p.bytes
		if leader, ok := s.leaders[p.topic][p.id]; ok && leader == id {
			s.one[p.topic] += p.bytes
		}
	}
	return nil
}

func readState(r *http.Request, h extension.Host) (State, *problem) {
	t, p := readTarget(r, h)
	if p != nil {
		return State{}, p
	}
	l, p := newLink(r, h, t)
	if p != nil {
		return State{}, p
	}
	ctx, cancel := context.WithTimeout(r.Context(), requestBudget)
	defer cancel()

	var s *sizes
	var controller *int
	failed := map[int]*problem{}
	asked := -1
	m, p := l.first(ctx, t, func(ctx context.Context, node Pod, b broker, m metadata) error {
		s, asked = sizesOf(m), node.ID
		if err := s.read(ctx, node.ID, b); err != nil {
			failed[node.ID] = l.said(node.Name, err)
			return nil
		}
		// Last on the connection: a broker passes this question on to the
		// controller, and while that one is down the answer does not come. The
		// broker itself must not be taken for silent.
		controller = readQuorumLeader(ctx, b)
		return nil
	})
	if p != nil {
		return State{}, p
	}

	list, rest := brokerList(t, m, failed)
	for id, why := range l.each(ctx, except(rest, asked), func(ctx context.Context, node Pod, b broker) error { return s.read(ctx, node.ID, b) }) {
		failed[id] = why
	}
	for i := range list {
		if disk, ok := s.disks[list[i].ID]; ok {
			list[i].Disk = &disk
		}
		list[i].Unread = failed[list[i].ID]
	}
	out := State{Via: l.via(), ClusterID: m.clusterID, Controller: living(controller, list), Brokers: list, TopicCount: len(m.topics)}
	var declared map[string]Declared
	declared, out.Declared = readDeclared(r, h, t)
	out.Topics = topicRows(m, s, declared)
	return out, nil
}

// living drops a controller that is a broker the cluster has lost: until
// another is elected the quorum still names it. One that is no broker at all is
// a node of its own, and stays.
func living(controller *int, list []Broker) *int {
	if controller != nil && slices.ContainsFunc(list, func(b Broker) bool { return b.ID == *controller && !b.Registered }) {
		return nil
	}
	return controller
}

func except(nodes []Pod, id int) []Pod {
	out := []Pod{}
	for _, n := range nodes {
		if n.ID != id {
			out = append(out, n)
		}
	}
	return out
}

// brokerList is every broker the cluster registers, a pod stands for, a node
// pool declares or a partition is kept on, and the nodes to ask. A broker whose
// pod is gone is in neither of the first two: it is the one a person looks for.
// Why one cannot be asked goes to failed.
func brokerList(t target, m metadata, failed map[int]*problem) ([]Broker, []Pod) {
	byID := map[int]*Broker{}
	for _, n := range t.Nodes {
		if n.Broker {
			byID[n.ID] = &Broker{ID: n.ID, Pod: n.Name, Ready: n.Ready}
		}
	}
	known := func(id int) {
		if byID[id] == nil {
			byID[id] = &Broker{ID: id}
		}
	}
	for _, pool := range t.Cluster.Cluster.Pools {
		if slices.Contains(pool.Roles, "broker") {
			for _, id := range pool.NodeIDs {
				known(id)
			}
		}
	}
	for _, topic := range m.topics {
		for _, p := range topic.partitions {
			for _, id := range p.replicas {
				known(id)
			}
		}
	}
	nodes := []Pod{}
	for id, host := range m.hosts {
		known(id)
		byID[id].Registered, byID[id].Rack = true, m.racks[id]
		if node, why := podFor(t, id, host); why != nil {
			failed[id] = why
		} else {
			nodes = append(nodes, node)
		}
	}
	for _, topic := range m.topics {
		for _, p := range topic.partitions {
			if b := byID[p.leader]; b != nil {
				b.Leaders++
			}
			for _, id := range p.replicas {
				if b := byID[id]; b != nil {
					b.Replicas++
				}
			}
		}
	}
	out := make([]Broker, 0, len(byID))
	for _, b := range byID {
		if !b.Registered {
			failed[b.ID] = problemf(http.StatusConflict, CodeNotRegistered, "Broker "+strconv.Itoa(b.ID)+" is not registered: it is stopped, or starting.", nil)
		}
		out = append(out, *b)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].ID < out[b].ID })
	sort.Slice(nodes, func(a, b int) bool { return nodes[a].ID < nodes[b].ID })
	return out, nodes
}

func topicRows(m metadata, s *sizes, declared map[string]Declared) []Topic {
	out := make([]Topic, 0, min(len(m.topics), maxTopics))
	for _, t := range m.topics[:min(len(m.topics), maxTopics)] {
		row := Topic{Name: t.name, Internal: t.internal, Partitions: len(t.partitions)}
		// One copy is known once every leader spoke, all of them once every
		// broker that holds one did.
		led, whole := true, true
		for _, p := range t.partitions {
			row.Replicas = max(row.Replicas, len(p.replicas))
			if len(p.isr) < len(p.replicas) {
				row.Under++
			}
			if p.leader < 0 {
				row.Offline++
				led, whole = false, false
			}
			_, said := s.disks[p.leader]
			led = led && said
			for _, id := range p.replicas {
				_, said := s.disks[id]
				whole = whole && said
			}
		}
		if led {
			one := s.one[t.name]
			row.Bytes = &one
		}
		if whole {
			all := s.all[t.name]
			row.Disk = &all
		}
		if d, ok := declared[t.name]; ok {
			row.Declared = &d
		}
		out = append(out, row)
	}
	return out
}

// readDeclared is the KafkaTopic of each topic that has one.
func readDeclared(r *http.Request, h extension.Host, t target) (map[string]Declared, Source) {
	c := t.Cluster.Cluster
	page, source := listKind(r, h, r.PathValue("cluster"), t.registry, TopicKind,
		extension.ListQuery{Namespace: c.Namespace, LabelSelector: labelCluster + "=" + c.Name, Limit: maxDeclared})
	out := map[string]Declared{}
	for i := range page.Items {
		o := &page.Items[i]
		// The topic's name is the resource's, unless it is one Kubernetes
		// does not take.
		name := str(o.Object, "spec", "topicName")
		if name == "" {
			name = o.GetName()
		}
		d := Declared{Name: o.GetName()}
		for _, c := range objects(o.Object, "status", "conditions") {
			if str(c, "type") == "Ready" {
				d.Ready = str(c, "status") == "True"
			}
		}
		out[name] = d
	}
	return out, source
}
