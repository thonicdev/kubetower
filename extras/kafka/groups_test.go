package kafka

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
	"github.com/twmb/franz-go/pkg/kversion"

	"github.com/thonicdev/kubetower/extension"
)

func (g *rig) client(t *testing.T, opts ...kgo.Opt) *kgo.Client {
	t.Helper()
	cl, err := kgo.NewClient(append([]kgo.Opt{kgo.SeedBrokers(g.fake.ListenAddrs()...), kgo.DisableClientMetrics()}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(cl.Close)
	return cl
}

// commit has a group without members commit offsets of orders.
func (g *rig) commit(t *testing.T, group string, offsets map[int32]int64) {
	t.Helper()
	req := kmsg.NewPtrOffsetCommitRequest()
	req.Group, req.Generation = group, -1
	topic := kmsg.NewOffsetCommitRequestTopic()
	topic.Topic = "orders"
	for p, offset := range offsets {
		row := kmsg.NewOffsetCommitRequestTopicPartition()
		row.Partition, row.Offset = p, offset
		topic.Partitions = append(topic.Partitions, row)
	}
	req.Topics = append(req.Topics, topic)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	resp, err := req.RequestWith(ctx, g.client(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range resp.Topics[0].Partitions {
		if err := kerr.ErrorForCode(p.ErrorCode); err != nil {
			t.Fatal(err)
		}
	}
}

// join is a consumer of orders in a group, once it has been given partitions.
func (g *rig) join(t *testing.T, group string, opts ...kgo.Opt) {
	t.Helper()
	given := make(chan struct{}, 100)
	cl := g.client(t, append([]kgo.Opt{kgo.ConsumerGroup(group), kgo.ConsumeTopics("orders"), kgo.DisableAutoCommit(), kgo.ClientID("reader"),
		kgo.OnPartitionsAssigned(func(_ context.Context, _ *kgo.Client, got map[string][]int32) {
			if len(got["orders"]) > 0 {
				given <- struct{}{}
			}
		})}, opts...)...)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for ctx.Err() == nil {
			cl.PollFetches(ctx)
		}
	}()
	t.Cleanup(func() { cancel(); <-done })
	select {
	case <-given:
	case <-time.After(15 * time.Second):
		t.Fatal("the consumer was given nothing")
	}
}

func allGroups(t *testing.T, h extension.Host, topic string) Groups {
	t.Helper()
	return decode[Groups](t, serve(h, http.MethodPost, demo+"/groups", `{"topic":"`+topic+`"}`))
}

func readOneGroup(t *testing.T, h extension.Host, id string) GroupDetail {
	t.Helper()
	return decode[GroupDetail](t, serve(h, http.MethodPost, demo+"/group", fmt.Sprintf(`{"group":%q}`, id)))
}

func names(list []Group) []string {
	out := []string{}
	for _, g := range list {
		out = append(out, g.ID)
	}
	return out
}

func theGroup(t *testing.T, list []Group, id string) Group {
	t.Helper()
	i := slices.IndexFunc(list, func(g Group) bool { return g.ID == id })
	if i < 0 {
		t.Fatalf("%s is not among %v", id, names(list))
	}
	return list[i]
}

func is(n *int64, want int64) bool { return n != nil && *n == want }

// Every partition holds one message; one committed nothing of has no lag, and
// one committed to its end has a lag of zero.
func TestAGroupsLag(t *testing.T) {
	g := openRig(t, 3)
	g.fill(t)
	g.commit(t, "billing", map[int32]int64{0: 0, 1: 0, 2: 1})
	g.commit(t, "audit", map[int32]int64{5: 9})
	out := allGroups(t, g.host, "")
	if !out.Complete || out.Hidden || out.Total != 2 || !slices.Equal(names(out.Groups), []string{"audit", "billing"}) {
		t.Fatalf("read %+v", out)
	}
	b := out.Groups[1]
	if !is(b.Lag, 2) || b.Unknown != 11 || b.State != "Empty" || b.Members != 0 || !slices.Equal(b.Topics, []string{"orders"}) {
		t.Errorf("billing is %+v", b)
	}
	// Ahead of the end: a topic made again. Nothing is known of its lag.
	if a := out.Groups[0]; a.Lag != nil || a.Unknown != 14 {
		t.Errorf("audit is %+v", a)
	}
	d := readOneGroup(t, g.host, "billing")
	if d.PartitionCount != 14 || len(d.Partitions) != 14 || !is(d.Group.Lag, 2) || d.Group.Unknown != 11 || d.Group.Broker != b.Broker {
		t.Fatalf("read %+v", d.Group)
	}
	for i, want := range []*int64{ptr(1), ptr(1), ptr(0), nil} {
		p := d.Partitions[i]
		if p.Partition != i || !reflect.DeepEqual(p.Lag, want) || !is(p.End, 1) || (p.Committed == nil) != (want == nil) {
			t.Errorf("partition %d is %+v", i, p)
		}
	}
}

func ptr(n int64) *int64 { return &n }

// An end nobody said is not an end at 0, which a group at 0 would be up to.
func TestAnEndNobodySaidIsNoLag(t *testing.T) {
	at := spot{"orders", 0}
	g := kept{committed: map[spot]int64{at: 0}}
	if lag := g.lag(at, map[spot]int64{}); lag != nil {
		t.Errorf("the lag is %d", *lag)
	}
	if lag := g.lag(at, map[spot]int64{at: 0}); !is(lag, 0) {
		t.Errorf("at its end, the lag is %v", lag)
	}
}

// A group two brokers name keeps the reading that worked, whichever came first.
func TestAGroupReadOnceStaysRead(t *testing.T) {
	read, unread := kept{Group: Group{ID: "billing", Broker: 1}}, kept{Group: Group{ID: "billing", Broker: 2, Unread: &problem{}}}
	for _, order := range [][]kept{{read, unread}, {unread, read}} {
		k := &keepers{groups: map[string]kept{}}
		for _, g := range order {
			k.keep(g)
		}
		if got := k.groups["billing"]; got.Unread != nil || got.Broker != 1 {
			t.Errorf("kept %+v", got.Group)
		}
	}
}

// A group of each protocol, read while its members hold it.
func TestGroupsOfBothProtocols(t *testing.T) {
	g := openRig(t, 3)
	g.fill(t)
	g.join(t, "old")
	g.join(t, "new", kgo.ServerSideBalancer())
	out := allGroups(t, g.host, "orders")
	for id, protocol := range map[string]string{"old": "classic", "new": "consumer"} {
		got := theGroup(t, out.Groups, id)
		if got.Unread != nil || got.Protocol != protocol || got.State != "Stable" || got.Members != 1 || got.Lag != nil || got.Unknown != 14 {
			t.Errorf("%s is %+v, %v", id, got, got.Unread)
		}
		d := readOneGroup(t, g.host, id)
		if len(d.Members) != 1 || d.Members[0].Client != "reader" || d.Members[0].Partitions == nil || *d.Members[0].Partitions != 14 || d.Members[0].Host == "" || d.Members[0].Host[0] == '/' {
			t.Fatalf("%s has members %+v", id, d.Members)
		}
		if p := d.Partitions[3]; p.Member != d.Members[0].ID || p.Committed != nil || p.Lag != nil || !is(p.End, 1) {
			t.Errorf("%s reads %+v", id, p)
		}
	}
}

// With no topic for them, no broker is asked for a coordinator, the topic is
// still not there after every route, and there is no group.
func TestNoOffsetsTopicIsCreated(t *testing.T) {
	fake, err := kfake.NewCluster(kfake.NumBrokers(3), kfake.SeedTopics(3, "orders"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(fake.Close)
	g := &rig{fake: fake, brokers: 3, seen: map[int16]int{}, host: strimzi(3, fake.ListenAddrs())}
	g.record()
	out := allGroups(t, g.host, "")
	if len(out.Groups) != 0 || !out.Complete || out.Hidden {
		t.Errorf("read %+v", out)
	}
	refusedWith(t, serve(g.host, http.MethodPost, demo+"/group", `{"group":"billing"}`), http.StatusNotFound, CodeNoSuchGroup)
	seen := g.received()
	if seen[int16(kmsg.FindCoordinator)] != 0 || seen[int16(kmsg.ListGroups)] != 4 { // one more by the broker that has not the group
		t.Errorf("the brokers received %v", seen)
	}
	for _, topic := range readBrokers(t, g.host).Topics {
		if topic.Name == offsetsTopic {
			t.Error("the topic was created")
		}
	}
}

// No group, groups an ACL hides, and groups kept where nobody leads are three
// answers.
func TestNoGroupIsSaidOnlyWhenItIsKnown(t *testing.T) {
	for name, c := range map[string]struct {
		rights                    int32
		leader                    int32
		complete, hidden, offline bool
		// named is what the brokers say of the topic groups are kept in where it
		// is not among all; 0 where it is.
		named int16
	}{
		"none":                 {1 << kmsg.ACLOperationDescribe, 0, true, false, false, 0},
		"no place yet":         {1 << kmsg.ACLOperationDescribe, 0, true, false, false, kerr.UnknownTopicOrPartition.Code},
		"a place an ACL hides": {1 << kmsg.ACLOperationDescribe, 0, false, false, false, kerr.TopicAuthorizationFailed.Code},
		"a place made since":   {1 << kmsg.ACLOperationDescribe, 0, false, false, false, kerr.NotLeaderForPartition.Code},
		"a place refused":      {1 << kmsg.ACLOperationDescribe, 0, false, false, false, 0},
		"an ACL":               {0, 0, false, true, false, 0},
		"other rights":         {1 << kmsg.ACLOperationAlter, 0, false, true, false, 0},
		"a broker too old":     {-2147483648, 0, false, true, false, 0},
		"a partition unled":    {1 << kmsg.ACLOperationDescribe, -1, false, false, true, 0},
		"an ACL and a silence": {0, -1, false, true, true, 0},
	} {
		m := described(1, 0)
		m.AuthorizedOperations = c.rights
		m.Topics[0].Topic = kmsg.StringPtr(offsetsTopic)
		m.Topics[0].Partitions[0].Leader = c.leader
		if name == "a place refused" {
			m.Topics[0].Partitions, m.Topics[0].ErrorCode = nil, kerr.TopicAuthorizationFailed.Code
		}
		h := strimzi(1, []string{rawBroker(t, map[int16]kmsg.Response{3: m, 16: kmsg.NewPtrListGroupsResponse()})})
		if c.named != 0 {
			h = unplaced(t, c.named)
		}
		out := allGroups(t, h, "")
		if out.Unplaced != (c.named == kerr.TopicAuthorizationFailed.Code || c.named == kerr.NotLeaderForPartition.Code || name == "a place refused") {
			t.Errorf("%s: unplaced is %v", name, out.Unplaced)
		}
		if out.Complete != c.complete || out.Hidden != c.hidden || (out.Offline > 0) != c.offline || out.Groups == nil || len(out.Groups) != 0 {
			t.Errorf("%s: %+v", name, out)
		}
	}
}

// unplaced is a cluster whose brokers leave the topic groups are kept in out of
// all, and answer this where the end of its first partition is asked for.
func unplaced(t *testing.T, code int16) *fakeHost {
	m := described(1, 0)
	m.AuthorizedOperations = 1 << kmsg.ACLOperationDescribe
	ends, topic := kmsg.NewPtrListOffsetsResponse(), kmsg.NewListOffsetsResponseTopic()
	topic.Topic, topic.Partitions = offsetsTopic, make([]kmsg.ListOffsetsResponseTopicPartition, 1)
	topic.Partitions[0].ErrorCode = code
	ends.Topics = append(ends.Topics, topic)
	return strimzi(1, []string{rawBroker(t, map[int16]kmsg.Response{2: ends, 3: m, 16: kmsg.NewPtrListGroupsResponse()})})
}

// Nothing moves: what the groups committed and who is in them is the same
// after every route.
func TestReadingLeavesGroupsAsTheyWere(t *testing.T) {
	g := openRig(t, 3)
	g.fill(t)
	g.commit(t, "billing", map[int32]int64{0: 0, 2: 1})
	g.join(t, "old")
	g.join(t, "new", kgo.ServerSideBalancer())
	cl := g.client(t)
	state := func() string {
		out := ""
		for _, id := range []string{"billing", "old", "new"} {
			offsets := kmsg.NewPtrOffsetFetchRequest()
			offsets.Group = id
			got, err := offsets.RequestWith(t.Context(), cl)
			if err != nil {
				t.Fatal(err)
			}
			said := []string{}
			for _, topic := range got.Topics {
				for _, p := range topic.Partitions {
					said = append(said, fmt.Sprint(topic.Topic, p.Partition, p.Offset))
				}
			}
			slices.Sort(said)
			classic, newer := kmsg.NewPtrDescribeGroupsRequest(), kmsg.NewPtrConsumerGroupDescribeRequest()
			classic.Groups, newer.Groups = []string{id}, []string{id}
			a, err := classic.RequestWith(t.Context(), cl)
			if err != nil {
				t.Fatal(err)
			}
			b, err := newer.RequestWith(t.Context(), cl)
			if err != nil {
				t.Fatal(err)
			}
			who, _ := json.Marshal([]any{a.Groups, b.Groups})
			out += fmt.Sprintln(id, said, string(who))
		}
		return out
	}
	before := state()
	allGroups(t, g.host, "")
	allGroups(t, g.host, "orders")
	for _, id := range []string{"billing", "old", "new"} {
		readOneGroup(t, g.host, id)
	}
	readOne(t, g.host, "orders")
	readBrokers(t, g.host)
	if after := state(); after != before {
		t.Errorf("before\n%safter\n%s", before, after)
	}
}

// A group that is named and not read further is there, with why; one that no
// broker could name leaves the list incomplete.
func TestAGroupThatIsNotReadIsNamed(t *testing.T) {
	for _, key := range []int16{int16(kmsg.DescribeGroups), int16(kmsg.OffsetFetch)} {
		g := openRig(t, 1)
		g.commit(t, "billing", map[int32]int64{0: 0})
		g.silence(t, key, 0)
		started := time.Now()
		out := allGroups(t, g.host, "orders")
		if b := theGroup(t, out.Groups, "billing"); b.Unread == nil || b.Unread.Code != CodeUnreachable || b.Lag != nil || b.State != "" || b.Topics == nil {
			t.Errorf("silent to %d: %+v", key, b)
		}
		refusedWith(t, serve(g.host, http.MethodPost, demo+"/group", `{"group":"billing"}`), http.StatusBadGateway, CodeGroupUnread)
		if took := time.Since(started); took > 2*brokerBudget+4*time.Second {
			t.Errorf("silent to %d: took %s", key, took)
		}
	}
	g := openRig(t, 2)
	g.silence(t, int16(kmsg.ListGroups), 1)
	out := allGroups(t, g.host, "")
	if out.Complete || out.Unread[1] == nil || out.Unread[0] != nil {
		t.Errorf("read %+v", out)
	}
}

// What a broker answers of one group is that group's, whatever it is.
func TestWhatABrokerRefusesOfAGroup(t *testing.T) {
	for code, want := range map[int16]struct {
		unread bool
		status int
		code   string
	}{
		kerr.GroupAuthorizationFailed.Code:  {true, http.StatusBadGateway, CodeKafkaRefused},
		kerr.CoordinatorLoadInProgress.Code: {true, http.StatusBadGateway, CodeGroupUnread},
		kerr.NotCoordinator.Code:            {true, http.StatusNotFound, CodeNoSuchGroup},
		kerr.GroupIDNotFound.Code:           {false, http.StatusNotFound, CodeNoSuchGroup},
	} {
		answers := groupsOf(2, 1, 1)
		describe := answers[15].(*kmsg.DescribeGroupsResponse)
		other := kmsg.NewDescribeGroupsResponseGroup()
		other.Group, other.State = "g1", "Empty"
		describe.Groups[0].ErrorCode = code
		describe.Groups = append(describe.Groups, other)
		h := strimzi(1, []string{rawBroker(t, answers)})
		out := allGroups(t, h, "")
		if g := theGroup(t, out.Groups, "g1"); g.Unread != nil {
			t.Errorf("%d: g1 is unread, %v", code, g.Unread)
		}
		if named := slices.Contains(names(out.Groups), "g0"); named != want.unread || (named && out.Groups[0].Unread == nil) {
			t.Errorf("%d: g0 is %+v", code, out.Groups)
		}
		refusedWith(t, serve(h, http.MethodPost, demo+"/group", `{"group":"g0"}`), want.status, want.code)
	}
}

// Brokers from before the newer protocol: a group the older one does not have
// is not there, and that is no failure.
func TestABrokerWithoutTheNewerProtocol(t *testing.T) {
	v := kversion.V3_6_0()
	g := openRig(t, 2, kfake.MaxVersions(v))
	g.commit(t, "billing", map[int32]int64{0: 0})
	if b := theGroup(t, allGroups(t, g.host, "").Groups, "billing"); b.Unread != nil || b.State != "Empty" {
		t.Errorf("billing is %+v, %v", b, b.Unread)
	}
	refusedWith(t, serve(g.host, http.MethodPost, demo+"/group", `{"group":"nowhere"}`), http.StatusNotFound, CodeNoSuchGroup)
}

// A group of a kind neither protocol describes (Kafka Streams' own) is named,
// with what it committed; a share group, which has no offset, is counted.
func TestAGroupOfAnotherKindIsNamed(t *testing.T) {
	for _, kind := range []string{"streams", "consumer"} {
		answers := groupsOf(1, 0, 1)
		list := answers[16].(*kmsg.ListGroupsResponse)
		list.Groups[0].ProtocolType = kind
		share := kmsg.NewListGroupsResponseGroup()
		share.Group, share.ProtocolType = "a-share-group", "share"
		list.Groups = append(list.Groups, share)
		answers[15].(*kmsg.DescribeGroupsResponse).Groups[0].State = "Dead"
		gone := kmsg.NewConsumerGroupDescribeResponseGroup()
		gone.Group, gone.ErrorCode = "g0", kerr.GroupIDNotFound.Code
		describe := kmsg.NewPtrConsumerGroupDescribeResponse()
		describe.Groups = append(describe.Groups, gone)
		answers[69] = describe
		h := strimzi(1, []string{rawBroker(t, answers)})
		out := allGroups(t, h, "orders")
		if kind == "consumer" { // deleted since it was listed
			if len(out.Groups) != 0 || out.Share != 1 {
				t.Errorf("read %+v", out)
			}
			refusedWith(t, serve(h, http.MethodPost, demo+"/group", `{"group":"g0"}`), http.StatusNotFound, CodeNoSuchGroup)
			continue
		}
		if out.Total != 1 || out.Share != 1 || !out.Complete || !slices.Equal(names(out.Groups), []string{"g0"}) {
			t.Fatalf("read %+v", out)
		}
		for _, g := range []Group{out.Groups[0], readOneGroup(t, h, "g0").Group} {
			if g.Unread != nil || g.Protocol != "streams" || g.State != "" || !g.MembersUnread || !slices.Equal(g.Topics, []string{"orders"}) {
				t.Errorf("g0 is %+v", g)
			}
		}
	}
}

// A topic with many partitions costs a group that names two of them no more
// than a small one: every group may read it.
func TestAGroupCostsWhatItNames(t *testing.T) {
	big := topicMeta{name: "orders"}
	for i := range 100_000 {
		big.partitions = append(big.partitions, partition{id: i})
	}
	read := map[string]bool{"orders": true}
	l := layoutOf(metadata{topics: []topicMeta{big}}, read)
	ends := map[spot]int64{{"orders", 0}: 5, {"orders", 1}: 5, {"another", 0}: 5}
	started := time.Now()
	for range 20_000 {
		g := kept{committed: map[spot]int64{{"orders", 0}: 2, {"orders", 200_000}: 1, {"another", 0}: 1}, assigned: map[spot]int{{"orders", 1}: 0, {"orders", 200_001}: 0, {"another", 1}: 0}}
		g.sum(read, l, ends)
		if !is(g.Lag, 3) || g.Unknown != 100_001 {
			t.Fatalf("lag %v, unknown %d", g.Lag, g.Unknown)
		}
	}
	// Two thousand million looks if each went through them all.
	if took := time.Since(started); took > 2*time.Second {
		t.Errorf("it took %v", took)
	}
	k := &keepers{groups: map[string]kept{"g0": {}}}
	if _, inTime := k.list(time.Now().Add(-time.Second), "", l, ends); inTime {
		t.Error("the time there is was not looked at")
	}
	if n := len((kept{committed: map[spot]int64{{"orders", 200_000}: 1}}).spots(l)); n != 100_001 {
		t.Errorf("%d partitions", n)
	}
}

func TestTheGroupsOfATopic(t *testing.T) {
	g := openRig(t, 3)
	g.commit(t, "billing", map[int32]int64{0: 0})
	if out := allGroups(t, g.host, "empty"); len(out.Groups) != 0 || !out.Complete || out.Total != 1 {
		t.Errorf("read %+v", out)
	}
	if out := allGroups(t, g.host, "orders"); len(out.Groups) != 1 {
		t.Errorf("read %+v", out)
	}
	for path, bodies := range map[string][]string{"/groups": {"{", `{"topic":"a b"}`}, "/group": {"", "{", `{"group":""}`}} {
		for _, body := range bodies {
			refusedWith(t, serve(g.host, http.MethodPost, demo+path, body), http.StatusBadRequest, CodeBadRequest)
		}
	}
}

// Groups past what is looked at are counted, and the list says it is not all.
// Partitions past what is kept leave their group named.
func TestGroupsHaveACeiling(t *testing.T) {
	answers := groupsOf(maxGroups+7, maxMembers+5, 2)
	share := kmsg.NewListGroupsResponseGroup()
	share.Group, share.ProtocolType = "a-share-group", "share"
	list := answers[16].(*kmsg.ListGroupsResponse)
	list.Groups = append(list.Groups, share)
	h := strimzi(1, []string{rawBroker(t, answers)})
	out := allGroups(t, h, "")
	if out.Total != maxGroups+7 || len(out.Groups) != maxGroups || out.Complete || out.Share != 1 {
		t.Errorf("%d of %d, complete %v, %d share groups", len(out.Groups), out.Total, out.Complete, out.Share)
	}
	// On a topic too, where those that do not read it are left out.
	for _, topic := range []string{"", "nobody-reads-it"} {
		if out := allGroups(t, h, topic); out.Past != 7 || out.Complete {
			t.Errorf("on %q: %d past the ceiling, complete %v", topic, out.Past, out.Complete)
		}
	}
	if slices.Contains(names(out.Groups), "a-share-group") {
		t.Error("a share group is among them")
	}
	if d := readOneGroup(t, h, "g0"); d.Group.Members != maxMembers+5 || len(d.Members) != maxMembers {
		t.Errorf("%d members of %d", len(d.Members), d.Group.Members)
	}
	k := &keepers{}
	if err := k.hold(maxHeld); err != nil {
		t.Error(err)
	}
	if err := k.hold(1); err == nil {
		t.Error("one more was kept")
	}
}

// The broker keeps an assignment unread, so it may be anything.
func TestAnAssignmentThatIsNotOne(t *testing.T) {
	good := kmsg.NewConsumerMemberAssignment()
	good.Topics = []kmsg.ConsumerMemberAssignmentTopic{{Topic: "orders", Partitions: []int32{0, 4}}, {Topic: "a b", Partitions: []int32{1}}, {Topic: "orders", Partitions: []int32{-3}}}
	raw := good.AppendTo(nil)
	g := kept{assigned: map[spot]int{}}
	if n, ok := g.assign(2, raw); !ok || n != 4 || !maps.Equal(g.assigned, map[spot]int{{"orders", 0}: 2, {"orders", 4}: 2}) {
		t.Errorf("read %d, %v", n, g.assigned)
	}
	for n := 1; n < len(raw)-4; n++ { // the last four are the user's own, which may be left out
		if _, ok := g.assign(0, raw[:n]); ok {
			t.Errorf("%d bytes of %d were taken for all", n, len(raw))
		}
	}
	if n, ok := g.assign(0, nil); n != 0 || !ok {
		t.Error("a member without a share is not one that cannot be read")
	}
	// Kafka Connect's members have bytes of their own.
	answers := groupsOf(1, 1, 1)
	answers[15].(*kmsg.DescribeGroupsResponse).Groups[0].ProtocolType = "connect"
	d := readOneGroup(t, strimzi(1, []string{rawBroker(t, answers)}), "g0")
	if d.Members[0].Partitions != nil {
		t.Errorf("a worker is assigned %d partitions", *d.Members[0].Partitions)
	}
}

// newGroup reads what the client's own decoder does, and an answer cut
// anywhere is an error.
func TestNewGroupsAreReadAsTheClientDoes(t *testing.T) {
	var odd kmsg.Tags
	odd.Set(9, []byte("odd"))
	for version := range kmsg.NewPtrConsumerGroupDescribeRequest().MaxVersion() + 1 {
		share := func(topic string, ids ...int32) kmsg.Assignment {
			return kmsg.Assignment{TopicPartitions: []kmsg.AssignmentTopicPartition{{Topic: topic, Partitions: ids, UnknownTags: odd}}, UnknownTags: odd}
		}
		want := kmsg.NewPtrConsumerGroupDescribeResponse()
		want.Version = version
		want.Groups = []kmsg.ConsumerGroupDescribeResponseGroup{{Group: "billing", State: "Reconciling", AssignorName: "uniform", UnknownTags: odd,
			Members: []kmsg.ConsumerGroupDescribeResponseGroupMember{
				{MemberID: "m0", InstanceID: kmsg.StringPtr("i0"), RackID: kmsg.StringPtr("r"), ClientID: "c0", ClientHost: "/10.0.0.1", SubscribedTopics: []string{"orders", "x"},
					SubscribedTopicRegex: kmsg.StringPtr("o.*"), Assignment: share("orders", 1, 2), TargetAssignment: share("orders", 1), UnknownTags: odd},
				{MemberID: "m1", ClientID: "c1", ClientHost: "h", TargetAssignment: share("orders", 2, 3)}}}}
		raw := want.AppendTo(nil)
		read := func(raw []byte) (*newGroup, error) {
			req := kmsg.NewPtrConsumerGroupDescribeRequest()
			req.Version = version
			g := newGroupRequest{req}.ResponseKind().(*newGroup)
			return g, g.ReadFrom(raw)
		}
		got, err := read(raw)
		two, none := 2, 0
		if err != nil || got.name != "billing" || got.groups != 1 || got.one.State != "Reconciling" || got.one.Members != 2 ||
			!reflect.DeepEqual(got.one.members, []Member{{"m0", "i0", "c0", "10.0.0.1", &two}, {"m1", "", "c1", "h", &none}}) ||
			!maps.Equal(got.one.assigned, map[spot]int{{"orders", 1}: 0, {"orders", 2}: 0}) {
			t.Errorf("version %d: %v, %+v", version, err, got.one)
		}
		for n := range raw {
			if _, err := read(raw[:n]); err == nil {
				t.Errorf("version %d: %d bytes of %d were taken for all", version, n, len(raw))
			}
		}
	}
}

// Groups whose members are too much for one answer are asked for in halves,
// and one that is too much alone is the only one not read.
func TestGroupsTooLargeTogetherAreReadApart(t *testing.T) {
	g := openRig(t, 1)
	ids := []string{"g0", "g1", "g2", "g3", "huge"}
	for _, id := range ids {
		g.commit(t, id, map[int32]int64{0: 0})
	}
	g.fake.ControlKey(int16(kmsg.DescribeGroups), func(r kmsg.Request) (kmsg.Response, error, bool) {
		g.fake.KeepControl()
		resp := r.ResponseKind().(*kmsg.DescribeGroupsResponse)
		for _, id := range r.(*kmsg.DescribeGroupsRequest).Groups {
			one := kmsg.NewDescribeGroupsResponseGroup()
			one.Group, one.State, one.ProtocolType = id, "Stable", "consumer"
			m := kmsg.NewDescribeGroupsResponseGroupMember()
			m.ProtocolMetadata = make([]byte, answerLimit[15]*2/3)
			if id == "huge" {
				m.ProtocolMetadata = make([]byte, answerLimit[15])
			}
			one.Members = append(one.Members, m)
			resp.Groups = append(resp.Groups, one)
		}
		return resp, nil, true
	})
	out := allGroups(t, g.host, "")
	for _, id := range ids {
		if got := theGroup(t, out.Groups, id); (got.Unread != nil) != (id == "huge") || (got.Unread == nil && got.Members != 1) {
			t.Errorf("%s is %+v, %v", id, got, got.Unread)
		}
	}
}

// A topic the brokers do not name to this console, and one of the newer
// protocol's groups, which the broker then refuses whole.
func TestATopicAnACLHidesIsSaid(t *testing.T) {
	answers := groupsOf(2, 1, 1)
	a := kmsg.NewConsumerMemberAssignment()
	a.Topics = []kmsg.ConsumerMemberAssignmentTopic{{Topic: "orders", Partitions: []int32{0}}, {Topic: "secret", Partitions: []int32{0, 1}}}
	describe := answers[15].(*kmsg.DescribeGroupsResponse)
	describe.Groups[0].Members[0].MemberAssignment = a.AppendTo(nil)
	dead := kmsg.NewDescribeGroupsResponseGroup()
	dead.Group, dead.State = "g1", "Dead"
	describe.Groups = append(describe.Groups, dead)
	refused := kmsg.NewConsumerGroupDescribeResponseGroup()
	refused.Group, refused.ErrorCode = "g1", kerr.TopicAuthorizationFailed.Code
	newer := kmsg.NewPtrConsumerGroupDescribeResponse()
	newer.Groups = append(newer.Groups, refused)
	answers[69] = newer
	h := strimzi(1, []string{rawBroker(t, answers)})
	out := allGroups(t, h, "")
	if g := theGroup(t, out.Groups, "g0"); !slices.Equal(g.Unseen, []string{"secret"}) || g.TopicCount != 2 || g.Unknown < 2 {
		t.Errorf("g0 is %+v", g)
	}
	if g := theGroup(t, out.Groups, "g1"); g.Unread == nil || g.Unread.Code != CodeKafkaRefused || g.Unseen == nil {
		t.Errorf("g1 is %+v", g)
	}
	if d := readOneGroup(t, h, "g0"); !slices.Equal(d.Group.Unseen, []string{"secret"}) {
		t.Errorf("read %+v", d.Group)
	}
}
