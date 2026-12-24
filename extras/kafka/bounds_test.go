package kafka

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// rawBroker answers each request with bytes made by hand, as a pod that only
// claims to be a broker could. It returns its address.
func rawBroker(t *testing.T, bodies map[int16][]byte) string {
	t.Helper()
	versions := map[int16]int16{2: 6, 3: 9, 32: 4, 35: 4, 55: 0}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	answer := func(c net.Conn) {
		defer func() { _ = c.Close() }()
		for {
			var size [4]byte
			if _, err := io.ReadFull(c, size[:]); err != nil {
				return
			}
			p := make([]byte, binary.BigEndian.Uint32(size[:]))
			if _, err := io.ReadFull(c, p); err != nil {
				return
			}
			key := int16(binary.BigEndian.Uint16(p))
			head := []byte{}
			body := bodies[key]
			if key == 18 {
				r := kmsg.NewPtrApiVersionsResponse()
				r.Version = int16(binary.BigEndian.Uint16(p[2:]))
				for k, v := range versions {
					a := kmsg.NewApiVersionsResponseApiKey()
					a.ApiKey, a.MaxVersion = k, v
					r.ApiKeys = append(r.ApiKeys, a)
				}
				body = r.AppendTo(nil)
			} else {
				head = []byte{0} // no tag in the header
			}
			out := binary.BigEndian.AppendUint32(nil, uint32(4+len(head)+len(body)))
			out = append(append(out, p[4:8]...), head...)
			if _, err := c.Write(append(out, body...)); err != nil {
				return
			}
		}
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go answer(c)
		}
	}()
	return l.Addr().String()
}

func uvarint(n int) []byte { return binary.AppendUvarint(nil, uint64(n)) }

// The answers that take the most memory for their size, of about size bytes.
var largest = map[string]struct {
	key  int16
	path string
	make func(size int) []byte
}{
	"metadata, topics with nothing in them": {3, "/brokers", func(size int) []byte {
		// One broker, named x, then as many topics as fit.
		b := []byte{0, 0, 0, 0, 2, 0, 0, 0, 0, 2, 'x', 0, 0, 0x23, 0x84, 0, 0, 0, 0, 0, 0, 0}
		n := (size - 40) / 14
		b = append(b, uvarint(n+1)...)
		for i := range n {
			b = binary.BigEndian.AppendUint32(append(b, 0, 0, 5), uint32(i))
			b = append(b, 0, 1, 0, 0, 0, 0, 0)
		}
		return append(b, 0, 0, 0, 0, 0)
	}},
	"metadata, tags nobody knows": {3, "/brokers", func(size int) []byte {
		b := []byte{0, 0, 0, 0, 1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0}
		n := (size - 40) / 5
		b = append(b, uvarint(n)...)
		for i := range n {
			b = append(append(b, uvarint(1<<21+i)...), 0)
		}
		return b
	}},
	"log directories": {35, "/brokers", func(size int) []byte {
		b := []byte{0, 0, 0, 0, 0, 0, 2, 0, 0, 1}
		n := (size - 40) / 3
		b = append(b, uvarint(n+1)...)
		for range n {
			b = append(b, 1, 1, 0)
		}
		return append(b, 0, 0)
	}},
	"settings": {32, "/topic", func(size int) []byte {
		b := []byte{0, 0, 0, 0, 2, 0, 0, 0, 2, 2, 'o'}
		n := (size - 40) / 13
		b = append(b, uvarint(n+1)...)
		for i := range n {
			b = binary.BigEndian.AppendUint32(append(b, 5), uint32(i)|0x41414141)
			b = append(b, 0, 0, 5, 0, 1, 2, 0, 0)
		}
		return append(b, 0, 0)
	}},
}

// oneTopic is the metadata of a broker 0 that holds the topic orders.
func oneTopic() []byte {
	m := kmsg.NewPtrMetadataResponse()
	m.Version = 9
	b := kmsg.NewMetadataResponseBroker()
	b.Host, b.Port = "x", 9092
	topic := kmsg.NewMetadataResponseTopic()
	topic.Topic = kmsg.StringPtr("orders")
	m.Brokers, m.Topics = append(m.Brokers, b), append(m.Topics, topic)
	return m.AppendTo(nil)
}

// heapDuring is the most the heap grew by while f ran, and what f allocated.
func heapDuring(f func()) (peak, allocated uint64) {
	runtime.GC()
	var before, now runtime.MemStats
	runtime.ReadMemStats(&before)
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		var at runtime.MemStats
		for {
			select {
			case <-stop:
				return
			case <-time.After(2 * time.Millisecond):
				runtime.ReadMemStats(&at)
				if at.HeapAlloc > before.HeapAlloc {
					peak = max(peak, at.HeapAlloc-before.HeapAlloc)
				}
			}
		}
	}()
	f()
	close(stop)
	<-done
	runtime.ReadMemStats(&now)
	return peak, now.TotalAlloc - before.TotalAlloc
}

// Four people at once, each given the largest answer that is taken, of the
// kind that takes the most memory. What it all takes stays under this: a
// console is given 1 GiB by default, and it holds much else.
const roomForAnswers = 384 << 20

func TestTheLargestAnswersTogetherStayBounded(t *testing.T) {
	for name, c := range largest {
		t.Run(name, func(t *testing.T) {
			bodies := map[int16][]byte{3: oneTopic(), 35: {0, 0, 0, 0, 0, 0, 1, 0}, 32: {0, 0, 0, 0, 1, 0}}
			bodies[c.key] = c.make(int(answerLimit[c.key]))
			at := rawBroker(t, bodies)
			peak, _ := heapDuring(func() {
				done := make(chan int, 4)
				for range cap(done) {
					go func() {
						rec := serve(strimzi(1, []string{at}), http.MethodPost, demo+c.path, `{"topic":"orders"}`)
						if rec.Body.Len() > 4<<20 {
							t.Errorf("%d bytes were answered", rec.Body.Len())
						}
						done <- rec.Code
					}()
				}
				for range cap(done) {
					<-done
				}
			})
			t.Logf("the heap grew by %d MiB", peak>>20)
			if peak > roomForAnswers {
				t.Errorf("the heap grew by %d MiB, past %d", peak>>20, roomForAnswers>>20)
			}
		})
	}
	if !decoding.TryAcquire(maxDecoding) || !kept.TryAcquire(maxKept) {
		t.Fatal("room was not given back")
	}
	decoding.Release(maxDecoding)
	kept.Release(maxKept)
}

// An answer past its limit is refused on its first bytes, and says so.
func TestAnAnswerPastItsLimitIsNotRead(t *testing.T) {
	for name, c := range largest {
		t.Run(name, func(t *testing.T) {
			bodies := map[int16][]byte{3: oneTopic(), 35: {0, 0, 0, 0, 0, 0, 1, 0}, 32: {0, 0, 0, 0, 1, 0}}
			bodies[c.key] = c.make(int(answerLimit[c.key]) + 100)
			h := strimzi(1, []string{rawBroker(t, bodies)})
			_, allocated := heapDuring(func() {
				rec := serve(h, http.MethodPost, demo+c.path, `{"topic":"orders"}`)
				if !strings.Contains(rec.Body.String(), `"`+CodeTooLarge+`"`) {
					t.Errorf("answered %d %.300s", rec.Code, rec.Body)
				}
			})
			if allocated > uint64(answerLimit[c.key]) && allocated > 8<<20 {
				t.Errorf("%d MiB were allocated for it", allocated>>20)
			}
		})
	}
}

func TestEveryReadHasALimitOfItsOwn(t *testing.T) {
	for key := range readOnly {
		if n := answerLimit[key]; n <= 0 || n > maxAnswer {
			t.Errorf("%s: %d", kmsg.NameForKey(key), n)
		}
	}
	if len(answerLimit) != len(readOnly) {
		t.Errorf("%d limits for %d reads", len(answerLimit), len(readOnly))
	}
}

// A broker that announces an answer and never sends it holds no room back.
func TestABrokerThatStallsHoldsNoRoom(t *testing.T) {
	near, far := net.Pipe()
	defer func() { _, _ = near.Close(), far.Close() }()
	g := &guarded{Conn: near, in: &intake{ctx: t.Context()}, asked: []int16{35}}
	go func() { _, _ = far.Write(append([]byte{0, 0, 4, 0}, make([]byte, 1000)...)) }()
	body := make([]byte, 2048)
	if n, err := io.ReadFull(g, body[:1004]); n != 1004 || err != nil {
		t.Fatalf("read %d, %v", n, err)
	}
	if !decoding.TryAcquire(maxDecoding) {
		t.Fatal("room is held for an answer that is not there")
	}
	decoding.Release(maxDecoding)
	go func() { _, _ = far.Write(make([]byte, 24+4)) }()
	if n, err := g.Read(body); n != 24 || err != nil {
		t.Fatalf("read %d, %v: past the end of the answer", n, err)
	}
	if decoding.TryAcquire(maxDecoding) {
		t.Fatal("no room is held for an answer that is there")
	}
	g.in.release()
	// What follows answers nothing.
	if _, err := io.ReadFull(g, body[:4]); err == nil {
		t.Error("an answer to nothing was read")
	}
}

// Metadata that would name more than this console holds is refused whole.
func TestTooManyNamesAreRefused(t *testing.T) {
	metadata := func(topics, holders int) []byte {
		m := kmsg.NewPtrMetadataResponse()
		m.Version = 9
		for i := range topics {
			topic := kmsg.NewMetadataResponseTopic()
			topic.Topic = kmsg.StringPtr("t")
			if i == 0 {
				p := kmsg.NewMetadataResponseTopicPartition()
				for id := range holders {
					p.Replicas = append(p.Replicas, int32(id))
				}
				topic.Partitions = append(topic.Partitions, p)
			}
			m.Topics = append(m.Topics, topic)
		}
		return m.AppendTo(nil)
	}
	for name, c := range map[string]struct {
		topics, holders int
		taken           bool
	}{"few": {2, 3, true}, "topics": {maxNamedTopics + 1, 1, false}, "brokers": {1, maxNamedBrokers + 1, false}} {
		h := strimzi(1, []string{rawBroker(t, map[int16][]byte{3: metadata(c.topics, c.holders), 35: {0, 0, 0, 0, 0, 0, 1, 0}})})
		rec := serve(h, http.MethodPost, demo+"/brokers", "")
		if (rec.Code == http.StatusOK) != c.taken || (!c.taken && !strings.Contains(rec.Body.String(), CodeTooLarge)) {
			t.Errorf("%s: %d %.200s", name, rec.Code, rec.Body)
		}
	}
}

func TestSettingsHaveACeiling(t *testing.T) {
	g := openRig(t, 1)
	g.fake.ControlKey(32, func(r kmsg.Request) (kmsg.Response, error, bool) {
		g.fake.KeepControl()
		resp := r.ResponseKind().(*kmsg.DescribeConfigsResponse)
		res := kmsg.NewDescribeConfigsResponseResource()
		for i := range maxConfigs + 7 {
			c := kmsg.NewDescribeConfigsResponseResourceConfig()
			c.Name, c.Value = "b", kmsg.StringPtr("v")
			if i == 0 {
				c.Name, c.Value = "a", kmsg.StringPtr(strings.Repeat("é", maxConfigValue))
			}
			res.Configs = append(res.Configs, c)
		}
		resp.Resources = append(resp.Resources, res)
		return resp, nil, true
	})
	d := readOne(t, g.host, "orders")
	if len(d.Config) != maxConfigs || d.ConfigCount != maxConfigs+7 {
		t.Errorf("%d settings of %d", len(d.Config), d.ConfigCount)
	}
	if c := d.Config[0]; !c.Cut || len(*c.Value) != maxConfigValue || d.Config[1].Cut {
		t.Errorf("the first value has %d bytes, cut %v", len(*c.Value), c.Cut)
	}
}

// What with hands over is bounded in time, and dead once it returns.
func TestABrokerIsLeftWithItsTunnel(t *testing.T) {
	l := linkOf(t, openRig(t, 1))
	var kept broker
	if err := l.with(t.Context(), "demo-main-0", func(ctx context.Context, b broker) error {
		kept = b
		if at, ok := ctx.Deadline(); !ok || time.Until(at) > 10*time.Second {
			t.Errorf("a broker is given until %v", at)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := kept.ask(t.Context(), kmsg.NewPtrMetadataRequest()); !errors.Is(err, kgo.ErrClientClosed) {
		t.Errorf("the client answers after its tunnel: %v", err)
	}
}
