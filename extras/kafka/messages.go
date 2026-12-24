package kafka

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"unicode/utf8"

	"github.com/thonicdev/kubetower/extension"
)

const (
	// pageMessages is how many messages one answer holds.
	pageMessages = 100
	// What is sent of a message. Its whole size is said beside.
	maxKey    = 4 << 10
	maxValue  = 32 << 10
	maxHeader = 1 << 10
	// maxMessagesAsk bounds the body: it can hold an offset for each partition.
	maxMessagesAsk = 512 << 10
	// maxSearch is in characters, as the page's own limit is.
	maxSearch = 200
)

// Header is one header of a message.
type Header struct {
	Key     []byte `json:"key"`
	KeySize int    `json:"keySize"`
	Value   []byte `json:"value"`
	// Size is the value's whole size, KeySize the key's.
	Size int `json:"size"`
}

// Message is one message. Its bytes travel as base64, null where the message
// has none: a null Value is a deletion.
type Message struct {
	Partition int    `json:"partition"`
	Offset    int64  `json:"offset"`
	Timestamp int64  `json:"timestamp"`
	Key       []byte `json:"key"`
	KeySize   int    `json:"keySize"`
	Value     []byte `json:"value"`
	ValueSize int    `json:"valueSize"`
	// Headers are the first ones, MoreHeaders how many follow.
	Headers     []Header `json:"headers"`
	MoreHeaders int      `json:"moreHeaders"`
}

// What stopped a read before its end (Messages.Stopped).
const (
	stoppedBytes    = "bytes"
	stoppedMessages = "messages"
	stoppedTime     = "time"
	// stoppedSize is an answer that holds all it may, short of a page.
	stoppedSize = "size"
)

// Skipped is a batch too large to open: its first and last offsets.
type Skipped struct {
	Partition int   `json:"partition"`
	First     int64 `json:"first"`
	Last      int64 `json:"last"`
}

// Place is where to go on in one partition. At is notStarted for one that was
// not reached.
type Place struct {
	Partition int   `json:"partition"`
	At        int64 `json:"at"`
}

// Messages is POST /clusters/{namespace}/{name}/messages.
type Messages struct {
	Via      Via       `json:"via"`
	Topic    string    `json:"topic"`
	Messages []Message `json:"messages"`
	// Looked is how many messages were read to find these.
	Looked int64 `json:"looked"`
	// Stopped is the ceiling that ended the read, empty when none did.
	Stopped string `json:"stopped"`
	// Next is where to go on, and in which order: the body of the next request
	// carries it as `at`. Empty when there is nothing more.
	Next []Place `json:"next"`
	// Skipped are the batches the read went past.
	Skipped []Skipped `json:"skipped"`
	// Unread is why a broker gave nothing, by its id, and Partitions why one
	// partition was not read further. One that is still in Next is asked again.
	Unread     map[int]*problem `json:"unread"`
	Partitions map[int]*problem `json:"partitions"`
}

// messagesAsk is the request's body.
type messagesAsk struct {
	Topic string `json:"topic"`
	// Partition is one partition, nil for all of them.
	Partition *int `json:"partition"`
	// From is newest (backwards from the end), offset or time (forwards).
	From   string `json:"from"`
	Offset int64  `json:"offset"`
	// Time is in milliseconds since 1970.
	Time int64 `json:"time"`
	// Search is text looked for in keys and values, whatever its case.
	Search string `json:"search"`
	// At is an answer's Next, to go on from it.
	At []Place `json:"at"`
}

const notStarted = -1

func (a messagesAsk) valid() bool {
	return topicName.MatchString(a.Topic) && slices.Contains([]string{"newest", "offset", "time"}, a.From) &&
		len(a.At) <= maxPartition && a.Offset >= 0 && a.Time >= 0 && utf8.RuneCountInString(a.Search) <= maxSearch && (a.Partition == nil || *a.Partition >= 0)
}

func (Kafka) messages(h extension.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Somebody's data: never kept by the browser.
		w.Header().Set("Cache-Control", "no-store")
		if !messagesOpen(r, h, r.PathValue("cluster")) {
			answer(w, Messages{}, problemf(http.StatusForbidden, CodeMessagesOff, "Messages are off for this cluster.", nil))
			return
		}
		var ask messagesAsk
		raw, err := io.ReadAll(io.LimitReader(r.Body, maxMessagesAsk+1))
		if err != nil || len(raw) > maxMessagesAsk || json.Unmarshal(raw, &ask) != nil || !ask.valid() {
			answer(w, Messages{}, problemf(http.StatusBadRequest, CodeBadRequest, "The request does not say which messages to read.", nil))
			return
		}
		inPlace(w, r, reading, func(r *http.Request) (Messages, *problem) { return readMessages(r, h, ask) })
	})
}

func readMessages(r *http.Request, h extension.Host, ask messagesAsk) (Messages, *problem) {
	t, p := readTarget(r, h)
	if p != nil {
		return Messages{}, p
	}
	l, p := newLink(r, h, t)
	if p != nil {
		return Messages{}, p
	}
	ctx := r.Context()
	out := Messages{Via: l.via(), Topic: ask.Topic, Messages: []Message{}, Next: []Place{}, Skipped: []Skipped{},
		Unread: map[int]*problem{}, Partitions: map[int]*problem{}}
	var q *query
	near, started := -1, false
	m, p := l.first(ctx, t, func(ctx context.Context, node Pod, b broker, m metadata) error {
		i := slices.IndexFunc(m.topics, func(t topicMeta) bool { return t.name == ask.Topic })
		if i < 0 {
			return problemf(http.StatusNotFound, CodeNoSuchTopic, "There is no topic "+ask.Topic+", or you may not see it.", nil)
		}
		found := m.topics[i]
		if found.internal {
			return problemf(http.StatusForbidden, CodeInternalTopic, ask.Topic+" is a topic Kafka keeps for itself.", nil)
		}
		if found.refused != nil {
			return found.refused
		}
		if p := ask.Partition; p != nil && !slices.ContainsFunc(found.partitions, func(x partition) bool { return x.id == *p }) {
			return problemf(http.StatusNotFound, CodeNoSuchTopic, fmt.Sprintf("There is no partition %d in %s.", *p, ask.Topic), nil)
		}
		q, near = newQuery(ask, found), node.ID
		if end, ok := r.Context().Deadline(); ok && end.Add(-toAnswer).Before(q.until) {
			q.until = end.Add(-toAnswer)
		}
		if started = q.starts(near); !started {
			return nil
		}
		if err := q.read(ctx, near, b); err != nil {
			out.Unread[near] = l.said(node.Name, err)
		}
		return nil
	})
	if p != nil {
		return Messages{}, p
	}

	read := func(node Pod) error {
		return l.with(ctx, node.Name, func(ctx context.Context, b broker) error { return q.read(ctx, node.ID, b) })
	}
	// more reads a broker again while it is a large batch that ended its tunnel.
	more := func(node Pod) {
		for out.Unread[node.ID] != nil && q.again(node.ID) {
			q.setCut(node.ID, false)
			delete(out.Unread, node.ID)
			if err := read(node); err != nil {
				out.Unread[node.ID] = l.said(node.Name, err)
			}
		}
	}
	if started {
		if node, why := podFor(t, near, m.hosts[near]); why == nil {
			more(node)
		}
	}
	nodes := []Pod{}
	for id := range q.led {
		if id < 0 || (id == near && started) {
			continue
		}
		if node, why := podFor(t, id, m.hosts[id]); why != nil {
			out.Unread[id] = why
		} else {
			nodes = append(nodes, node)
		}
	}
	slices.SortFunc(nodes, func(a, b Pod) int { return cmp.Or(cmp.Compare(q.turn(a.ID), q.turn(b.ID)), cmp.Compare(a.ID, b.ID)) })
	for id, why := range l.each(ctx, nodes, func(ctx context.Context, node Pod, b broker) error { return q.read(ctx, node.ID, b) }) {
		out.Unread[id] = why
	}
	for _, node := range nodes {
		more(node)
	}
	q.gather(&out)
	return out, nil
}

// keep copies what is sent of a message: the batch it came from is let go.
func keep(partition int, rec record) Message {
	m := Message{Partition: partition, Offset: rec.offset, Timestamp: rec.timestamp, Headers: []Header{}, MoreHeaders: rec.more,
		Key: head(rec.key, maxKey), KeySize: len(rec.key), Value: head(rec.value, maxValue), ValueSize: len(rec.value)}
	for _, h := range rec.headers {
		m.Headers = append(m.Headers, Header{Key: head(h.key, maxHeader), KeySize: len(h.key), Value: head(h.value, maxHeader), Size: len(h.value)})
	}
	return m
}

// head is a copy of the first bytes of in. No bytes and no value stay two
// different things.
func head(in []byte, most int) []byte {
	if in == nil {
		return nil
	}
	return append(make([]byte, 0, min(len(in), most)), in[:min(len(in), most)]...)
}

// weight is about what a kept message holds in memory.
func (m Message) weight() int64 {
	n := 200 + len(m.Key) + len(m.Value)
	for _, h := range m.Headers {
		n += 80 + len(h.Key) + len(h.Value)
	}
	return int64(n)
}

// sent is no less than a message takes in an answer, its bytes as base64.
func (m Message) sent() int {
	n := 256 + base64.StdEncoding.EncodedLen(len(m.Key)) + base64.StdEncoding.EncodedLen(len(m.Value))
	for _, h := range m.Headers {
		n += 96 + base64.StdEncoding.EncodedLen(len(h.Key)) + base64.StdEncoding.EncodedLen(len(h.Value))
	}
	return n
}

// gather merges what the partitions gave into one page, by time, and says
// where each one goes on. Within a partition the order is always its own.
func (q *query) gather(out *Messages) {
	readers := []*reader{}
	for id, mine := range q.led {
		for _, r := range mine {
			switch {
			case id < 0:
				r.wait = true
				out.Partitions[r.id] = problemf(http.StatusBadGateway, CodeKafkaRefused, "This partition has no leader.", nil)
			case r.why != nil:
				out.Partitions[r.id] = r.why
			}
			readers = append(readers, r)
		}
	}
	sort.Slice(readers, func(a, b int) bool { return readers[a].id < readers[b].id })
	// What is left of an answer beside the messages. An offset to go on from
	// and its partition are 60 bytes at most, a batch gone past 80.
	rest, _ := json.Marshal(out)
	room := maxSent - len(rest) - 1024 - 60*len(readers)
	for _, r := range readers {
		room -= 80 * len(r.skipped)
	}
	taken := make([]int, len(readers))
	for len(out.Messages) < pageMessages {
		best := -1
		for i, r := range readers {
			if taken[i] == len(r.kept) {
				continue
			}
			if best < 0 {
				best = i
				continue
			}
			mine, other := r.kept[taken[i]].Timestamp, readers[best].kept[taken[best]].Timestamp
			if (q.backwards() && mine > other) || (!q.backwards() && mine < other) {
				best = i
			}
		}
		if best < 0 {
			break
		}
		next := readers[best].kept[taken[best]]
		if room -= next.sent(); room < 0 {
			q.stop(stoppedSize)
			break
		}
		out.Messages = append(out.Messages, next)
		taken[best]++
	}
	// The partitions that went further go after those that did not, and those
	// that no broker gave anything of go last: on the next page they would take
	// the time of the others again.
	const waited, went, unread = 0, 1, 2
	class := map[int]int{}
	for i, r := range readers {
		at, more := r.at, !r.known || !r.ended(q.backwards())
		if taken[i] < len(r.kept) {
			// Found and not shown: the next page starts with it.
			more, at = true, r.kept[taken[i]].Offset
			if q.backwards() {
				at++
			}
		} else if r.why != nil && !r.wait {
			more = false
		}
		// A batch past where the partition goes on from is met again there. One
		// may start before the partition does, its first messages deleted.
		r.skipped = slices.DeleteFunc(r.skipped, func(s Skipped) bool { return (max(s.First, r.begin) >= at) != q.backwards() })
		if more {
			out.Next = append(out.Next, Place{r.id, at})
			switch {
			case at != r.start:
				class[r.id] = went
			case r.wait || out.Unread[r.leader] != nil:
				class[r.id] = unread
			default:
				class[r.id] = waited
			}
		}
		slices.SortFunc(r.skipped, func(a, b Skipped) int { return cmp.Compare(a.First, b.First) })
		out.Skipped = append(out.Skipped, r.skipped...)
	}
	order := map[int]int{}
	for _, r := range readers {
		order[r.id] = r.order
	}
	slices.SortStableFunc(out.Next, func(a, b Place) int {
		return cmp.Or(cmp.Compare(class[a.Partition], class[b.Partition]), cmp.Compare(order[a.Partition], order[b.Partition]))
	})
	out.Looked, out.Stopped = q.budget.looked, q.stopped
}
