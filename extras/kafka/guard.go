package kafka

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"

	"github.com/twmb/franz-go/pkg/kmsg"
)

// errNotARead is the guard refusing a request, before a byte of it is sent.
var errNotARead = errors.New("is not a read this console may send")

// readOnly is every Kafka request this package may put on a broker's socket,
// by API key, with the lowest version allowed.
//
// Metadata starts at 4: below it the request has no flag to keep a broker
// from creating the topics it names. The flag itself is read too (`creates`).
var readOnly = map[int16]int16{
	1:  0, // Fetch
	2:  0, // ListOffsets
	3:  4, // Metadata
	9:  0, // OffsetFetch
	15: 0, // DescribeGroups
	16: 0, // ListGroups
	17: 1, // SaslHandshake: 0 is followed by bare bytes, not by a request
	18: 0, // ApiVersions
	29: 0, // DescribeAcls
	32: 0, // DescribeConfigs
	35: 0, // DescribeLogDirs
	36: 0, // SaslAuthenticate
	55: 0, // DescribeQuorum
	60: 0, // DescribeCluster
	69: 0, // ConsumerGroupDescribe
}

// guarded is a broker connection that sends reads and nothing else. It sits
// above TLS, where a request is still in clear.
//
// The client writes one whole request per Write: four bytes of size, two of
// API key, two of version. Anything else is refused, a partial request
// included, so nothing can follow an allowed header unread.
type guarded struct{ net.Conn }

func (g guarded) Write(p []byte) (int, error) {
	if err := allowed(p); err != nil {
		return 0, err
	}
	return g.Conn.Write(p)
}

func allowed(p []byte) error {
	if len(p) < 8 || int64(binary.BigEndian.Uint32(p)) != int64(len(p)-4) {
		return fmt.Errorf("a write that is not one whole request %w", errNotARead)
	}
	key, version := int16(binary.BigEndian.Uint16(p[4:])), int16(binary.BigEndian.Uint16(p[6:]))
	if lowest, ok := readOnly[key]; !ok || version < lowest {
		return fmt.Errorf("request %d version %d %w", key, version, errNotARead)
	}
	if key == metadataKey && creates(p[8:], version) {
		return fmt.Errorf("a metadata request that may create a topic %w", errNotARead)
	}
	return nil
}

const metadataKey = 3

// creates says whether a Metadata request, from its correlation id on, lets
// the broker create the topics it names. One that cannot be read counts as one
// that does.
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
	return req.ReadFrom(p) != nil || req.AllowAutoTopicCreation
}
