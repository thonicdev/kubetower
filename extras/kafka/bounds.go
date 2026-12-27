package kafka

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"

	"github.com/twmb/franz-go/pkg/kversion"
)

// A broker is whatever pod answers behind the labels Strimzi writes, in a
// server many people share, and an answer takes more memory decoded than on the
// wire. So a request holds one of a few places (places.go), and what it can
// take there is bounded: an answer has a largest size by the request it
// answers, refused on its first four bytes, and is asked for in a version that
// decodes to a few times its size.

// answerLimit is the largest answer taken to each request of readOnly and
// toSignIn.
var answerLimit = map[int16]int64{
	1:  4 << 20,   // Fetch: half of it is asked for
	2:  1 << 20,   // ListOffsets: one topic, maxPartition partitions
	3:  4 << 20,   // Metadata: about 95,000 partitions of three replicas
	9:  1 << 20,   // OffsetFetch: one group, about 45,000 partitions
	15: 2 << 20,   // DescribeGroups: a few groups, their members' own bytes included
	16: 512 << 10, // ListGroups: about 15,000 groups on one broker
	17: 4 << 10,   // SaslHandshake
	18: 64 << 10,  // ApiVersions
	29: 2 << 20,   // DescribeAcls: about 50,000 rules
	32: 256 << 10, // DescribeConfigs: one topic, a few kilobytes
	36: 4 << 10,   // SaslAuthenticate
	35: 4 << 20,   // DescribeLogDirs: about 150,000 replicas on one broker
	55: 64 << 10,  // DescribeQuorum
	69: 1 << 20,   // ConsumerGroupDescribe: one group, about 5,000 members
}

// maxAnswer is the largest of them.
const maxAnswer = 4 << 20

// versions are those the client speaks: the last without tags. With them a
// broker may add to every entry fields nobody knows, and the client keeps each
// in a map. DescribeLogDirs is needed in a later one, and
// ConsumerGroupDescribe has no other: logDirs and newGroup read those.
func versions() *kversion.Versions {
	v := kversion.Stable()
	v.SetMaxKeyVersion(1, 11)
	v.SetMaxKeyVersion(2, 5)
	v.SetMaxKeyVersion(3, 8)
	v.SetMaxKeyVersion(9, 5)
	v.SetMaxKeyVersion(15, 4)
	v.SetMaxKeyVersion(16, 2)
	v.SetMaxKeyVersion(29, 1)
	v.SetMaxKeyVersion(32, 3)
	v.SetMaxKeyVersion(36, 1)
	return v
}

var (
	// errTooLarge is an answer past its limit, or that names more than is kept.
	errTooLarge = errors.New("the answer is larger than this console reads")
	// errNotKafka is an answer no Kafka broker gives.
	errNotKafka = errors.New("the answer is not one Kafka gives")
)

// refusal is why the connections of one broker refused an answer. The client
// reports it as a broken connection.
type refusal struct {
	mu  sync.Mutex
	err error
	// ends is closed with the connection whose answer was refused.
	ends <-chan struct{}
}

func (r *refusal) set(err error) error { return r.ending(err, nil) }

// ending is set for an answer refused halfway, which ends its connection.
func (r *refusal) ending(err error, ends <-chan struct{}) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.err, r.ends = err, ends
	return err
}

func (r *refusal) get() (<-chan struct{}, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.ends, r.err
}

// guarded is a broker connection that sends reads and nothing else (allowed),
// and takes answers no larger than those reads have. It sits above TLS, where
// both are in clear.
//
// The client writes one whole request per Write: four bytes of size, two of API
// key, two of version. Anything else is refused, a partial request included, so
// nothing can follow an allowed header unread.
type guarded struct {
	net.Conn
	no *refusal
	// signsIn is whether it has a password to prove (toSignIn).
	signsIn bool

	mu sync.Mutex
	// fetch is the version Fetch was last asked in.
	fetch int16
	// asked are the requests still to be answered, in order.
	asked []int16
	// head is the size of the answer being read, as far as it came; left is
	// what remains of its body.
	head []byte
	left int64

	closing sync.Once
	closed  chan struct{}
}

// guard is conn, guarded.
func guard(conn net.Conn, no *refusal, signsIn bool) *guarded {
	return &guarded{Conn: conn, no: no, signsIn: signsIn, closed: make(chan struct{})}
}

func (g *guarded) Close() error {
	err := g.Conn.Close()
	g.closing.Do(func() { close(g.closed) })
	return err
}

func (g *guarded) Write(p []byte) (int, error) {
	if err := allowed(p, g.signsIn); err != nil {
		return 0, err
	}
	g.mu.Lock()
	key := int16(binary.BigEndian.Uint16(p[4:]))
	if key == fetchKey {
		g.fetch = int16(binary.BigEndian.Uint16(p[6:]))
	}
	g.asked = append(g.asked, key)
	g.mu.Unlock()
	return g.Conn.Write(p)
}

// Read never crosses from one answer into the next.
func (g *guarded) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if g.left == 0 {
		return g.readHead(p)
	}
	n, err := g.Conn.Read(p[:min(int64(len(p)), g.left)])
	g.left -= int64(n)
	return n, g.turnedAway(err)
}

// turnedAway keeps a TLS alert the broker sent: how it refuses a client's
// certificate, once the handshake is over on this side.
func (g *guarded) turnedAway(err error) error {
	if isAlert(err) {
		return g.no.set(err)
	}
	return err
}

func isAlert(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) && op.Op == "remote error"
}

func (g *guarded) readHead(p []byte) (int, error) {
	n, err := g.Conn.Read(p[:min(len(p), 4-len(g.head))])
	g.head = append(g.head, p[:n]...)
	if len(g.head) < 4 {
		return n, g.turnedAway(err)
	}
	size := int64(binary.BigEndian.Uint32(g.head))
	g.head = nil
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.asked) == 0 {
		return 0, g.no.ending(fmt.Errorf("an answer to nothing that was asked: %w", io.ErrUnexpectedEOF), g.closed)
	}
	key := g.asked[0]
	g.asked = g.asked[1:]
	if size > answerLimit[key] && key == fetchKey {
		return 0, g.no.ending(startOf(g.Conn, g.fetch), g.closed)
	}
	if size > answerLimit[key] {
		return 0, g.no.ending(fmt.Errorf("%w: %d bytes to request %d, of %d at most", errTooLarge, size, key, answerLimit[key]), g.closed)
	}
	g.left = size
	return n, err
}
