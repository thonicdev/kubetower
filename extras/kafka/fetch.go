package kafka

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"

	"github.com/twmb/franz-go/pkg/kbin"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// fetchRequest is Fetch, its answer read by fetched.
type fetchRequest struct{ *kmsg.FetchRequest }

func (r fetchRequest) ResponseKind() kmsg.Response {
	return &fetched{FetchResponse: kmsg.FetchResponse{Version: r.Version}}
}

// fetchedPart is what a broker sent of one partition. Its bytes are the
// answer's.
type fetchedPart struct {
	id      int
	code    int16
	aborted []byte
	batches []byte
}

// fetched reads the answer without building an entry for all it announces: the
// client's own decoder makes sixteen times the size of one that names nothing.
type fetched struct {
	kmsg.FetchResponse
	parts []fetchedPart
}

// abortedSize is one cancelled transaction: its producer and first offset.
const abortedSize = 16

// ReadFrom reads versions 4 to 11: the request is sent in no other (guard.go,
// versions).
func (f *fetched) ReadFrom(src []byte) error {
	b := kbin.Reader{Src: src}
	b.Int32() // how long the broker held the answer back
	if f.Version >= 7 {
		f.ErrorCode = b.Int16()
		b.Int32() // a session, which is never asked for
	}
	// A length is not believed: each loop ends with the bytes.
	for range b.ArrayLen() {
		b.Span(int(b.Int16()))
		for range b.ArrayLen() {
			p := fetchedPart{id: int(b.Int32()), code: b.Int16()}
			b.Span(f.offsets())
			p.aborted = b.Span(int(max(b.Int32(), 0)) * abortedSize)
			if f.Version >= 11 {
				b.Int32() // another replica to read from
			}
			p.batches = b.Span(int(max(b.Int32(), 0)))
			if !b.Ok() {
				return kbin.ErrNotEnoughData
			}
			f.parts = append(f.parts, p)
		}
		if !b.Ok() {
			return kbin.ErrNotEnoughData
		}
	}
	return b.Complete()
}

// offsets is how many bytes say where a partition ends, and begins from
// version 5 on.
func (f *fetched) offsets() int {
	if f.Version >= 5 {
		return 24
	}
	return 16
}

// maxStart is how much of an answer past its limit is read, to find the batch
// that made it so.
const maxStart = 1 << 20

// largeBatch is an answer to Fetch past its limit. Kafka sends the first batch
// whole, however large: its header says which offsets to go past.
type largeBatch struct {
	// partition is the one the answer was read up to, -1 for none.
	partition   int
	first, last int64
	// why is what kept the header from being found, nil when it was.
	why error
}

func (l *largeBatch) Error() string {
	if l.why != nil {
		return fmt.Sprintf("%v: no batch to go past in its start: %v", errTooLarge, l.why)
	}
	return fmt.Sprintf("%v: the batch of offsets %d to %d", errTooLarge, l.first, l.last)
}

func (l *largeBatch) Unwrap() error { return errTooLarge }

// startOf reads the start of an answer to Fetch, from its correlation id to
// the header of its first batch. Nothing of it is kept.
func startOf(r io.Reader, version int16) *largeBatch {
	out := &largeBatch{partition: -1}
	in := bufio.NewReader(io.LimitReader(r, maxStart))
	var scratch [27]byte
	take := func(n int) []byte {
		if out.why == nil {
			_, out.why = io.ReadFull(in, scratch[:n])
		}
		if out.why != nil {
			clear(scratch[:])
		}
		return scratch[:n]
	}
	pass := func(n int64) {
		if out.why == nil && n > 0 {
			_, out.why = io.CopyN(io.Discard, in, n)
		}
	}
	count := func() int64 { return int64(int32(binary.BigEndian.Uint32(take(4)))) }
	pass(8)
	if version >= 7 {
		pass(6)
	}
	answer := fetched{FetchResponse: kmsg.FetchResponse{Version: version}}
	for topics := count(); topics > 0 && out.why == nil; topics-- {
		pass(int64(int16(binary.BigEndian.Uint16(take(2)))))
		for parts := count(); parts > 0 && out.why == nil; parts-- {
			id := int(int32(binary.BigEndian.Uint32(take(4))))
			if out.why != nil {
				return out
			}
			out.partition = id
			pass(2 + int64(answer.offsets()))
			pass(count() * abortedSize)
			if version >= 11 {
				pass(4)
			}
			size := count()
			if size <= 0 {
				continue
			}
			head := take(len(scratch))
			if out.why != nil {
				return out
			}
			out.first = int64(binary.BigEndian.Uint64(head))
			out.last = out.first + int64(int32(binary.BigEndian.Uint32(head[23:])))
			batch := int64(int32(binary.BigEndian.Uint32(head[8:]))) + 12
			switch {
			case head[16] != 2:
				out.why = errOldFormat
			case out.first < 0 || out.last < out.first || batch <= maxPartitionFetch || batch > size:
				// A batch within what was asked for is not what made the
				// answer too large.
				out.why = errCorrupt
			}
			return out
		}
	}
	if out.why == nil {
		out.why = errCorrupt
	}
	return out
}
