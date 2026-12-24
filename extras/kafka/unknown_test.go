package kafka

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/twmb/franz-go/pkg/kmsg"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/thonicdev/kubetower/extension"
)

// What a broker did not say is unknown, never zero: each way it can leave
// something out.

// changed lets f change what the brokers answer to one request.
func changed[T kmsg.Response](g *rig, key int16, f func(kmsg.Request, T)) {
	g.fake.ControlKey(key, func(r kmsg.Request) (kmsg.Response, error, bool) {
		g.fake.KeepControl()
		resp := r.ResponseKind().(T)
		f(r, resp)
		return resp, nil, true
	})
}

func topicNamed(t *testing.T, s State, name string) Topic {
	t.Helper()
	for _, x := range s.Topics {
		if x.Name == name {
			return x
		}
	}
	t.Fatalf("no topic %s", name)
	return Topic{}
}

func sized(topic string, partitions ...int32) kmsg.DescribeLogDirsResponseDirTopic {
	out := kmsg.NewDescribeLogDirsResponseDirTopic()
	out.Topic = topic
	for _, id := range partitions {
		p := kmsg.NewDescribeLogDirsResponseDirTopicPartition()
		p.Partition, p.Size = id, 5
		out.Partitions = append(out.Partitions, p)
	}
	return out
}

func TestALogDirectoryThatDoesNotSay(t *testing.T) {
	orders := []int32{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13}
	full := func() kmsg.DescribeLogDirsResponseDir {
		d := kmsg.NewDescribeLogDirsResponseDir()
		d.Dir, d.Topics = "/a", append(d.Topics, sized("orders", orders...), sized("empty", 0))
		return d
	}
	for name, c := range map[string]struct {
		answer                func(*kmsg.DescribeLogDirsResponse)
		disk, orders, nothing bool // known: the broker's disk, the size of orders, of empty
		bytes                 int64
	}{
		"everything named": {func(r *kmsg.DescribeLogDirsResponse) { r.Dirs = append(r.Dirs, full()) }, true, true, true, 70},
		"the whole answer refused": {func(r *kmsg.DescribeLogDirsResponse) {
			r.ErrorCode = 31
			r.Dirs = append(r.Dirs, full())
		}, false, false, false, 0},
		"a partition left out": {func(r *kmsg.DescribeLogDirsResponse) {
			d := full()
			d.Topics[0] = sized("orders", orders[1:]...)
			r.Dirs = append(r.Dirs, d)
		}, true, false, true, 0},
		"a topic left out": {func(r *kmsg.DescribeLogDirsResponse) {
			d := full()
			d.Topics = d.Topics[:1]
			r.Dirs = append(r.Dirs, d)
		}, true, true, false, 70},
		"one named twice, another left out": {func(r *kmsg.DescribeLogDirsResponse) {
			d := full()
			d.Topics[0] = sized("orders", append([]int32{1}, orders[1:]...)...)
			r.Dirs = append(r.Dirs, d)
		}, true, false, true, 0},
		"a copy being moved here": {func(r *kmsg.DescribeLogDirsResponse) {
			d, other := full(), kmsg.NewDescribeLogDirsResponseDir()
			moving := sized("orders", 0)
			moving.Partitions[0].IsFuture = true
			other.Topics = append(other.Topics, moving)
			d.Topics[0] = sized("orders", orders[1:]...)
			r.Dirs = append(r.Dirs, d, other)
		}, true, false, true, 0},
		"a second directory it cannot read": {func(r *kmsg.DescribeLogDirsResponse) {
			bad := kmsg.NewDescribeLogDirsResponseDir()
			bad.ErrorCode = 56 // KAFKA_STORAGE_ERROR
			r.Dirs = append(r.Dirs, full(), bad)
		}, false, false, false, 0},
		"no directory at all": {func(*kmsg.DescribeLogDirsResponse) {}, false, false, false, 0},
	} {
		t.Run(name, func(t *testing.T) {
			g := openRig(t, 1)
			changed(g, 35, func(_ kmsg.Request, r *kmsg.DescribeLogDirsResponse) { c.answer(r) })
			s := readBrokers(t, g.host)
			if b := s.Brokers[0]; (b.Disk != nil) != c.disk || (b.Unread == nil) != c.disk {
				t.Errorf("the broker: %+v %+v", b.Disk, b.Unread)
			}
			row := topicNamed(t, s, "orders")
			if (row.Bytes != nil) != c.orders || (row.Disk != nil) != c.orders || (row.Bytes != nil && *row.Bytes != c.bytes) {
				t.Errorf("orders: %v %v", row.Bytes, row.Disk)
			}
			if row = topicNamed(t, s, "empty"); (row.Bytes != nil) != c.nothing || (row.Disk != nil) != c.nothing {
				t.Errorf("empty: %v %v", row.Bytes, row.Disk)
			}
		})
	}
}

// A topic, or a partition, given with an error is not one without partitions
// and without a byte.
func TestATopicGivenWithAnError(t *testing.T) {
	g := openRig(t, 1)
	changed(g, 3, func(_ kmsg.Request, r *kmsg.MetadataResponse) {
		b := kmsg.NewMetadataResponseBroker()
		b.Host, b.Port = "x", 9092
		r.Brokers = append(r.Brokers, b)
		for name, code := range map[string][2]int16{"denied": {29, 0}, "bare": {0, 0}, "half": {0, 72}, "sound": {0, replicaNotAvailable}} {
			topic := kmsg.NewMetadataResponseTopic()
			topic.Topic, topic.ErrorCode = kmsg.StringPtr(name), code[0]
			if code[0] == 0 && name != "bare" {
				p := kmsg.NewMetadataResponseTopicPartition()
				p.ErrorCode, p.Leader, p.Replicas, p.ISR = code[1], 0, []int32{0}, []int32{0}
				topic.Partitions = append(topic.Partitions, p)
			}
			r.Topics = append(r.Topics, topic)
		}
	})
	changed(g, 35, func(_ kmsg.Request, r *kmsg.DescribeLogDirsResponse) {
		d := kmsg.NewDescribeLogDirsResponseDir()
		d.Topics = append(d.Topics, sized("half", 0), sized("sound", 0))
		r.Dirs = append(r.Dirs, d)
	})
	s := readBrokers(t, g.host)
	for _, name := range []string{"denied", "bare"} {
		if x := topicNamed(t, s, name); x.Unread == nil || x.Bytes != nil || x.Disk != nil {
			t.Errorf("%s: %+v", name, x)
		}
	}
	if s.Totals.Unread != 2 || s.Totals.Topics != 4 {
		t.Errorf("totals: %+v", s.Totals)
	}
	if x := topicNamed(t, s, "half"); x.Bytes != nil || x.Disk != nil {
		t.Errorf("half: %+v", x)
	}
	if x := topicNamed(t, s, "sound"); x.Unread != nil || x.Bytes == nil || x.Disk == nil {
		t.Errorf("sound: %+v", x)
	}
	refusedWith(t, serve(g.host, http.MethodPost, demo+"/topic", `{"topic":"denied"}`), http.StatusBadGateway, CodeKafkaRefused)
}

func TestAnOffsetThatIsRefusedIsUnknown(t *testing.T) {
	g := openRig(t, 1)
	changed(g, 2, func(r kmsg.Request, resp *kmsg.ListOffsetsResponse) {
		topic := kmsg.NewListOffsetsResponseTopic()
		topic.Topic = "orders"
		for _, x := range r.(*kmsg.ListOffsetsRequest).Topics[0].Partitions {
			p := kmsg.NewListOffsetsResponseTopicPartition()
			p.Partition, p.Offset = x.Partition, 12
			if x.Partition == 1 {
				p.ErrorCode = 6
			}
			topic.Partitions = append(topic.Partitions, p)
		}
		resp.Topics = append(resp.Topics, topic)
	})
	d := readOne(t, g.host, "orders")
	if p := d.Partitions[0]; p.Begin == nil || *p.Begin != 12 || p.End == nil {
		t.Errorf("partition 0: %+v", p)
	}
	if p := d.Partitions[1]; p.Begin != nil || p.End != nil {
		t.Errorf("partition 1: %v %v", *p.Begin, *p.End)
	}
}

func TestAQuorumThatDoesNotSay(t *testing.T) {
	for name, c := range map[string]struct {
		code, partition int16
		leader          int32
		known           bool
	}{"named": {0, 0, 0, true}, "refused": {31, 0, 0, false}, "its partition refused": {0, 3, 0, false}, "none elected": {0, 0, -1, false}} {
		g := openRig(t, 1)
		g.fake.ControlKey(18, everyRead(g))
		changed(g, 55, func(_ kmsg.Request, r *kmsg.DescribeQuorumResponse) {
			p := kmsg.NewDescribeQuorumResponseTopicPartition()
			p.ErrorCode, p.LeaderID = c.partition, c.leader
			topic := kmsg.NewDescribeQuorumResponseTopic()
			topic.Partitions = append(topic.Partitions, p)
			r.ErrorCode, r.Topics = c.code, append(r.Topics, topic)
		})
		if got := readBrokers(t, g.host).Controller; (got != nil) != c.known {
			t.Errorf("%s: controller %v", name, got)
		}
	}
}

// A tunnel that ends at another pod, or does not say where, is not used.
func TestATunnelToAnotherPodIsNotUsed(t *testing.T) {
	for name, astray := range map[string]func(*extension.Tunnel){
		"another pod": func(t *extension.Tunnel) { t.Pod = "demo-main-9" },
		"not told":    func(t *extension.Tunnel) { t.PodKnown = false },
	} {
		g := openRig(t, 1)
		g.host.astray = astray
		g.record()
		refusedWith(t, serve(g.host, http.MethodPost, demo+"/brokers", ""), http.StatusBadGateway, CodeTunnelFailed)
		if n := len(g.received()); n != 0 || g.host.active != 0 {
			t.Errorf("%s: %d kinds of request sent, %d tunnels open", name, n, g.host.active)
		}
	}
}

func TestAPodOfAnotherClusterIsNoNode(t *testing.T) {
	for cluster, want := range map[string]bool{"demo": true, "other": false} {
		o := brokerPod("shop", "demo", 3)
		o["metadata"].(map[string]any)["labels"].(map[string]any)[labelCluster] = cluster
		if _, ok := podOf(&unstructured.Unstructured{Object: o}, "demo"); ok != want {
			t.Errorf("labelled %s: %v", cluster, ok)
		}
	}
}

// Another pod carrying a broker's id does not hide the pod that broker names.
func TestTwoPodsWithOneID(t *testing.T) {
	c := target{Nodes: []Pod{{Name: "demo-a-1", ID: 1, Broker: true}, {Name: "demo-main-1", ID: 1, Broker: true}}}
	c.Cluster.Cluster.Name = "demo"
	if pod, why := podFor(c, 1, "demo-main-1.demo-kafka-brokers.shop.svc"); why != nil || pod.Name != "demo-main-1" {
		t.Errorf("%+v %v", pod, why)
	}
}

func TestPartitionsHaveACeiling(t *testing.T) {
	g := openRig(t, 1)
	changed(g, 3, func(_ kmsg.Request, r *kmsg.MetadataResponse) {
		b := kmsg.NewMetadataResponseBroker()
		b.Host, b.Port = "x", 9092
		topic := kmsg.NewMetadataResponseTopic()
		topic.Topic = kmsg.StringPtr("orders")
		for i := range maxPartition + 5 {
			p := kmsg.NewMetadataResponseTopicPartition()
			p.Partition, p.Leader = int32(i), -1
			topic.Partitions = append(topic.Partitions, p)
		}
		r.Brokers, r.Topics = append(r.Brokers, b), append(r.Topics, topic)
	})
	if d := readOne(t, g.host, "orders"); len(d.Partitions) != maxPartition || d.PartitionCount != maxPartition+5 {
		t.Errorf("%d partitions of %d", len(d.Partitions), d.PartitionCount)
	}
}

// Past maxTopics the list is cut, the totals are not, and what is in trouble
// is listed first.
func TestTotalsCountWhatIsNotListed(t *testing.T) {
	m := metadata{}
	for i := range maxTopics + 10 {
		x := topicMeta{name: fmt.Sprintf("t%05d", i), internal: i == maxTopics+1, partitions: []partition{{leader: 1, replicas: []int32{1}, isr: []int32{1}}}}
		switch i {
		case maxTopics + 7:
			x.partitions[0].leader = -1
		case maxTopics + 8:
			x.partitions[0].isr = nil
		}
		m.topics = append(m.topics, x)
	}
	rows, totals := topicRows(m, sizesOf(m), nil)
	if totals != (Totals{Topics: maxTopics + 10, Internal: 1, Under: 1, Offline: 1}) || len(rows) != maxTopics {
		t.Fatalf("%d rows, %+v", len(rows), totals)
	}
	if a, b := rows[maxTopics-2].Name, rows[maxTopics-1].Name; a != "t05007" || b != "t05008" {
		t.Errorf("last: %s %s", a, b)
	}
}

// A disk whose size the broker does not know, -1, has none.
func TestADiskWithoutASizeHasNone(t *testing.T) {
	g := openRig(t, 1)
	total, usable := int64(100), int64(-1)
	changed(g, 35, func(_ kmsg.Request, r *kmsg.DescribeLogDirsResponse) {
		d := kmsg.NewDescribeLogDirsResponseDir()
		d.TotalBytes, d.UsableBytes = total, usable
		r.Dirs = append(r.Dirs, d)
	})
	for range 2 {
		if d := readBrokers(t, g.host).Brokers[0].Disk; d == nil || d.Total != nil || d.Usable != nil {
			t.Errorf("total %d, usable %d: %+v", total, usable, d)
		}
		total, usable = usable, total
	}
}
