package kafka

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// realBatches are the batches of a log written by a real broker, Kafka 4.4.0:
// a producer of Kafka's own wrote "tiny" and then 200 rows, at zstd level 20
// and again at level 22, between plain ones.
func realBatches(t *testing.T) [][]byte {
	t.Helper()
	raw, err := os.ReadFile("testdata/zstd-levels-20-22.bin")
	if err != nil {
		t.Fatal(err)
	}
	out := [][]byte{}
	for len(raw) > 0 {
		size := binary.BigEndian.Uint32(raw[8:]) + 12
		out, raw = append(out, raw[:size]), raw[size:]
	}
	return out
}

// The highest levels of zstd announce a window far larger than any batch.
func TestTheHighestZstdLevelsAreRead(t *testing.T) {
	g := openMessages(t)
	g.holds(t, map[int32][][]byte{0: realBatches(t)})
	want := []string{}
	for i := range 422 {
		want = append(want, fmt.Sprintf("0/%d", i))
	}
	for _, from := range []string{"newest", "offset"} {
		follow(t, g, messagesAsk{Topic: "orders", From: from}, 6).once(t, want)
	}
	got := askMessages(t, g.host, messagesAsk{Topic: "orders", From: "offset", Search: "tiny"})
	if !slices.Equal(values(got.Messages), []string{"tiny", "tiny"}) {
		t.Errorf("found %v", values(got.Messages))
	}
}

// The window is lowered, not the limit: past maxBatch a batch is still gone
// past, whatever its frame announces, and opened into no more than that.
func TestALargeWindowOpensNoLargerBatch(t *testing.T) {
	wide := []*kgo.Record{}
	for range 40 {
		wide = append(wide, &kgo.Record{Value: make([]byte, 500<<10)})
	}
	var b kmsg.RecordBatch
	if err := b.ReadFrom(batchOf(t, kgo.ZstdCompression(), wide)); err != nil {
		t.Fatal(err)
	}
	if b.Records[4]&(1<<5) != 0 {
		t.Fatal("the frame announces no window")
	}
	b.Records[5] = 17 << 3 // 128 MiB
	g := openMessages(t)
	g.holds(t, map[int32][][]byte{0: {batchOf(t, kgo.NoCompression(), numbered(1, 0)), sealed(b), batchOf(t, kgo.NoCompression(), numbered(1, 0))}})
	for _, from := range []string{"newest", "offset"} {
		var got Messages
		_, allocated := heapDuring(func() { got = askMessages(t, g.host, messagesAsk{Topic: "orders", From: from}) })
		if len(got.Messages) != 2 || !slices.Equal(got.Skipped, []Skipped{{0, 1, 40}}) || len(got.Partitions) != 0 {
			t.Errorf("%s: %d messages, skipped %v, partitions %v", from, len(got.Messages), got.Skipped, got.Partitions)
		}
		if allocated > 8*maxBatch {
			t.Errorf("%s: %d MiB allocated", from, allocated>>20)
		}
	}
}

// refuseOnce makes the brokers refuse one partition with code, once.
func (g *rig) refuseOnce(key int16, partition int32, code int16) *atomic.Bool {
	done := &atomic.Bool{}
	g.fake.ControlKey(key, func(r kmsg.Request) (kmsg.Response, error, bool) {
		if done.Load() {
			return nil, nil, false
		}
		g.fake.KeepControl()
		switch req := r.(type) {
		case *kmsg.FetchRequest:
			resp := req.ResponseKind().(*kmsg.FetchResponse)
			topic := kmsg.NewFetchResponseTopic()
			topic.Topic = "orders"
			for _, p := range req.Topics[0].Partitions {
				if p.Partition != partition {
					continue
				}
				row := kmsg.NewFetchResponseTopicPartition()
				row.Partition, row.ErrorCode = partition, code
				topic.Partitions = append(topic.Partitions, row)
				done.Store(true)
			}
			if !done.Load() {
				return nil, nil, false
			}
			resp.Topics = append(resp.Topics, topic)
			return resp, nil, true
		case *kmsg.ListOffsetsRequest:
			resp := req.ResponseKind().(*kmsg.ListOffsetsResponse)
			topic := kmsg.NewListOffsetsResponseTopic()
			topic.Topic = "orders"
			for _, p := range req.Topics[0].Partitions {
				row := kmsg.NewListOffsetsResponseTopicPartition()
				row.Partition, row.ErrorCode, row.Offset = p.Partition, code, -1
				if p.Partition == partition {
					done.Store(true)
				}
				topic.Partitions = append(topic.Partitions, row)
			}
			resp.Topics = append(resp.Topics, topic)
			return resp, nil, true
		}
		return nil, nil, false
	})
	return done
}

// A partition whose leader moves is named, and is on the next page: nothing it
// holds goes missing unsaid.
func TestAPartitionThatMovesIsAskedAgain(t *testing.T) {
	for name, c := range map[string]struct {
		key  int16
		code int16
	}{
		"fetch, not the leader":      {fetchKey, kerr.NotLeaderForPartition.Code},
		"fetch, no leader yet":       {fetchKey, kerr.LeaderNotAvailable.Code},
		"fetch, deleted meanwhile":   {fetchKey, kerr.OffsetOutOfRange.Code},
		"offsets, not the leader":    {int16(kmsg.ListOffsets), kerr.NotLeaderForPartition.Code},
		"offsets, storage is ailing": {int16(kmsg.ListOffsets), kerr.KafkaStorageError.Code},
	} {
		for _, from := range []string{"newest", "offset"} {
			t.Run(name+" "+from, func(t *testing.T) {
				g := openMessages(t)
				g.produce(t, "orders", kgo.NoCompression(), numbered(3, 0), numbered(3, 1))
				done := g.refuseOnce(c.key, 1, c.code)
				ask, shown, named := messagesAsk{Topic: "orders", From: from}, map[string]int{}, false
				for page := 1; ; page++ {
					got := askMessages(t, g.host, ask)
					for _, m := range got.Messages {
						shown[fmt.Sprintf("%d/%d", m.Partition, m.Offset)]++
					}
					for id := range got.Partitions {
						named = true
						if !slices.ContainsFunc(got.Next, func(p Place) bool { return p.Partition == id }) {
							t.Errorf("partition %d is named and not asked again: %v", id, got.Next)
						}
					}
					if ask.At = got.Next; len(ask.At) == 0 {
						break
					}
					if page == 4 {
						t.Fatalf("still at %v", got.Next)
					}
				}
				book{shown: shown}.once(t, []string{"0/0", "0/1", "0/2", "1/0", "1/1", "1/2"})
				if !done.Load() || !named {
					t.Errorf("refused %v, named %v", done.Load(), named)
				}
			})
		}
	}
}

// A refusal that will be the same on every page ends the partition.
func TestALastingRefusalEndsAPartition(t *testing.T) {
	g := openMessages(t)
	g.produce(t, "orders", kgo.NoCompression(), numbered(3, 1))
	g.refuseOnce(fetchKey, 1, kerr.TopicAuthorizationFailed.Code)
	got := askMessages(t, g.host, messagesAsk{Topic: "orders", From: "newest"})
	if got.Partitions[1] == nil || len(got.Next) != 0 {
		t.Errorf("partitions %v, next %v", got.Partitions, got.Next)
	}
}

// Going backwards, what is newer than a batch that does not read is shown.
func TestWhatIsNewerThanABrokenBatchIsShown(t *testing.T) {
	broken := batchOf(t, kgo.NoCompression(), numbered(1, 0))
	broken[len(broken)-1] ^= 1
	for _, at := range []int{0, 1, 7, 38, 39} {
		log, want := [][]byte{}, []string{}
		for i := range 40 {
			one := batchOf(t, kgo.NoCompression(), numbered(1, 0))
			if i == at {
				one = broken
			}
			if i > at {
				want = append(want, fmt.Sprintf("0/%d", i))
			}
			log = append(log, one)
		}
		g := openMessages(t)
		g.holds(t, map[int32][][]byte{0: log})
		got := askMessages(t, g.host, messagesAsk{Topic: "orders", From: "newest"})
		shown := map[string]int{}
		for _, m := range got.Messages {
			shown[fmt.Sprintf("0/%d", m.Offset)]++
		}
		book{shown: shown}.once(t, want)
		if p := got.Partitions[0]; p == nil || p.Code != CodeBatchCorrupt || len(got.Next) != 0 {
			t.Errorf("broken at %d: partitions %v, next %v", at, got.Partitions, got.Next)
		}
	}
}

func TestTextIsFoundWhereverItLies(t *testing.T) {
	text := lower([]byte("Néedle"))
	for _, size := range []int{len(text), 4095, 4096, 4097, 8191, 12_345} {
		for _, at := range []int{0, 1, 4090, 4091, 4095, 4096, 8180, size - len(text)} {
			if at < 0 || at+len(text) > size {
				continue
			}
			in := bytes.Repeat([]byte("n"), size)
			copy(in[at:], "NéeDLE")
			if !holds(in, text) || string(in[at:at+len(text)]) != "NéeDLE" {
				t.Errorf("not found at %d of %d", at, size)
			}
			in[at+len(text)-1] = 'x'
			if holds(in, text) {
				t.Errorf("found at %d of %d, where it is not", at, size)
			}
		}
	}
	if holds(nil, text) || holds([]byte("need"), text) {
		t.Error("found in less than itself")
	}
}

// The page counts characters, and so does the route.
func TestASearchIsCountedInCharacters(t *testing.T) {
	g := openMessages(t)
	g.produce(t, "orders", kgo.NoCompression(), numbered(1, 0))
	askMessages(t, g.host, messagesAsk{Topic: "orders", From: "newest", Search: strings.Repeat("é", maxSearch)})
	refusedWith(t, serve(g.host, http.MethodPost, demo+"/messages", `{"topic":"orders","from":"newest","search":"`+strings.Repeat("é", maxSearch+1)+`"}`), http.StatusBadRequest, CodeBadRequest)
}

// A partition that has no leader for now is asked again too, after the others.
func TestALeaderlessPartitionIsNext(t *testing.T) {
	q := newQuery(messagesAsk{Topic: "orders", From: "newest", At: []Place{{1, 9}, {0, notStarted}}},
		topicMeta{name: "orders", partitions: []partition{{id: 0, leader: 7}, {id: 1, leader: -1}}})
	out := Messages{Partitions: map[int]*problem{}}
	q.gather(&out)
	if out.Partitions[1] == nil || !slices.Equal(out.Next, []Place{{0, notStarted}, {1, 9}}) {
		t.Errorf("partitions %v, next %v", out.Partitions, out.Next)
	}
}

// A batch gone past in a window that is begun again was not reached: what is
// older than a broken batch is not read.
func TestWhatIsOlderThanABrokenBatchIsNotNamed(t *testing.T) {
	small := func() []byte { return batchOf(t, kgo.NoCompression(), numbered(1, 0)) }
	broken := small()
	broken[len(broken)-1] ^= 1
	wide := []*kgo.Record{}
	for range 40 {
		wide = append(wide, &kgo.Record{Value: make([]byte, 500<<10)})
	}
	g := openMessages(t)
	// The second window, four offsets, holds the end of the wide batch and the
	// broken one after it.
	g.holds(t, map[int32][][]byte{0: {small(), batchOf(t, kgo.ZstdCompression(), wide), broken, small(), small()}})
	got := askMessages(t, g.host, messagesAsk{Topic: "orders", From: "newest"})
	if len(got.Messages) != 2 || len(got.Skipped) != 0 || got.Partitions[0] == nil {
		t.Errorf("%d messages, skipped %v, partitions %v", len(got.Messages), got.Skipped, got.Partitions)
	}
}

// A page that fills up in the middle of a window leaves a batch gone past in it
// to the page that reaches it.
func TestASkippedBatchIsNamedByOnePage(t *testing.T) {
	large := batchOf(t, kgo.NoCompression(), slices.Repeat([]*kgo.Record{{Value: make([]byte, 1<<20)}}, 5))
	log := [][]byte{large}
	for range 200 {
		log = append(log, batchOf(t, kgo.NoCompression(), numbered(1, 0)))
	}
	g := openMessages(t)
	g.holds(t, map[int32][][]byte{0: log})
	ask, named, shown := messagesAsk{Topic: "orders", From: "newest"}, 0, 0
	for range 6 {
		got := askMessages(t, g.host, ask)
		named, shown = named+len(got.Skipped), shown+len(got.Messages)
		if ask.At = got.Next; len(ask.At) == 0 {
			break
		}
	}
	if named != 1 || shown != 200 || len(ask.At) != 0 {
		t.Errorf("named %d times, %d messages, next %v", named, shown, ask.At)
	}
}

func TestAPartitionThatIsNotThereIsSaid(t *testing.T) {
	g := openMessages(t)
	refusedWith(t, serve(g.host, http.MethodPost, demo+"/messages", `{"topic":"orders","from":"newest","partition":99}`), http.StatusNotFound, CodeNoSuchTopic)
}

// What a page took further comes after what it left alone.
func TestWhatWentFurtherGoesLast(t *testing.T) {
	q := newQuery(messagesAsk{Topic: "orders", From: "newest", At: []Place{{0, 10}, {1, 10}, {2, 10}}},
		topicMeta{name: "orders", partitions: []partition{{id: 0}, {id: 1}, {id: 2}}})
	q.led[0][0].at = 5
	out := Messages{Partitions: map[int]*problem{}}
	q.gather(&out)
	if !slices.Equal(out.Next, []Place{{1, 10}, {2, 10}, {0, 5}}) {
		t.Errorf("next %v", out.Next)
	}
}

// What is kept of the messages is paid from the same budget as the batches.
func TestWhatIsKeptIsCounted(t *testing.T) {
	g := openRig(t, 1)
	g.holds(t, map[int32][][]byte{0: {batchOf(t, kgo.NoCompression(), []*kgo.Record{{Value: make([]byte, 100<<10)}, {Key: []byte("k"), Value: []byte("v")}})}})
	q := newQuery(messagesAsk{Topic: "orders", From: "offset"}, topicMeta{name: "orders", partitions: []partition{{id: 0}}})
	if err := linkOf(t, g).with(t.Context(), "demo-main-0", func(ctx context.Context, b broker) error { return q.read(ctx, 0, b) }); err != nil {
		t.Fatal(err)
	}
	kept, weight := q.led[0][0].kept, int64(0)
	for _, m := range kept {
		weight += m.weight()
	}
	// The batch is let go once it is read, and what it held is not given back.
	batch := maxExpanded - q.budget.bytes - weight
	if len(kept) != 2 || weight < maxValue || batch < 100<<10 || batch > 101<<10 {
		t.Errorf("%d kept, weighing %d; %d counted beside them", len(kept), weight, batch)
	}
}

// Brokers that say nothing are waited for two at a time, whatever is asked.
func TestNoMoreThanTwoTunnelsLookForABroker(t *testing.T) {
	hasten(t)
	g := openRig(t, 5)
	g.host.setting = "on"
	g.silence(t, -1, 0, 1, 2, 3, 4)
	serve(g.host, http.MethodPost, demo+"/messages", `{"topic":"orders","from":"newest"}`)
	if g.host.peak != maxTunnels || len(g.host.opened) != maxFirst {
		t.Errorf("%d tunnels at once, %d in all", g.host.peak, len(g.host.opened))
	}
}

// A batch that opens to more than maxBatch may be refused for what it repeats
// from further back, before its size is: it is too large, not broken.
func TestABatchThatLooksFurtherBackIsTooLarge(t *testing.T) {
	frame, err := os.ReadFile("testdata/zstd-far-repeat.bin")
	if err != nil {
		t.Fatal(err)
	}
	far := sealed(kmsg.RecordBatch{Magic: 2, Attributes: int16(kgo.CodecZstd), NumRecords: 1, ProducerID: -1, ProducerEpoch: -1, FirstSequence: -1, Records: frame})
	one := batchOf(t, kgo.NoCompression(), numbered(1, 0))
	g := openMessages(t)
	g.holds(t, map[int32][][]byte{0: {one, far, one}})
	for _, from := range []string{"newest", "offset"} {
		got := askMessages(t, g.host, messagesAsk{Topic: "orders", From: from})
		if len(got.Messages) != 2 || !slices.Equal(got.Skipped, []Skipped{{0, 1, 1}}) || len(got.Partitions) != 0 {
			t.Errorf("%s: %d messages, skipped %v, partitions %v", from, len(got.Messages), got.Skipped, got.Partitions)
		}
	}
}

// A partition may begin in the middle of a batch, its first messages deleted.
func TestASkippedBatchIsNamedAcrossTheBeginning(t *testing.T) {
	q := newQuery(messagesAsk{Topic: "orders", From: "newest"}, topicMeta{name: "orders", partitions: []partition{{id: 0}}})
	r := q.led[0][0]
	r.known, r.begin, r.end, r.at, r.window = true, 10, 21, 21, 1
	r.inside, r.from, r.reached = true, 20, 20
	q.goPast(r, &largeBatch{partition: 0, first: 5, last: 20})
	out := Messages{Partitions: map[int]*problem{}}
	q.gather(&out)
	if !slices.Equal(out.Skipped, []Skipped{{0, 5, 20}}) || len(out.Next) != 0 {
		t.Errorf("skipped %v, next %v", out.Skipped, out.Next)
	}
}

// A date the broker refuses to look up is not a date past the last message.
func TestADateThatIsRefusedIsAskedAgain(t *testing.T) {
	g := openMessages(t)
	g.produce(t, "orders", kgo.NoCompression(), numbered(3, 0), numbered(3, 1))
	refused := atomic.Bool{}
	g.fake.ControlKey(int16(kmsg.ListOffsets), func(r kmsg.Request) (kmsg.Response, error, bool) {
		g.fake.KeepControl()
		req := r.(*kmsg.ListOffsetsRequest)
		if req.Topics[0].Partitions[0].Timestamp < 0 || refused.Swap(true) {
			return nil, nil, false
		}
		resp := req.ResponseKind().(*kmsg.ListOffsetsResponse)
		topic := kmsg.NewListOffsetsResponseTopic()
		topic.Topic = "orders"
		for _, p := range req.Topics[0].Partitions {
			row := kmsg.NewListOffsetsResponseTopicPartition()
			row.Partition, row.ErrorCode, row.Offset = p.Partition, kerr.NotLeaderForPartition.Code, -1
			topic.Partitions = append(topic.Partitions, row)
		}
		resp.Topics = append(resp.Topics, topic)
		return resp, nil, true
	})
	ask, shown := messagesAsk{Topic: "orders", From: "time", Time: 1}, map[string]int{}
	first := askMessages(t, g.host, ask)
	if len(first.Partitions) == 0 {
		t.Error("no partition is named")
	}
	for got := first; ; got = askMessages(t, g.host, ask) {
		for _, m := range got.Messages {
			shown[fmt.Sprintf("%d/%d", m.Partition, m.Offset)]++
		}
		if ask.At = got.Next; len(ask.At) == 0 {
			break
		}
	}
	book{shown: shown}.once(t, []string{"0/0", "0/1", "0/2", "1/0", "1/1", "1/2"})
	// Past the last message there is nothing, and nothing to say.
	late := askMessages(t, g.host, messagesAsk{Topic: "orders", From: "time", Time: 4_000_000_000_000})
	if len(late.Messages)+len(late.Partitions)+len(late.Next) != 0 {
		t.Errorf("past the last message: %d messages, partitions %v, next %v", len(late.Messages), late.Partitions, late.Next)
	}
}

// What is newer than a batch too large to be sent, and that cannot be gone past,
// is shown as it is beside a small one.
func TestWhatIsNewerThanALargeUnreadableBatchIsShown(t *testing.T) {
	old := batchOf(t, kgo.NoCompression(), slices.Repeat([]*kgo.Record{{Value: make([]byte, 1<<20)}}, 5))
	old[16] = 1
	log, want := [][]byte{old}, []string{}
	for i := range 40 {
		log = append(log, batchOf(t, kgo.NoCompression(), numbered(1, 0)))
		want = append(want, fmt.Sprintf("0/%d", i+5))
	}
	g := openMessages(t)
	g.holds(t, map[int32][][]byte{0: log})
	ask, shown, code := messagesAsk{Topic: "orders", From: "newest"}, map[string]int{}, ""
	for range 6 {
		got := askMessages(t, g.host, ask)
		for _, m := range got.Messages {
			shown[fmt.Sprintf("0/%d", m.Offset)]++
		}
		if p := got.Partitions[0]; p != nil {
			code = p.Code
		}
		if ask.At = got.Next; len(ask.At) == 0 {
			break
		}
	}
	book{shown: shown}.once(t, want)
	if code != CodeBatchOld || len(ask.At) != 0 {
		t.Errorf("ended with %q, next %v", code, ask.At)
	}
}
