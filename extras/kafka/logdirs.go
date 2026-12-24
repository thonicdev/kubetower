package kafka

import (
	"github.com/twmb/franz-go/pkg/kbin"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// logDirsRequest is DescribeLogDirs, its answer read by logDirs.
type logDirsRequest struct {
	*kmsg.DescribeLogDirsRequest
	each func(topic []byte, partition int, bytes int64)
}

func (r logDirsRequest) ResponseKind() kmsg.Response {
	return &logDirs{DescribeLogDirsResponse: kmsg.DescribeLogDirsResponse{Version: r.Version}, each: r.each}
}

// logDirs reads the answer as it goes and builds nothing of it. The versions
// that say how large a disk is carry tags, and the client keeps a map of those
// it does not know for every replica: up to 78 times the size of the answer.
type logDirs struct {
	kmsg.DescribeLogDirsResponse
	// each is given every replica, and only bytes that die with the answer.
	each func(topic []byte, partition int, bytes int64)

	disk Disk
	// dirs counts the directories, refused is the first error among them.
	dirs    int
	refused error
}

func (l *logDirs) ReadFrom(src []byte) error {
	b := kbin.Reader{Src: src}
	flexible := l.IsFlexible()
	length := func() int32 {
		if flexible {
			return b.CompactArrayLen()
		}
		return b.ArrayLen()
	}
	text := func() []byte {
		if flexible {
			return b.Span(int(b.Uvarint()) - 1)
		}
		return b.Span(int(b.Int16()))
	}
	tags := func() {
		if flexible {
			kmsg.SkipTags(&b)
		}
	}
	total, usable, sized := int64(0), int64(0), true
	b.Int32() // how long the broker held the answer back
	if l.Version >= 3 {
		l.ErrorCode = b.Int16()
	}
	// A length is not believed: each loop ends with the bytes.
	for range length() {
		if err := refusedKafka(b.Int16()); err != nil && l.refused == nil {
			l.refused = err
		}
		l.dirs++
		text()
		for range length() {
			topic := text()
			for range length() {
				id, size := b.Int32(), b.Int64()
				b.Int64() // how far it lags
				future := b.Bool()
				tags()
				if !b.Ok() {
					return kbin.ErrNotEnoughData
				}
				l.disk.Used += size
				if !future {
					l.each(topic, int(id), size)
				}
			}
			tags()
			if !b.Ok() {
				return kbin.ErrNotEnoughData
			}
		}
		if l.Version >= 4 {
			t, u := b.Int64(), b.Int64()
			sized = sized && t >= 0 && u >= 0
			total, usable = total+t, usable+u
		} else {
			sized = false
		}
		if l.Version >= 5 {
			b.Bool()
		}
		tags()
		if !b.Ok() {
			return kbin.ErrNotEnoughData
		}
	}
	tags()
	if sized {
		l.disk.Total, l.disk.Usable = &total, &usable
	}
	return b.Complete()
}
