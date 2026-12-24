package kafka

import (
	"slices"
	"testing"
)

// gone is a cluster of three whose broker 0 is stopped and its pod deleted:
// the brokers no longer name it, and no pod stands for it.
func gone() (target, metadata) {
	t := target{}
	t.Cluster.Cluster.Name = "demo"
	t.Cluster.Cluster.Pools = []Pool{{Name: "main", Roles: []string{"controller", "broker"}, nodeIDs: []int{0, 1, 2}}, {Name: "quorum", Roles: []string{"controller"}, nodeIDs: []int{8}}}
	t.Nodes = []Pod{{Name: "demo-main-1", ID: 1, Broker: true, Ready: true}, {Name: "demo-main-2", ID: 2, Broker: true, Ready: true}}
	return t, metadata{
		hosts: map[int]string{1: "demo-main-1.demo", 2: "demo-main-2.demo"},
		topics: []topicMeta{
			{name: "moved", partitions: []partition{{id: 0, leader: 1, replicas: []int32{0, 1}, isr: []int32{1}}}},
			{name: "lost", partitions: []partition{{id: 0, leader: -1, replicas: []int32{0}, isr: []int32{0}}}},
		},
	}
}

func ids(list []Broker) []int {
	out := []int{}
	for _, b := range list {
		out = append(out, b.ID)
	}
	return out
}

func TestABrokerWhosePodIsGoneIsNamed(t *testing.T) {
	for name, forget := range map[string]func(*target, *metadata){
		"declared and holding copies": func(*target, *metadata) {},
		"declared, holding nothing":   func(_ *target, m *metadata) { m.topics = nil },
		"holding copies, pools unread": func(c *target, _ *metadata) {
			c.Cluster.Cluster.Pools = nil
		},
	} {
		c, m := gone()
		forget(&c, &m)
		failed := map[int]*problem{}
		list, _, _ := brokerList(c, m, failed)
		if got := ids(list); !slices.Equal(got, []int{0, 1, 2}) {
			t.Errorf("%s: brokers %v", name, got)
			continue
		}
		if list[0].Registered || failed[0] == nil || failed[0].Code != CodeNotRegistered {
			t.Errorf("%s: broker 0 is %+v, failed %v", name, list[0], failed[0])
		}
	}
}

// A pool made smaller on purpose, its copies moved away first: the broker it
// no longer has is no missing broker.
func TestAPoolMadeSmallerLeavesNoBrokerBehind(t *testing.T) {
	c, m := gone()
	c.Cluster.Cluster.Pools[0].nodeIDs = []int{1, 2}
	m.topics = []topicMeta{{name: "moved", partitions: []partition{{id: 0, leader: 1, replicas: []int32{1, 2}, isr: []int32{1, 2}}}}}
	failed := map[int]*problem{}
	if list, _, _ := brokerList(c, m, failed); !slices.Equal(ids(list), []int{1, 2}) {
		t.Errorf("brokers %v", ids(list))
	}
	if failed[0] != nil {
		t.Errorf("broker 0 is reported: %v", failed[0])
	}
}

// One copy is known when its leader named it, whatever a follower did; all of
// them only when every broker that holds one named it.
func TestTheTwoSizesAreKnownApart(t *testing.T) {
	_, m := gone()
	s := sizesOf(m)
	s.rows[0].one, s.rows[0].leaders, s.rows[0].all, s.rows[0].copies = 7, 1, 7, 1
	rows, _ := topicRows(m, s, nil)
	if rows[0].Bytes == nil || *rows[0].Bytes != 7 || rows[0].Disk != nil {
		t.Errorf("moved: %+v", rows[0])
	}
	if rows[1].Bytes != nil || rows[1].Disk != nil || rows[1].Offline != 1 {
		t.Errorf("lost: %+v", rows[1])
	}
}

// Until another is elected, the quorum still names a controller that died.
func TestADeadBrokerIsNoController(t *testing.T) {
	list := []Broker{{ID: 0}, {ID: 1, Registered: true}}
	for id, want := range map[int]bool{0: false, 1: true, 8: true} {
		if got := living(&id, list); (got != nil) != want {
			t.Errorf("controller %d shown: %v", id, got != nil)
		}
	}
	if living(nil, list) != nil {
		t.Error("an unknown controller is shown")
	}
}
