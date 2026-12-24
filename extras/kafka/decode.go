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
	errBytes     = errors.New("the request decompressed all it may")
	errMessages  = errors.New("the request looked at all the messages it may")
	errBatchSize = errors.New("a batch is too large to open")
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

// fetch counts what a broker sent, and says whether more may be asked.
func (b *budget) fetch(n int) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.fetched -= int64(n)
	return b.fetched > 0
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
	// aborted is each cancelled transaction of the answer, in any order. Its
	// messages stay in the log, and no consumer is meant to see them.
	aborted []kmsg.FetchResponseTopicPartitionAbortedTransaction
	// take is handed each message, and says whether to go on.
	take func(record) bool
}

// read hands take the messages of raw from offset from up to, not including,
// offset to. It returns the offset up to which everything was read, and what
// stopped it. A batch cut short at the end is no error: a broker ends an answer
// where its limit falls.
func (s scan) read(raw []byte, from, to int64) (int64, error) {
	next := from
	aborted := slices.Clone(s.aborted)
	slices.SortFunc(aborted, func(a, b kmsg.FetchResponseTopicPartitionAbortedTransaction) int {
		return cmp.Compare(a.FirstOffset, b.FirstOffset)
	})
	cancelled := map[int64]bool{}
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
		for len(aborted) > 0 && aborted[0].FirstOffset <= last {
			cancelled[aborted[0].ProducerID] = true
			aborted = aborted[1:]
		}
		control := batch.Attributes&0x20 != 0
		if control && abortMarker(batch.Records) {
			delete(cancelled, batch.ProducerID)
		}
		// A control batch marks the end of a transaction: it holds no message.
		hidden := control || (batch.Attributes&0x10 != 0 && cancelled[batch.ProducerID])
		if last < next {
			continue
		}
		if !hidden {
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

func (s scan) batch(batch *kmsg.RecordBatch, from, to int64) (int64, bool, error) {
	if !s.budget.open() {
		return from, false, errBytes
	}
	used := maxBatch
	defer func() { s.budget.close(used) }()
	in, err := s.inflate.Decompress(batch.Records, kgo.CompressionCodecType(batch.Attributes&7))
	if errors.Is(err, kgo.ErrMaxDecompress) || len(in) > maxBatch {
		return from, false, errBatchSize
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
