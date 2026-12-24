package kafka

import (
	"cmp"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"slices"
	"sync"

	"github.com/twmb/franz-go/pkg/kbin"
	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// What a topic holds is written by whoever may produce to it, and a megabyte
// of it can expand to gigabytes. The client's own limit is for one batch, and
// its decoder allocates every record and header a batch announces before
// reading any. So the batches are read here: one at a time, nothing allocated
// on a batch's word, every expanded byte paid from one budget for the request.

const (
	// maxFetched is what one request may read from the brokers.
	maxFetched = 32 << 20
	// maxLooked is how many messages one request looks at, shown or not.
	maxLooked = 50_000
	// maxExpanded is what one request may decompress, every broker and every
	// batch of it together.
	maxExpanded = 64 << 20
	// maxBatch is what one batch may decompress to, the most held at once.
	maxBatch = 16 << 20
	// maxHeaders is how many headers of a message are kept.
	maxHeaders = 100
)

var (
	errBytes     = errors.New("the request read or decompressed all it may")
	errMessages  = errors.New("the request looked at all the messages it may")
	errCorrupt   = errors.New("a batch does not read as Kafka writes one")
	errOldFormat = errors.New("a batch is in the format of Kafka before 0.11")
)

// budget is what one request may still read, decompress and look at. It is
// shared by the brokers it asks, two at a time.
type budget struct {
	mu       sync.Mutex
	fetched  int64
	bytes    int64
	messages int64
	looked   int64
}

func newBudget() *budget {
	return &budget{fetched: maxFetched, bytes: maxExpanded, messages: maxLooked}
}

// ask takes the largest answer there is before a broker is asked for one, so
// two brokers cannot both spend the last of it.
func (b *budget) ask() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.fetched < maxAnswer {
		return false
	}
	b.fetched -= maxAnswer
	return true
}

// answered gives back what the answer did not use.
func (b *budget) answered(n int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.fetched += int64(maxAnswer - n)
}

// open takes a whole batch's worth before it is decompressed, so two brokers
// cannot both spend the last of it.
func (b *budget) open() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.bytes < maxBatch {
		return false
	}
	b.bytes -= maxBatch
	return true
}

// close gives back what the batch did not use.
func (b *budget) close(used int) { b.spend(int64(used) - maxBatch) }

// spend counts bytes that are held: a batch's own, and what is kept of it.
func (b *budget) spend(n int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.bytes -= n
}

func (b *budget) look() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.messages <= 0 {
		return false
	}
	b.messages--
	b.looked++
	return true
}

// header is one header of a message, its bytes those of the batch.
type header struct{ key, value []byte }

// record is one message as the batch holds it. Its bytes live as long as the
// batch: what is kept is copied. A nil value is a deletion.
type record struct {
	offset, timestamp int64
	key, value        []byte
	headers           []header
	// more is how many headers were not kept.
	more int
}

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

func crcOf(in []byte) uint32 { return crc32.Checksum(in, castagnoli) }

// batchHead is the fixed part of a batch, up to its records.
const batchHead = 61

// scan reads the batches of one partition.
type scan struct {
	budget *budget
	// inflate is bounded at maxBatch by the client it comes from.
	inflate kgo.Decompressor
	// aborted is each cancelled transaction of the answer, by first offset. Its
	// messages stay in the log, and no consumer is meant to see them.
	aborted []cancelled
	// skip is told of a batch that is too large to open, and gone past.
	skip func(first, last int64)
	// widen is given a batch that starts before the offset next, and says from
	// which one to read it.
	widen func(first, next int64) int64
	// take is handed each message, and says whether to go on.
	take func(record) bool
	// used is how large the batches read were.
	used int64
}

// cancelled is a transaction that was: its messages from first on, up to its
// marker, are not shown.
type cancelled struct{ producer, first int64 }

// cancelled are the transactions a broker says were, by first offset.
func (p fetchedPart) cancelled() []cancelled {
	out := make([]cancelled, 0, len(p.aborted)/abortedSize)
	for in := p.aborted; len(in) >= abortedSize; in = in[abortedSize:] {
		out = append(out, cancelled{int64(binary.BigEndian.Uint64(in)), int64(binary.BigEndian.Uint64(in[8:]))})
	}
	slices.SortFunc(out, func(a, b cancelled) int { return cmp.Compare(a.first, b.first) })
	return out
}

// read hands take the messages of raw from offset from up to, not including,
// offset to. It returns the offset up to which everything was read, and what
// stopped it. A batch cut short at the end is no error: a broker ends an answer
// where its limit falls.
func (s *scan) read(raw []byte, from, to int64) (int64, error) {
	next := from
	aborted := s.aborted
	hiding := map[int64]bool{}
	for len(raw) >= 17 && next < to {
		size := int64(int32(binary.BigEndian.Uint32(raw[8:]))) + 12
		if size < 17 {
			return next, errCorrupt
		}
		if int64(len(raw)) < size {
			break
		}
		if raw[16] != 2 {
			return next, errOldFormat
		}
		if size < batchHead || crcOf(raw[21:size]) != binary.BigEndian.Uint32(raw[17:]) {
			return next, errCorrupt
		}
		var batch kmsg.RecordBatch
		if batch.ReadFrom(raw[:size]) != nil || batch.LastOffsetDelta < 0 {
			return next, errCorrupt
		}
		raw = raw[size:]
		last := batch.FirstOffset + int64(batch.LastOffsetDelta)
		for len(aborted) > 0 && aborted[0].first <= last {
			hiding[aborted[0].producer] = true
			aborted = aborted[1:]
		}
		control := batch.Attributes&0x20 != 0
		if control && abortMarker(batch.Records) {
			delete(hiding, batch.ProducerID)
		}
		// A control batch marks the end of a transaction: it holds no message.
		hidden := control || (batch.Attributes&0x10 != 0 && hiding[batch.ProducerID])
		if last < next {
			continue
		}
		if batch.FirstOffset >= to {
			return to, nil
		}
		s.used += size
		if !hidden {
			if batch.FirstOffset < next {
				next = s.widen(batch.FirstOffset, next)
			}
			reached, more, err := s.batch(&batch, next, to)
			if err != nil || !more {
				return reached, err
			}
		}
		next = min(last+1, to)
	}
	return next, nil
}

// abortMarker reads the one record of a control batch: a transaction that was
// cancelled, as against one that was committed.
func abortMarker(in []byte) bool {
	r := kbin.Reader{Src: in}
	r.Varint()
	r.Int8()
	r.Varlong()
	r.Varint()
	key := r.VarintBytes()
	return r.Ok() && len(key) >= 4 && binary.BigEndian.Uint16(key[2:]) == 0
}

func (s *scan) batch(batch *kmsg.RecordBatch, from, to int64) (int64, bool, error) {
	if !s.budget.open() {
		return from, false, errBytes
	}
	used := maxBatch
	defer func() { s.budget.close(used) }()
	lowered := batch.Attributes&7 == int16(kgo.CodecZstd) && fitWindow(batch.Records)
	in, err := s.inflate.Decompress(batch.Records, kgo.CompressionCodecType(batch.Attributes&7))
	if errors.Is(err, kgo.ErrMaxDecompress) || len(in) > maxBatch || (err != nil && lowered) {
		s.skip(batch.FirstOffset, batch.FirstOffset+int64(batch.LastOffsetDelta))
		return from, true, nil
	}
	if err != nil {
		return from, false, errCorrupt
	}
	used = len(in)
	next := from
	for range batch.NumRecords {
		length, w := kbin.Varint(in)
		if w <= 0 || length < 0 || int(length) > len(in)-w {
			return next, false, errCorrupt
		}
		rec, ok := readRecord(in[w:w+int(length)], batch)
		in = in[w+int(length):]
		if !ok {
			return next, false, errCorrupt
		}
		if rec.offset < next {
			continue
		}
		if rec.offset >= to {
			break
		}
		if !s.budget.look() {
			return next, false, errMessages
		}
		next = rec.offset + 1
		if !s.take(rec) {
			return next, false, nil
		}
	}
	return next, true, nil
}

// fitWindow lowers the window a zstd frame announces to maxBatch. The highest
// levels announce up to 128 MiB for a batch of a few bytes, and a decoder
// refuses that before reading it. Nothing is lost: a batch that opens to maxBatch
// at most never looks further back. A larger one is too large, whether its size or
// a look further back is what the decoder refuses. It says whether it did.
func fitWindow(frame []byte) bool {
	const (
		magic  = 0xFD2FB528
		single = 1 << 5  // no window: the frame says its whole size instead
		fits   = 14 << 3 // 2^(10+14) bytes, which is maxBatch
	)
	if len(frame) > 5 && binary.LittleEndian.Uint32(frame) == magic && frame[4]&single == 0 && frame[5] > fits {
		frame[5] = fits
		return true
	}
	return false
}

func readRecord(in []byte, batch *kmsg.RecordBatch) (record, bool) {
	r := kbin.Reader{Src: in}
	r.Int8()
	at, delta := r.Varlong(), r.Varint()
	rec := record{offset: batch.FirstOffset + int64(delta), timestamp: batch.FirstTimestamp + at}
	// The broker's own time, where the topic is set to keep it.
	if batch.Attributes&8 != 0 {
		rec.timestamp = batch.MaxTimestamp
	}
	rec.key, rec.value = r.VarintBytes(), r.VarintBytes()
	count := int(r.Varint())
	if !r.Ok() || delta < 0 || count < 0 {
		return record{}, false
	}
	// Whatever count says, the first header that is not there ends it.
	for range count {
		h := header{r.VarintBytes(), r.VarintBytes()}
		if !r.Ok() {
			return record{}, false
		}
		if len(rec.headers) < maxHeaders {
			rec.headers = append(rec.headers, h)
		} else {
			rec.more++
		}
	}
	return rec, true
}
