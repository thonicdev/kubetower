package kafka

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// fetchedOf is an answer of two partitions, the first with cancelled
// transactions and no batch, the second with a batch.
func fetchedOf(version int16, cancelled int, batches []byte) *kmsg.FetchResponse {
	resp := kmsg.NewPtrFetchResponse()
	resp.Version = version
	topic := kmsg.NewFetchResponseTopic()
	topic.Topic = "orders"
	for id := range int32(2) {
		p := kmsg.NewFetchResponseTopicPartition()
		p.Partition, p.HighWatermark, p.LastStableOffset = 4+id, 90, 80
		if id == 0 {
			for i := range cancelled {
				p.AbortedTransactions = append(p.AbortedTransactions, kmsg.FetchResponseTopicPartitionAbortedTransaction{ProducerID: int64(i), FirstOffset: int64(100 - i)})
			}
		} else {
			p.RecordBatches = batches
		}
		topic.Partitions = append(topic.Partitions, p)
	}
	resp.Topics = append(resp.Topics, topic)
	return resp
}

// fetched reads what the client's own decoder does, in every version sent, and
// an answer cut anywhere is an error.
func TestAFetchIsReadAsTheClientDoes(t *testing.T) {
	top, _ := versions().LookupMaxKeyVersion(fetchKey)
	for version := readOnly[fetchKey]; version <= top; version++ {
		raw := fetchedOf(version, 3, []byte("batches")).AppendTo(nil)
		var model kmsg.FetchResponse
		model.Version = version
		if err := model.ReadFrom(raw); err != nil {
			t.Fatal(err)
		}
		read := func(raw []byte) (*fetched, error) {
			req := kmsg.NewPtrFetchRequest()
			req.Version = version
			f := fetchRequest{req}.ResponseKind().(*fetched)
			return f, f.ReadFrom(raw)
		}
		f, err := read(raw)
		if err != nil || len(f.parts) != 2 {
			t.Fatalf("version %d: %v, %+v", version, err, f.parts)
		}
		for i, p := range f.parts {
			want := model.Topics[0].Partitions[i]
			if p.id != int(want.Partition) || p.code != want.ErrorCode || !bytes.Equal(p.batches, want.RecordBatches) || len(p.cancelled()) != len(want.AbortedTransactions) {
				t.Errorf("version %d: %+v, want %+v", version, p, want)
			}
		}
		if got := f.parts[0].cancelled(); !slices.Equal(got, []cancelled{{2, 98}, {1, 99}, {0, 100}}) {
			t.Errorf("version %d: cancelled %v", version, got)
		}
		for n := range raw {
			if _, err := read(raw[:n]); err == nil {
				t.Errorf("version %d: %d bytes of %d were taken for all", version, n, len(raw))
			}
		}
	}
}

// The start of an answer too large says which batch made it so, in every
// version, or that it does not.
func TestTheStartOfALargeAnswer(t *testing.T) {
	at := func(first int64, raw []byte) []byte {
		out := slices.Clone(raw)
		binary.BigEndian.PutUint64(out, uint64(first))
		return out
	}
	large := batchOf(t, kgo.NoCompression(), []*kgo.Record{{Value: make([]byte, 3<<20)}, {Value: make([]byte, 2<<20)}})
	small := batchOf(t, kgo.NoCompression(), []*kgo.Record{{Value: []byte("v")}})
	old := slices.Clone(large)
	old[16] = 1
	top, _ := versions().LookupMaxKeyVersion(fetchKey)
	for version := readOnly[fetchKey]; version <= top; version++ {
		start := func(resp *kmsg.FetchResponse) []byte { return resp.AppendTo([]byte{0, 0, 0, 7}) }
		whole := start(fetchedOf(version, 9, at(40, large)))
		if got := startOf(bytes.NewReader(whole), version); got.why != nil || got.partition != 5 || got.first != 40 || got.last != 41 {
			t.Errorf("version %d: %+v", version, got)
		}
		for n := range 250 {
			if got := startOf(bytes.NewReader(whole[:n]), version); got.why == nil {
				t.Fatalf("version %d: %d bytes were enough: %+v", version, n, got)
			}
		}
		for name, c := range map[string]struct {
			raw  []byte
			want error
		}{
			"a small batch first": {start(fetchedOf(version, 0, append(slices.Clone(small), large...))), errCorrupt},
			"an old format":       {start(fetchedOf(version, 0, old)), errOldFormat},
			"no batch":            {start(fetchedOf(version, 9, nil)), errCorrupt},
			"too much before it":  {start(fetchedOf(version, maxStart/abortedSize, large)), nil},
		} {
			if got := startOf(bytes.NewReader(c.raw), version); got.why == nil || (c.want != nil && !errors.Is(got.why, c.want)) || !errors.Is(got, errTooLarge) {
				t.Errorf("version %d, %s: %+v", version, name, got)
			}
		}
	}
}

// A fetch as a replica would tell the leader how far that replica is.
func TestAFetchIsAConsumers(t *testing.T) {
	for version := int16(0); version <= kmsg.NewPtrFetchRequest().MaxVersion(); version++ {
		for _, replica := range []int32{-2, -1, 0, 3} {
			for _, id := range []string{"", "kubetower"} {
				req := kmsg.NewPtrFetchRequest()
				req.SetVersion(version)
				req.ReplicaID = replica
				raw := kmsg.NewRequestFormatter(kmsg.FormatterClientID(id)).AppendRequest(nil, req, 7)
				if err := allowed(raw, false); (err == nil) != (replica == -1 && version >= 4 && version <= 11) {
					t.Errorf("version %d, replica %d: %v", version, replica, err)
				}
			}
		}
	}
}

// holds makes the brokers answer Fetch as Kafka does from the batches of each
// partition: from the batch that holds the offset asked, the first one whole
// whatever its size, and those after it within what was asked. It returns how
// many times they were asked.
func (g *rig) holds(t *testing.T, logs map[int32][][]byte) func() int {
	t.Helper()
	type span struct {
		first, last int64
		raw         []byte
	}
	held, asked := map[int32][]span{}, 0
	var mu sync.Mutex
	ends := map[int32]int64{}
	for id, batches := range logs {
		next := int64(0)
		for _, raw := range batches {
			raw = slices.Clone(raw)
			binary.BigEndian.PutUint64(raw, uint64(next))
			last := next + int64(binary.BigEndian.Uint32(raw[23:]))
			held[id] = append(held[id], span{next, last, raw})
			next = last + 1
		}
		ends[id] = next
	}
	g.endsAt(func(partition int32) int64 { return ends[partition] })
	g.fake.ControlKey(fetchKey, func(r kmsg.Request) (kmsg.Response, error, bool) {
		g.fake.KeepControl()
		mu.Lock()
		asked++
		mu.Unlock()
		req := r.(*kmsg.FetchRequest)
		resp := req.ResponseKind().(*kmsg.FetchResponse)
		topic := kmsg.NewFetchResponseTopic()
		topic.Topic = "orders"
		sent := 0
		for _, p := range req.Topics[0].Partitions {
			row := kmsg.NewFetchResponseTopicPartition()
			row.Partition, row.RecordBatches = p.Partition, []byte{}
			mine := 0
			for _, s := range held[p.Partition] {
				if s.last < p.FetchOffset {
					continue
				}
				if sent > 0 && (sent+len(s.raw) > int(req.MaxBytes) || mine+len(s.raw) > int(p.PartitionMaxBytes)) {
					break
				}
				row.RecordBatches = append(row.RecordBatches, s.raw...)
				sent, mine = sent+len(s.raw), mine+len(s.raw)
			}
			topic.Partitions = append(topic.Partitions, row)
		}
		resp.Topics = append(resp.Topics, topic)
		return resp, nil, true
	})
	return func() int { mu.Lock(); defer mu.Unlock(); return asked }
}

// A batch too large to be sent, or to be opened, is named and gone past both
// ways, whether or not the tunnel ends with the connection it cost.
func TestALargeBatchIsGonePast(t *testing.T) {
	few := func(names ...string) []byte {
		out := []*kgo.Record{}
		for _, n := range names {
			out = append(out, &kgo.Record{Value: []byte(n)})
		}
		return batchOf(t, kgo.NoCompression(), out)
	}
	sent := batchOf(t, kgo.NoCompression(), slices.Repeat([]*kgo.Record{{Value: make([]byte, 1<<20)}}, 5))
	opened := batchOf(t, kgo.ZstdCompression(), slices.Repeat([]*kgo.Record{{Value: make([]byte, 1<<20)}}, 17))
	for _, c := range []struct {
		name    string
		log     [][]byte
		want    []string
		skipped []Skipped
	}{
		{"past what is sent", [][]byte{few("a", "b"), sent, few("c", "d")}, []string{"a", "b", "c", "d"}, []Skipped{{0, 2, 6}}},
		{"past what is opened", [][]byte{few("a", "b"), opened, few("c", "d")}, []string{"a", "b", "c", "d"}, []Skipped{{0, 2, 18}}},
		{"both, and nothing around", [][]byte{sent, opened}, []string{}, []Skipped{{0, 0, 4}, {0, 5, 21}}},
		{"three in a row", [][]byte{few("a"), sent, sent, sent, few("b")}, []string{"a", "b"}, []Skipped{{0, 1, 5}, {0, 6, 10}, {0, 11, 15}}},
	} {
		for _, from := range []string{"newest", "offset"} {
			for _, fragile := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s, %s, fragile %v", c.name, from, fragile), func(t *testing.T) {
					g := openRig(t, 1)
					g.host.setting, g.host.fragile = "on", fragile
					asked := g.holds(t, map[int32][][]byte{0: c.log, 1: {few("beside")}})
					got := askMessages(t, g.host, messagesAsk{Topic: "orders", From: from})
					seen := []string{}
					for _, m := range got.Messages {
						if m.Partition == 0 {
							seen = append(seen, string(m.Value))
						}
					}
					if from == "newest" {
						slices.Reverse(seen)
					}
					if !slices.Equal(seen, c.want) || !slices.Equal(got.Skipped, c.skipped) || len(got.Messages) != len(c.want)+1 {
						t.Errorf("shown %v of %d, skipped %v", seen, len(got.Messages), got.Skipped)
					}
					if len(got.Next) != 0 || got.Stopped != "" || len(got.Unread) != 0 || len(got.Partitions) != 0 {
						t.Errorf("next %v, stopped %q, unread %v, partitions %v", got.Next, got.Stopped, got.Unread, got.Partitions)
					}
					t.Logf("%d fetches, %d tunnels", asked(), len(g.host.opened))
					if len(g.host.opened) > 1+len(c.skipped) || g.host.peak > maxTunnels {
						t.Errorf("tunnels %v, %d at once", g.host.opened, g.host.peak)
					}
				})
			}
		}
	}
}

// More of them than a page has room for: the pages go on past them all the
// same, and each is named once.
func TestManyLargeBatchesAreGonePast(t *testing.T) {
	g := openRig(t, 1)
	g.host.setting = "on"
	sent := batchOf(t, kgo.NoCompression(), slices.Repeat([]*kgo.Record{{Value: make([]byte, 1<<20)}}, 5))
	g.holds(t, map[int32][][]byte{0: slices.Repeat([][]byte{sent}, 20)})
	for _, from := range []string{"newest", "offset"} {
		ask, named, pages := messagesAsk{Topic: "orders", From: from}, map[int64]int{}, 0
		for {
			got := askMessages(t, g.host, ask)
			for _, s := range got.Skipped {
				named[s.First]++
			}
			if pages++; pages > 5 || len(got.Skipped) == 0 {
				t.Fatalf("%s: page %d, skipped %v, stopped %q", from, pages, got.Skipped, got.Stopped)
			}
			if ask.At = got.Next; len(got.Next) == 0 {
				break
			}
		}
		if len(named) != 20 {
			t.Errorf("%s: %d were named", from, len(named))
		}
		for first, times := range named {
			if times != 1 {
				t.Errorf("%s: the one at %d was named %d times", from, first, times)
			}
		}
	}
}

// A batch gone past beyond the last message shown is the next page's to name.
func TestASkippedBatchIsNamedWhereItIsReached(t *testing.T) {
	one := func(v string) []byte { return batchOf(t, kgo.NoCompression(), []*kgo.Record{{Value: []byte(v)}}) }
	large := batchOf(t, kgo.NoCompression(), slices.Repeat([]*kgo.Record{{Value: make([]byte, 1<<20)}}, 5))
	g := openRig(t, 1)
	g.host.setting = "on"
	g.holds(t, map[int32][][]byte{0: {batchOf(t, kgo.NoCompression(), numbered(pageMessages, 0))}, 1: {one("a"), large, one("b")}})
	for _, from := range []string{"newest", "offset"} {
		ask := messagesAsk{Topic: "orders", From: from}
		first := askMessages(t, g.host, ask)
		ask.At = first.Next
		second := askMessages(t, g.host, ask)
		if len(first.Messages) != pageMessages || len(first.Skipped) != 0 || len(second.Messages) != 2 || !slices.Equal(second.Skipped, []Skipped{{1, 1, 5}}) {
			t.Errorf("%s: %d messages and %v, then %d and %v", from, len(first.Messages), first.Skipped, len(second.Messages), second.Skipped)
		}
	}
}

// No batch in the start of an answer too large: the partition is named, and
// those beside it are read.
func TestAnAnswerWithNoBatchInItsStart(t *testing.T) {
	g := openRig(t, 1)
	g.host.setting = "on"
	g.fake.ControlKey(fetchKey, func(r kmsg.Request) (kmsg.Response, error, bool) {
		g.fake.KeepControl()
		req := r.(*kmsg.FetchRequest)
		if req.Topics[0].Partitions[0].Partition != 0 {
			return nil, nil, false
		}
		resp := fetchedOf(req.Version, 300_000, nil)
		resp.Topics[0].Partitions[0].Partition = 0
		return resp, nil, true
	})
	g.holds(t, map[int32][][]byte{0: {batchOf(t, kgo.NoCompression(), numbered(2, 0))}, 1: {batchOf(t, kgo.NoCompression(), numbered(3, 1))}})
	got := askMessages(t, g.host, messagesAsk{Topic: "orders", From: "newest"})
	if why := got.Partitions[0]; why == nil || why.Code != CodeBatchTooLarge || !strings.Contains(why.Message, "offset 1") {
		t.Errorf("partition 0: %+v", why)
	}
	if !slices.Equal(values(got.Messages), []string{"m2", "m1", "m0"}) || len(got.Next) != 0 {
		t.Errorf("beside it: %v, next %v", values(got.Messages), got.Next)
	}
}

// A broker that holds the console to a quota answers with nothing and a delay:
// it is asked again, however often it does.
func TestAQuotaIsWaitedFor(t *testing.T) {
	g := openRig(t, 1)
	g.host.setting = "on"
	held := 0
	g.fake.ControlKey(fetchKey, func(r kmsg.Request) (kmsg.Response, error, bool) {
		if held++; held > 2*maxNothing {
			return nil, nil, false
		}
		g.fake.KeepControl()
		resp := fetchedOf(r.(*kmsg.FetchRequest).Version, 0, nil)
		resp.ThrottleMillis = 1
		return resp, nil, true
	})
	g.holds(t, map[int32][][]byte{0: {batchOf(t, kgo.NoCompression(), numbered(2, 0))}})
	got := askMessages(t, g.host, messagesAsk{Topic: "orders", From: "newest"})
	if !slices.Equal(values(got.Messages), []string{"m1", "m0"}) || len(got.Partitions) != 0 {
		t.Errorf("%v, partitions %v", values(got.Messages), got.Partitions[0])
	}
}

// The largest messages there are: a page holds as many as an answer may, and
// the next one starts with the first that did not fit.
func TestAPageIsNoLargerThanAnAnswer(t *testing.T) {
	g := openMessages(t)
	headers := []kgo.RecordHeader{}
	for i := range maxHeaders {
		headers = append(headers, kgo.RecordHeader{Key: fmt.Sprintf("%0*d", maxHeader+5, i), Value: make([]byte, maxHeader+7)})
	}
	batches, want := [][]*kgo.Record{}, []string{}
	for i := range 60 {
		batches = append(batches, []*kgo.Record{{Partition: int32(i % 2), Key: make([]byte, maxKey+1), Value: make([]byte, maxValue+1), Headers: headers}})
		want = append(want, fmt.Sprintf("%d/%d", i%2, i/2))
	}
	g.produce(t, "orders", kgo.ZstdCompression(), batches...)
	for _, from := range []string{"newest", "offset"} {
		b := follow(t, g, messagesAsk{Topic: "orders", From: from}, 6)
		b.once(t, want)
		if first := b.pages[0]; first.Stopped != stoppedSize || len(first.Messages) < 20 {
			t.Errorf("%s: stopped %q after %d messages", from, first.Stopped, len(first.Messages))
		}
		m := b.pages[0].Messages[0]
		if h := m.Headers[0]; len(h.Key) != maxHeader || h.KeySize != maxHeader+5 || len(h.Value) != maxHeader || h.Size != maxHeader+7 ||
			len(m.Key) != maxKey || m.KeySize != maxKey+1 || len(m.Value) != maxValue || m.ValueSize != maxValue+1 {
			t.Errorf("%s: what is cut is not said", from)
		}
	}
}

// A header's key may be as large as a batch: its start is kept, and its size.
func TestAHeadersKeyIsCut(t *testing.T) {
	g := openMessages(t)
	raw := batchOf(t, kgo.ZstdCompression(), []*kgo.Record{{Value: []byte("v"), Headers: []kgo.RecordHeader{{Key: strings.Repeat("k", 12<<20)}}}})
	g.answerWith(map[int32][]byte{0: raw})
	got := askMessages(t, g.host, messagesAsk{Topic: "orders", From: "newest"}).Messages
	if len(got) != 1 || len(got[0].Headers) != 1 || len(got[0].Headers[0].Key) != maxHeader || got[0].Headers[0].KeySize != 12<<20 {
		t.Errorf("%d messages", len(got))
	}
}

func TestMessagesTakeAPlace(t *testing.T) {
	wait := placeWait
	placeWait = 0
	t.Cleanup(func() { placeWait = wait })
	g := openMessages(t)
	for i := range maxPlaces {
		leave, ok := reading.take(t.Context(), fmt.Sprint("other", i))
		if !ok {
			t.Fatal("no place")
		}
		defer leave()
	}
	refusedWith(t, serve(g.host, http.MethodPost, demo+"/messages", `{"topic":"orders","from":"newest"}`), http.StatusTooManyRequests, CodeBusy)
	if len(g.host.opened) != 0 {
		t.Errorf("tunnels opened: %v", g.host.opened)
	}
}

// Every place taken twice over by the costliest messages, with reads of the
// topic itself among them.
func TestMessagesReadTogetherStayBounded(t *testing.T) {
	g := openMessages(t)
	batches := [][]*kgo.Record{}
	for i := range 280 {
		batches = append(batches, []*kgo.Record{{Partition: int32(i % 14), Value: make([]byte, 900<<10)}})
	}
	g.produce(t, "orders", kgo.ZstdCompression(), batches...)
	tiny := make([]*kgo.Record, 1_500_000)
	for i := range tiny {
		tiny[i] = &kgo.Record{}
	}
	wide := []*kgo.Record{}
	for range 15 {
		wide = append(wide, &kgo.Record{Value: make([]byte, 1<<20)})
	}
	for name, raw := range map[string][]byte{"many batches": nil, "tiny messages": batchOf(t, kgo.ZstdCompression(), tiny), "wide batches": batchOf(t, kgo.ZstdCompression(), wide),
		"wide batches, gzip": batchOf(t, kgo.GzipCompression(), wide), "wide batches, lz4": batchOf(t, kgo.Lz4Compression(), wide), "wide batches, snappy": batchOf(t, kgo.SnappyCompression(), wide)} {
		t.Run(name, func(t *testing.T) {
			g := g
			if raw != nil {
				g = openMessages(t)
				logs := map[int32][][]byte{}
				for p := range int32(14) {
					logs[p] = slices.Repeat([][]byte{raw}, 5)
				}
				g.holds(t, logs)
			}
			peak, _ := heapDuring(func() {
				var wg sync.WaitGroup
				for i := range 2 * maxPlaces {
					wg.Go(func() {
						path, body := "/messages", `{"topic":"orders","from":"newest","search":"absent"}`
						if i%4 == 3 {
							path, body = "/topic", `{"topic":"orders"}`
						}
						rec := serve(g.host, http.MethodPost, demo+path, body, func(r *http.Request) {
							r.AddCookie(&http.Cookie{Name: "kubetower_session", Value: fmt.Sprint(i)})
						})
						if rec.Code != http.StatusOK && rec.Code != http.StatusTooManyRequests {
							t.Errorf("answered %d %.300s", rec.Code, rec.Body)
						}
					})
				}
				wg.Wait()
			})
			t.Logf("the heap grew by %d MiB", peak>>20)
			if peak > roomForAnswers {
				t.Errorf("the heap grew by %d MiB, past %d", peak>>20, roomForAnswers>>20)
			}
			allPlaces(t)
		})
	}
}

// What is read of a topic is written to no log.
func TestNothingIsLogged(t *testing.T) {
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(name, "_test.go") && regexp.MustCompile(`"log(/slog)?"|klog|kgo\.WithLogger|os\.Std|fmt\.Print`).Match(raw) {
			t.Errorf("%s can write to a log", name)
		}
	}
}
