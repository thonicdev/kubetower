package kafka

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"github.com/thonicdev/kubetower/extension"
)

// What reaches a broker, recorded by the brokers, while every route runs.
func TestTheBrokersReceiveNothingButReads(t *testing.T) {
	g := openRig(t, 7)
	g.commit(t, "billing", map[int32]int64{0: 1})
	g.fill(t)
	g.fake.ControlKey(3, func(r kmsg.Request) (kmsg.Response, error, bool) {
		g.fake.KeepControl()
		if m := r.(*kmsg.MetadataRequest); m.Topics != nil || m.AllowAutoTopicCreation {
			t.Errorf("metadata names %d topics, creation allowed %v", len(m.Topics), m.AllowAutoTopicCreation)
		}
		return nil, nil, false
	})
	state := readBrokers(t, g.host)
	readOne(t, g.host, "orders")
	serve(g.host, http.MethodPost, demo+"/topic", `{"topic":"nowhere"}`)
	g.host.setting = "on"
	askMessages(t, g.host, messagesAsk{Topic: "orders", From: "newest"})
	allGroups(t, g.host, "")
	readOneGroup(t, g.host, "billing")
	serve(g.host, http.MethodPost, demo+"/group", `{"group":"nowhere"}`)
	serve(g.host, http.MethodPost, demo+"/acls", "")

	if len(state.Brokers) != 7 || len(state.Topics) != 3 {
		t.Fatalf("read %d brokers and %d topics, want 7 and 3", len(state.Brokers), len(state.Topics))
	}
	seen := g.received()
	for key, n := range seen {
		if _, ok := readOnly[key]; !ok {
			t.Errorf("a broker received %s %d times", kmsg.NameForKey(key), n)
		}
	}
	for key := range readOnly {
		if key == int16(kmsg.DescribeQuorum) {
			continue // the fake brokers say they do not know it
		}
		if seen[key] == 0 {
			t.Errorf("no broker received %s: the recorder is not seeing the routes", kmsg.NameForKey(key))
		}
	}
}

// A write sent by the raw client is refused on the connection.
func TestAWriteNeverReachesABroker(t *testing.T) {
	g := openRig(t, 1)
	g.record()
	l := linkOf(t, g)
	err := l.with(t.Context(), "demo-main-0", func(ctx context.Context, b broker) error {
		// One read first, so the connection is open and the refusals are the
		// guard's.
		if _, err := readMetadata(ctx, b); err != nil {
			return err
		}
		g.received()
		metadata := kmsg.NewPtrMetadataRequest()
		metadata.SetVersion(3)
		for _, req := range []kmsg.Request{
			kmsg.NewPtrProduceRequest(), kmsg.NewPtrOffsetCommitRequest(), kmsg.NewPtrJoinGroupRequest(),
			kmsg.NewPtrFindCoordinatorRequest(), kmsg.NewPtrSyncGroupRequest(), kmsg.NewPtrHeartbeatRequest(), kmsg.NewPtrLeaveGroupRequest(),
			kmsg.NewPtrConsumerGroupHeartbeatRequest(), kmsg.NewPtrTxnOffsetCommitRequest(), kmsg.NewPtrInitProducerIDRequest(), kmsg.NewPtrCreateTopicsRequest(),
			kmsg.NewPtrDeleteTopicsRequest(), kmsg.NewPtrDeleteRecordsRequest(), kmsg.NewPtrIncrementalAlterConfigsRequest(),
			kmsg.NewPtrCreateACLsRequest(), kmsg.NewPtrDeleteGroupsRequest(), kmsg.NewPtrOffsetDeleteRequest(),
		} {
			if _, err := b.ask(ctx, req); !errors.Is(err, errNotARead) {
				t.Errorf("%s answered %v", kmsg.NameForKey(req.Key()), err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for key := range g.received() {
		if key != 18 {
			t.Errorf("a broker received %s", kmsg.NameForKey(key))
		}
	}
}

// Before 2.8 a broker creates the topics Kafka keeps for itself where the
// metadata names one, whatever the request says of creation. So none is named:
// where groups were never kept, nor where a page's address names such a topic,
// or one there is not.
func TestNoTopicIsNamedToABroker(t *testing.T) {
	fake, err := kfake.NewCluster(kfake.NumBrokers(1), kfake.SeedTopics(1, "orders"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fake.Close)
	g := &rig{fake: fake, brokers: 1, seen: map[int16]int{}, host: strimzi(1, fake.ListenAddrs())}
	g.host.setting = "on"
	placed := 0
	g.fake.Control(func(r kmsg.Request) (kmsg.Response, error, bool) {
		g.fake.KeepControl()
		g.mu.Lock()
		defer g.mu.Unlock()
		switch r := r.(type) {
		case *kmsg.MetadataRequest:
			if r.Topics != nil || r.AllowAutoTopicCreation {
				t.Errorf("metadata names %d topics, creation allowed %v", len(r.Topics), r.AllowAutoTopicCreation)
			}
		case *kmsg.ListOffsetsRequest:
			for _, x := range r.Topics {
				if x.Topic == offsetsTopic {
					placed++
				}
			}
		}
		return nil, nil, false
	})
	groups := allGroups(t, g.host, "")
	if groups.Unplaced || !groups.Complete || placed != 1 {
		t.Errorf("unplaced %v, complete %v, asked %d times", groups.Unplaced, groups.Complete, placed)
	}
	readBrokers(t, g.host)
	for _, topic := range []string{offsetsTopic, "__transaction_state", "nowhere"} {
		refusedWith(t, serve(g.host, http.MethodPost, demo+"/topic", `{"topic":"`+topic+`"}`), http.StatusNotFound, CodeNoSuchTopic)
		refusedWith(t, serve(g.host, http.MethodPost, demo+"/messages", `{"topic":"`+topic+`","from":"newest"}`), http.StatusNotFound, CodeNoSuchTopic)
		if rec := serve(g.host, http.MethodPost, demo+"/groups", `{"topic":"`+topic+`"}`); rec.Code != http.StatusOK {
			t.Errorf("groups of %s answered %d %s", topic, rec.Code, rec.Body)
		}
	}
	if got := readBrokers(t, g.host).Totals.Topics; got != 1 {
		t.Errorf("%d topics now, of 1", got)
	}
}

func linkOf(t *testing.T, g *rig) *link {
	t.Helper()
	r := newRequest(t)
	tg, p := readTarget(r, g.host)
	if p != nil {
		t.Fatal(p)
	}
	l, p := newLink(r, g.host, tg, "")
	if p != nil {
		t.Fatal(p)
	}
	return l
}

func newRequest(t *testing.T) *http.Request {
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "/", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.SetPathValue("cluster", "prod")
	r.SetPathValue("namespace", "shop")
	r.SetPathValue("name", "demo")
	return r
}

func TestTheGuardTakesWholeReadsOnly(t *testing.T) {
	request := func(key, version byte, size int) []byte {
		b := make([]byte, 4+size)
		b[3], b[5], b[7] = byte(size), key, version
		return b
	}
	for name, c := range map[string]struct {
		bytes []byte
		taken bool
	}{
		"a read":                          {request(35, 1, 10), true},
		"metadata that may create topics": {request(3, 3, 10), false},
		"a bare SASL handshake":           {request(17, 0, 10), false},
		"a fetch of replica 0":            {request(1, 11, 14), false},
		"a fetch that cannot be read":     {request(1, 11, 10), false},
		"produce":                         {request(0, 9, 10), false},
		"find coordinator":                {request(10, 4, 10), false},
		"a request cut short":             {request(35, 1, 10)[:9], false},
		"a second request behind a read":  {append(request(35, 1, 10), request(0, 9, 10)...), false},
		"metadata that cannot be read":    {request(3, 12, 10), false},
		"less than a header":              {[]byte{0, 0, 0, 2, 0, 3}, false},
		"nothing":                         {nil, false},
	} {
		if err := allowed(c.bytes, false); (err == nil) != c.taken {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The bytes are the client's own, at every version the guard takes: a request
// that names a topic is refused, with the flag that lets the broker create it
// or without, and so is the flag alone. One for every topic is a read.
func TestMetadataThatMayCreateATopicIsRefused(t *testing.T) {
	topic := kmsg.NewMetadataRequestTopic()
	topic.Topic = kmsg.StringPtr("orders")
	for version := readOnly[metadataKey]; version <= kmsg.NewPtrMetadataRequest().MaxVersion(); version++ {
		for _, id := range []string{"", "kubetower"} {
			for _, create := range []bool{false, true} {
				for _, named := range [][]kmsg.MetadataRequestTopic{nil, {topic}} {
					req := kmsg.NewPtrMetadataRequest()
					req.SetVersion(version)
					req.Topics = named
					req.AllowAutoTopicCreation = create
					raw := kmsg.NewRequestFormatter(kmsg.FormatterClientID(id)).AppendRequest(nil, req, 7)
					if err := allowed(raw, false); (err != nil) != (create || named != nil) {
						t.Errorf("version %d, client %q, creation %v, %d named: %v", version, id, create, len(named), err)
					}
				}
			}
		}
	}
}

// The allowlist is edited by hand: what a request is called says whether it
// belongs there, and what the routes send says whether it is needed.
func TestTheAllowlistNamesReadsOnly(t *testing.T) {
	read := regexp.MustCompile(`^(ApiVersions|Fetch|Metadata|ListOffsets|ListGroups|OffsetFetch|ConsumerGroupDescribe|Describe[A-Za-z]+)$`)
	for key := range readOnly {
		if name := kmsg.NameForKey(key); !read.MatchString(name) {
			t.Errorf("%d is %s", key, name)
		}
	}
	if readOnly[fetchKey] < 4 {
		t.Error("fetch below version 4 returns messages nobody committed")
	}
	if readOnly[3] < 4 {
		t.Error("metadata below version 4 may create the topics it names")
	}
}

// One door: the client is made in with() and asked in ask(), nowhere else.
func TestNothingAsksABrokerRoundTheGuard(t *testing.T) {
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	made, asked, guards, loose := 0, 0, 0, 0
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		made += strings.Count(text, "kgo.NewClient(")
		asked += strings.Count(text, "kc.SeedBrokers()")
		guards += strings.Count(text, "return guard(")
		loose += strings.Count(text, "&guarded{")
		for _, call := range regexp.MustCompile(`\bkc\.\w+`).FindAllString(text, -1) {
			if !slices.Contains([]string{"kc.SeedBrokers", "kc.Close", "kc.OptValue"}, call) {
				t.Errorf("%s calls %s", name, call)
			}
		}
	}
	if made != 1 || asked != 1 || guards != 2 || loose != 1 {
		t.Errorf("%d clients made, %d asked, %d guarded connections, %d made by hand; want 1, 1, 2 and 1", made, asked, guards, loose)
	}
}

// Seven brokers: two tunnels at a time, each opened once - no read needed a
// second try - and none left open.
func TestTunnelsAreFewAndGivenBack(t *testing.T) {
	g := openRig(t, 7)
	g.fill(t)
	for range 10 {
		g.host.opened, g.host.peak = nil, 0
		state := readBrokers(t, g.host)
		if len(g.host.opened) != 7 || g.host.peak > 2 || g.host.active != 0 {
			t.Fatalf("opened %v, %d at once, %d left", g.host.opened, g.host.peak, g.host.active)
		}
		for _, b := range state.Brokers {
			if b.Unread != nil || b.Disk == nil {
				t.Fatalf("broker %d was not read: %v", b.ID, b.Unread)
			}
		}
	}
	if len(g.host.ports) != 1 || !g.host.ports[9092] {
		t.Errorf("tunnels went to ports %v, want the listener's alone", g.host.ports)
	}
}

// Looking at a topic that does not exist creates nothing, on a broker that
// creates topics by itself.
func TestLookingAtATopicCreatesNothing(t *testing.T) {
	g := openRig(t, 1, kfake.AllowAutoTopicCreation())
	refusedWith(t, serve(g.host, http.MethodPost, demo+"/topic", `{"topic":"nowhere"}`), http.StatusNotFound, CodeNoSuchTopic)
	for _, topic := range readBrokers(t, g.host).Topics {
		if topic.Name == "nowhere" {
			t.Error("the topic was created")
		}
	}
}

// advertise makes the brokers answer Metadata with other addresses.
func (g *rig) advertise(t *testing.T, hosts map[int32]string) {
	t.Helper()
	g.fake.ControlKey(3, func(r kmsg.Request) (kmsg.Response, error, bool) {
		g.fake.KeepControl()
		resp := r.ResponseKind().(*kmsg.MetadataResponse)
		for id, host := range hosts {
			b := kmsg.NewMetadataResponseBroker()
			b.NodeID, b.Host, b.Port = id, host, 9092
			resp.Brokers = append(resp.Brokers, b)
		}
		topic := kmsg.NewMetadataResponseTopic()
		topic.Topic = kmsg.StringPtr("orders")
		for id := range hosts {
			p := kmsg.NewMetadataResponseTopicPartition()
			p.Partition, p.Leader, p.Replicas, p.ISR = id, id, []int32{id}, []int32{id}
			topic.Partitions = append(topic.Partitions, p)
		}
		resp.Topics = append(resp.Topics, topic)
		return resp, nil, true
	})
}

// An advertised address is never dialed: a broker is reached at its own pod or
// not at all.
func TestAnAdvertisedAddressIsNeverDialed(t *testing.T) {
	g := openRig(t, 3)
	g.advertise(t, map[int32]string{
		0: "demo-main-0.demo-kafka-brokers.shop.svc", // its own pod
		1: "kafka.example.com",                       // set by hand: its pod all the same
		2: "demo-main-0.demo-kafka-brokers.shop.svc", // another broker's pod
		9: "evil.example.com",                        // no pod
	})
	state := readBrokers(t, g.host)
	for _, pod := range g.host.opened {
		if pod != "demo-main-0" && pod != "demo-main-1" {
			t.Errorf("a tunnel was opened to %s", pod)
		}
	}
	for _, b := range state.Brokers {
		if refused := b.ID == 2 || b.ID == 9; refused != (b.Unread != nil && b.Unread.Code == CodeNoBroker) {
			t.Errorf("broker %d: %v", b.ID, b.Unread)
		}
	}
	if topic := state.Topics[0]; topic.Bytes != nil {
		t.Errorf("the size of a topic with unread brokers is %d, want unknown", *topic.Bytes)
	}
}

// A pod that only wears the labels is no broker.
func TestAPodIsABrokerByItsName(t *testing.T) {
	g := openRig(t, 1)
	for _, name := range []string{"something-else", "5", "demo-main-5x"} {
		posing := brokerPod("shop", "demo", 5)
		posing["metadata"].(map[string]any)["name"] = name
		g.host.objects["pods"] = append(g.host.objects["pods"], posing)
	}
	if c := decode[Cluster](t, serve(g.host, http.MethodGet, demo, "")); len(c.Nodes) != 1 {
		t.Errorf("nodes are %v", c.Nodes)
	}
}

func TestABrokerThatDidNotAnswerIsNamed(t *testing.T) {
	g := openRig(t, 7)
	// The fake cluster draws the leaders: each broker is given two, or the
	// unread ones may lead nothing, and the size is known.
	for p := range int32(14) {
		if err := g.fake.MoveTopicPartition("orders", p, p%7); err != nil {
			t.Fatal(err)
		}
	}
	g.fill(t)
	g.host.refuse["demo-main-3"] = extension.ErrDenied
	g.host.addrs["demo-main-5"] = "127.0.0.1:1"
	state := readBrokers(t, g.host)
	want := map[int]string{3: CodeTunnelForbidden, 5: CodeUnreachable}
	for _, b := range state.Brokers {
		code := ""
		if b.Unread != nil {
			code = b.Unread.Code
		}
		if code != want[b.ID] || (b.Disk == nil) != (want[b.ID] != "") {
			t.Errorf("broker %d: %q, disk %v", b.ID, code, b.Disk)
		}
	}
	for _, topic := range state.Topics {
		if topic.Name == "orders" && topic.Bytes != nil {
			t.Errorf("orders weighs %d with two brokers unread", *topic.Bytes)
		}
	}
	detail := readOne(t, g.host, "orders")
	silentLeaders := map[int]bool{}
	for _, p := range detail.Partitions {
		silent := *p.Leader == 3 || *p.Leader == 5
		if silent != (p.End == nil) || silent != (p.Bytes == nil) {
			t.Errorf("partition %d of broker %d ends at %v", p.ID, *p.Leader, p.End)
		}
		if silent {
			silentLeaders[*p.Leader] = true
			if detail.Unread[*p.Leader] == nil {
				t.Errorf("broker %d gave nothing and is not named", *p.Leader)
			}
		}
	}
	if len(detail.Unread) != 2 || len(silentLeaders) != 2 {
		t.Errorf("brokers unread %v, silent leaders %v", detail.Unread, silentLeaders)
	}
}

// A panic while one broker is read is that broker's failure, not the
// console's end, and its tunnel is given back.
func TestAPanicOnOneBrokerIsItsOwn(t *testing.T) {
	g := openRig(t, 5)
	l := linkOf(t, g)
	nodes := []Pod{}
	for i := range 5 {
		nodes = append(nodes, Pod{ID: i, Name: fmt.Sprintf("demo-main-%d", i)})
	}
	failed := l.each(t.Context(), nodes, func(_ context.Context, node Pod, _ broker) error {
		if node.ID%2 == 0 {
			panic("a marker value")
		}
		return nil
	})
	if len(failed) != 3 || failed[0] == nil || failed[0].Code != CodeReadFailed || strings.Contains(failed[0].Message+failed[0].Detail, "marker") {
		t.Errorf("failed: %v", failed)
	}
	if g.host.active != 0 {
		t.Errorf("%d tunnels left open", g.host.active)
	}
}

// A broker passes the controller's question on, and no answer comes while the
// controller is down. The broker that was asked has answered for itself.
func TestASilentControllerIsNotASilentBroker(t *testing.T) {
	g := openRig(t, 3)
	g.fill(t)
	g.fake.ControlKey(int16(kmsg.ApiVersions), everyRead(g))
	release := make(chan struct{})
	defer close(release)
	held := 0
	g.fake.ControlKey(int16(kmsg.DescribeQuorum), func(kmsg.Request) (kmsg.Response, error, bool) {
		g.fake.KeepControl()
		held++
		g.fake.SleepControl(func() { <-release })
		return nil, nil, false
	})
	began := time.Now()
	state := readBrokers(t, g.host)
	if held == 0 {
		t.Fatal("the controller was not asked for: this proves nothing")
	}
	if state.Controller != nil {
		t.Errorf("controller %d", *state.Controller)
	}
	for _, b := range state.Brokers {
		if b.Unread != nil || b.Disk == nil {
			t.Errorf("broker %d: %+v", b.ID, b.Unread)
		}
	}
	if took := time.Since(began); took > quorumBudget+2*time.Second {
		t.Errorf("it took %v", took)
	}
}

// everyRead makes the fake brokers say they answer every read, the quorum's
// among them.
func everyRead(g *rig) func(kmsg.Request) (kmsg.Response, error, bool) {
	return func(r kmsg.Request) (kmsg.Response, error, bool) {
		g.fake.KeepControl()
		resp := r.ResponseKind().(*kmsg.ApiVersionsResponse)
		for key := range readOnly {
			k := kmsg.NewApiVersionsResponseApiKey()
			k.ApiKey, k.MaxVersion = key, kmsg.RequestForKey(key).MaxVersion()
			if key == metadataKey {
				k.MinVersion = 4
				k.MaxVersion = 12
			}
			resp.ApiKeys = append(resp.ApiKeys, k)
		}
		return resp, nil, true
	}
}
