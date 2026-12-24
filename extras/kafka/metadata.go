package kafka

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/twmb/franz-go/pkg/kmsg"
)

// partition is one partition as the brokers' metadata gives it.
type partition struct {
	id, leader    int
	replicas, isr []int
	// unsaid is whether the broker gave it with an error.
	unsaid bool
}

// topicMeta is one topic of the metadata.
type topicMeta struct {
	name     string
	internal bool
	// refused is the error the broker gave in place of its partitions.
	refused    error
	partitions []partition
}

// metadata is a cluster as one of its brokers describes it.
type metadata struct {
	clusterID string
	// hosts are the registered brokers, by id, with the address each one
	// advertises: compared, never dialed.
	hosts  map[int]string
	racks  map[int]string
	topics []topicMeta
}

func ints(in []int32) []int {
	out := make([]int, len(in))
	for i, v := range in {
		out[i] = int(v)
	}
	return out
}

// replicaNotAvailable is no error of a partition: a replica of it is down.
const replicaNotAvailable = 9

// readMetadata always asks for every topic: naming one is how a broker that
// creates topics automatically is made to create it. guard.go refuses the
// versions of the request that cannot say not to.
func readMetadata(ctx context.Context, b broker) (metadata, error) {
	req := kmsg.NewPtrMetadataRequest()
	req.Topics = nil
	req.AllowAutoTopicCreation = false
	raw, err := b.ask(ctx, req)
	if err != nil {
		return metadata{}, err
	}
	resp := raw.(*kmsg.MetadataResponse)
	if len(resp.Topics) > maxNamedTopics || len(resp.Brokers) > maxNamedBrokers {
		return metadata{}, fmt.Errorf("%w: %d topics on %d brokers", errTooLarge, len(resp.Topics), len(resp.Brokers))
	}
	m := metadata{hosts: map[int]string{}, racks: map[int]string{}}
	if resp.ClusterID != nil {
		m.clusterID = *resp.ClusterID
	}
	for _, x := range resp.Brokers {
		m.hosts[int(x.NodeID)] = x.Host
		if x.Rack != nil {
			m.racks[int(x.NodeID)] = *x.Rack
		}
	}
	holders := map[int32]bool{}
	for _, t := range resp.Topics {
		if t.Topic == nil {
			continue
		}
		topic := topicMeta{name: *t.Topic, internal: t.IsInternal || strings.HasPrefix(*t.Topic, "__"),
			refused: refusedKafka(t.ErrorCode)}
		for _, p := range t.Partitions {
			for _, id := range p.Replicas {
				holders[id] = true
			}
			if len(holders) > maxNamedBrokers {
				return metadata{}, fmt.Errorf("%w: replicas on more than %d brokers", errTooLarge, maxNamedBrokers)
			}
			topic.partitions = append(topic.partitions, partition{id: int(p.Partition), leader: int(p.Leader),
				replicas: ints(p.Replicas), isr: ints(p.ISR), unsaid: p.ErrorCode != 0 && p.ErrorCode != replicaNotAvailable})
		}
		sort.Slice(topic.partitions, func(a, b int) bool { return topic.partitions[a].id < topic.partitions[b].id })
		m.topics = append(m.topics, topic)
	}
	sort.Slice(m.topics, func(a, b int) bool { return m.topics[a].name < m.topics[b].name })
	return m, nil
}

// readQuorumLeader is the node id of the active controller. A broker's
// metadata names one of the brokers at random there, so the quorum is asked;
// nil when it could not be told.
func readQuorumLeader(ctx context.Context, b broker) *int {
	ctx, cancel := context.WithTimeout(ctx, quorumBudget)
	defer cancel()
	req := kmsg.NewPtrDescribeQuorumRequest()
	topic := kmsg.NewDescribeQuorumRequestTopic()
	topic.Topic = "__cluster_metadata"
	topic.Partitions = []kmsg.DescribeQuorumRequestTopicPartition{kmsg.NewDescribeQuorumRequestTopicPartition()}
	req.Topics = append(req.Topics, topic)
	raw, err := b.ask(ctx, req)
	if err != nil {
		return nil
	}
	resp := raw.(*kmsg.DescribeQuorumResponse)
	if resp.ErrorCode != 0 || len(resp.Topics) != 1 || len(resp.Topics[0].Partitions) != 1 {
		return nil
	}
	if p := resp.Topics[0].Partitions[0]; p.ErrorCode == 0 && p.LeaderID >= 0 {
		id := int(p.LeaderID)
		return &id
	}
	return nil
}

// Disk is what a broker's log directories hold. Total and Usable are nil on a
// broker too old to say them.
type Disk struct {
	Used   int64  `json:"used"`
	Total  *int64 `json:"total"`
	Usable *int64 `json:"usable"`
}

// readLogDirs asks one broker for the size of its replicas: every topic's, or
// only's. A directory it could not read makes the whole answer unknown: a sum
// without it would read as a smaller topic.
func readLogDirs(ctx context.Context, b broker, only *topicMeta, each func(topic string, partition int, bytes int64)) (Disk, error) {
	req := kmsg.NewPtrDescribeLogDirsRequest()
	req.Topics = nil
	if only != nil {
		t := kmsg.NewDescribeLogDirsRequestTopic()
		t.Topic = only.name
		for _, p := range only.partitions {
			t.Partitions = append(t.Partitions, int32(p.id))
		}
		req.Topics = append(req.Topics, t)
	}
	raw, err := b.ask(ctx, req)
	if err != nil {
		return Disk{}, err
	}
	resp := raw.(*kmsg.DescribeLogDirsResponse)
	if err := refusedKafka(resp.ErrorCode); err != nil {
		return Disk{}, err
	}
	if len(resp.Dirs) == 0 {
		// What an old broker answers instead of an authorization error.
		return Disk{}, errors.New("the broker named no log directory")
	}
	for _, d := range resp.Dirs {
		if err := refusedKafka(d.ErrorCode); err != nil {
			return Disk{}, err
		}
	}
	disk, total, usable, sized := Disk{}, int64(0), int64(0), true
	for _, d := range resp.Dirs {
		sized = sized && d.TotalBytes >= 0 && d.UsableBytes >= 0
		total, usable = total+d.TotalBytes, usable+d.UsableBytes
		for _, t := range d.Topics {
			for _, p := range t.Partitions {
				disk.Used += p.Size
				if !p.IsFuture {
					each(t.Topic, int(p.Partition), p.Size)
				}
			}
		}
	}
	if sized {
		disk.Total, disk.Usable = &total, &usable
	}
	return disk, nil
}

// podFor is the node a registered broker runs in: the broker pod that carries
// its id. A broker whose advertised in-cluster name is another pod's is not
// matched, so nothing is asked in its place.
func podFor(t target, id int, host string) (Pod, *problem) {
	first, rest, _ := strings.Cut(host, ".")
	service := t.Cluster.Cluster.Name + "-kafka-brokers."
	for _, n := range t.Nodes {
		if n.ID != id || !n.Broker {
			continue
		}
		if strings.HasPrefix(rest, service) && first != n.Name {
			continue
		}
		return n, nil
	}
	return Pod{}, problemf(http.StatusNotFound, CodeNoBroker, "No broker pod you may read carries this broker's id.", nil)
}

// first is the metadata from the first broker that answers, and then's reads
// of that same broker while its tunnel is open. Three are tried.
func (l *link) first(ctx context.Context, t target, then func(context.Context, Pod, broker, metadata) error) (metadata, *problem) {
	nodes := brokerNodes(t)
	if len(nodes) == 0 {
		return metadata{}, problemf(http.StatusConflict, CodeNoBroker, "No broker pod of this Kafka cluster is running, or you may read none.", nil)
	}
	var last *problem
	for _, node := range nodes[:min(3, len(nodes))] {
		var m metadata
		read := false
		err := l.with(ctx, node.Name, func(ctx context.Context, b broker) error {
			var err error
			if m, err = readMetadata(ctx, b); err != nil {
				return err
			}
			if err := l.keep(ctx, b.in.weight()); err != nil {
				return err
			}
			read = true
			return then(ctx, node, b, m)
		})
		var p *problem
		if err != nil {
			p = l.said(node.Name, err)
		}
		// A problem then hands up is the request's own answer (no such topic).
		if read {
			return m, p
		}
		last = p
		if slices.Contains([]string{CodeReadOnly, CodeUnknownCluster}, p.Code) {
			break
		}
	}
	return metadata{}, last
}
