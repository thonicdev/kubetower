package kafka

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"

	"golang.org/x/sync/semaphore"
)

// A broker is whatever pod answers behind the labels Strimzi writes, and an
// answer takes far more memory decoded than on the wire: up to thirty times, in
// a server many people share. So an answer has a size of its own by the request
// it answers, refused on its first four bytes, before anything is set aside for
// it; and the console decodes only so many bytes at a time, whoever asked.

// answerLimit is the largest answer taken to each request of readOnly.
var answerLimit = map[int16]int64{
	2:  1 << 20,   // ListOffsets: one topic, maxPartition partitions
	3:  4 << 20,   // Metadata: about 95,000 partitions of three replicas
	18: 64 << 10,  // ApiVersions
	32: 256 << 10, // DescribeConfigs: one topic, a few kilobytes
	35: 4 << 20,   // DescribeLogDirs: about 150,000 replicas on one broker
	55: 64 << 10,  // DescribeQuorum
}

const (
	// maxAnswer is the largest of them.
	maxAnswer = 4 << 20
	// maxDecoding is how many bytes of answers the console decodes at a time,
	// all people together: one of the largest, or dozens of ordinary ones.
	maxDecoding = maxAnswer
	// maxKept is how many bytes of metadata are held at a time, from their
	// answer until the request that asked is done.
	maxKept = 6 * maxAnswer
)

var (
	decoding = semaphore.NewWeighted(maxDecoding)
	kept     = semaphore.NewWeighted(maxKept)
)

// errTooLarge is an answer past its limit, or metadata past what is kept.
var errTooLarge = errors.New("the answer is larger than this console reads")

// intake is what the connections of one broker read. One request is in flight
// at a time (broker.ask).
type intake struct {
	ctx context.Context

	mu sync.Mutex
	// held is what the last answer took of decoding, size how large it was.
	held, size int64
	// refused is the answer that was too large. The client reports it as a
	// broken connection.
	refused error
}

// arrived waits for room to decode an answer of n bytes. It is called once the
// whole of it is there, so a slow broker holds nothing back.
func (in *intake) arrived(n int64) error {
	in.release()
	if err := decoding.Acquire(in.ctx, n); err != nil {
		return err
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	in.held, in.size = n, n
	return nil
}

// release gives back the last answer's room, once what was wanted of it is
// copied: at the next request, and when the broker is left.
func (in *intake) release() {
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.held > 0 {
		decoding.Release(in.held)
		in.held = 0
	}
}

func (in *intake) refuse(err error) error {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.refused = err
	return err
}

// weight is how large the last answer was.
func (in *intake) weight() int64 {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.size
}

func (in *intake) why() error {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.refused
}

// keep takes room for the metadata a request holds on to, drop gives it back
// when that request is done.
func (l *link) keep(ctx context.Context, n int64) error {
	l.drop()
	if err := kept.Acquire(ctx, n); err != nil {
		return err
	}
	l.kept = n
	return nil
}

func (l *link) drop() {
	kept.Release(l.kept)
	l.kept = 0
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
	in *intake

	mu sync.Mutex
	// asked are the requests still to be answered, in order.
	asked []int16
	// head is the size of the answer being read, as far as it came; left is
	// what remains of its body, size all of it.
	head       []byte
	left, size int64
}

func (g *guarded) Write(p []byte) (int, error) {
	if err := allowed(p); err != nil {
		return 0, err
	}
	g.mu.Lock()
	g.asked = append(g.asked, int16(binary.BigEndian.Uint16(p[4:])))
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
	if n > 0 && g.left == 0 {
		if err := g.in.arrived(g.size); err != nil {
			return 0, err
		}
	}
	return n, err
}

func (g *guarded) readHead(p []byte) (int, error) {
	n, err := g.Conn.Read(p[:min(len(p), 4-len(g.head))])
	g.head = append(g.head, p[:n]...)
	if len(g.head) < 4 {
		return n, err
	}
	size := int64(binary.BigEndian.Uint32(g.head))
	g.head = nil
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.asked) == 0 {
		return 0, g.in.refuse(fmt.Errorf("an answer to nothing that was asked: %w", io.ErrUnexpectedEOF))
	}
	key := g.asked[0]
	g.asked = g.asked[1:]
	if size > answerLimit[key] {
		return 0, g.in.refuse(fmt.Errorf("%w: %d bytes to request %d, of %d at most", errTooLarge, size, key, answerLimit[key]))
	}
	g.left, g.size = size, size
	return n, err
}
