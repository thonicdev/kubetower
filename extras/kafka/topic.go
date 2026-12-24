package kafka

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/twmb/franz-go/pkg/kmsg"

	"github.com/thonicdev/kubetower/extension"
)

// Partition is one partition of a topic. Begin, End and Bytes are nil when its
// leader did not say them.
type Partition struct {
	ID       int     `json:"id"`
	Leader   *int    `json:"leader"`
	Replicas []int32 `json:"replicas"`
	InSync   []int32 `json:"inSync"`
	// Begin is the first offset still kept, End the next one to be written.
	Begin *int64 `json:"begin"`
	End   *int64 `json:"end"`
	Bytes *int64 `json:"bytes"`
}

// Config is one setting of a topic. A sensitive one has no value.
type Config struct {
	Name  string  `json:"name"`
	Value *string `json:"value"`
	// Own is whether it is set on the topic itself.
	Own       bool   `json:"own"`
	Source    string `json:"source"`
	Sensitive bool   `json:"sensitive"`
	// Cut is whether Value is only the start of it.
	Cut bool `json:"cut,omitempty"`
}

// TopicDetail is POST /clusters/{namespace}/{name}/topic.
type TopicDetail struct {
	Via        Via         `json:"via"`
	Name       string      `json:"name"`
	Internal   bool        `json:"internal"`
	Partitions []Partition `json:"partitions"`
	// PartitionCount is every partition, Partitions at most maxPartition.
	PartitionCount int      `json:"partitionCount"`
	Config         []Config `json:"config"`
	// ConfigCount is every setting, Config at most maxConfigs.
	ConfigCount int `json:"configCount"`
	// ConfigUnread is why the configuration was not read.
	ConfigUnread *problem `json:"configUnread,omitempty"`
	// Unread is why a broker gave nothing, by its id.
	Unread map[int]*problem `json:"unread"`
}

// maxAsk bounds a request's body.
const maxAsk = 4 << 10

// topicName is what Kafka takes for a topic's name.
var topicName = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,249}$`)

func (Kafka) topic(h extension.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var ask struct {
			Topic string `json:"topic"`
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, maxAsk+1))
		if err != nil || len(raw) > maxAsk || json.Unmarshal(raw, &ask) != nil || !topicName.MatchString(ask.Topic) {
			answer(w, TopicDetail{}, problemf(http.StatusBadRequest, CodeBadRequest, "The request does not name a topic.", nil))
			return
		}
		inPlace(w, r, reading, func(r *http.Request) (TopicDetail, *problem) { return readTopic(r, h, ask.Topic) })
	})
}

func readTopic(r *http.Request, h extension.Host, name string) (TopicDetail, *problem) {
	t, p := readTarget(r, h)
	if p != nil {
		return TopicDetail{}, p
	}
	l, p := newLink(r, h, t)
	if p != nil {
		return TopicDetail{}, p
	}
	ctx := r.Context()
	out := TopicDetail{Via: l.via(), Name: name, Config: []Config{}, Unread: map[int]*problem{}}
	var found topicMeta
	var parts *partitions
	asked := -1
	m, p := l.first(ctx, t, func(ctx context.Context, node Pod, b broker, m metadata) error {
		i := slices.IndexFunc(m.topics, func(t topicMeta) bool { return t.name == name })
		if i < 0 {
			return problemf(http.StatusNotFound, CodeNoSuchTopic, "There is no topic "+name+", or you may not see it.", nil)
		}
		found = m.topics[i]
		if found.refused != nil {
			return found.refused
		}
		out.PartitionCount = len(found.partitions)
		found.partitions = found.partitions[:min(len(found.partitions), maxPartition)]
		parts, asked = newPartitions(found), node.ID
		config, err := readConfig(ctx, b, name)
		if err != nil {
			out.ConfigUnread = l.said(node.Name, err)
		} else {
			out.Config, out.ConfigCount = config[:min(len(config), maxConfigs)], len(config)
		}
		if err := parts.read(ctx, node.ID, b); err != nil {
			out.Unread[node.ID] = l.said(node.Name, err)
		}
		return nil
	})
	if p != nil {
		return TopicDetail{}, p
	}

	// Only the leaders are asked: their offsets are the partition's, and their
	// copy its size.
	leaders := map[int]bool{}
	for _, p := range found.partitions {
		if p.leader >= 0 && p.leader != asked {
			leaders[p.leader] = true
		}
	}
	nodes := []Pod{}
	for id := range leaders {
		if node, why := podFor(t, id, m.hosts[id]); why != nil {
			out.Unread[id] = why
		} else {
			nodes = append(nodes, node)
		}
	}
	sort.Slice(nodes, func(a, b int) bool { return nodes[a].ID < nodes[b].ID })
	for id, why := range l.each(ctx, nodes, func(ctx context.Context, node Pod, b broker) error { return parts.read(ctx, node.ID, b) }) {
		out.Unread[id] = why
	}
	out.Internal, out.Partitions = found.internal, parts.list
	return out, nil
}

// partitions gathers what each leader says of its partitions.
type partitions struct {
	mu    sync.Mutex
	topic topicMeta
	list  []Partition
	at    map[int]int
}

// listed is never null, as the page reads it.
func listed(ids []int32) []int32 {
	if ids == nil {
		return []int32{}
	}
	return ids
}

func newPartitions(t topicMeta) *partitions {
	p := &partitions{topic: t, list: make([]Partition, 0, len(t.partitions)), at: map[int]int{}}
	for i, x := range t.partitions {
		row := Partition{ID: x.id, Replicas: listed(x.replicas), InSync: listed(x.isr)}
		if x.leader >= 0 {
			row.Leader = &x.leader
		}
		p.at[x.id] = i
		p.list = append(p.list, row)
	}
	return p
}

func (p *partitions) read(ctx context.Context, id int, b broker) error {
	led := topicMeta{name: p.topic.name}
	mine := map[int]bool{}
	for _, x := range p.topic.partitions {
		if x.leader == id {
			led.partitions = append(led.partitions, x)
			mine[x.id] = true
		}
	}
	if len(led.partitions) == 0 {
		return nil
	}
	for _, at := range []int64{firstOffset, nextOffset} {
		offsets, err := readOffsets(ctx, b, led, at, false)
		if err != nil {
			return err
		}
		p.mu.Lock()
		for partition, offset := range offsets {
			if i, ok := p.at[partition]; ok && mine[partition] {
				if at == nextOffset {
					p.list[i].End = &offset
				} else {
					p.list[i].Begin = &offset
				}
			}
		}
		p.mu.Unlock()
	}
	sizes := map[int]int64{}
	_, err := readLogDirs(ctx, b, &led, func(topic []byte, partition int, bytes int64) {
		if mine[partition] && string(topic) == led.name {
			sizes[partition] = bytes
		}
	})
	if err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for partition, bytes := range sizes {
		p.list[p.at[partition]].Bytes = &bytes
	}
	return nil
}

// What readOffsets looks for, as Kafka numbers it. A time in milliseconds is
// the first message written since.
const (
	firstOffset = -2
	nextOffset  = -1
)

// readOffsets is one offset of each partition a broker leads. One it refuses
// is left out: unknown, never zero. With committed, an unfinished transaction is
// the end.
func readOffsets(ctx context.Context, b broker, led topicMeta, at int64, committed bool) (map[int]int64, error) {
	req := kmsg.NewPtrListOffsetsRequest()
	req.ReplicaID = -1
	if committed {
		req.IsolationLevel = 1
	}
	t := kmsg.NewListOffsetsRequestTopic()
	t.Topic = led.name
	for _, x := range led.partitions {
		p := kmsg.NewListOffsetsRequestTopicPartition()
		p.Partition = int32(x.id)
		p.Timestamp = at
		t.Partitions = append(t.Partitions, p)
	}
	req.Topics = append(req.Topics, t)
	raw, err := b.ask(ctx, req)
	if err != nil {
		return nil, err
	}
	out := map[int]int64{}
	for _, t := range raw.(*kmsg.ListOffsetsResponse).Topics {
		for _, p := range t.Partitions {
			if p.ErrorCode == 0 && (p.Offset >= 0 || at >= 0) {
				out[int(p.Partition)] = p.Offset
			}
		}
	}
	return out, nil
}

func readConfig(ctx context.Context, b broker, topic string) ([]Config, error) {
	req := kmsg.NewPtrDescribeConfigsRequest()
	res := kmsg.NewDescribeConfigsRequestResource()
	res.ResourceType, res.ResourceName = kmsg.ConfigResourceTypeTopic, topic
	req.Resources = append(req.Resources, res)
	raw, err := b.ask(ctx, req)
	if err != nil {
		return nil, err
	}
	out := []Config{}
	for _, r := range raw.(*kmsg.DescribeConfigsResponse).Resources {
		if err := refusedKafka(r.ErrorCode); err != nil {
			return nil, err
		}
		for _, c := range r.Configs {
			row := Config{Name: short(c.Name), Value: c.Value, Own: c.Source == kmsg.ConfigSourceDynamicTopicConfig,
				Source: c.Source.String(), Sensitive: c.IsSensitive}
			switch {
			case c.IsSensitive:
				row.Value = nil
			case c.Value != nil && len(*c.Value) > maxConfigValue:
				start := strings.ToValidUTF8((*c.Value)[:maxConfigValue], "")
				row.Value, row.Cut = &start, true
			}
			out = append(out, row)
		}
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Own != out[b].Own {
			return out[a].Own
		}
		return out[a].Name < out[b].Name
	})
	return out, nil
}
