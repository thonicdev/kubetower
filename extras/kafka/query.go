package kafka

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"
)

const (
	// toAnswer is what is left of requestBudget once the reading has ended.
	toAnswer = time.Second
	// maxPartitionFetch is the most asked of one partition at a time, and
	// minPartitionFetch the least.
	maxPartitionFetch = 1 << 20
	minPartitionFetch = 64 << 10
	// maxWindow is how many offsets are read at once going backwards. The
	// first window is one offset, and each is up to four times the last.
	maxWindow = 4096
	// maxNothing is how many times in a page a broker may send nothing of a
	// partition that has more, as one does whose older messages are slow to come
	// back from remote storage. One that holds a client to a quota sends nothing as well,
	// and says for how long: those are not counted.
	maxNothing = 3
)

// Variables for the tests, which cannot wait that long.
var (
	// readFor is how long one broker's partitions are read before the answer
	// says where it stopped, readAll how long all of them are. Both end before
	// the tunnel's own budget does, which would lose what was read.
	readFor = 5 * time.Second
	readAll = 14 * time.Second
)

// query is one request for messages, across the brokers that lead its
// partitions.
//
// **Every page takes a partition further.** Reading many at once can spend the
// whole budget with none of them done, and the next page would do the same. So
// each begins with one batch, the least there is to finish and which a new
// budget always holds, and reads more at once only while that is little. Which
// one is first changes from page to page (gather), so that none waits for all the
// others to end, and a broker that says nothing takes no other's turn twice.
type query struct {
	ask    messagesAsk
	search []byte
	topic  topicMeta
	led    map[int][]*reader
	budget *budget
	until  time.Time

	mu      sync.Mutex
	stopped string
	// cut are the brokers whose last connection was closed on a large batch.
	cut map[int]bool
}

func newQuery(ask messagesAsk, t topicMeta) *query {
	q := &query{ask: ask, search: lower([]byte(ask.Search)), topic: t, led: map[int][]*reader{}, budget: newBudget(),
		until: time.Now().Add(readAll), cut: map[int]bool{}}
	at := map[int]int{}
	for i, p := range ask.At {
		at[p.Partition] = i
	}
	for i, x := range t.partitions[:min(len(t.partitions), maxPartition)] {
		order, going := at[x.id]
		if (ask.Partition != nil && *ask.Partition != x.id) || (len(ask.At) > 0 && !going) {
			continue
		}
		r := &reader{id: x.id, leader: x.leader, order: i, at: notStarted, window: 1, ask: minPartitionFetch}
		if going {
			r.order, r.at = order, max(ask.At[order].At, notStarted)
		}
		r.start = r.at
		q.led[x.leader] = append(q.led[x.leader], r)
	}
	for _, mine := range q.led {
		slices.SortFunc(mine, func(a, b *reader) int { return cmp.Compare(a.order, b.order) })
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

func (q *query) setCut(id int, cut bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.cut[id] = cut
}

// again says whether a broker is worth another tunnel: the last one may have
// closed with the connection a large batch ended.
func (q *query) again(id int) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.cut[id] && time.Now().Before(q.until)
}

// starts says whether a broker is read in the tunnel its metadata came through,
// before any other: on the first page, and when its turn is the first. It has
// just answered, where the others may say nothing.
func (q *query) starts(broker int) bool {
	if len(q.ask.At) == 0 {
		return true
	}
	for id := range q.led {
		if id >= 0 && q.turn(id) < q.turn(broker) {
			return false
		}
	}
	return true
}

// turn is where the first partition a broker leads stands in order.
func (q *query) turn(broker int) int {
	if len(q.led[broker]) == 0 {
		return maxPartition
	}
	return q.led[broker][0].order
}

func prefer(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	}
	return 1
}

// reader is one partition being read. Only the worker of its leader touches
// it, until every worker is done.
type reader struct {
	id, leader int
	// order is its turn, and start where this page began.
	order int
	start int64
	// at is where it is: everything before it was read going forwards,
	// everything from it on going backwards.
	at         int64
	begin, end int64
	// known is whether its leader said begin and end.
	known bool
	// kept is what it found, in the order it was asked for: newest first going
	// backwards, oldest first otherwise.
	kept []Message
	// skipped are the batches it went past unopened.
	skipped []Skipped
	// why ends the partition's reading, for this page only where wait is set:
	// its leader is moving, what it was asked for has just been deleted, or
	// nothing comes. The next page asks the metadata again.
	why  *problem
	wait bool
	// ask is how many bytes the next request asks for, nothing how many in a
	// row brought none.
	ask     int64
	nothing int

	// The window being read backwards: from, up to at, how far it got, and how
	// large the batches in it were. A window counts once it is whole: half of
	// one would leave a hole.
	inside                bool
	window, from, reached int64
	// narrow is set once a batch did not read: what is newer than it is looked
	// for in ever smaller windows.
	narrow bool
	cost   int64
	found  []Message
	// dropped is whether found lost its oldest, past what a page shows.
	dropped bool
}

func (q *query) backwards() bool { return q.ask.From == "newest" }

func (r *reader) done(backwards bool) bool {
	return r.why != nil || len(r.kept) >= pageMessages || r.ended(backwards)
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
	until := time.Now().Add(readFor)
	if q.until.Before(until) {
		until = q.until
	}
	if time.Now().After(until) {
		q.stop(stoppedTime)
		return nil
	}
	ctx, cancel := context.WithDeadline(ctx, until)
	defer cancel()
	answered := false
	err := q.place(ctx, b, mine)
	if err == nil {
		answered, err = q.rounds(ctx, id, b, mine)
	}
	switch {
	case errors.Is(err, errBytes):
		q.stop(stoppedBytes)
		return nil
	case errors.Is(err, errMessages):
		q.stop(stoppedMessages)
		return nil
	case err != nil && ctx.Err() != nil:
		q.stop(stoppedTime)
		if answered {
			return nil
		}
	}
	return err
}

// rounds asks one broker again and again, and says whether it answered at all.
func (q *query) rounds(ctx context.Context, id int, b broker, mine []*reader) (answered bool, err error) {
	for {
		open := slices.DeleteFunc(slices.Clone(mine), func(r *reader) bool { return r.done(q.backwards()) })
		if len(open) == 0 {
			return answered, nil
		}
		if ctx.Err() != nil {
			return answered, ctx.Err()
		}
		moved, err := q.fetch(ctx, id, b, open)
		if err != nil {
			return answered, err
		}
		answered = true
		// The first partition named is the one a broker always sends a whole
		// batch of, so those that got nothing go first.
		slices.SortStableFunc(mine, func(a, b *reader) int { return prefer(!moved[a], !moved[b]) })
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
			r.why, r.wait = problemf(http.StatusBadGateway, CodeKafkaRefused, "The broker did not say where this partition begins and ends.", nil), true
			continue
		}
		start, said := starts[r.id]
		if q.ask.From == "time" && r.at == notStarted && !said {
			r.why, r.wait = problemf(http.StatusBadGateway, CodeKafkaRefused, "The broker did not say where that date is in this partition.", nil), true
			continue
		}
		r.begin, r.end, r.known = begin, end, true
		switch {
		case r.at != notStarted:
		case q.ask.From == "offset":
			r.at = q.ask.Offset
		case q.ask.From == "time":
			r.at = start
			if start < 0 {
				// No message is that recent: there is nothing to read.
				r.at = end
			}
		default:
			r.at = end
		}
		going := r.start != notStarted
		r.at = min(max(r.at, begin), end)
		if !going {
			r.start = r.at
		}
	}
	return nil
}

// fetch asks once for what comes next in each partition of open, and says
// which got further.
func (q *query) fetch(ctx context.Context, id int, b broker, open []*reader) (map[*reader]bool, error) {
	// A whole answer's worth is taken first, so two brokers cannot both spend
	// the last of it.
	if !q.budget.ask() {
		return nil, errBytes
	}
	req := kmsg.NewPtrFetchRequest()
	req.ReplicaID = -1
	req.MaxWaitMillis = 250
	req.MinBytes = 1
	req.MaxBytes = maxAnswer / 2
	// Committed messages only, and no session kept by the broker.
	req.IsolationLevel = 1
	req.SessionEpoch = -1
	t := kmsg.NewFetchRequestTopic()
	t.Topic = q.topic.name
	byID := map[int]*reader{}
	for _, r := range open {
		p := kmsg.NewFetchRequestTopicPartition()
		p.Partition, p.PartitionMaxBytes, p.FetchOffset = int32(r.id), int32(r.ask), r.at
		if q.backwards() {
			if !r.inside {
				r.inside, r.from = true, max(r.begin, r.at-r.window)
				r.reached, r.found, r.dropped, r.cost = r.from, nil, false, 0
			}
			p.FetchOffset = r.reached
		}
		t.Partitions = append(t.Partitions, p)
		byID[r.id] = r
	}
	req.Topics = append(req.Topics, t)
	moved := map[*reader]bool{}
	raw, err := b.ask(ctx, fetchRequest{req})
	var large *largeBatch
	if errors.As(err, &large) {
		// The connection is gone, and the answer is counted as one of the
		// largest size.
		q.setCut(id, true)
		r := byID[large.partition]
		if r == nil {
			r = open[0]
		}
		moved[r] = q.goPast(r, large)
		return moved, nil
	}
	if err != nil {
		return nil, err
	}
	q.setCut(id, false)
	resp := raw.(*fetched)
	size := 0
	for _, p := range resp.parts {
		size += len(p.batches) + len(p.aborted)
	}
	q.budget.answered(size)
	if err := refusedKafka(resp.ErrorCode); err != nil {
		return nil, err
	}
	for _, p := range resp.parts {
		r := byID[p.id]
		if r == nil {
			continue
		}
		delete(byID, p.id)
		if err := refusedKafka(p.code); err != nil {
			r.why, r.wait = problemf(http.StatusBadGateway, CodeKafkaRefused, "The broker refused this partition.", err), passing(p.code)
			continue
		}
		if ctx.Err() != nil {
			continue
		}
		went, err := q.take(b, r, p)
		moved[r] = went
		if err != nil {
			return nil, err
		}
	}
	for i, r := range open {
		switch {
		case moved[r]:
			r.nothing = 0
			if !q.backwards() || r.inside {
				r.ask = min(r.ask*4, maxPartitionFetch)
			}
		case i == 0 && r.why == nil && ctx.Err() == nil && resp.ThrottleMillis == 0:
			if r.nothing++; r.nothing == maxNothing {
				r.why, r.wait = problemf(http.StatusBadGateway, CodeUnreachable,
					fmt.Sprintf("The broker sends nothing from offset %d on.", q.where(r)), nil), true
			}
			fallthrough
		default:
			r.ask = maxPartitionFetch
		}
	}
	return moved, nil
}

// where is the offset a partition is asked from.
func (q *query) where(r *reader) int64 {
	if q.backwards() {
		return r.reached
	}
	return r.at
}

// goPast takes a partition past a batch too large to be sent, or names it as
// one that cannot be read further.
func (q *query) goPast(r *reader, large *largeBatch) bool {
	at := q.where(r)
	unnamed := large.why != nil || large.last < at || large.partition != r.id
	switch {
	case unnamed && q.backwards() && r.window > 1:
		q.shrink(r)
		return true
	case errors.Is(large.why, errOldFormat):
		r.why = oldFormat()
		return false
	case unnamed:
		r.why = problemf(http.StatusBadGateway, CodeBatchTooLarge,
			fmt.Sprintf("What this partition holds at offset %d is too large to read.", at), large)
		return false
	}
	to := r.end
	if q.backwards() {
		to = r.at
	}
	if large.first < to {
		q.skip(r, large.first, large.last)
	}
	reached := min(large.last+1, to)
	if !q.backwards() {
		r.at = reached
		return true
	}
	r.reached, r.cost = reached, r.cost+maxAnswer
	if reached == to {
		q.endWindow(r)
	}
	return true
}

// skip names a batch that is not opened. Going backwards, the window then
// starts before it: there is nothing to read in between.
func (q *query) skip(r *reader, first, last int64) {
	r.skipped = append(r.skipped, Skipped{Partition: r.id, First: first, Last: last})
	if q.backwards() {
		r.from = min(r.from, max(first, r.begin))
	}
}

func oldFormat() *problem {
	return problemf(http.StatusBadGateway, CodeBatchOld, "This partition holds messages in the format of Kafka before 0.11.", nil)
}

// take reads what a broker sent of one partition. An error is a ceiling of the
// whole request; what is wrong with one partition is its own (reader.why).
func (q *query) take(b broker, r *reader, p fetchedPart) (bool, error) {
	from, to := r.at, r.end
	if q.backwards() {
		from, to = r.reached, r.at
	}
	s := scan{budget: q.budget, inflate: b.inflate(), aborted: p.cancelled(),
		skip: func(first, last int64) { q.skip(r, first, last) },
		widen: func(first, next int64) int64 {
			// The batch is opened whole in any case: what it holds before the
			// window is read now rather than opened again for the next one.
			if q.backwards() && next == r.from {
				r.from = min(r.from, max(first, r.begin, r.at-maxWindow))
				return r.from
			}
			return next
		},
		take: func(rec record) bool {
			if !q.matches(rec) {
				return true
			}
			m := keep(r.id, rec)
			q.budget.spend(m.weight())
			if !q.backwards() {
				r.kept = append(r.kept, m)
				return len(r.kept) < pageMessages
			}
			r.found = append(r.found, m)
			if len(r.found) > pageMessages-len(r.kept) {
				q.budget.spend(-r.found[0].weight())
				r.found[0] = Message{}
				r.found, r.dropped = r.found[1:], true
			}
			return true
		}}
	reached, err := s.read(p.batches, from, to)
	if (errors.Is(err, errOldFormat) || errors.Is(err, errCorrupt)) && q.backwards() && r.window > 1 {
		q.shrink(r)
		return true, nil
	}
	if q.backwards() {
		r.reached, r.cost = reached, r.cost+s.used
		if err == nil && reached >= to {
			q.endWindow(r)
		}
	} else {
		r.at = reached
	}
	switch {
	case errors.Is(err, errOldFormat):
		r.why = oldFormat()
	case errors.Is(err, errCorrupt):
		r.why = problemf(http.StatusBadGateway, CodeBatchCorrupt, "A batch of this partition does not read.", nil)
	case err != nil:
		return false, err
	}
	return reached > from, nil
}

// passing says whether a refusal is of the moment: a leader that moves, or
// messages the topic no longer keeps, for which place finds the new start.
func passing(code int16) bool {
	err := kerr.ErrorForCode(code)
	return kerr.IsRetriable(err) || errors.Is(err, kerr.OffsetOutOfRange)
}

// shrink begins a window again, smaller, after a batch in it did not read. The
// messages after that batch are newer, and shown: only a window of that batch
// alone ends the partition.
func (q *query) shrink(r *reader) {
	for _, m := range r.found {
		q.budget.spend(-m.weight())
	}
	r.found, r.inside, r.narrow = nil, false, true
	r.window = max(r.window/4, 1)
}

// endWindow ends a window read backwards: what it holds is kept, newest first, and
// the next window is the one before it, as wide as the batches allow.
func (q *query) endWindow(r *reader) {
	const wanted = maxPartitionFetch
	switch {
	case r.narrow:
	case r.cost*4 <= wanted:
		r.window = min(r.window*4, maxWindow)
	case r.cost > 2*wanted:
		r.window = max(r.window/4, 1)
	}
	if width := r.at - r.from; width > 0 {
		r.ask = min(max(r.cost*r.window/width*3/2, minPartitionFetch), maxPartitionFetch)
	}
	r.at = r.from
	if r.dropped {
		r.at = r.found[0].Offset
	}
	slices.Reverse(r.found)
	r.kept = append(r.kept, r.found...)
	r.found, r.inside = nil, false
}

// matches says whether a message holds the text looked for.
func (q *query) matches(rec record) bool {
	return len(q.search) == 0 || holds(rec.key, q.search) || holds(rec.value, q.search)
}

// holds looks for text, whatever its case, a piece at a time: a value can be as
// large as a batch, and a copy of it would be in no budget.
func holds(in, text []byte) bool {
	var piece [4096]byte
	for {
		n := copy(piece[:], in)
		fold(piece[:n])
		if bytes.Contains(piece[:n], text) {
			return true
		}
		if n == len(in) {
			return false
		}
		// What begins at the end of a piece is found in the next.
		in = in[n-len(text)+1:]
	}
}

// lower folds ASCII letters and leaves every other byte alone, so bytes that
// are no text keep their length and their meaning.
func lower(in []byte) []byte {
	out := bytes.Clone(in)
	fold(out)
	return out
}

func fold(in []byte) {
	for i, c := range in {
		if 'A' <= c && c <= 'Z' {
			in[i] = c + 'a' - 'A'
		}
	}
}
