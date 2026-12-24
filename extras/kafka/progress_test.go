package kafka

import (
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/twmb/franz-go/pkg/kgo"

	"github.com/thonicdev/kubetower/extension"
)

// movedOn is whether one partition at least goes on past where it was, or has
// nothing more.
func movedOn(newest bool, before, after []Place) bool {
	now := map[int]int64{}
	for _, p := range after {
		now[p.Partition] = p.At
	}
	for _, was := range before {
		at, more := now[was.Partition]
		if !more || (was.At == notStarted && at != notStarted) || (was.At != notStarted && at != was.At && (at < was.At) == newest) {
			return true
		}
	}
	return false
}

// book is what page after page showed.
type book struct {
	shown map[string]int
	pages []Messages
}

// follow reads page after page until only the partitions of silent are left,
// which each page must name. Each one must take a partition further.
func follow(t *testing.T, g *rig, ask messagesAsk, most int, silent ...int) book {
	t.Helper()
	b := book{shown: map[string]int{}}
	for {
		got := askMessages(t, g.host, ask)
		b.pages = append(b.pages, got)
		page := len(b.pages)
		for _, m := range got.Messages {
			b.shown[fmt.Sprintf("%d/%d", m.Partition, m.Offset)]++
		}
		if len(got.Partitions) != 0 || (len(silent) == 0 && got.Stopped == stoppedTime) {
			t.Fatalf("page %d: partitions %v, stopped %q", page, got.Partitions, got.Stopped)
		}
		if named := slices.Sorted(maps.Keys(got.Unread)); !slices.Equal(named, silent) {
			t.Errorf("page %d: brokers %v are named, want %v", page, named, silent)
		}
		if (page > 1 && !movedOn(ask.From == "newest", ask.At, got.Next)) || (page == 1 && len(got.Messages) == 0 && ask.Search == "") {
			t.Fatalf("page %d: %d messages, stopped %q, still at %v", page, len(got.Messages), got.Stopped, got.Next)
		}
		if !slices.ContainsFunc(got.Next, func(p Place) bool { return !slices.Contains(silent, p.Partition%max(g.brokers, 1)) }) {
			return b
		}
		if page == most {
			t.Fatalf("no end after %d pages: %v", page, got.Next)
		}
		ask.At = got.Next
	}
}

// once asserts that each of want was shown once, and nothing else.
func (b book) once(t *testing.T, want []string) {
	t.Helper()
	for _, at := range want {
		if b.shown[at] != 1 {
			t.Errorf("%s was shown %d times", at, b.shown[at])
		}
	}
	if len(b.shown) != len(want) {
		t.Errorf("%d messages shown of %d", len(b.shown), len(want))
	}
}

// large fills every partition with each messages of 900 KiB, and names those of
// the brokers that are not silent. Partition p is led by broker p modulo n.
func (g *rig) large(t *testing.T, each int, silent ...int) []string {
	t.Helper()
	batches, want := [][]*kgo.Record{}, []string{}
	for i := range each {
		for p := range 14 {
			if i > 0 && slices.Contains(silent, p%g.brokers) {
				continue
			}
			batches = append(batches, []*kgo.Record{{Partition: int32(p), Value: make([]byte, 900<<10)}})
			if !slices.Contains(silent, p%g.brokers) {
				want = append(want, fmt.Sprintf("%d/%d", p, i))
			}
		}
	}
	g.produce(t, "orders", kgo.NoCompression(), batches...)
	return want
}

// hasten makes the waits of a read short, in the same proportions.
func hasten(t *testing.T) {
	t.Helper()
	one, all, next := readFor, readAll, nextBroker
	readFor, readAll, nextBroker = one/10, all/10, next/10
	t.Cleanup(func() { readFor, readAll, nextBroker = one, all, next })
}

// Large messages in every partition: no page may end with nothing read, and
// each message is shown once.
func TestEveryPageMovesOn(t *testing.T) {
	for _, brokers := range []int{1, 3} {
		g := openRig(t, brokers)
		g.host.setting = "on"
		want := g.large(t, 5)
		for _, from := range []string{"newest", "offset"} {
			t.Run(fmt.Sprintf("%d brokers, %s", brokers, from), func(t *testing.T) {
				b := follow(t, g, messagesAsk{Topic: "orders", From: from}, 6)
				t.Logf("%d pages", len(b.pages))
				b.once(t, want)
			})
		}
	}
}

// Brokers that take a connection and say nothing are named on every page, and
// do not keep the partitions of the one that answers from being read: whether
// they are silent to everything or to Fetch alone, and wherever it stands.
func TestSilentBrokersDoNotHoldTheOthers(t *testing.T) {
	hasten(t)
	for _, c := range []struct {
		name    string
		silent  []int
		only    int16
		large   bool
		waiting int // the pages that may pass before the healthy one is read
	}{
		{"the first three", []int{0, 1, 2}, -1, false, 0},
		{"the last three", []int{1, 2, 3}, -1, false, 0},
		{"the first two", []int{0, 1}, -1, false, 0},
		{"three to fetch", []int{0, 1, 2}, fetchKey, false, 1},
		{"the first three, large messages", []int{0, 1, 2}, -1, true, 0},
		{"the last three, large messages", []int{1, 2, 3}, -1, true, 0},
	} {
		for _, from := range []string{"newest", "offset"} {
			t.Run(c.name+", "+from, func(t *testing.T) {
				g := openRig(t, 4)
				g.host.setting = "on"
				each := 5
				want := []string{}
				if c.large {
					want = g.large(t, 15, c.silent...)
				} else {
					for p := range 14 {
						g.produce(t, "orders", kgo.NoCompression(), numbered(each, p))
						for i := range each {
							if !slices.Contains(c.silent, p%4) {
								want = append(want, fmt.Sprintf("%d/%d", p, i))
							}
						}
					}
				}
				g.silence(t, c.only, c.silent...)
				ask := messagesAsk{Topic: "orders", From: from}
				for range c.waiting {
					if got := askMessages(t, g.host, ask); len(got.Messages) == 0 {
						ask.At = got.Next
					}
				}
				b := follow(t, g, ask, 6, c.silent...)
				t.Logf("%d pages", len(b.pages))
				b.once(t, want)
				last := b.pages[len(b.pages)-1].Next
				for p := range 14 {
					if left := slices.ContainsFunc(last, func(x Place) bool { return x.Partition == p }); left != slices.Contains(c.silent, p%4) {
						t.Errorf("partition %d is to go on from: %v", p, left)
					}
				}
			})
		}
	}
}

// A batch of more messages than a page looks at is read backwards too, a part
// of it at a time.
func TestAHugeBatchIsReadBackwards(t *testing.T) {
	const many = maxLooked * 5 / 2
	records := make([]*kgo.Record, many)
	for i := range records {
		records[i] = &kgo.Record{}
	}
	records[0] = &kgo.Record{Value: []byte("needle")}
	g := openMessages(t)
	g.answerWith(map[int32][]byte{0: batchOf(t, kgo.ZstdCompression(), records)})
	b := follow(t, g, messagesAsk{Topic: "orders", From: "newest", Search: "needle"}, 6)
	b.once(t, []string{"0/0"})
	if b.pages[0].Looked < maxLooked/2 {
		t.Errorf("the first page looked at %d", b.pages[0].Looked)
	}
}

// What a page left alone comes first on the next one, in the order it was asked
// in, and what it took further comes after.
func TestThePartitionsTakeTurns(t *testing.T) {
	g := openRig(t, 1)
	g.host.setting = "on"
	g.large(t, 6)
	first := askMessages(t, g.host, messagesAsk{Topic: "orders", From: "newest"})
	at := slices.Clone(first.Next)
	slices.Reverse(at)
	was := map[int]int64{}
	for _, p := range at {
		was[p.Partition] = p.At
	}
	next := askMessages(t, g.host, messagesAsk{Topic: "orders", From: "newest", At: at}).Next
	stage, last, waited := 0, -1, 0
	for _, p := range next {
		moved := 0
		if p.At != was[p.Partition] {
			moved = 1
		} else {
			waited++
		}
		turn := slices.IndexFunc(at, func(x Place) bool { return x.Partition == p.Partition })
		if moved < stage || (moved == stage && turn < last) {
			t.Fatalf("after %v: %v", at, next)
		}
		stage, last = moved, turn
	}
	if len(next) < 3 || waited == len(next) {
		t.Errorf("next %v", next)
	}
}

// More silent brokers than one page has time for: they go last on the next one,
// which reaches the broker that answers.
func TestManySilentBrokersDoNotComeFirstTwice(t *testing.T) {
	hasten(t)
	g := openRig(t, 8)
	g.host.setting = "on"
	g.produce(t, "orders", kgo.NoCompression(), numbered(3, 7))
	for p := range 7 {
		g.produce(t, "orders", kgo.NoCompression(), numbered(1, p))
	}
	g.silence(t, fetchKey, 0, 1, 2, 3, 4, 5, 6)
	for _, from := range []string{"newest", "offset"} {
		ask := messagesAsk{Topic: "orders", From: from}
		first := askMessages(t, g.host, ask)
		if len(first.Messages) != 0 || first.Stopped != stoppedTime {
			t.Fatalf("%s: the first page had time for all: %d messages", from, len(first.Messages))
		}
		ask.At = first.Next
		if second := askMessages(t, g.host, ask); len(second.Messages) != 3 {
			t.Errorf("%s: %d messages, after %v", from, len(second.Messages), first.Next)
		}
	}
}

// The same with the ceiling on the messages looked at.
func TestEveryPageMovesOnPastTheMessagesCeiling(t *testing.T) {
	g := openMessages(t)
	want := []string{}
	for _, p := range []int{0, 1, 2} {
		all := numbered(maxLooked/2, p)
		for i := 0; i < len(all); i += 5000 {
			all[i].Value = []byte("needle")
			want = append(want, fmt.Sprintf("%d/%d", p, i))
		}
		g.produce(t, "orders", kgo.SnappyCompression(), all)
	}
	for _, from := range []string{"newest", "offset"} {
		b := follow(t, g, messagesAsk{Topic: "orders", From: from, Search: "needle"}, 6)
		if len(b.pages) < 2 {
			t.Errorf("%s: the ceiling was not reached", from)
		}
		b.once(t, want)
	}
}

// The broker whose metadata was read is asked for messages in the same tunnel,
// though the first partitions are another's.
func TestTheFirstBrokerIsReachedOnce(t *testing.T) {
	g := openRig(t, 2)
	g.host.setting = "on"
	g.host.refuse["demo-main-0"] = extension.ErrDenied
	askMessages(t, g.host, messagesAsk{Topic: "orders", From: "newest"})
	if !slices.Equal(g.host.opened, []string{"demo-main-0", "demo-main-1", "demo-main-0"}) {
		t.Errorf("tunnels: %v", g.host.opened)
	}
}
