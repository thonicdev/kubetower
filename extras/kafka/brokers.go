package kafka

import (
	"cmp"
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
	// Unread is why the brokers did not describe it: nothing else is known then.
	Unread *problem `json:"unread,omitempty"`
	// Under counts the partitions with fewer replicas in sync than they have,
	// Offline those without a leader.
	Under   int `json:"under"`
	Offline int `json:"offline"`
	// Bytes is one copy of the topic, Disk all of them. nil when a broker that
	// holds part of it did not name every partition it should.
	Bytes    *int64    `json:"bytes"`
	Disk     *int64    `json:"disk"`
	Declared *Declared `json:"declared,omitempty"`
}

// Totals counts every topic, the internal ones included.
type Totals struct {
	// Unread is how many the brokers did not describe: Under and Offline are at
	// least what they say then.
	Unread   int `json:"unread"`
	Topics   int `json:"topics"`
	Internal int `json:"internal"`
	Under    int `json:"under"`
	Offline  int `json:"offline"`
}

// State is POST /clusters/{namespace}/{name}/brokers.
type State struct {
	Via        Via      `json:"via"`
	ClusterID  string   `json:"clusterId,omitempty"`
	Controller *int     `json:"controller"`
	Brokers    []Broker `json:"brokers"`
	// BrokersCut is whether the node pools declare more than Brokers holds.
	BrokersCut bool    `json:"brokersCut,omitempty"`
	Topics     []Topic `json:"topics"`
	// Topics is at most maxTopics of them, those with a partition in trouble
	// first; Totals counts every one.
	Totals Totals `json:"totals"`
	// Hidden is whether an ACL may keep some topics from who asked: every count
	// is then of those it was shown.
	Hidden   bool   `json:"hidden"`
	Declared Source `json:"declared"`
}

func (Kafka) brokers(h extension.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var ask askedAs
		if !asks(r, &ask) || !ask.valid() {
			answer(w, State{}, badUser())
			return
		}
		inPlace(w, r, reading, func(r *http.Request) (State, *problem) { return readState(r, h, ask.User) })
	})
}

// sizes adds up what the brokers say their replicas weigh. A size is known
// once every replica it is made of was named by the broker that holds it: a
// broker that answered and left one out did not say it is empty.
type sizes struct {
	mu sync.Mutex
	at map[string]int // a topic's place in rows
	// rows is what was said of each topic.
	rows  []weighed
	disks map[int]Disk
}

type weighed struct {
	topic topicMeta
	// one is the weight of the leaders' copies and leaders how many were
	// named, all and copies the same of every copy.
	one, all        int64
	leaders, copies int
}

func sizesOf(m metadata) *sizes {
	s := &sizes{at: make(map[string]int, len(m.topics)), rows: make([]weighed, len(m.topics)), disks: map[int]Disk{}}
	for i, t := range m.topics {
		s.at[t.name], s.rows[i].topic = i, t
	}
	return s
}

// read asks one broker, and keeps what it said only once it said it all.
func (s *sizes) read(ctx context.Context, id int, b broker) error {
	type part struct {
		row, at int
		bytes   int64
	}
	var parts []part
	disk, err := readLogDirs(ctx, b, nil, func(topic []byte, partition int, bytes int64) {
		row, ok := s.at[string(topic)]
		if !ok {
			return
		}
		at, ok := slices.BinarySearchFunc(s.rows[row].topic.partitions, partition, idOf)
		if ok {
			parts = append(parts, part{row, at, bytes})
		}
	})
	if err != nil {
		return err
	}
	// A broker names a replica once.
	slices.SortFunc(parts, func(a, b part) int { return cmp.Or(a.row-b.row, a.at-b.at) })
	parts = slices.CompactFunc(parts, func(a, b part) bool { return a.row == b.row && a.at == b.at })
	s.mu.Lock()
	defer s.mu.Unlock()
	s.disks[id] = disk
	for _, p := range parts {
		row := &s.rows[p.row]
		x := row.topic.partitions[p.at]
		if x.leader == id {
			row.one, row.leaders = row.one+p.bytes, row.leaders+1
		}
		if slices.Contains(x.replicas, int32(id)) {
			row.all, row.copies = row.all+p.bytes, row.copies+1
		}
	}
	return nil
}

func idOf(p partition, id int) int { return p.id - id }

func readState(r *http.Request, h extension.Host, as string) (State, *problem) {
	t, l, p := reach(r, h, as)
	if p != nil {
		return State{}, p
	}
	ctx := r.Context()
	var s *sizes
	var controller *int
	failed := map[int]*problem{}
	asked, sees := -1, false
	m, p := l.first(ctx, t, func(ctx context.Context, node Pod, b broker, m metadata) error {
		s, asked = sizesOf(m), node.ID
		sees = seesTopics(ctx, b, t, l)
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

	list, rest, cut := brokerList(t, m, failed)
	for id, why := range l.each(ctx, except(rest, asked), func(ctx context.Context, node Pod, b broker) error { return s.read(ctx, node.ID, b) }) {
		failed[id] = why
	}
	for i := range list {
		if disk, ok := s.disks[list[i].ID]; ok {
			list[i].Disk = &disk
		}
		list[i].Unread = failed[list[i].ID]
	}
	out := State{Via: l.via(), ClusterID: m.clusterID, Controller: living(controller, list), Brokers: list, BrokersCut: cut, Hidden: !sees}
	var declared map[string]Declared
	declared, out.Declared = readDeclared(r, h, t)
	out.Topics, out.Totals = topicRows(m, s, declared)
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
func brokerList(t target, m metadata, failed map[int]*problem) (list []Broker, nodes []Pod, cut bool) {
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
	for _, topic := range m.topics {
		for _, p := range topic.partitions {
			for _, id := range p.replicas {
				known(int(id))
			}
		}
	}
	nodes = []Pod{}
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
				if b := byID[int(id)]; b != nil {
					b.Replicas++
				}
			}
		}
	}
	// Last, for what room is left: the pools say it, and no broker does.
	for _, pool := range t.Cluster.Cluster.Pools {
		if !slices.Contains(pool.Roles, "broker") {
			continue
		}
		cut = cut || pool.cut
		for _, id := range pool.nodeIDs {
			if byID[id] == nil && len(byID) >= maxNamedBrokers {
				cut = true
				break
			}
			known(id)
		}
	}
	list = make([]Broker, 0, len(byID))
	for _, b := range byID {
		if !b.Registered {
			failed[b.ID] = problemf(http.StatusConflict, CodeNotRegistered, "Broker "+strconv.Itoa(b.ID)+" is not registered: it is stopped, or starting.", nil)
		}
		list = append(list, *b)
	}
	sort.Slice(list, func(a, b int) bool { return list[a].ID < list[b].ID })
	sort.Slice(nodes, func(a, b int) bool { return nodes[a].ID < nodes[b].ID })
	return list, nodes, cut
}

// topicRows is a row for each topic, at most maxTopics, and the count of all.
func topicRows(m metadata, s *sizes, declared map[string]Declared) ([]Topic, Totals) {
	all := make([]Topic, 0, len(m.topics))
	totals := Totals{Topics: len(m.topics)}
	for i, t := range m.topics {
		row := Topic{Name: t.name, Internal: t.internal, Partitions: len(t.partitions)}
		if t.refused != nil {
			row.Unread = problemf(http.StatusBadGateway, CodeKafkaRefused, "The brokers did not describe this topic.", t.refused)
		}
		copies, unsaid := 0, t.refused != nil
		for _, p := range t.partitions {
			row.Replicas = max(row.Replicas, len(p.replicas))
			copies += len(p.replicas)
			unsaid = unsaid || p.unsaid
			if len(p.isr) < len(p.replicas) {
				row.Under++
			}
			if p.leader < 0 {
				row.Offline++
				unsaid = true
			}
		}
		said := s.rows[i]
		if !unsaid && said.leaders == len(t.partitions) {
			row.Bytes = &said.one
		}
		if !unsaid && said.copies == copies {
			row.Disk = &said.all
		}
		if d, ok := declared[t.name]; ok {
			row.Declared = &d
		}
		if row.Unread != nil {
			totals.Unread++
		}
		if row.Internal {
			totals.Internal++
		}
		if row.Under > 0 {
			totals.Under++
		}
		if row.Offline > 0 {
			totals.Offline++
		}
		all = append(all, row)
	}
	if len(all) <= maxTopics {
		return all, totals
	}
	// What is left out is what has nothing to say.
	calm := func(t Topic) bool { return t.Unread == nil && t.Under == 0 && t.Offline == 0 }
	slices.SortStableFunc(all, func(a, b Topic) int {
		if calm(a) == calm(b) {
			return 0
		}
		if calm(b) {
			return -1
		}
		return 1
	})
	out := slices.Clone(all[:maxTopics])
	slices.SortFunc(out, func(a, b Topic) int { return cmp.Compare(a.Name, b.Name) })
	return out, totals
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
