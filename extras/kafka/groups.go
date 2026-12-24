package kafka

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"

	"github.com/thonicdev/kubetower/extension"
)

// Group is one consumer group.
type Group struct {
	ID string `json:"id"`
	// Broker is the one that keeps it.
	Broker int `json:"broker"`
	// Unread is why nothing else is known of it.
	Unread *problem `json:"unread,omitempty"`
	State  string   `json:"state,omitempty"`
	// Protocol is `classic`, `consumer` for the one Kafka 4 brings, or `streams`
	// for the one Kafka Streams has of its own.
	Protocol string `json:"protocol,omitempty"`
	Members  int    `json:"members"`
	// MembersUnread is a `streams` group, whose state and members this console
	// does not read: Members is then no count.
	MembersUnread bool `json:"membersUnread,omitempty"`
	// Topics are those it committed to or is assigned, at most maxGroupTopics
	// in the list; TopicCount is all of them.
	Topics     []string `json:"topics"`
	TopicCount int      `json:"topicCount"`
	// Unseen are those of them the brokers do not name to this console, at most
	// maxGroupTopics: deleted, or hidden by an ACL. A topic nobody is assigned
	// can be hidden with no sign of it, its offsets left out by the broker.
	Unseen []string `json:"unseen"`
	// Lag is the sum over the partitions whose lag is known, nil when none is.
	// Unknown counts the others: never committed, or an end nobody said.
	Lag     *int64 `json:"lag"`
	Unknown int    `json:"unknown"`
}

// Groups is POST /clusters/{namespace}/{name}/groups.
type Groups struct {
	Via    Via     `json:"via"`
	Groups []Group `json:"groups"`
	// Total is how many were named, and Past how many of them were past
	// maxGroups, and not looked at.
	Total int `json:"total"`
	Past  int `json:"past"`
	// Share counts the share groups, which have no offset of this kind and are
	// not among Groups.
	Share int `json:"share"`
	// Complete is whether these are all the groups there are. With none, only
	// then is there no group.
	Complete bool `json:"complete"`
	// Hidden is whether an ACL may keep some from this listener.
	Hidden bool `json:"hidden"`
	// Offline counts the partitions groups are kept in that have no leader:
	// no broker names what is in them.
	Offline int `json:"offline"`
	// Unplaced is whether the brokers did not say where groups are kept, which
	// an ACL can hide: Offline is then no count.
	Unplaced bool `json:"unplaced"`
	// Unread is why a broker gave nothing, by its id.
	Unread map[int]*problem `json:"unread"`
}

// Member is one member of a group.
type Member struct {
	ID       string `json:"id"`
	Instance string `json:"instance,omitempty"`
	Client   string `json:"client"`
	Host     string `json:"host"`
	// Partitions is how many it is assigned, nil when its assignment is not one
	// this console reads.
	Partitions *int `json:"partitions"`
}

// GroupPartition is one partition of a topic a group reads. A nil is what
// nobody said: a partition never committed has no lag, not one of zero.
type GroupPartition struct {
	Topic     string `json:"topic"`
	Partition int    `json:"partition"`
	Committed *int64 `json:"committed"`
	End       *int64 `json:"end"`
	Lag       *int64 `json:"lag"`
	// Member is the id of the member it is assigned to.
	Member string `json:"member,omitempty"`
}

// GroupDetail is POST /clusters/{namespace}/{name}/group.
type GroupDetail struct {
	Via   Via   `json:"via"`
	Group Group `json:"group"`
	// Members is at most maxMembers, Group.Members is every one.
	Members []Member `json:"members"`
	// Partitions is at most maxPartition, PartitionCount is every one.
	Partitions     []GroupPartition `json:"partitions"`
	PartitionCount int              `json:"partitionCount"`
	Unread         map[int]*problem `json:"unread"`
}

func (Kafka) groups(h extension.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var ask struct {
			Topic string `json:"topic"`
		}
		if !asks(r, &ask) || (ask.Topic != "" && !topicName.MatchString(ask.Topic)) {
			answer(w, Groups{}, problemf(http.StatusBadRequest, CodeBadRequest, "The request names something that is no topic.", nil))
			return
		}
		inPlace(w, r, reading, func(r *http.Request) (Groups, *problem) { return readGroups(r, h, ask.Topic) })
	})
}

func (Kafka) group(h extension.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var ask struct {
			Group string `json:"group"`
		}
		if !asks(r, &ask) || ask.Group == "" {
			answer(w, GroupDetail{}, problemf(http.StatusBadRequest, CodeBadRequest, "The request does not name a group.", nil))
			return
		}
		inPlace(w, r, reading, func(r *http.Request) (GroupDetail, *problem) { return readGroup(r, h, ask.Group) })
	})
}

// asks reads a request's body into ask; an empty body asks for nothing.
func asks(r *http.Request, ask any) bool {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxAsk+1))
	return err == nil && len(raw) <= maxAsk && (len(raw) == 0 || json.Unmarshal(raw, ask) == nil)
}

// offsetsTopic is where Kafka keeps its groups.
const offsetsTopic = "__consumer_offsets"

func readGroups(r *http.Request, h extension.Host, topic string) (Groups, *problem) {
	t, p := readTarget(r, h)
	if p != nil {
		return Groups{}, p
	}
	l, p := newLink(r, h, t)
	if p != nil {
		return Groups{}, p
	}
	k, m, p := l.gather(r.Context(), t, "")
	if p != nil {
		return Groups{}, p
	}
	out := Groups{Via: l.via(), Groups: []Group{}, Hidden: !m.seesGroups, Total: len(k.groups) + len(k.past), Past: len(k.past), Share: len(k.share), Unplaced: k.unplaced, Unread: k.silent}
	for _, x := range m.topics {
		if x.name == offsetsTopic {
			for _, p := range x.partitions {
				if p.leader < 0 {
					out.Offline++
				}
			}
		}
	}
	out.Complete = m.seesGroups && !k.unplaced && out.Offline == 0 && len(k.silent) == 0 && len(k.past) == 0

	wanted := map[string]bool{}
	for id, g := range k.groups {
		read := g.reads()
		if topic != "" && g.Unread == nil && !read[topic] {
			// One that could not be read may read it.
			delete(k.groups, id)
			continue
		}
		maps.Copy(wanted, read)
	}
	if topic != "" {
		wanted = map[string]bool{topic: true}
	}
	all := layoutOf(m, wanted)
	ends := map[spot]int64{}
	if len(k.groups) > 0 {
		var unread map[int]*problem
		ends, unread = l.ends(r.Context(), t, m, wanted)
		for id, why := range unread {
			if out.Unread[id] == nil {
				out.Unread[id] = why
			}
		}
	}
	var inTime bool
	if out.Groups, inTime = k.list(time.Now().Add(toSum), topic, all, ends); !inTime {
		return Groups{}, problemf(http.StatusBadGateway, CodeTooLarge, "There are more groups than this console adds up in time.", nil)
	}
	return out, nil
}

// list is the groups with their lag, on one topic or on all they read, and
// whether that was done by then.
func (k *keepers) list(by time.Time, topic string, all layout, ends map[spot]int64) ([]Group, bool) {
	out := []Group{}
	for _, id := range slices.Sorted(maps.Keys(k.groups)) {
		if time.Now().After(by) {
			return nil, false
		}
		g := k.groups[id]
		read := g.reads()
		names := slices.Sorted(maps.Keys(read))
		g.Topics, g.TopicCount, g.Unseen = firstTopics(names), len(names), all.unseen(names)
		if topic != "" {
			read = map[string]bool{topic: read[topic]}
		}
		g.sum(read, all, ends)
		out = append(out, g.Group)
	}
	return out, true
}

func readGroup(r *http.Request, h extension.Host, id string) (GroupDetail, *problem) {
	t, p := readTarget(r, h)
	if p != nil {
		return GroupDetail{}, p
	}
	l, p := newLink(r, h, t)
	if p != nil {
		return GroupDetail{}, p
	}
	k, m, p := l.gather(r.Context(), t, id)
	if p != nil {
		return GroupDetail{}, p
	}
	g, ok := k.groups[id]
	switch {
	case ok && g.Unread != nil:
		return GroupDetail{}, g.Unread
	case !ok && len(k.silent) > 0:
		ids := slices.Sorted(maps.Keys(k.silent))
		for _, id := range ids {
			if k.silent[id].Code == CodeTooLarge {
				return GroupDetail{}, k.silent[id] // it did answer
			}
		}
		return GroupDetail{}, problemf(http.StatusBadGateway, CodeGroupUnread, "The broker that keeps this group did not answer.", k.silent[ids[0]])
	case !ok:
		return GroupDetail{}, problemf(http.StatusNotFound, CodeNoSuchGroup, "There is no consumer group of this name.", nil)
	}
	read := g.reads()
	g.Topics = slices.Sorted(maps.Keys(read))
	all := layoutOf(m, read)
	g.TopicCount, g.Unseen = len(g.Topics), all.unseen(g.Topics)
	out := GroupDetail{Via: l.via(), Members: append([]Member{}, g.members...), Partitions: []GroupPartition{}}
	var ends map[spot]int64
	ends, out.Unread = l.ends(r.Context(), t, m, read)
	g.sum(read, all, ends)
	out.Group = g.Group
	spots := g.spots(all)
	out.PartitionCount = len(spots)
	for _, at := range spots[:min(len(spots), maxPartition)] {
		row := GroupPartition{Topic: at.topic, Partition: at.partition, Lag: g.lag(at, ends)}
		if n, ok := g.committed[at]; ok {
			row.Committed = &n
		}
		if n, ok := ends[at]; ok {
			row.End = &n
		}
		if i, ok := g.assigned[at]; ok && i < len(g.members) {
			row.Member = g.members[i].ID
		}
		out.Partitions = append(out.Partitions, row)
	}
	return out, nil
}

func firstTopics(names []string) []string {
	return append([]string{}, names[:min(len(names), maxGroupTopics)]...)
}

// layout is the partitions the brokers name, for the topics these groups read:
// built once, so that a group costs what it names and no more.
type layout struct {
	known map[string]bool
	// count is how many partitions a topic has, there each of them.
	count map[string]int
	there map[spot]bool
}

func layoutOf(m metadata, topics map[string]bool) layout {
	l := layout{known: map[string]bool{}, count: map[string]int{}, there: map[spot]bool{}}
	for _, x := range m.topics {
		l.known[x.name] = true
		if !topics[x.name] {
			continue
		}
		for _, p := range x.partitions {
			if at := (spot{x.name, p.id}); !l.there[at] {
				l.there[at] = true
				l.count[x.name]++
			}
		}
	}
	return l
}

// unseen is which of these topics the brokers did not name.
func (l layout) unseen(names []string) []string {
	return firstTopics(slices.DeleteFunc(slices.Clone(names), func(name string) bool { return l.known[name] }))
}

// spot is one partition of one topic.
type spot struct {
	topic     string
	partition int
}

// kept is a group as the broker that keeps it gives it.
type kept struct {
	Group
	members []Member
	// committed is the next offset it will read, assigned the member (its place
	// in members) that reads it.
	committed map[spot]int64
	assigned  map[spot]int
}

// reads is the topics it committed to or is assigned.
func (g kept) reads() map[string]bool {
	out := map[string]bool{}
	for at := range g.committed {
		out[at.topic] = true
	}
	for at := range g.assigned {
		out[at.topic] = true
	}
	return out
}

// spots is every partition of the topics it reads, in order: those the topics
// have, and those the group alone still names.
func (g kept) spots(l layout) []spot {
	all := maps.Clone(l.there)
	for at := range g.committed {
		all[at] = true
	}
	for at := range g.assigned {
		all[at] = true
	}
	return slices.SortedFunc(maps.Keys(all), func(a, b spot) int {
		return cmp.Or(strings.Compare(a.topic, b.topic), a.partition-b.partition)
	})
}

// lag is how far behind it is on one partition, nil when that is not known:
// never committed, an end nobody said, or an end before what was committed,
// which is a topic made again.
func (g kept) lag(at spot, ends map[spot]int64) *int64 {
	done, ok := g.committed[at]
	end, said := ends[at]
	if !ok || !said || end < done {
		return nil
	}
	n := end - done
	return &n
}

// sum adds up the lag over these topics. It looks at what the group names, and
// only counts the partitions it does not: a topic can have many, and be read by
// every group.
func (g *kept) sum(topics map[string]bool, l layout, ends map[spot]int64) {
	for topic, read := range topics {
		if read {
			g.Unknown += l.count[topic]
		}
	}
	for at := range g.committed {
		if !topics[at.topic] {
			continue
		}
		n := g.lag(at, ends)
		if !l.there[at] {
			g.Unknown++
		}
		if n == nil {
			continue
		}
		g.Unknown--
		if g.Lag == nil {
			g.Lag = new(int64)
		}
		*g.Lag += *n
	}
	for at := range g.assigned {
		if _, ok := g.committed[at]; !ok && topics[at.topic] && !l.there[at] {
			g.Unknown++
		}
	}
}

// keepers gathers the groups from the brokers that keep them.
type keepers struct {
	l *link
	// only is the one group wanted; empty for all.
	only string

	mu     sync.Mutex
	groups map[string]kept
	// named are the groups to look at, past those that maxGroups left out.
	named, past map[string]bool
	// share are the share groups, left out.
	share map[string]bool
	held  int
	// unplaced is whether no broker said where groups are kept.
	unplaced bool
	// silent is why a broker named no group, or not all.
	silent map[int]*problem
}

// read asks one broker for the groups it keeps. A broker lists those alone,
// and says of any other that it does not keep it.
func (k *keepers) read(ctx context.Context, node Pod, b broker) error {
	names := []string{k.only}
	var listed map[string]string
	if k.only == "" {
		var err error
		listed, err = listGroups(ctx, b)
		if err != nil && listed == nil {
			return err
		}
		names = k.name(listed)
		if err != nil {
			// Still loading them: it named those it has.
			k.mu.Lock()
			k.silent[node.ID] = k.l.said(node.Name, err)
			k.mu.Unlock()
		}
	}
	for some := range slices.Chunk(names, 20) {
		described, err := describeGroups(ctx, b, some)
		for _, id := range some {
			g, why := described[id], err
			if why == nil {
				why = g.err
			}
			if why == nil && g.dead {
				g, why = describeNew(ctx, b, id)
			}
			if isKafka(why, kerr.GroupIDNotFound) || errors.Is(why, errNoSuchKind) {
				// Neither protocol has it, and the broker may still list it.
				if k.only != "" {
					var unlisted error
					if listed, unlisted = listGroups(ctx, b); listed == nil && unlisted != nil {
						return unlisted
					}
				}
				if listed[id] == "streams" {
					g, why = oneGroup{kept: kept{Group: Group{Protocol: "streams", MembersUnread: true}}}, nil
				}
			}
			if isKafka(why, kerr.GroupIDNotFound) || errors.Is(why, errNoSuchKind) || (k.only != "" && isKafka(why, kerr.NotCoordinator)) {
				continue // deleted since, or another broker's
			}
			if why == nil {
				g.committed, why = readCommitted(ctx, b, id)
			}
			if why != nil && k.only != "" && !isKafka(why, kerr.GroupAuthorizationFailed) {
				return why
			}
			g.ID, g.Broker = id, node.ID
			if why == nil {
				why = k.hold(len(g.committed) + len(g.assigned))
			}
			if why != nil {
				g.kept = kept{Group: Group{ID: id, Broker: node.ID, Topics: []string{}, Unseen: []string{}, Unread: k.l.said(node.Name, why)}}
			}
			k.keep(g.kept)
		}
	}
	return nil
}

// name notes the groups a broker listed, and is those to look at.
func (k *keepers) name(listed map[string]string) []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := []string{}
	for _, id := range slices.Sorted(maps.Keys(listed)) {
		if listed[id] == "share" {
			k.share[id] = true
			continue
		}
		if !k.named[id] && len(k.named) == maxGroups {
			k.past[id] = true
			continue
		}
		k.named[id] = true
		out = append(out, id)
	}
	return out
}

func (k *keepers) keep(g kept) {
	k.mu.Lock()
	defer k.mu.Unlock()
	// One handed over in between is named by two brokers, and read by one.
	if had, ok := k.groups[g.ID]; !ok || had.Unread != nil {
		k.groups[g.ID] = g
	}
}

func (k *keepers) hold(partitions int) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.held+partitions > maxHeld {
		return problemf(http.StatusBadGateway, CodeTooLarge, "The groups read more partitions than this console keeps.", nil)
	}
	k.held += partitions
	return nil
}

func isKafka(err error, one ...*kerr.Error) bool {
	return slices.ContainsFunc(one, func(e *kerr.Error) bool { return errors.Is(err, e) })
}

// listGroups is the groups a broker keeps, by their id. With an error the list
// is what it has so far, nil for none. Each has the kind the broker gives:
// `consumer`, `share`, `streams`, or that of another program (`connect`).
func listGroups(ctx context.Context, b broker) (map[string]string, error) {
	raw, err := b.ask(ctx, kmsg.NewPtrListGroupsRequest())
	if err != nil {
		return nil, err
	}
	resp := raw.(*kmsg.ListGroupsResponse)
	if len(resp.Groups) == 0 {
		return nil, refusedKafka(resp.ErrorCode)
	}
	out := map[string]string{}
	for _, g := range resp.Groups {
		out[g.Group] = g.ProtocolType
	}
	return out, refusedKafka(resp.ErrorCode)
}

// oneGroup is what a broker says of a group, without its offsets.
type oneGroup struct {
	kept
	err error
	// dead is a group it has none of this protocol by that name.
	dead bool
}

// describeGroups reads groups of the older protocol. Asked for too many at once
// it is asked for fewer, and one that is too much alone is that group's error.
func describeGroups(ctx context.Context, b broker, ids []string) (map[string]oneGroup, error) {
	req := kmsg.NewPtrDescribeGroupsRequest()
	req.Groups = ids
	raw, err := b.ask(ctx, req)
	if errors.Is(err, errTooLarge) && len(ids) > 1 {
		out, err := describeGroups(ctx, b, ids[:len(ids)/2])
		if err != nil {
			return nil, err
		}
		rest, err := describeGroups(ctx, b, ids[len(ids)/2:])
		if err != nil {
			return nil, err
		}
		maps.Copy(out, rest)
		return out, nil
	}
	if errors.Is(err, errTooLarge) {
		return map[string]oneGroup{ids[0]: {err: err}}, nil
	}
	if err != nil {
		return nil, err
	}
	out := map[string]oneGroup{}
	for _, id := range ids {
		out[id] = oneGroup{err: errors.New("the broker said nothing of it")}
	}
	for _, g := range raw.(*kmsg.DescribeGroupsResponse).Groups {
		if _, asked := out[g.Group]; !asked {
			continue
		}
		one := oneGroup{err: refusedKafka(g.ErrorCode), dead: g.State == "Dead"}
		one.State, one.Protocol, one.Members = short(g.State), "classic", len(g.Members)
		one.assigned = map[spot]int{}
		for i, m := range g.Members {
			row := memberOf(m.MemberID, m.InstanceID, m.ClientID, m.ClientHost)
			// Another protocol's bytes mean something else (Kafka Connect's).
			if g.ProtocolType == "consumer" {
				if n, ok := one.assign(i, m.MemberAssignment); ok {
					row.Partitions = &n
				}
			}
			if i < maxMembers {
				one.members = append(one.members, row)
			}
		}
		out[g.Group] = one
	}
	return out, nil
}

func memberOf(id string, instance *string, client, host string) Member {
	m := Member{ID: short(id), Client: short(client), Host: short(strings.TrimPrefix(host, "/"))}
	if instance != nil {
		m.Instance = short(*instance)
	}
	return m
}

// assign reads an assignment as the consumers of the older protocol write it.
// The broker keeps it unread, so it may be anything. A member waiting for its
// share has none, which is empty.
func (g *kept) assign(member int, raw []byte) (int, bool) {
	if len(raw) == 0 {
		return 0, true
	}
	var a kmsg.ConsumerMemberAssignment
	if a.ReadFrom(raw) != nil {
		return 0, false
	}
	n := 0
	for _, t := range a.Topics {
		for _, p := range t.Partitions {
			g.give(member, t.Topic, p)
			n++
		}
	}
	return n, true
}

func (g *kept) give(member int, topic string, partition int32) {
	if topicName.MatchString(topic) && partition >= 0 {
		g.assigned[spot{topic, int(partition)}] = member
	}
}

// readCommitted is every offset a group committed. A partition without one is
// not there.
func readCommitted(ctx context.Context, b broker, id string) (map[spot]int64, error) {
	req := kmsg.NewPtrOffsetFetchRequest()
	req.Group, req.Topics = id, nil
	raw, err := b.ask(ctx, req)
	if err != nil {
		return nil, err
	}
	resp := raw.(*kmsg.OffsetFetchResponse)
	if err := refusedKafka(resp.ErrorCode); err != nil {
		return nil, err
	}
	out := map[spot]int64{}
	for _, t := range resp.Topics {
		if !topicName.MatchString(t.Topic) {
			continue
		}
		for _, p := range t.Partitions {
			if p.ErrorCode == 0 && p.Offset >= 0 && p.Partition >= 0 {
				out[spot{t.Topic, int(p.Partition)}] = p.Offset
			}
		}
	}
	return out, nil
}

// gather reads the groups, or only one, from every registered broker.
func (l *link) gather(ctx context.Context, t target, only string) (*keepers, metadata, *problem) {
	l.rights = true
	k := &keepers{l: l, only: only, groups: map[string]kept{}, named: map[string]bool{}, past: map[string]bool{}, share: map[string]bool{}, silent: map[int]*problem{}}
	asked := -1
	m, p := l.first(ctx, t, func(ctx context.Context, node Pod, b broker, m metadata) error {
		asked = node.ID
		k.unplaced = only == "" && !placed(ctx, b, m)
		if err := k.read(ctx, node, b); err != nil {
			k.silent[node.ID] = l.said(node.Name, err)
		}
		return nil
	})
	if p != nil {
		return nil, m, p
	}
	if len(k.groups) > 0 && only != "" {
		return k, m, nil
	}
	ids := map[int]bool{}
	for id := range m.hosts {
		ids[id] = id != asked
	}
	ctx, found := context.WithCancel(ctx)
	defer found()
	silent := l.askThose(ctx, t, m, ids, func(ctx context.Context, node Pod, b broker) error {
		err := k.read(ctx, node, b)
		if err == nil && only != "" {
			k.mu.Lock()
			defer k.mu.Unlock()
			if len(k.groups) > 0 {
				found() // the others do not keep it
			}
		}
		return err
	})
	maps.Copy(k.silent, silent)
	return k, m, nil
}

// placed is whether the broker says where groups are kept, or that there is no
// such place yet, where nobody ever committed. A topic an ACL hides is missing
// from the list of all, as one that does not exist is. Asked for the end of its
// first partition, a broker refuses the one and does not know the other: the
// right it looks at is the same. Metadata would tell them apart too, and before
// 2.8 a broker creates this topic where that names it, whatever the request
// says of it.
func placed(ctx context.Context, b broker, m metadata) bool {
	for _, x := range m.topics {
		if x.name == offsetsTopic {
			return x.refused == nil
		}
	}
	raw, err := b.ask(ctx, endsOf([]spot{{offsetsTopic, 0}}))
	if err != nil {
		return false
	}
	for _, x := range raw.(*kmsg.ListOffsetsResponse).Topics {
		if x.Topic == offsetsTopic && len(x.Partitions) == 1 {
			return isKafka(refusedKafka(x.Partitions[0].ErrorCode), kerr.UnknownTopicOrPartition)
		}
	}
	return false
}

// askThose runs use on the brokers of ids that are true, and is why each of
// those gave nothing.
func (l *link) askThose(ctx context.Context, t target, m metadata, ids map[int]bool, use func(context.Context, Pod, broker) error) map[int]*problem {
	nodes, unread := []Pod{}, map[int]*problem{}
	for id, wanted := range ids {
		if !wanted {
			continue
		}
		if node, why := podFor(t, id, m.hosts[id]); why != nil {
			unread[id] = why
		} else {
			nodes = append(nodes, node)
		}
	}
	slices.SortFunc(nodes, func(a, b Pod) int { return a.ID - b.ID })
	maps.Copy(unread, l.each(ctx, nodes, use))
	return unread
}

// ends is the next offset of every partition of the topics these groups read,
// or of one topic. It is read after what they committed, so that a group that
// keeps up is not ahead of it.
func (l *link) ends(ctx context.Context, t target, m metadata, topics map[string]bool) (map[spot]int64, map[int]*problem) {
	leaders := map[int]bool{}
	for _, x := range m.topics {
		if topics[x.name] {
			for _, p := range x.partitions {
				if p.leader >= 0 {
					leaders[p.leader] = true
				}
			}
		}
	}
	var mu sync.Mutex
	out := map[spot]int64{}
	unread := l.askThose(ctx, t, m, leaders, func(ctx context.Context, node Pod, b broker) error {
		led := []spot{}
		for _, x := range m.topics {
			if !topics[x.name] {
				continue
			}
			for _, p := range x.partitions {
				if p.leader == node.ID {
					led = append(led, spot{x.name, p.id})
				}
			}
		}
		for some := range slices.Chunk(led, maxPartition) {
			said, err := readEnds(ctx, b, some)
			if err != nil {
				return err
			}
			mu.Lock()
			maps.Copy(out, said)
			mu.Unlock()
		}
		return nil
	})
	return out, unread
}

// readEnds is the next offset of partitions a broker leads, those of one topic
// together. One it refuses is left out.
func readEnds(ctx context.Context, b broker, led []spot) (map[spot]int64, error) {
	wanted := map[spot]bool{}
	for _, at := range led {
		wanted[at] = true
	}
	raw, err := b.ask(ctx, endsOf(led))
	if err != nil {
		return nil, err
	}
	out := map[spot]int64{}
	for _, t := range raw.(*kmsg.ListOffsetsResponse).Topics {
		for _, p := range t.Partitions {
			if at := (spot{t.Topic, int(p.Partition)}); wanted[at] && p.ErrorCode == 0 && p.Offset >= 0 {
				out[at] = p.Offset
			}
		}
	}
	return out, nil
}

// endsOf asks for the next offset of partitions, those of one topic together.
func endsOf(led []spot) *kmsg.ListOffsetsRequest {
	req := kmsg.NewPtrListOffsetsRequest()
	req.ReplicaID = -1
	for _, at := range led {
		if n := len(req.Topics); n == 0 || req.Topics[n-1].Topic != at.topic {
			t := kmsg.NewListOffsetsRequestTopic()
			t.Topic = at.topic
			req.Topics = append(req.Topics, t)
		}
		p := kmsg.NewListOffsetsRequestTopicPartition()
		p.Partition, p.Timestamp = int32(at.partition), nextOffset
		last := &req.Topics[len(req.Topics)-1]
		last.Partitions = append(last.Partitions, p)
	}
	return req
}
