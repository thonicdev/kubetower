package kafka

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// rawBroker answers each request with what answers holds for it, whatever was
// asked, as a pod that only claims to be a broker could; a request it holds
// nothing for is never answered. It returns its address.
func rawBroker(t *testing.T, answers map[int16]kmsg.Response) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	var mu sync.Mutex
	encoded := map[[2]int16][]byte{}
	body := func(key, version int16) []byte {
		mu.Lock()
		defer mu.Unlock()
		at := [2]int16{key, version}
		if encoded[at] != nil {
			return encoded[at]
		}
		resp := answers[key]
		if key == 18 {
			r := kmsg.NewPtrApiVersionsResponse()
			for k := range readOnly {
				a := kmsg.NewApiVersionsResponseApiKey()
				a.ApiKey, a.MaxVersion = k, kmsg.RequestForKey(k).MaxVersion()
				r.ApiKeys = append(r.ApiKeys, a)
			}
			resp = r
		}
		if resp == nil {
			return nil
		}
		resp.SetVersion(version)
		out := []byte{}
		if resp.IsFlexible() && key != 18 {
			out = append(out, 0) // no tag in the header
		}
		encoded[at] = resp.AppendTo(out)
		return encoded[at]
	}
	serve := func(c net.Conn) {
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
			out := body(int16(binary.BigEndian.Uint16(p)), int16(binary.BigEndian.Uint16(p[2:])))
			if out == nil {
				_, _ = io.Copy(io.Discard, c)
				return
			}
			head := append(binary.BigEndian.AppendUint32(nil, uint32(4+len(out))), p[4:8]...)
			if _, err := (&net.Buffers{head, out}).WriteTo(c); err != nil {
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
			go serve(c)
		}
	}()
	return l.Addr().String()
}

// described is the metadata of a broker 0, with one topic of n partitions kept
// on replicas.
func described(n int, replicas ...int32) *kmsg.MetadataResponse {
	m := kmsg.NewPtrMetadataResponse()
	b := kmsg.NewMetadataResponseBroker()
	b.Host, b.Port = "x", 9092
	topic := kmsg.NewMetadataResponseTopic()
	topic.Topic = kmsg.StringPtr("orders")
	for i := range n {
		p := kmsg.NewMetadataResponseTopicPartition()
		p.Partition, p.Leader, p.Replicas, p.ISR = int32(i), 0, replicas, replicas
		topic.Partitions = append(topic.Partitions, p)
	}
	m.Brokers, m.Topics = append(m.Brokers, b), append(m.Topics, topic)
	return m
}

// dirsOf is one log directory that holds n topics, each with replicas of them,
// and a tag nobody knows on every one.
func dirsOf(n, replicas int, name string) *kmsg.DescribeLogDirsResponse {
	var odd kmsg.Tags
	odd.Set(9, nil)
	r, d := kmsg.NewPtrDescribeLogDirsResponse(), kmsg.NewDescribeLogDirsResponseDir()
	d.Topics = make([]kmsg.DescribeLogDirsResponseDirTopic, n)
	for i := range d.Topics {
		d.Topics[i].Topic, d.Topics[i].UnknownTags = name, odd
		d.Topics[i].Partitions = make([]kmsg.DescribeLogDirsResponseDirTopicPartition, replicas)
		for k := range d.Topics[i].Partitions {
			d.Topics[i].Partitions[k].Partition, d.Topics[i].Partitions[k].UnknownTags = int32(k), odd
		}
	}
	r.Dirs = append(r.Dirs, d)
	return r
}

// The answers that take the most memory for their size, each just under its
// limit once times is 1, and well past it at 2.
var largest = map[string]struct {
	path    string
	status  int
	answers func(times int) map[int16]kmsg.Response
}{
	"partitions, and as many sizes": {"/brokers", http.StatusOK, func(times int) map[int16]kmsg.Response {
		return map[int16]kmsg.Response{3: described(times*120_000, 0), 35: dirsOf(1, times*170_000, "orders"), 55: kmsg.NewPtrDescribeQuorumResponse()}
	}},
	"topics with one partition": {"/brokers", http.StatusOK, func(times int) map[int16]kmsg.Response {
		m := described(0)
		m.Topics = nil
		for i := range times * maxNamedTopics {
			topic := described(1, 0).Topics[0]
			topic.Topic = kmsg.StringPtr(fmt.Sprintf("t%032d", i))
			m.Topics = append(m.Topics, topic)
		}
		return map[int16]kmsg.Response{3: m, 35: dirsOf(times*800_000, 0, ""), 55: kmsg.NewPtrDescribeQuorumResponse()}
	}},
	"topics with nothing in them": {"/brokers", http.StatusBadGateway, func(times int) map[int16]kmsg.Response {
		m := described(0)
		m.Topics = make([]kmsg.MetadataResponseTopic, times*290_000)
		for i := range m.Topics {
			m.Topics[i].Topic = kmsg.StringPtr("t")
		}
		return map[int16]kmsg.Response{3: m}
	}},
	"one topic, all of it": {"/topic", http.StatusOK, func(times int) map[int16]kmsg.Response {
		offsets, topic := kmsg.NewPtrListOffsetsResponse(), kmsg.NewListOffsetsResponseTopic()
		topic.Topic = "orders"
		topic.Partitions = make([]kmsg.ListOffsetsResponseTopicPartition, times*40_000)
		for i := range topic.Partitions {
			topic.Partitions[i].Partition = int32(i)
		}
		offsets.Topics = append(offsets.Topics, topic)
		configs, res := kmsg.NewPtrDescribeConfigsResponse(), kmsg.NewDescribeConfigsResponseResource()
		res.Configs = make([]kmsg.DescribeConfigsResponseResourceConfig, times*17_000)
		for i := range res.Configs {
			res.Configs[i].Name = "\x01"
		}
		configs.Resources = append(configs.Resources, res)
		return map[int16]kmsg.Response{3: described(times*120_000, 0), 2: offsets, 32: configs, 35: dirsOf(1, times*170_000, "orders")}
	}},
	"groups, their members and their offsets": {"/groups", http.StatusOK, func(times int) map[int16]kmsg.Response {
		return groupsOf(times*36_000, times*13_000, times*47_000)
	}},
	"a group, its members and its offsets": {"/group", http.StatusOK, func(times int) map[int16]kmsg.Response {
		return groupsOf(times*36_000, times*13_000, times*47_000)
	}},
	"groups, one of as many topics":      {"/groups", http.StatusOK, manyTopics},
	"a group of as many topics":          {"/group", http.StatusOK, manyTopics},
	"a group of too many partitions":     {"/group", http.StatusBadGateway, manyAssigned},
	"groups, one of too many partitions": {"/groups", http.StatusOK, manyAssigned},
	"a group of the newer protocol":      {"/group", http.StatusBadGateway, manyAssignedNewly},
	"groups, one of the newer protocol":  {"/groups", http.StatusOK, manyAssignedNewly},
}

// groupsOf is a broker that names groups, one of which has members, and has
// offsets of each.
func groupsOf(groups, members, offsets int) map[int16]kmsg.Response {
	m := described(1, 0)
	m.AuthorizedOperations = 1 << kmsg.ACLOperationDescribe
	kept := described(1, 0).Topics[0]
	kept.Topic = kmsg.StringPtr(offsetsTopic)
	m.Topics = append(m.Topics, kept)
	list := kmsg.NewPtrListGroupsResponse()
	list.Groups = make([]kmsg.ListGroupsResponseGroup, groups)
	for i := range list.Groups {
		list.Groups[i].Group = fmt.Sprintf("g%d", i)
	}
	one := kmsg.NewDescribeGroupsResponseGroup()
	one.Group, one.State, one.ProtocolType = "g0", "Stable", "consumer"
	a := kmsg.NewConsumerMemberAssignment()
	a.Topics = []kmsg.ConsumerMemberAssignmentTopic{{Topic: "orders", Partitions: make([]int32, 30)}}
	one.Members = make([]kmsg.DescribeGroupsResponseGroupMember, members)
	for i := range one.Members {
		one.Members[i].MemberAssignment = a.AppendTo(nil)
	}
	describe := kmsg.NewPtrDescribeGroupsResponse()
	describe.Groups = append(describe.Groups, one)
	fetch, topic := kmsg.NewPtrOffsetFetchResponse(), kmsg.NewOffsetFetchResponseTopic()
	topic.Topic = "orders"
	topic.Partitions = make([]kmsg.OffsetFetchResponseTopicPartition, offsets)
	for i := range topic.Partitions {
		topic.Partitions[i].Partition = int32(i)
	}
	fetch.Topics = append(fetch.Topics, topic)
	return map[int16]kmsg.Response{2: kmsg.NewPtrListOffsetsResponse(), 3: m, 9: fetch, 15: describe, 16: list}
}

// heapDuring is the most the heap grew by while f ran, and what f allocated.
// The collector runs often, so the first is what was held and little else.
func heapDuring(f func()) (peak, allocated uint64) {
	defer debug.SetGCPercent(debug.SetGCPercent(10))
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

// assigned makes the one member of g0 read these.
func assigned(answers map[int16]kmsg.Response, topics []kmsg.ConsumerMemberAssignmentTopic) {
	a := kmsg.NewConsumerMemberAssignment()
	a.Topics = topics
	g := &answers[15].(*kmsg.DescribeGroupsResponse).Groups[0]
	g.Members = make([]kmsg.DescribeGroupsResponseGroupMember, 1)
	g.Members[0].MemberAssignment = a.AppendTo(nil)
}

// manyTopics is a group whose one member reads a partition of as many topics
// as an answer holds, and has committed to others.
func manyTopics(times int) map[int16]kmsg.Response {
	answers := groupsOf(1, 0, 0)
	name := func(i int) string { return fmt.Sprintf("t%032d", i) }
	m := answers[3].(*kmsg.MetadataResponse)
	for i := range (maxNamedTopics - 2) / (times * times * times * times) { // past the limit, few are enough
		topic := described(1, 0).Topics[0]
		topic.Topic = kmsg.StringPtr(name(i))
		m.Topics = append(m.Topics, topic)
	}
	topics := make([]kmsg.ConsumerMemberAssignmentTopic, times*47_000)
	for i := range topics {
		topics[i] = kmsg.ConsumerMemberAssignmentTopic{Topic: name(i), Partitions: []int32{0}}
	}
	assigned(answers, topics)
	fetch, ends := answers[9].(*kmsg.OffsetFetchResponse), answers[2].(*kmsg.ListOffsetsResponse)
	fetch.Topics = make([]kmsg.OffsetFetchResponseTopic, times*16_000)
	for i := range fetch.Topics {
		p := kmsg.NewOffsetFetchResponseTopicPartition()
		p.Offset = 1
		fetch.Topics[i].Topic, fetch.Topics[i].Partitions = name(maxNamedTopics+i), []kmsg.OffsetFetchResponseTopicPartition{p}
	}
	ends.Topics = make([]kmsg.ListOffsetsResponseTopic, 10_000)
	for i := range ends.Topics {
		ends.Topics[i].Topic, ends.Topics[i].Partitions = name(i), make([]kmsg.ListOffsetsResponseTopicPartition, 1)
	}
	return answers
}

// manyAssigned is a group whose one member says it reads more partitions than
// are kept, as many as an answer holds.
func manyAssigned(times int) map[int16]kmsg.Response {
	answers := groupsOf(1, 0, 0)
	assigned(answers, []kmsg.ConsumerMemberAssignmentTopic{{Topic: "orders", Partitions: upTo32(times * 520_000)}})
	return answers
}

func manyAssignedNewly(times int) map[int16]kmsg.Response {
	answers := groupsOf(1, 0, 0)
	answers[15].(*kmsg.DescribeGroupsResponse).Groups[0].State = "Dead"
	g := kmsg.NewConsumerGroupDescribeResponseGroup()
	g.Group, g.State, g.Members = "g0", "Stable", make([]kmsg.ConsumerGroupDescribeResponseGroupMember, 1)
	g.Members[0].Assignment.TopicPartitions = []kmsg.AssignmentTopicPartition{{Topic: "orders", Partitions: upTo32(times * 260_000)}}
	describe := kmsg.NewPtrConsumerGroupDescribeResponse()
	describe.Groups = append(describe.Groups, g)
	answers[69] = describe
	return answers
}

func upTo32(n int) []int32 {
	out := make([]int32, n)
	for i := range out {
		out[i] = int32(i)
	}
	return out
}

// asked is serve for one sign-in of many.
func asked(h *fakeHost, person int, path string) *httptest.ResponseRecorder {
	return serve(h, http.MethodPost, demo+path, `{"topic":"orders","group":"g0"}`, func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "kubetower_session", Value: fmt.Sprint(person)})
	})
}

// allPlaces are free, or the test fails.
func allPlaces(t *testing.T) {
	t.Helper()
	reading.mu.Lock()
	defer reading.mu.Unlock()
	if reading.taken != 0 || len(reading.by) != 0 {
		t.Errorf("%d places are still held, %v", reading.taken, reading.by)
	}
}

// Every place taken by the worst answers there are, twice over. What it all
// takes stays under this: a console is given 1 GiB by default, and it holds
// much else.
const roomForAnswers = 512 << 20

func TestTheLargestAnswersTogetherStayBounded(t *testing.T) {
	if maxPlaces > 6 {
		t.Error("measured with six places, here and in a console of 1 GiB: measure both again")
	}
	for name, c := range largest {
		t.Run(name, func(t *testing.T) {
			h := strimzi(1, []string{rawBroker(t, c.answers(1))})
			// Once before: what the fake broker builds is not the console's.
			if rec := asked(h, 0, c.path); rec.Code != c.status || strings.Contains(rec.Body.String(), "bytes to request") {
				t.Fatalf("answered %d %.300s", rec.Code, rec.Body)
			}
			peak, _ := heapDuring(func() {
				var wg sync.WaitGroup
				for i := range 2 * maxPlaces {
					wg.Go(func() {
						rec := asked(h, i, c.path)
						if rec.Code != c.status && rec.Code != http.StatusTooManyRequests {
							t.Errorf("answered %d %.300s", rec.Code, rec.Body)
						}
						if rec.Body.Len() > maxSent {
							t.Errorf("%d bytes were sent", rec.Body.Len())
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

// An answer of exactly its limit is taken, and one byte more is refused on its
// first four, before room is made for it, and said as what it is.
func TestAnAnswerPastItsLimitIsNotRead(t *testing.T) {
	for key, limit := range map[int16]int64{1: 4 << 20, 2: 1 << 20, 3: 4 << 20, 9: 1 << 20, 15: 2 << 20, 16: 512 << 10,
		18: 64 << 10, 32: 256 << 10, 35: 4 << 20, 55: 64 << 10, 69: 1 << 20} {
		for over := range int64(2) {
			near, far := net.Pipe()
			g := guard(near, &refusal{}, false)
			g.asked = []int16{key}
			go func() {
				_, _ = far.Write(binary.BigEndian.AppendUint32(nil, uint32(limit+over)))
				if over == 1 {
					_ = far.Close() // nothing of it comes, a batch's header included
				}
			}()
			_, err := io.ReadFull(g, make([]byte, 4))
			ends, why := g.no.get()
			if (err != nil) != (over == 1) || errors.Is(why, errTooLarge) != (over == 1) || (ends != nil) != (over == 1) {
				t.Errorf("request %d, %d bytes: %v, %v, its connection ends: %t", key, limit+over, err, why, ends != nil)
			}
			_, _ = near.Close(), far.Close()
		}
	}
	if len(answerLimit) != len(readOnly)+len(toSignIn) {
		t.Errorf("%d limits for %d reads", len(answerLimit), len(readOnly)+len(toSignIn))
	}
	for name, c := range largest {
		h := strimzi(1, []string{rawBroker(t, c.answers(2))})
		_ = asked(h, 0, c.path)
		_, allocated := heapDuring(func() {
			if rec := asked(h, 0, c.path); !strings.Contains(rec.Body.String(), `"`+CodeTooLarge+`"`) {
				t.Errorf("%s: answered %d %.300s", name, rec.Code, rec.Body)
			}
		})
		if allocated > 8<<20 {
			t.Errorf("%s: %d MiB were allocated for it", name, allocated>>20)
		}
	}
}

// Read never goes from one answer into the next, and takes none that nothing
// asked for.
func TestAnAnswerIsReadByItself(t *testing.T) {
	near, far := net.Pipe()
	defer func() { _, _ = near.Close(), far.Close() }()
	g := guard(near, &refusal{}, false)
	g.asked = []int16{35}
	go func() { _, _ = far.Write(append([]byte{0, 0, 0, 24}, make([]byte, 24+4)...)) }()
	body := make([]byte, 2048)
	if n, err := io.ReadFull(g, body[:4]); n != 4 || err != nil {
		t.Fatalf("read %d, %v", n, err)
	}
	if n, err := g.Read(body); n != 24 || err != nil {
		t.Fatalf("read %d, %v: past the end of the answer", n, err)
	}
	if _, err := io.ReadFull(g, body[:4]); err == nil {
		t.Error("an answer to nothing was read")
	}
	if ends, _ := g.no.get(); ends == nil {
		t.Error("an answer to nothing does not end its connection")
	}
}

// The client keeps the tags it does not know in a map for each entry, so what
// it decodes itself has none, or is small.
func TestWhatTheClientDecodesHasNoTags(t *testing.T) {
	for key := range readOnly {
		version, ok := versions().LookupMaxKeyVersion(key)
		if !ok {
			t.Fatalf("request %d has no version", key)
		}
		r := kmsg.ResponseForKey(key)
		r.SetVersion(version)
		if _, own := (logDirsRequest{DescribeLogDirsRequest: kmsg.NewPtrDescribeLogDirsRequest()}).ResponseKind().(*logDirs); key == 35 && own {
			continue
		}
		if _, own := (newGroupRequest{kmsg.NewPtrConsumerGroupDescribeRequest()}).ResponseKind().(*newGroup); key == 69 && own {
			continue
		}
		if version > 11 && key == fetchKey {
			t.Errorf("fetch goes out in version %d, which fetched does not read", version)
		}
		if r.IsFlexible() && answerLimit[key] > 64<<10 {
			t.Errorf("%s version %d has tags, in up to %d bytes", kmsg.NameForKey(key), version, answerLimit[key])
		}
	}
}

// logDirs reads what the client's own decoder does, in every version, and an
// answer cut anywhere is an error.
func TestLogDirectoriesAreReadAsTheClientDoes(t *testing.T) {
	for version := range kmsg.NewPtrDescribeLogDirsRequest().MaxVersion() + 1 {
		want := dirsOf(2, 3, "orders")
		want.Version = version
		want.Dirs = append(want.Dirs, dirsOf(1, 2, "other").Dirs...)
		for i := range want.Dirs {
			d := &want.Dirs[i]
			d.Dir, d.TotalBytes, d.UsableBytes = "/data", 1000, int64(100+i)
			for k := range d.Topics {
				for j := range d.Topics[k].Partitions {
					d.Topics[k].Partitions[j].Size = int64(1 + 7*i + 3*k + j)
				}
			}
		}
		want.Dirs[0].Topics[1].Partitions[2].IsFuture = true
		raw := want.AppendTo(nil)
		var got, model bytes.Buffer
		used := int64(0)
		for _, d := range want.Dirs {
			for _, x := range d.Topics {
				for _, p := range x.Partitions {
					used += p.Size
					if !p.IsFuture {
						_, _ = fmt.Fprintln(&model, x.Topic, p.Partition, p.Size)
					}
				}
			}
		}
		read := func(raw []byte) (*logDirs, error) {
			got.Reset()
			req := kmsg.NewPtrDescribeLogDirsRequest()
			req.Version = version
			l := logDirsRequest{req, func(topic []byte, id int, size int64) { _, _ = fmt.Fprintln(&got, string(topic), id, size) }}.ResponseKind().(*logDirs)
			return l, l.ReadFrom(raw)
		}
		l, err := read(raw)
		if err != nil || got.String() != model.String() || l.disk.Used != used || l.dirs != 2 || l.refused != nil {
			t.Errorf("version %d: %v, %+v\n%s", version, err, l, got.String())
		}
		if sized := version >= 4; sized != (l.disk.Total != nil) || (sized && (*l.disk.Total != 2000 || *l.disk.Usable != 201)) {
			t.Errorf("version %d: total %v", version, l.disk.Total)
		}
		for n := range raw {
			if _, err := read(raw[:n]); err == nil {
				t.Errorf("version %d: %d bytes of %d were taken for all", version, n, len(raw))
			}
		}
	}
}

// Metadata that would name more than this console holds is refused whole, and
// so is what no Kafka cluster is.
func TestTooManyNamesAreRefused(t *testing.T) {
	ids := func(n int) []int32 {
		out := make([]int32, n)
		for i := range out {
			out[i] = int32(i)
		}
		return out
	}
	topics := func(n int, name string) *kmsg.MetadataResponse {
		m := described(1, 0)
		for range n - 1 {
			m.Topics = append(m.Topics, m.Topics[0])
		}
		m.Topics[0].Topic = &name
		return m
	}
	split := described(2, ids(maxNamedBrokers)...)
	split.Topics[0].Partitions[1].Replicas = []int32{maxNamedBrokers}
	brokers := described(1, 0)
	for range maxNamedBrokers {
		brokers.Brokers = append(brokers.Brokers, brokers.Brokers[0])
	}
	kept := described(1, 0)
	kept.Topics[0].Partitions[0].Replicas = make([]int32, maxNamedBrokers+1)
	synced := described(1, 0)
	synced.Topics[0].Partitions[0].ISR = make([]int32, maxNamedBrokers+1)
	for name, c := range map[string]struct {
		answer *kmsg.MetadataResponse
		code   string
	}{
		"few":                    {topics(2, "a.b_c-D9"), ""},
		"topics":                 {topics(maxNamedTopics+1, "t"), CodeTooLarge},
		"brokers":                {brokers, CodeTooLarge},
		"holders":                {split, CodeTooLarge},
		"one replica many times": {kept, CodeTooLarge},
		"in sync many times":     {synced, CodeTooLarge},
		"the longest name":       {topics(1, strings.Repeat("n", 249)), ""},
		"a longer name":          {topics(1, strings.Repeat("n", 250)), CodeKafkaRefused},
		"a name of other bytes":  {topics(1, "a\x01"), CodeKafkaRefused},
	} {
		h := strimzi(1, []string{rawBroker(t, map[int16]kmsg.Response{3: c.answer, 35: dirsOf(1, 0, ""), 55: kmsg.NewPtrDescribeQuorumResponse()})})
		rec := asked(h, 0, "/brokers")
		if (rec.Code == http.StatusOK) != (c.code == "") || (c.code != "" && !strings.Contains(rec.Body.String(), `"`+c.code+`"`)) {
			t.Errorf("%s: %d %.200s", name, rec.Code, rec.Body)
		}
	}
}

// Too large is said of the answer that was, not of the ones that follow.
func TestARefusedAnswerIsNotSaidOfTheNext(t *testing.T) {
	l := linkOf(t, openRig(t, 1))
	if err := l.with(t.Context(), "demo-main-0", func(ctx context.Context, b broker) error {
		_ = b.no.set(errTooLarge)
		gone, cancel := context.WithCancel(ctx)
		cancel()
		if _, err := b.ask(gone, kmsg.NewPtrMetadataRequest()); err == nil || errors.Is(err, errTooLarge) {
			t.Errorf("the next failure is said as %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// slowToClose is a connection that takes a while to close, or until the test
// ends.
type slowToClose struct {
	net.Conn
	until  <-chan time.Time
	closed *atomic.Bool
}

func (s slowToClose) Close() error {
	<-s.until
	s.closed.Store(true)
	return s.Conn.Close()
}

// The client says that an answer was refused before it closes the connection:
// what is asked next waits for it, or would be lost with it.
func TestWhatFollowsARefusedAnswerWaitsForItsConnectionToClose(t *testing.T) {
	groups := kmsg.NewPtrDescribeGroupsResponse()
	one := kmsg.NewDescribeGroupsResponseGroup()
	one.ProtocolType = strings.Repeat("x", 30<<10)
	for range answerLimit[15]/(30<<10) + 1 {
		groups.Groups = append(groups.Groups, one)
	}
	at := rawBroker(t, map[int16]kmsg.Response{15: groups})
	ask := func(ctx context.Context, until <-chan time.Time) (closed bool, err error) {
		var gone atomic.Bool
		no := &refusal{}
		kc, err := kgo.NewClient(kgo.SeedBrokers(at), kgo.RequestRetries(0), kgo.DisableClientMetrics(),
			kgo.Dialer(func(ctx context.Context, _, addr string) (net.Conn, error) {
				var d net.Dialer
				conn, err := d.DialContext(ctx, "tcp", addr)
				if err != nil {
					return nil, err
				}
				return guard(slowToClose{conn, until, &gone}, no, false), nil
			}))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(kc.Close)
		_, err = broker{kc: kc, no: no}.ask(ctx, kmsg.NewPtrDescribeGroupsRequest())
		return gone.Load(), err
	}
	if closed, err := ask(t.Context(), time.After(100*time.Millisecond)); !closed || !errors.Is(err, errTooLarge) {
		t.Errorf("closed: %t, %v: the next request could go out on the connection", closed, err)
	}
	// Never past the request's own deadline.
	never := make(chan time.Time)
	t.Cleanup(func() { close(never) })
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if closed, err := ask(ctx, never); closed || !errors.Is(err, errTooLarge) {
		t.Errorf("closed: %t, %v, want the refusal at the deadline", closed, err)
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

// The page reads lists: one the broker left empty is not null.
func TestAnEmptyListIsSentAsOne(t *testing.T) {
	h := strimzi(1, []string{rawBroker(t, map[int16]kmsg.Response{3: described(1), 2: kmsg.NewPtrListOffsetsResponse(),
		32: kmsg.NewPtrDescribeConfigsResponse(), 35: dirsOf(1, 1, "orders")})})
	if rec := asked(h, 0, "/topic"); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "null,\"inSync") || !strings.Contains(rec.Body.String(), `"replicas":[],"inSync":[]`) {
		t.Errorf("%d %.300s", rec.Code, rec.Body)
	}
}

// What a broker names itself by is cut where Kafka would cut a topic's.
func TestNamesAreCut(t *testing.T) {
	long := strings.Repeat("é", 1000)
	m := described(1, 0)
	m.ClusterID, m.Brokers[0].Rack = &long, &long
	configs, res := kmsg.NewPtrDescribeConfigsResponse(), kmsg.NewDescribeConfigsResponseResource()
	res.Configs = append(res.Configs, kmsg.DescribeConfigsResponseResourceConfig{Name: long})
	configs.Resources = append(configs.Resources, res)
	h := strimzi(1, []string{rawBroker(t, map[int16]kmsg.Response{3: m, 2: kmsg.NewPtrListOffsetsResponse(), 32: configs,
		35: dirsOf(1, 1, "orders"), 55: kmsg.NewPtrDescribeQuorumResponse()})})
	s, d := readBrokers(t, h), readOne(t, h, "orders")
	want := strings.Repeat("é", 124)
	if s.ClusterID != want || s.Brokers[0].Rack != want || d.Config[0].Name != want {
		t.Errorf("%d, %d and %d bytes", len(s.ClusterID), len(s.Brokers[0].Rack), len(d.Config[0].Name))
	}
}

// Sizes read before a directory that failed are not a topic's.
func TestATopicOnADirectoryThatFailed(t *testing.T) {
	dirs := dirsOf(1, 1, "orders")
	bad := kmsg.NewDescribeLogDirsResponseDir()
	bad.ErrorCode = 56
	dirs.Dirs = append(dirs.Dirs, bad)
	h := strimzi(1, []string{rawBroker(t, map[int16]kmsg.Response{3: described(1, 0), 2: kmsg.NewPtrListOffsetsResponse(),
		32: kmsg.NewPtrDescribeConfigsResponse(), 35: dirs})})
	if d := readOne(t, h, "orders"); d.Partitions[0].Bytes != nil || d.Unread[0] == nil {
		t.Errorf("%v, unread %v", d.Partitions[0].Bytes, d.Unread)
	}
}
