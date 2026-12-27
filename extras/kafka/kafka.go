// Package kafka is the Kafka Explorer extra: the Kafka clusters the Strimzi
// operator runs, their brokers and their topics, behind its own per-cluster
// switch.
//
// **Read-only.** The operator's resources and the pods are read through
// Host.List, reviewed for the person behind the request. The brokers are asked
// through a tunnel to each pod (extension.PodForwarder), reviewed for that
// person too, and every request passes the allowlist of guard.go before a byte
// of it is sent.
//
// **An address a broker advertises is never dialed.** A Kafka client normally
// reconnects to the addresses its first broker hands out, which do not resolve
// outside the cluster and could name anything. Here each broker has its own
// client and its own tunnel (broker.go), both chosen from the pods the person
// may read, and both gone when that broker has answered.
//
// **Messages are behind a setting**, off at first and read by the server
// (settings.go). They are read by offset, with no consumer group, under
// ceilings on what is sent, opened and looked at (query.go, decode.go).
//
// **Consumer groups are asked for where they are kept** (groups.go): no broker is
// asked for a group's coordinator, which may create a topic, and no offset is
// committed.
//
// **A listener that asks for credentials gets those of a KafkaUser the person
// names** (credentials.go): read for that person through Host.Reveal once the
// tunnel is open, sent only to a broker whose certificate was checked, and in
// no answer, log line or error. The cluster's ACLs are read, never changed
// (acls.go).
//
// Nothing is kept between requests: no cache, no client, no watch.
package kafka

import (
	"net/http"
	"time"

	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/thonicdev/kubetower/extension"
)

// Key is `kafka`: the page's URL segment, the KT_EXTRAS name and the key the
// per-cluster switch is stored under.
const Key = "kafka"

// The operator's kinds, as the custom-resource catalog resolves them.
const (
	group       = "kafka.strimzi.io"
	ClusterKind = "kafkas." + group
	PoolKind    = "kafkanodepools." + group
	TopicKind   = "kafkatopics." + group
	UserKind    = "kafkausers." + group
)

// The labels Strimzi writes on what belongs to a Kafka cluster.
const (
	labelCluster    = "strimzi.io/cluster"
	labelPool       = "strimzi.io/pool-name"
	labelBroker     = "strimzi.io/broker-role"
	labelController = "strimzi.io/controller-role"
)

// The ports of Strimzi's control plane and of the replication between brokers.
// Neither is a person's to reach.
const (
	controlPort     = 9090
	replicationPort = 9091
)

// The ceilings on what one request reads and answers. A list cut short by one
// is said, never drawn as whole.
const (
	maxClusters  = 500
	maxPools     = 2000
	maxPods      = 500
	maxDeclared  = 5000
	maxTopics    = 5000
	maxPartition = 10000
	maxConfigs   = 500
	// maxConfigValue is how much of one setting's value is sent.
	maxConfigValue = 4 << 10
	// What the metadata of one Kafka cluster may name. Past it the cluster is
	// not read at all.
	maxNamedTopics  = 50_000
	maxNamedBrokers = 1000
	// What is read of one resource, which whoever writes it fills.
	maxListeners    = 20
	maxCertificates = 10
	maxWarnings     = 20
	// maxGroups is how many groups are looked at, and maxHeld how many
	// partitions of theirs are kept, committed and assigned.
	maxGroups = 1000
	maxHeld   = 100_000
	// toSum is how long their lag may take to add up, once all is read.
	toSum = 2 * time.Second
	// maxMembers is how many members of one group are sent, and
	// maxGroupTopics how many topics of each in the list.
	maxMembers     = 1000
	maxGroupTopics = 50
	// maxUsers is how many KafkaUsers of a cluster are looked at, and
	// maxUserRules how many operations of the rules of each.
	maxUsers     = 1000
	maxUserRules = 200
	maxSupers    = 100
	// maxRules is how many rules of the brokers are sent, those of the same
	// operations but one counted once.
	maxRules = 5000
	// maxMessage is how much of a condition's message is sent.
	maxMessage = 1000
)

var podsGVR = schema.GroupVersionResource{Version: "v1", Resource: "pods"}

// Kafka is the extension. It holds nothing between requests.
type Kafka struct{}

// New is the constructor `cmd/kubetower` calls.
func New() Kafka { return Kafka{} }

func (Kafka) Key() string   { return Key }
func (Kafka) Label() string { return "Kafka Explorer" }

// Summary is the catalog entry.
func (Kafka) Summary() string {
	return "See every Kafka cluster Strimzi runs: brokers, topics, partitions, replicas in sync, sizes and " +
		"configuration, consumer groups and their lag, ACLs, and messages where a setting allows them. Read-only."
}

// Requires is Strimzi's Kafka kind (extension.Requirer).
func (Kafka) Requires() []extension.Requirement {
	return []extension.Requirement{{Any: []schema.GroupResource{{Group: group, Resource: "kafkas"}}}}
}

// Needs names the operator and what the person must be able to do.
func (Kafka) Needs() string {
	return "the Strimzi operator; the right to list its resources (kafka.strimzi.io) and pods, and to port-forward to the broker pods; for a listener that asks for credentials, to read the Secret of one KafkaUser"
}

// Legacy is empty: the key has never been anything else.
func (Kafka) Legacy() []string { return nil }

// Routes are reads only. Those that open tunnels are POSTs, so that nothing
// but the page itself can start one; a topic or a group is named in the body.
func (x Kafka) Routes(h extension.Host) []extension.Route {
	return []extension.Route{
		{Method: http.MethodGet, Pattern: "/{$}", Handler: x.overview(h)},
		{Method: http.MethodGet, Pattern: "/home", Handler: x.home(h)},
		{Method: http.MethodGet, Pattern: "/clusters/{namespace}/{name}", Handler: x.cluster(h)},
		{Method: http.MethodPost, Pattern: "/clusters/{namespace}/{name}/brokers", Handler: x.brokers(h)},
		{Method: http.MethodPost, Pattern: "/clusters/{namespace}/{name}/topic", Handler: x.topic(h)},
		{Method: http.MethodPost, Pattern: "/clusters/{namespace}/{name}/messages", Handler: x.messages(h)},
		{Method: http.MethodPost, Pattern: "/clusters/{namespace}/{name}/groups", Handler: x.groups(h)},
		{Method: http.MethodPost, Pattern: "/clusters/{namespace}/{name}/group", Handler: x.group(h)},
		{Method: http.MethodPost, Pattern: "/clusters/{namespace}/{name}/acls", Handler: x.acls(h)},
	}
}
