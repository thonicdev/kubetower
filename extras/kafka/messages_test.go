package kafka

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"

	"github.com/thonicdev/kubetower/extension"
)

func askMessages(t *testing.T, h extension.Host, ask messagesAsk) Messages {
	t.Helper()
	body, err := json.Marshal(ask)
	if err != nil {
		t.Fatal(err)
	}
	rec := serve(h, http.MethodPost, demo+"/messages", string(body))
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("messages may be kept by the browser")
	}
	return decode[Messages](t, rec)
}

// produce writes batches to partition 0 of topic, each one a request.
func (g *rig) produce(t *testing.T, topic string, codec kgo.CompressionCodec, batches ...[]*kgo.Record) {
	t.Helper()
	cl, err := kgo.NewClient(kgo.SeedBrokers(g.fake.ListenAddrs()...), kgo.RecordPartitioner(kgo.ManualPartitioner()),
		kgo.ProducerBatchCompression(codec), kgo.ProducerBatchMaxBytes(1<<20), kgo.MaxBufferedBytes(1<<30),
		kgo.BrokerMaxWriteBytes(1<<30), kgo.ProducerLinger(20*time.Millisecond), kgo.DisableClientMetrics())
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	for _, batch := range batches {
		for _, r := range batch {
			r.Topic = topic
		}
		if err := cl.ProduceSync(ctx, batch...).FirstErr(); err != nil {
			t.Fatal(err)
		}
	}
}

// numbered is n messages on a partition, one a second, m0 first.
func numbered(n, partition int) []*kgo.Record {
	out := []*kgo.Record{}
	for i := range n {
		out = append(out, &kgo.Record{Partition: int32(partition), Timestamp: time.UnixMilli(1_700_000_000_000 + int64(i)*1000),
			Key: fmt.Appendf(nil, "k%d", i), Value: fmt.Appendf(nil, "m%d", i)})
	}
	return out
}

func openMessages(t *testing.T, opts ...kfake.Opt) *rig {
	t.Helper()
	g := openRig(t, 3, opts...)
	g.host.setting = "on"
	return g
}

func values(list []Message) []string {
	out := []string{}
	for _, m := range list {
		out = append(out, string(m.Value))
	}
	return out
}

func TestMessagesAreRefusedWithoutATunnelWhenOff(t *testing.T) {
	g := openRig(t, 1)
	for _, c := range []struct{ setting, env string }{{"", ""}, {"off", ""}, {"ON", ""}, {"true", ""}, {"on", "off"}, {"on", "yes"}} {
		g.host.setting = c.setting
		t.Setenv(MessagesEnv, c.env)
		refusedWith(t, serve(g.host, http.MethodPost, demo+"/messages", `{"topic":"orders","from":"newest"}`), http.StatusForbidden, CodeMessagesOff)
	}
	if len(g.host.opened) != 0 {
		t.Errorf("tunnels opened: %v", g.host.opened)
	}
	// The variable opens it alone, as it closes it alone.
	g.host.setting = "off"
	t.Setenv(MessagesEnv, "on")
	askMessages(t, g.host, messagesAsk{Topic: "orders", From: "newest"})
}

func TestTheSettingIsReadByTheServer(t *testing.T) {
	s := New().Settings()
	if len(s) != 1 || !s[0].Text || s[0].Env != MessagesEnv || !s[0].PerCluster || s[0].Choices[0].Value != "off" {
		t.Errorf("settings: %+v", s)
	}
}

func TestInternalTopicsAreRefused(t *testing.T) {
	g := openMessages(t)
	refusedWith(t, serve(g.host, http.MethodPost, demo+"/messages", `{"topic":"__consumer_offsets","from":"newest"}`), http.StatusForbidden, CodeInternalTopic)
	refusedWith(t, serve(g.host, http.MethodPost, demo+"/messages", `{"topic":"missing","from":"newest"}`), http.StatusNotFound, CodeNoSuchTopic)
	for _, body := range []string{`{"topic":"orders"}`, `{"topic":"orders","from":"newest","partition":-1}`, `{"topic":"a b","from":"newest"}`,
		`{"topic":"orders","from":"offset","offset":-2}`, `{"topic":"orders","from":"newest","search":"` + strings.Repeat("x", maxSearch+1) + `"}`} {
		refusedWith(t, serve(g.host, http.MethodPost, demo+"/messages", body), http.StatusBadRequest, CodeBadRequest)
	}
}

// Every message once, newest first, then oldest first, whatever the page it
// falls in.
func TestPagesFollowEachOther(t *testing.T) {
	g := openMessages(t)
	batches := [][]*kgo.Record{}
	for _, p := range []int{0, 1, 5} {
		all := numbered(150, p)
		for len(all) > 0 {
			n := min(7, len(all))
			batches, all = append(batches, all[:n]), all[n:]
		}
	}
	g.produce(t, "orders", kgo.ZstdCompression(), batches...)
	one := 1
	for _, ask := range []messagesAsk{{From: "newest"}, {From: "offset"}, {From: "newest", Partition: &one}, {From: "offset", Partition: &one}} {
		ask.Topic = "orders"
		from, want := ask.From, 450
		if ask.Partition != nil {
			want = 150
		}
		seen, last, pages := map[string]bool{}, map[int]int64{}, 0
		for {
			got := askMessages(t, g.host, ask)
			pages++
			if len(got.Unread) != 0 || len(got.Partitions) != 0 || got.Stopped != "" {
				t.Fatalf("%s: %+v", from, got)
			}
			for i, m := range got.Messages {
				at := fmt.Sprintf("%d/%d", m.Partition, m.Offset)
				if seen[at] {
					t.Fatalf("%s: %s twice", from, at)
				}
				seen[at] = true
				if string(m.Value) != fmt.Sprintf("m%d", m.Offset) || string(m.Key) != fmt.Sprintf("k%d", m.Offset) {
					t.Fatalf("%s: %s is %s", from, at, m.Value)
				}
				if before, ok := last[m.Partition]; ok && (before < m.Offset) != (from == "offset") {
					t.Fatalf("%s: %d after %d", from, m.Offset, before)
				}
				last[m.Partition] = m.Offset
				if i > 0 && m.Timestamp != got.Messages[i-1].Timestamp && (got.Messages[i-1].Timestamp < m.Timestamp) != (from == "offset") {
					t.Fatalf("%s: out of order at %s", from, at)
				}
			}
			if len(got.Next) == 0 {
				break
			}
			ask.At = got.Next
			if pages > 10 {
				t.Fatal("no end")
			}
		}
		if len(seen) != want || pages < (want+99)/100 {
			t.Errorf("%s: %d messages in %d pages", from, len(seen), pages)
		}
	}
}

func TestFromAnOffsetAndFromADate(t *testing.T) {
	g := openMessages(t)
	g.produce(t, "orders", kgo.NoCompression(), numbered(20, 3))
	three := 3
	got := askMessages(t, g.host, messagesAsk{Topic: "orders", From: "offset", Offset: 17, Partition: &three})
	if !slices.Equal(values(got.Messages), []string{"m17", "m18", "m19"}) || len(got.Next) != 0 {
		t.Errorf("from an offset: %v %v", values(got.Messages), got.Next)
	}
	got = askMessages(t, g.host, messagesAsk{Topic: "orders", From: "time", Time: 1_700_000_000_000 + 17_500})
	if !slices.Equal(values(got.Messages), []string{"m18", "m19"}) {
		t.Errorf("from a date: %v", values(got.Messages))
	}
	got = askMessages(t, g.host, messagesAsk{Topic: "orders", From: "time", Time: 1_900_000_000_000})
	if len(got.Messages) != 0 || len(got.Next) != 0 {
		t.Errorf("from the future: %v", values(got.Messages))
	}
	other := 4
	if got = askMessages(t, g.host, messagesAsk{Topic: "orders", From: "newest", Partition: &other}); len(got.Messages) != 0 {
		t.Errorf("another partition: %v", values(got.Messages))
	}
}

func TestADeletionIsNotAnEmptyText(t *testing.T) {
	g := openMessages(t)
	many := []kgo.RecordHeader{}
	for i := range maxHeaders + 3 {
		many = append(many, kgo.RecordHeader{Key: fmt.Sprint(i), Value: []byte("v")})
	}
	g.produce(t, "orders", kgo.NoCompression(), []*kgo.Record{
		{Key: []byte("gone")}, {Value: []byte{}}, {Value: bytes.Repeat([]byte("x"), maxValue+10), Headers: many}})
	got := askMessages(t, g.host, messagesAsk{Topic: "orders", From: "offset"}).Messages
	if len(got) != 3 || got[0].Value != nil || got[1].Value == nil || got[1].Key != nil || len(got[1].Value) != 0 {
		t.Fatalf("%+v", got)
	}
	if m := got[2]; len(m.Value) != maxValue || m.ValueSize != maxValue+10 || len(m.Headers) != maxHeaders || m.MoreHeaders != 3 {
		t.Errorf("shown %d of %d, %d headers and %d", len(m.Value), m.ValueSize, len(m.Headers), m.MoreHeaders)
	}
}

func TestSearchLooksAtWholeKeysAndValues(t *testing.T) {
	g := openMessages(t)
	all := numbered(3000, 0)
	all[5].Key = []byte("Customer-ÉA")
	all[2500].Value = append(bytes.Repeat([]byte("x"), maxValue), "CUSTOMER"...)
	g.produce(t, "orders", kgo.SnappyCompression(), all)
	for _, from := range []string{"newest", "offset"} {
		got := askMessages(t, g.host, messagesAsk{Topic: "orders", From: from, Search: "cusTomer"})
		if len(got.Messages) != 2 || got.Looked != 3000 || len(got.Next) != 0 {
			t.Errorf("%s: %d found, %d looked at, next %v", from, len(got.Messages), got.Looked, got.Next)
		}
	}
}

// A search ends at a ceiling, says so, and goes on to what it had not read:
// nothing found twice, nothing jumped over.
func TestASearchStopsAndGoesOn(t *testing.T) {
	g := openMessages(t)
	all := numbered(maxLooked+2000, 0)
	want := []int64{}
	for i := range all {
		// 5500 is in the window going backwards stops in, past where it stops.
		if i%1000 != 0 && i != 5500 {
			continue
		}
		all[i].Value, want = []byte("needle"), append(want, int64(i))
	}
	g.produce(t, "orders", kgo.SnappyCompression(), all)
	for _, from := range []string{"newest", "offset"} {
		ask := messagesAsk{Topic: "orders", From: from, Search: "needle"}
		one := askMessages(t, g.host, ask)
		if one.Stopped != stoppedMessages || one.Looked != maxLooked || len(one.Next) != 1 {
			t.Fatalf("%s: stopped %q after %d, next %v", from, one.Stopped, one.Looked, one.Next)
		}
		ask.At = one.Next
		two := askMessages(t, g.host, ask)
		found := []int64{}
		for _, m := range append(one.Messages, two.Messages...) {
			found = append(found, m.Offset)
		}
		slices.Sort(found)
		if len(two.Messages) == 0 || !slices.Equal(found, want) || two.Stopped != "" || len(two.Next) != 0 {
			t.Errorf("%s: then stopped %q, next %v, found %v", from, two.Stopped, two.Next, found)
		}
	}
}

// What the brokers send is counted too, before anything is opened.
func TestTheBytesReadHaveACeiling(t *testing.T) {
	const each = 900 << 10
	g := openMessages(t)
	batches := [][]*kgo.Record{}
	for range 60 {
		batches = append(batches, []*kgo.Record{{Value: make([]byte, each)}})
	}
	g.produce(t, "orders", kgo.NoCompression(), batches...)
	got := askMessages(t, g.host, messagesAsk{Topic: "orders", From: "offset", Search: "absent"})
	if got.Stopped != stoppedBytes || got.Looked > maxFetched/each+1 || len(got.Next) != 1 {
		t.Errorf("stopped %q after %d messages, next %v", got.Stopped, got.Looked, got.Next)
	}
}

// A broker that never sends what it announced is not asked for ever.
func TestAReadThatGoesNowhereEnds(t *testing.T) {
	g := openRig(t, 1)
	g.answerWith(map[int32][]byte{0: nil})
	q := newQuery(messagesAsk{Topic: "orders", From: "offset"}, topicMeta{name: "orders", partitions: []partition{{id: 0}}})
	q.until = time.Now().Add(400 * time.Millisecond)
	if err := linkOf(t, g).with(t.Context(), "demo-main-0", func(ctx context.Context, b broker) error { return q.read(ctx, 0, b) }); err != nil {
		t.Fatal(err)
	}
	if r := q.led[0][0]; q.stopped != "" || r.why == nil || r.why.Code != CodeUnreachable || !strings.Contains(r.why.Message, "offset 0") {
		t.Errorf("stopped %q, %+v", q.stopped, r.why)
	}
	// It may be slow to come back from remote storage: the next page asks again.
	out := Messages{Partitions: map[int]*problem{}}
	if q.gather(&out); !slices.Equal(out.Next, []Place{{0, 0}}) {
		t.Errorf("next %v", out.Next)
	}
}

var codecs = map[string]kgo.CompressionCodec{"gzip": kgo.GzipCompression(), "snappy": kgo.SnappyCompression(),
	"lz4": kgo.Lz4Compression(), "zstd": kgo.ZstdCompression()}

// Many small batches, each within its own limit, that expand to far more than
// a request may hold together.
func TestTheExpansionCeilingHoldsForTheWholeRequest(t *testing.T) {
	const each, count = 900 << 10, 280 // 246 MB once open
	g := openMessages(t)
	batches := [][]*kgo.Record{}
	for i := range count {
		batches = append(batches, []*kgo.Record{{Partition: int32(i % 14), Value: make([]byte, each)}})
	}
	g.produce(t, "orders", kgo.ZstdCompression(), batches...)
	for _, from := range []string{"newest", "offset"} {
		var got Messages
		grew, _ := heapDuring(func() { got = askMessages(t, g.host, messagesAsk{Topic: "orders", From: from, Search: "absent"}) })
		if got.Stopped != stoppedBytes || got.Looked > maxExpanded/each || len(got.Next) == 0 {
			t.Errorf("%s: stopped %q after %d messages, next %v", from, got.Stopped, got.Looked, got.Next)
		}
		t.Logf("%s: the heap grew by %d MB at most", from, grew>>20)
		if grew > 100<<20 {
			t.Errorf("%s: the heap grew by %d MB", from, grew>>20)
		}
	}
}

// A message can be seven bytes: a batch within its limit then holds millions,
// each of them an entry if they were all decoded before any was counted.
func TestMessagesAreCountedAsTheyAreDecoded(t *testing.T) {
	const tiny = 1_500_000
	records := make([]*kgo.Record, tiny)
	for i := range records {
		records[i] = &kgo.Record{}
	}
	raw := batchOf(t, kgo.ZstdCompression(), records)
	records = nil
	g := openMessages(t)
	logs := map[int32][]byte{}
	for p := range int32(14) {
		logs[p] = raw
	}
	g.answerWith(logs)
	var got Messages
	grew, _ := heapDuring(func() { got = askMessages(t, g.host, messagesAsk{Topic: "orders", From: "offset", Search: "absent"}) })
	t.Logf("%d bytes closed, %d messages in each of 14 partitions: %d looked at, the heap grew by %d MiB", len(raw), tiny, got.Looked, grew>>20)
	if got.Stopped != stoppedMessages || got.Looked != maxLooked || len(got.Next) == 0 {
		t.Errorf("stopped %q after %d messages, next %v", got.Stopped, got.Looked, got.Next)
	}
	if grew > 128<<20 {
		t.Errorf("the heap grew by %d MiB", grew>>20)
	}
}

// One batch that expands past maxBatch is gone past and named, in each format,
// and the partition beside it is still read.
func TestABatchThatExpandsTooMuchIsRefused(t *testing.T) {
	for name, codec := range codecs {
		t.Run(name, func(t *testing.T) {
			g := openMessages(t)
			// Written as a broker would hold it: the test's client refuses to
			// make one record this large.
			records := []*kgo.Record{}
			for range 40 {
				records = append(records, &kgo.Record{Value: make([]byte, 500<<10)})
			}
			raw := batchOf(t, codec, records)
			if len(raw) > 2<<20 {
				t.Fatalf("the batch is %d bytes closed", len(raw))
			}
			g.answerWith(map[int32][]byte{0: raw, 1: batchOf(t, codec, numbered(3, 1))})
			got := askMessages(t, g.host, messagesAsk{Topic: "orders", From: "offset"})
			if len(got.Partitions) != 0 || !slices.Equal(got.Skipped, []Skipped{{0, 0, 39}}) || len(got.Next) != 0 {
				t.Errorf("partition 0: %+v, skipped %v, next %v", got.Partitions[0], got.Skipped, got.Next)
			}
			if !slices.Equal(values(got.Messages), []string{"m0", "m1", "m2"}) {
				t.Errorf("beside it: %v", values(got.Messages))
			}
		})
	}
}

// batchOf is one closed batch of records.
func batchOf(t *testing.T, codec kgo.CompressionCodec, records []*kgo.Record) []byte {
	t.Helper()
	inner := []byte{}
	for i, r := range records {
		rec := kmsg.Record{OffsetDelta: int32(i), Key: r.Key, Value: r.Value}
		for _, h := range r.Headers {
			rec.Headers = append(rec.Headers, kmsg.Header{Key: h.Key, Value: h.Value})
		}
		body := rec.AppendTo(nil)[1:] // its length is 0, one byte
		rec.Length = int32(len(body))
		inner = rec.AppendTo(inner)
	}
	c, err := kgo.DefaultCompressor(codec)
	if err != nil {
		t.Fatal(err)
	}
	packed, kind := inner, kgo.CodecNone
	if c != nil {
		packed, kind = c.Compress(new(bytes.Buffer), inner)
	}
	return sealed(kmsg.RecordBatch{Magic: 2, Attributes: int16(kind), LastOffsetDelta: int32(len(records) - 1),
		NumRecords: int32(len(records)), ProducerID: -1, ProducerEpoch: -1, FirstSequence: -1, Records: packed})
}

func sealed(b kmsg.RecordBatch) []byte {
	b.Length = int32(len(b.AppendTo(nil)) - 12)
	b.CRC = int32(crcOf(b.AppendTo(nil)[21:]))
	return b.AppendTo(nil)
}

// endsAt makes the brokers say every partition begins at 0, and where it ends.
func (g *rig) endsAt(end func(partition int32) int64) {
	g.fake.ControlKey(int16(kmsg.ListOffsets), func(r kmsg.Request) (kmsg.Response, error, bool) {
		g.fake.KeepControl()
		req := r.(*kmsg.ListOffsetsRequest)
		resp := req.ResponseKind().(*kmsg.ListOffsetsResponse)
		for _, t := range req.Topics {
			out := kmsg.NewListOffsetsResponseTopic()
			out.Topic = t.Topic
			for _, p := range t.Partitions {
				row := kmsg.NewListOffsetsResponseTopicPartition()
				row.Partition = p.Partition
				row.Offset = 0
				if p.Timestamp == nextOffset {
					row.Offset = end(p.Partition)
				}
				out.Partitions = append(out.Partitions, row)
			}
			resp.Topics = append(resp.Topics, out)
		}
		return resp, nil, true
	})
}

// answerWith makes the brokers answer logs, by partition, whatever offset is
// asked: each is said to end at its last message, or at 1000 when it is empty.
// A partition it does not name is empty.
func (g *rig) answerWith(logs map[int32][]byte) {
	end := func(partition int32) int64 {
		raw, named := logs[partition]
		var b kmsg.RecordBatch
		switch {
		case !named:
			return 0
		case b.ReadFrom(raw) != nil:
			return 1000
		}
		return int64(b.LastOffsetDelta) + 1
	}
	g.endsAt(end)
	g.fake.ControlKey(int16(kmsg.Fetch), func(r kmsg.Request) (kmsg.Response, error, bool) {
		g.fake.KeepControl()
		req := r.(*kmsg.FetchRequest)
		resp := req.ResponseKind().(*kmsg.FetchResponse)
		for _, t := range req.Topics {
			out := kmsg.NewFetchResponseTopic()
			out.Topic, out.TopicID = t.Topic, t.TopicID
			for _, p := range t.Partitions {
				row := kmsg.NewFetchResponseTopicPartition()
				row.Partition, row.RecordBatches = p.Partition, logs[p.Partition]
				row.HighWatermark, row.LastStableOffset = end(p.Partition), end(p.Partition)
				out.Partitions = append(out.Partitions, row)
			}
			resp.Topics = append(resp.Topics, out)
		}
		return resp, nil, true
	})
}

// A batch says how many messages and headers it holds: neither is believed.
func TestABatchIsNotTakenAtItsWord(t *testing.T) {
	good := batchOf(t, kgo.NoCompression(), []*kgo.Record{{Value: []byte("one")}, {Value: []byte("two")}})
	kc, err := kgo.NewClient(kgo.SeedBrokers("127.0.0.1:1"), kgo.MaxDecompressBatchBytes(maxBatch))
	if err != nil {
		t.Fatal(err)
	}
	defer kc.Close()
	run := func(raw []byte, from, to int64) ([]string, int64, error) {
		got := []string{}
		s := scan{budget: newBudget(), widen: func(_, next int64) int64 { return next }, inflate: broker{kc: kc}.inflate(), take: func(r record) bool { got = append(got, string(r.value)); return true }}
		reached, err := s.read(raw, from, to)
		return got, reached, err
	}
	if got, reached, err := run(good, 0, 10); !slices.Equal(got, []string{"one", "two"}) || reached != 2 || err != nil {
		t.Fatalf("%v %d %v", got, reached, err)
	}
	if got, reached, err := run(good, 1, 10); !slices.Equal(got, []string{"two"}) || reached != 2 || err != nil {
		t.Errorf("from 1: %v %d %v", got, reached, err)
	}
	if got, reached, err := run(good, 0, 1); !slices.Equal(got, []string{"one"}) || reached != 1 || err != nil {
		t.Errorf("up to 1: %v %d %v", got, reached, err)
	}
	if got, reached, err := run(append(slices.Clone(good), good[:40]...), 0, 10); len(got) != 2 || reached != 2 || err != nil {
		t.Errorf("cut short: %v %d %v", got, reached, err)
	}
	change := func(f func(*kmsg.RecordBatch)) []byte {
		var b kmsg.RecordBatch
		if err := b.ReadFrom(slices.Clone(good)); err != nil {
			t.Fatal(err)
		}
		f(&b)
		return sealed(b)
	}
	old := slices.Clone(good)
	old[16] = 1
	flipped := slices.Clone(good)
	flipped[len(flipped)-2] ^= 1 // a letter of the last message
	negative := slices.Clone(good)
	copy(negative[8:], []byte{0xff, 0xff, 0xff, 0xff})
	for name, c := range map[string]struct {
		raw  []byte
		want error
	}{
		"a billion messages": {change(func(b *kmsg.RecordBatch) { b.NumRecords = 1 << 30 }), errCorrupt},
		"a billion headers": {change(func(b *kmsg.RecordBatch) {
			b.NumRecords, b.Records = 1, []byte{18, 0, 0, 0, 1, 1, 0x80, 0x80, 0x80, 0x08}
		}), errCorrupt},
		"negative headers": {change(func(b *kmsg.RecordBatch) { b.NumRecords, b.Records = 1, []byte{12, 0, 0, 0, 1, 1, 1} }), errCorrupt},
		"a long message":   {change(func(b *kmsg.RecordBatch) { b.NumRecords, b.Records = 1, []byte{0xfe, 0xff, 0xff, 0xff, 0x0f, 0} }), errCorrupt},
		"a negative end":   {change(func(b *kmsg.RecordBatch) { b.LastOffsetDelta = -5 }), errCorrupt},
		"an unknown codec": {change(func(b *kmsg.RecordBatch) { b.Attributes = 7 }), errCorrupt},
		"a wrong checksum": {flipped, errCorrupt},
		"a negative size":  {negative, errCorrupt},
		"an old format":    {old, errOldFormat},
	} {
		if _, _, err := run(c.raw, 0, 10); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for n := range len(good) {
		_, _, _ = run(good[:n], 0, 10)
	}
}

// A cancelled transaction stays in the log: it is not shown.
func TestACancelledTransactionIsNotShown(t *testing.T) {
	g := openMessages(t)
	cl, err := kgo.NewClient(kgo.SeedBrokers(g.fake.ListenAddrs()...), kgo.TransactionalID("till"),
		kgo.RecordPartitioner(kgo.ManualPartitioner()), kgo.DisableClientMetrics())
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	for i, end := range []kgo.TransactionEndTry{kgo.TryCommit, kgo.TryAbort, kgo.TryCommit} {
		if err := cl.BeginTransaction(); err != nil {
			t.Fatal(err)
		}
		for j := range 3 {
			if err := cl.ProduceSync(ctx, &kgo.Record{Topic: "orders", Value: fmt.Appendf(nil, "t%d-%d", i, j)}).FirstErr(); err != nil {
				t.Fatal(err)
			}
		}
		if err := cl.EndTransaction(ctx, end); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"t0-0", "t0-1", "t0-2", "t2-0", "t2-1", "t2-2"}
	if got := askMessages(t, g.host, messagesAsk{Topic: "orders", From: "offset"}); !slices.Equal(values(got.Messages), want) || len(got.Next) != 0 {
		t.Errorf("oldest first: %v %v", values(got.Messages), got.Next)
	}
	slices.Reverse(want)
	if got := askMessages(t, g.host, messagesAsk{Topic: "orders", From: "newest"}); !slices.Equal(values(got.Messages), want) || len(got.Next) != 0 {
		t.Errorf("newest first: %v %v", values(got.Messages), got.Next)
	}
	// One left open: what follows it is not shown yet, and nothing waits.
	if err := cl.BeginTransaction(); err != nil {
		t.Fatal(err)
	}
	if err := cl.ProduceSync(ctx, &kgo.Record{Topic: "orders", Value: []byte("open")}).FirstErr(); err != nil {
		t.Fatal(err)
	}
	if got := askMessages(t, g.host, messagesAsk{Topic: "orders", From: "newest"}); !slices.Equal(values(got.Messages), want) || got.Stopped != "" {
		t.Errorf("with one open: %v, stopped %q", values(got.Messages), got.Stopped)
	}
}

// No group is joined, made or moved, and the brokers receive reads alone.
func TestReadingMessagesTouchesNoGroup(t *testing.T) {
	g := openMessages(t)
	g.produce(t, "orders", kgo.NoCompression(), numbered(10, 0))
	cl, err := kgo.NewClient(kgo.SeedBrokers(g.fake.ListenAddrs()...), kgo.DisableClientMetrics())
	if err != nil {
		t.Fatal(err)
	}
	defer cl.Close()
	groups := func() string {
		commit := kmsg.NewPtrOffsetFetchRequest()
		commit.Group = "billing"
		grp := kmsg.NewOffsetFetchRequestGroup()
		grp.Group = "billing"
		commit.Groups = append(commit.Groups, grp)
		held, err := commit.RequestWith(t.Context(), cl)
		if err != nil {
			t.Fatal(err)
		}
		list, err := kmsg.NewPtrListGroupsRequest().RequestWith(t.Context(), cl)
		if err != nil {
			t.Fatal(err)
		}
		at := []int64{}
		for _, g := range held.Groups {
			for _, t := range g.Topics {
				for _, p := range t.Partitions {
					at = append(at, p.Offset)
				}
			}
		}
		return fmt.Sprint(at, len(list.Groups))
	}
	commit := kmsg.NewPtrOffsetCommitRequest()
	commit.Group, commit.Generation = "billing", -1
	topic := kmsg.NewOffsetCommitRequestTopic()
	topic.Topic = "orders"
	part := kmsg.NewOffsetCommitRequestTopicPartition()
	part.Offset = 4
	topic.Partitions = append(topic.Partitions, part)
	commit.Topics = append(commit.Topics, topic)
	if _, err := commit.RequestWith(t.Context(), cl); err != nil {
		t.Fatal(err)
	}
	before := groups()
	if !strings.Contains(before, "4") {
		t.Fatalf("the group holds %s", before)
	}
	g.record()
	for _, from := range []string{"newest", "offset", "time"} {
		if got := askMessages(t, g.host, messagesAsk{Topic: "orders", From: from}); len(got.Messages) != 10 {
			t.Errorf("%s: %d messages", from, len(got.Messages))
		}
	}
	sent := slices.Sorted(maps.Keys(g.received()))
	if !slices.Equal(sent, []int16{1, 2, 3, 18}) {
		t.Errorf("the brokers received %v", sent)
	}
	if after := groups(); after != before {
		t.Errorf("the group held %s, then %s", before, after)
	}
}

func TestABrokerThatIsRefusedLeavesTheOthersReadable(t *testing.T) {
	g := openMessages(t)
	for p := range 14 {
		g.produce(t, "orders", kgo.NoCompression(), numbered(1, p))
	}
	g.host.refuse["demo-main-1"] = extension.ErrDenied
	got := askMessages(t, g.host, messagesAsk{Topic: "orders", From: "newest"})
	if len(got.Unread) != 1 || got.Unread[1] == nil || got.Unread[1].Code != CodeTunnelForbidden || len(got.Messages) == 0 || len(got.Messages) >= 14 {
		t.Errorf("%d messages, unread %+v", len(got.Messages), got.Unread)
	}
}

// A broker whose turn came too late is gone on to, not forgotten.
func TestABrokerReachedTooLateIsNext(t *testing.T) {
	q := newQuery(messagesAsk{Topic: "orders", From: "newest"}, topicMeta{name: "orders", partitions: []partition{{id: 0, leader: 7}, {id: 1, leader: 7}}})
	q.until = time.Now().Add(-time.Second)
	if err := q.read(t.Context(), 7, broker{}); err != nil {
		t.Fatal(err)
	}
	out := Messages{Partitions: map[int]*problem{}}
	q.gather(&out)
	if out.Stopped != stoppedTime || !slices.Equal(out.Next, []Place{{0, notStarted}, {1, notStarted}}) {
		t.Errorf("stopped %q, next %v", out.Stopped, out.Next)
	}
}

// The client with makes is what bounds a batch, before it is held.
func TestTheClientRefusesALargeBatch(t *testing.T) {
	c, err := kgo.DefaultCompressor(kgo.ZstdCompression())
	if err != nil {
		t.Fatal(err)
	}
	large, kind := c.Compress(new(bytes.Buffer), make([]byte, maxBatch+1))
	if err := linkOf(t, openRig(t, 1)).with(t.Context(), "demo-main-0", func(_ context.Context, b broker) error {
		if _, err := b.inflate().Decompress(large, kind); !errors.Is(err, kgo.ErrMaxDecompress) {
			t.Errorf("a batch past maxBatch: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
