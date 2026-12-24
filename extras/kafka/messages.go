package kafka

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kmsg"

	"github.com/thonicdev/kubetower/extension"
)

const (
	// pageMessages is how many messages one answer holds.
	pageMessages = 100
	// What is sent of a message. Its whole size is said beside.
	maxKey    = 4 << 10
	maxValue  = 32 << 10
	maxHeader = 1 << 10
	// maxPartitionFetch is what one partition may send in one answer.
	maxPartitionFetch = 1 << 20
	// readFor is how long one broker's partitions are read before the answer
	// says where it stopped, readAll how long all of them are. Both end before
	// the tunnel's own budget does, which would lose what was read.
	readFor = 5 * time.Second
	readAll = 14 * time.Second
	// firstWindow is how far back the newest messages are first looked for;
	// each window after it is four times larger, up to maxWindow.
	firstWindow = 4
	maxWindow   = 4096
	// maxMessagesAsk bounds the body: it can hold an offset for each partition.
	maxMessagesAsk = 256 << 10
	maxSearch      = 200
)

// Header is one header of a message.
type Header struct {
	Key   []byte `json:"key"`
	Value []byte `json:"value"`
	// Size is the value's whole size.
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
)

// Messages is POST /clusters/{namespace}/{name}/messages.
type Messages struct {
	Via      Via       `json:"via"`
	Topic    string    `json:"topic"`
	Messages []Message `json:"messages"`
	// Looked is how many messages were read to find these.
	Looked int64 `json:"looked"`
	// Stopped is the ceiling that ended the read, empty when none did.
	Stopped string `json:"stopped"`
	// Next is where to go on, by partition: the body of the next request
	// carries it as `at`. Empty when there is nothing more.
	Next map[int]int64 `json:"next"`
	// Unread is why a broker gave nothing, by its id, and Partitions why one
	// partition was not read further.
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
	// At is an answer's Next, to go on from it; notStarted is a partition the
	// answer did not reach.
	At map[int]int64 `json:"at"`
}

const notStarted = -1

func (a messagesAsk) valid() bool {
	return topicName.MatchString(a.Topic) && slices.Contains([]string{"newest", "offset", "time"}, a.From) &&
		a.Offset >= 0 && a.Time >= 0 && len(a.Search) <= maxSearch && (a.Partition == nil || *a.Partition >= 0)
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
		out, p := readMessages(r, h, ask)
		answer(w, out, p)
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
	ctx, cancel := context.WithTimeout(r.Context(), requestBudget)
	defer cancel()

	out := Messages{Via: l.via(), Topic: ask.Topic, Messages: []Message{}, Next: map[int]int64{},
		Unread: map[int]*problem{}, Partitions: map[int]*problem{}}
	var q *query
	asked := -1
	m, p := l.first(ctx, t, func(ctx context.Context, node Pod, b broker, m metadata) error {
		i := slices.IndexFunc(m.topics, func(t topicMeta) bool { return t.name == ask.Topic })
		if i < 0 {
			return problemf(http.StatusNotFound, CodeNoSuchTopic, "There is no topic "+ask.Topic+", or you may not see it.", nil)
		}
		if m.topics[i].internal {
			return problemf(http.StatusForbidden, CodeInternalTopic, ask.Topic+" is a topic Kafka keeps for itself.", nil)
		}
		q, asked = newQuery(ask, m.topics[i]), node.ID
		if err := q.read(ctx, node.ID, b); err != nil {
			out.Unread[node.ID] = l.said(node.Name, err)
		}
		return nil
	})
	if p != nil {
		return Messages{}, p
	}

	nodes := []Pod{}
	for id := range q.led {
		if id == asked {
			continue
		}
		if node, why := podFor(t, id, m.hosts[id]); why != nil {
			out.Unread[id] = why
		} else {
			nodes = append(nodes, node)
		}
	}
	sort.Slice(nodes, func(a, b int) bool { return nodes[a].ID < nodes[b].ID })
	for id, why := range l.each(ctx, nodes, func(ctx context.Context, node Pod, b broker) error { return q.read(ctx, node.ID, b) }) {
		out.Unread[id] = why
	}
	q.gather(&out)
	return out, nil
}

// query is one request for messages, across the brokers that lead its
// partitions.
type query struct {
	ask    messagesAsk
	search []byte
	topic  topicMeta
	led    map[int][]*reader
	budget *budget
	until  time.Time

	mu      sync.Mutex
	stopped string
}

func newQuery(ask messagesAsk, t topicMeta) *query {
	q := &query{ask: ask, search: lower([]byte(ask.Search)), topic: t, led: map[int][]*reader{}, budget: newBudget(),
		until: time.Now().Add(readAll)}
	for _, x := range t.partitions[:min(len(t.partitions), maxPartition)] {
		at, going := ask.At[x.id]
		if (ask.Partition != nil && *ask.Partition != x.id) || (len(ask.At) > 0 && !going) {
			continue
		}
		if !going {
			at = notStarted
		}
		q.led[x.leader] = append(q.led[x.leader], &reader{id: x.id, at: at, window: firstWindow})
	}
	return q
}

func (q *query) stop(why string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.stopped == "" {
		q.stopped = why
	}
}

// reader is one partition being read. Only the worker of its leader touches
// it, until every worker is done.
type reader struct {
	id int
	// at is where it is: everything before it was read going forwards,
	// everything from it on going backwards.
	at         int64
	begin, end int64
	// known is whether its leader said begin and end, late that its turn never
	// came.
	known, late bool
	// kept is what it found, in the order it was asked for: newest first going
	// backwards, oldest first otherwise.
	kept []Message
	why  *problem

	// The window being read backwards: from, up to at, and how far it got.
	window, from, reached int64
	found                 []Message
}

func (q *query) backwards() bool { return q.ask.From == "newest" }

func (r *reader) done(backwards bool) bool {
	if r.why != nil || len(r.kept) >= pageMessages {
		return true
	}
	return r.ended(backwards)
}

func (r *reader) ended(backwards bool) bool {
	if backwards {
		return r.at <= r.begin
	}
	return r.at >= r.end
}

// read looks for messages in the partitions one broker leads, until each has a
// page of them, has no more, or a ceiling is reached.
func (q *query) read(ctx context.Context, id int, b broker) error {
	mine := q.led[id]
	if len(mine) == 0 {
		return nil
	}
	if time.Now().After(q.until) {
		for _, r := range mine {
			r.late = true
		}
		q.stop(stoppedTime)
		return nil
	}
	until := time.Now().Add(readFor)
	if q.until.Before(until) {
		until = q.until
	}
	if err := q.place(ctx, b, mine); err != nil {
		return err
	}
	for {
		open := []*reader{}
		for _, r := range mine {
			if !r.done(q.backwards()) {
				open = append(open, r)
			}
		}
		if len(open) == 0 {
			return nil
		}
		if time.Now().After(until) {
			q.stop(stoppedTime)
			return nil
		}
		moved, err := q.fetch(ctx, b, open, until)
		switch {
		case errors.Is(err, errBytes):
			q.stop(stoppedBytes)
			return nil
		case errors.Is(err, errMessages):
			q.stop(stoppedMessages)
			return nil
		case err != nil:
			return err
		}
		// The first partition named is the one a broker always sends a whole
		// batch of, so those that got nothing go first.
		slices.SortStableFunc(mine, func(a, b *reader) int {
			if moved[a] == moved[b] {
				return 0
			}
			if moved[a] {
				return 1
			}
			return -1
		})
	}
}

// place reads where each partition begins and ends, and puts it where the
// request starts.
func (q *query) place(ctx context.Context, b broker, mine []*reader) error {
	led := topicMeta{name: q.topic.name}
	for _, r := range mine {
		led.partitions = append(led.partitions, partition{id: r.id})
	}
	begins, err := readOffsets(ctx, b, led, firstOffset, true)
	if err != nil {
		return err
	}
	ends, err := readOffsets(ctx, b, led, nextOffset, true)
	if err != nil {
		return err
	}
	var starts map[int]int64
	if q.ask.From == "time" {
		if starts, err = readOffsets(ctx, b, led, q.ask.Time, true); err != nil {
			return err
		}
	}
	for _, r := range mine {
		begin, one := begins[r.id]
		end, two := ends[r.id]
		if !one || !two {
			r.why = problemf(http.StatusBadGateway, CodeKafkaRefused, "The broker did not say where this partition begins and ends.", nil)
			continue
		}
		r.begin, r.end, r.known = begin, end, true
		switch {
		case r.at != notStarted:
		case q.ask.From == "offset":
			r.at = q.ask.Offset
		case q.ask.From == "time":
			// No message is that recent: there is nothing to read.
			r.at = end
			if start, ok := starts[r.id]; ok {
				r.at = start
			}
		default:
			r.at = end
		}
		r.at = min(max(r.at, begin), end)
	}
	return nil
}

// fetch asks once for what comes next in each partition, and says which got
// further.
func (q *query) fetch(ctx context.Context, b broker, open []*reader, until time.Time) (map[*reader]bool, error) {
	req := kmsg.NewPtrFetchRequest()
	req.MaxWaitMillis = 250
	req.MinBytes = 1
	req.MaxBytes = maxAnswer / 2
	// Committed messages only, and no session kept by the broker.
	req.IsolationLevel = 1
	req.SessionEpoch = -1
	t := kmsg.NewFetchRequestTopic()
	t.Topic, t.TopicID = q.topic.name, q.topic.id
	byID := map[int32]*reader{}
	for _, r := range open {
		if q.backwards() && r.from >= r.reached {
			r.from = max(r.begin, r.at-r.window)
			r.reached, r.found = r.from, nil
		}
		p := kmsg.NewFetchRequestTopicPartition()
		p.Partition, p.PartitionMaxBytes = int32(r.id), maxPartitionFetch
		p.FetchOffset = r.at
		if q.backwards() {
			p.FetchOffset = r.reached
		}
		t.Partitions = append(t.Partitions, p)
		byID[p.Partition] = r
	}
	req.Topics = append(req.Topics, t)
	raw, err := b.ask(ctx, req)
	if err != nil {
		return nil, err
	}
	resp := raw.(*kmsg.FetchResponse)
	if err := refusedKafka(resp.ErrorCode); err != nil {
		return nil, err
	}
	moved := map[*reader]bool{}
	size := 0
	for _, t := range resp.Topics {
		for i := range t.Partitions {
			p := &t.Partitions[i]
			size += len(p.RecordBatches)
			r := byID[p.Partition]
			if r == nil {
				continue
			}
			if err := refusedKafka(p.ErrorCode); err != nil {
				r.why = problemf(http.StatusBadGateway, CodeKafkaRefused, "The broker refused this partition.", err)
				continue
			}
			if time.Now().After(until) {
				continue
			}
			went, err := q.take(b, r, p)
			moved[r] = went
			if err != nil {
				return nil, err
			}
		}
	}
	if !q.budget.fetch(size) {
		return nil, errBytes
	}
	return moved, nil
}

// take reads what a broker sent of one partition. An error is a ceiling of the
// whole request; what is wrong with one partition is its own (reader.why).
func (q *query) take(b broker, r *reader, p *kmsg.FetchResponseTopicPartition) (bool, error) {
	from, to := r.at, r.end
	if q.backwards() {
		from, to = r.reached, r.at
	}
	s := scan{budget: q.budget, inflate: b.inflate(), aborted: p.AbortedTransactions, take: func(rec record) bool {
		if !q.matches(rec) {
			return true
		}
		m := keep(r.id, rec)
		q.budget.spend(m.weight())
		if q.backwards() {
			r.found = append(r.found, m)
			return true
		}
		r.kept = append(r.kept, m)
		return len(r.kept) < pageMessages
	}}
	reached, err := s.read(p.RecordBatches, from, to)
	if q.backwards() {
		r.reached = reached
		// A window counts once it is whole: half of one would leave a hole.
		if err == nil && r.reached >= r.at {
			r.turn()
		}
	} else {
		r.at = reached
	}
	switch {
	case errors.Is(err, errBatchSize):
		r.why = problemf(http.StatusBadGateway, CodeBatchTooLarge, "A batch of this partition is too large to open.", nil)
	case errors.Is(err, errOldFormat):
		r.why = problemf(http.StatusBadGateway, CodeBatchOld, "This partition holds messages in the format of Kafka before 0.11.", nil)
	case errors.Is(err, errCorrupt):
		r.why = problemf(http.StatusBadGateway, CodeBatchCorrupt, "A batch of this partition does not read.", nil)
	case err != nil:
		return false, err
	}
	return reached > from, nil
}

// turn ends a window read backwards: what it holds is kept, newest first, and
// the next window is the one before it.
func (r *reader) turn() {
	slices.Reverse(r.found)
	r.at = r.from
	if room := pageMessages - len(r.kept); len(r.found) > room {
		r.found = r.found[:room]
		r.at = r.found[room-1].Offset
	}
	r.kept = append(r.kept, r.found...)
	r.found, r.from, r.reached = nil, 0, 0
	r.window = min(r.window*4, maxWindow)
}

// matches says whether a message holds the text looked for.
func (q *query) matches(rec record) bool {
	return len(q.search) == 0 || bytes.Contains(lower(rec.key), q.search) || bytes.Contains(lower(rec.value), q.search)
}

// lower folds ASCII letters and leaves every other byte alone, so bytes that
// are no text keep their length and their meaning.
func lower(in []byte) []byte {
	out := make([]byte, len(in))
	for i, c := range in {
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		out[i] = c
	}
	return out
}

// keep copies what is sent of a message: the batch it came from is let go.
func keep(partition int, rec record) Message {
	m := Message{Partition: partition, Offset: rec.offset, Timestamp: rec.timestamp, Headers: []Header{}, MoreHeaders: rec.more,
		Key: head(rec.key, maxKey), KeySize: len(rec.key), Value: head(rec.value, maxValue), ValueSize: len(rec.value)}
	for _, h := range rec.headers {
		m.Headers = append(m.Headers, Header{Key: head(h.key, maxHeader), Value: head(h.value, maxHeader), Size: len(h.value)})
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

// gather merges what the partitions gave into one page, by time, and says
// where each one goes on. Within a partition the order is always its own.
func (q *query) gather(out *Messages) {
	readers := []*reader{}
	for id, mine := range q.led {
		for _, r := range mine {
			switch {
			case id < 0:
				out.Partitions[r.id] = problemf(http.StatusBadGateway, CodeKafkaRefused, "This partition has no leader.", nil)
			case r.why != nil:
				out.Partitions[r.id] = r.why
			}
			readers = append(readers, r)
		}
	}
	sort.Slice(readers, func(a, b int) bool { return readers[a].id < readers[b].id })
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
		out.Messages = append(out.Messages, readers[best].kept[taken[best]])
		taken[best]++
	}
	for i, r := range readers {
		at, more := r.at, r.late || (r.known && !r.ended(q.backwards()))
		if taken[i] < len(r.kept) {
			// Found and not shown: the next page starts with it.
			more, at = true, r.kept[taken[i]].Offset
			if q.backwards() {
				at++
			}
		} else if r.why != nil {
			more = false
		}
		if more {
			out.Next[r.id] = at
		}
	}
	out.Looked, out.Stopped = q.budget.looked, q.stopped
}
