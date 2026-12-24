package kafka

import (
	"context"
	"errors"
	"strings"

	"github.com/twmb/franz-go/pkg/kbin"
	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// newGroupRequest is ConsumerGroupDescribe, its answer read by newGroup.
type newGroupRequest struct {
	*kmsg.ConsumerGroupDescribeRequest
}

func (r newGroupRequest) ResponseKind() kmsg.Response {
	return &newGroup{ConsumerGroupDescribeResponse: kmsg.ConsumerGroupDescribeResponse{Version: r.Version}}
}

// newGroup reads one group of the protocol Kafka 4 brings, and builds nothing
// of what is not shown. Every version of the answer has tags, and the client
// would keep a map of them for every member (logDirs).
type newGroup struct {
	kmsg.ConsumerGroupDescribeResponse
	name string
	one  oneGroup
	// groups counts them: one is asked for.
	groups int
}

// errNoSuchKind is a broker without the newer protocol: a group the older one
// does not have is not there at all. The client does not export its own error,
// and a test holds its words.
var errNoSuchKind = errors.New("this broker has no group of the newer protocol")

// describeNew reads one group of the newer protocol.
func describeNew(ctx context.Context, b broker, id string) (oneGroup, error) {
	req := kmsg.NewPtrConsumerGroupDescribeRequest()
	req.Groups = []string{id}
	raw, err := b.ask(ctx, newGroupRequest{req})
	if err != nil && strings.Contains(err.Error(), "broker is too old") {
		return oneGroup{}, errNoSuchKind
	}
	if err != nil {
		return oneGroup{}, err
	}
	said := raw.(*newGroup)
	if said.groups != 1 || said.name != id {
		return oneGroup{}, errors.New("the broker said nothing of it")
	}
	if isKafka(said.one.err, kerr.UnsupportedVersion) {
		return oneGroup{}, errNoSuchKind
	}
	return said.one, said.one.err
}

func (g *newGroup) ReadFrom(src []byte) error {
	b := kbin.Reader{Src: src}
	g.one.assigned = map[spot]int{}
	b.Int32() // how long the broker held the answer back
	// A length is not believed: each loop ends with the bytes.
	for range b.CompactArrayLen() {
		g.groups++
		g.one.err = refusedKafka(b.Int16())
		b.CompactNullableString()
		g.name = b.CompactString()
		g.one.State, g.one.Protocol = short(b.CompactString()), "consumer"
		b.Int32() // its epoch
		b.Int32() // its assignment's
		b.CompactString()
		for range b.CompactArrayLen() {
			id, instance := b.CompactString(), b.CompactNullableString()
			b.CompactNullableString() // its rack
			b.Int32()                 // its epoch
			client, host := b.CompactString(), b.CompactString()
			for range b.CompactArrayLen() {
				b.CompactString()
				if !b.Ok() {
					return kbin.ErrNotEnoughData
				}
			}
			b.CompactNullableString() // the topics it asks for by a pattern
			// What it reads now, then what it is to read.
			n := 0
			for _, now := range []bool{true, false} {
				for range b.CompactArrayLen() {
					b.Uuid()
					topic := b.CompactString()
					for range b.CompactArrayLen() {
						p := b.Int32()
						if !b.Ok() {
							return kbin.ErrNotEnoughData
						}
						if now {
							g.one.give(g.one.Members, topic, p)
							n++
						}
					}
					kmsg.SkipTags(&b)
					if !b.Ok() {
						return kbin.ErrNotEnoughData
					}
				}
				kmsg.SkipTags(&b)
			}
			if g.Version >= 1 {
				b.Int8() // whether it came from the older protocol
			}
			kmsg.SkipTags(&b)
			if !b.Ok() {
				return kbin.ErrNotEnoughData
			}
			if g.one.Members < maxMembers {
				row := memberOf(id, instance, client, host)
				row.Partitions = &n
				g.one.members = append(g.one.members, row)
			}
			g.one.Members++
		}
		b.Int32() // what may be done with it
		kmsg.SkipTags(&b)
		if !b.Ok() {
			return kbin.ErrNotEnoughData
		}
	}
	kmsg.SkipTags(&b)
	return b.Complete()
}
