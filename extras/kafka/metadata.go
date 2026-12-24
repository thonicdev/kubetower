package kafka

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/twmb/franz-go/pkg/kmsg"
)

// partition is one partition as the brokers' metadata gives it.
type partition struct {
	id, leader int
	// replicas and isr are the answer's own lists.
	replicas, isr []int32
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
	// seesGroups is whether the broker says this listener is shown every group
	// there is. False when it was not asked, or is too old to say.
	seesGroups bool
}

// short is a name as it is sent: no longer than Kafka lets a topic's be.
func short(s string) string { return upTo(249, s) }

func upTo(longest int, s string) string {
	if len(s) <= longest {
		return s
	}
	return strings.ToValidUTF8(s[:longest], "")
}

// replicaNotAvailable is no error of a partition: a replica of it is down.
const replicaNotAvailable = 9

// readMetadata asks for every topic: naming one is how a broker that creates
// topics automatically is made to create it, and placed alone does, saying not
// to. guard.go refuses the versions of the request that cannot say so.
func readMetadata(ctx context.Context, b broker) (metadata, error) {
	req := kmsg.NewPtrMetadataRequest()
	req.Topics = nil
	req.AllowAutoTopicCreation = false
	req.IncludeClusterAuthorizedOperations = b.rights
	raw, err := b.ask(ctx, req)
	if err != nil {
		return metadata{}, err
	}
	resp := raw.(*kmsg.MetadataResponse)
	if len(resp.Topics) > maxNamedTopics || len(resp.Brokers) > maxNamedBrokers {
		return metadata{}, fmt.Errorf("%w: %d topics on %d brokers", errTooLarge, len(resp.Topics), len(resp.Brokers))
	}
	m := metadata{hosts: map[int]string{}, racks: map[int]string{},
		seesGroups: b.rights && resp.AuthorizedOperations > 0 && resp.AuthorizedOperations&(1<<kmsg.ACLOperationDescribe) != 0}
	if resp.ClusterID != nil {
		m.clusterID = short(*resp.ClusterID)
	}
	for _, x := range resp.Brokers {
		m.hosts[int(x.NodeID)] = x.Host
		if x.Rack != nil {
			m.racks[int(x.NodeID)] = short(*x.Rack)
		}
	}
	holders := map[int32]bool{}
	for _, t := range resp.Topics {
		if t.Topic == nil {
			continue
		}
		if !topicName.MatchString(*t.Topic) {
			return metadata{}, fmt.Errorf("%w: a topic's name of %d bytes", errNotKafka, len(*t.Topic))
		}
		topic := topicMeta{name: *t.Topic, internal: t.IsInternal || strings.HasPrefix(*t.Topic, "__"),
			refused: refusedKafka(t.ErrorCode), partitions: make([]partition, 0, len(t.Partitions))}
		if topic.refused == nil && len(t.Partitions) == 0 {
			topic.refused = errors.New("the broker gave it no partition")
		}
		for _, p := range t.Partitions {
			if len(p.Replicas) > maxNamedBrokers || len(p.ISR) > maxNamedBrokers {
				return metadata{}, fmt.Errorf("%w: a partition on more than %d brokers", errTooLarge, maxNamedBrokers)
			}
			for _, id := range p.Replicas {
				holders[id] = true
			}
			if len(holders) > maxNamedBrokers {
				return metadata{}, fmt.Errorf("%w: replicas on more than %d brokers", errTooLarge, maxNamedBrokers)
			}
			topic.partitions = append(topic.partitions, partition{id: int(p.Partition), leader: int(p.Leader),
				replicas: p.Replicas, isr: p.ISR, unsaid: p.ErrorCode != 0 && p.ErrorCode != replicaNotAvailable})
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
// without it would read as a smaller topic. So what each was given counts for
// nothing when this fails.
func readLogDirs(ctx context.Context, b broker, only *topicMeta, each func(topic []byte, partition int, bytes int64)) (Disk, error) {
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
	raw, err := b.ask(ctx, logDirsRequest{req, each})
	if err != nil {
		return Disk{}, err
	}
	said := raw.(*logDirs)
	if err := refusedKafka(said.ErrorCode); err != nil {
		return Disk{}, err
	}
	if said.dirs == 0 {
		// What an old broker answers instead of an authorization error.
		return Disk{}, errors.New("the broker named no log directory")
	}
	return said.disk, said.refused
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
