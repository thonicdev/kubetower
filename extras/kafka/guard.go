package kafka

import (
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/twmb/franz-go/pkg/kmsg"
)

// errNotARead is the guard refusing a request, before a byte of it is sent.
var errNotARead = errors.New("is not a read this console may send")

// readOnly is every Kafka request this package may put on a broker's socket,
// by API key, with the lowest version allowed: those it sends, and no more.
//
// Fetch starts at 4, the first to leave out messages nobody committed, and
// goes out as a consumer's: as a replica's it would move what the partition's
// leader takes for copied (`copies`).
//
// FindCoordinator is not here: a broker asked for a group's coordinator creates
// the topic the groups are kept in when there is none. Each broker is asked for
// the groups it keeps instead (groups.go).
//
// Metadata starts at 4: below it the request has no flag to keep a broker
// from creating the topics it names. The flag itself is read too, and no topic
// may be named at all: before 2.8 a broker does not look at the flag for the
// topics Kafka keeps for itself (`creates`).
var readOnly = map[int16]int16{
	1:  4, // Fetch
	2:  0, // ListOffsets
	3:  4, // Metadata
	9:  2, // OffsetFetch: below it, no version asks for all a group committed
	15: 0, // DescribeGroups
	16: 0, // ListGroups
	18: 0, // ApiVersions
	29: 0, // DescribeAcls
	32: 0, // DescribeConfigs
	35: 0, // DescribeLogDirs
	55: 0, // DescribeQuorum
	69: 0, // ConsumerGroupDescribe
}

// toSignIn are the requests of an authentication, taken on a connection that
// has a password to prove and on no other. The first is 1: below it the
// exchange has no header of Kafka's to read.
var toSignIn = map[int16]int16{
	17: 1, // SaslHandshake
	36: 0, // SaslAuthenticate
}

func allowed(p []byte, signsIn bool) error {
	if len(p) < 8 || int64(binary.BigEndian.Uint32(p)) != int64(len(p)-4) {
		return fmt.Errorf("a write that is not one whole request %w", errNotARead)
	}
	key, version := int16(binary.BigEndian.Uint16(p[4:])), int16(binary.BigEndian.Uint16(p[6:]))
	lowest, ok := readOnly[key]
	if !ok && signsIn {
		lowest, ok = toSignIn[key]
	}
	if !ok || version < lowest {
		return fmt.Errorf("request %d version %d %w", key, version, errNotARead)
	}
	if key == metadataKey && creates(p[8:], version) {
		return fmt.Errorf("a metadata request that may create a topic %w", errNotARead)
	}
	if key == fetchKey && copies(p[8:], version) {
		return fmt.Errorf("a fetch in the name of a replica %w", errNotARead)
	}
	return nil
}

const (
	fetchKey    = 1
	metadataKey = 3
)

// copies says whether a Fetch request, from its correlation id on, is not a
// consumer's, whose replica is -1. Up to version 11, the last one sent
// (versions), it comes first. One that cannot be read counts as a replica's.
func copies(p []byte, version int16) bool {
	if version > 11 || len(p) < 6 {
		return true
	}
	p = p[min(6+max(int(int16(binary.BigEndian.Uint16(p[4:]))), 0), len(p)):]
	return len(p) < 4 || int32(binary.BigEndian.Uint32(p)) != -1
}

// creates says whether a Metadata request, from its correlation id on, may make
// the broker create a topic: it names one, or says that it may. One that cannot
// be read counts as one that does.
func creates(p []byte, version int16) bool {
	req := kmsg.NewPtrMetadataRequest()
	if version > req.MaxVersion() || len(p) < 6 {
		return true
	}
	req.SetVersion(version)
	if id := int(int16(binary.BigEndian.Uint16(p[4:]))); id > 0 {
		p = p[min(id, len(p)-6):]
	}
	p = p[6:]
	if req.IsFlexible() {
		// The header's tagged fields, of which the client sends none.
		if len(p) == 0 || p[0] != 0 {
			return true
		}
		p = p[1:]
	}
	return req.ReadFrom(p) != nil || req.AllowAutoTopicCreation || len(req.Topics) > 0
}
