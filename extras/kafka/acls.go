package kafka

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kmsg"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/thonicdev/kubetower/extension"
)

// clusterResource is the name Kafka gives the cluster itself in a rule.
const clusterResource = "kafka-cluster"

// Rule is what one principal may or may not do on one resource, from one host.
type Rule struct {
	Resource   string   `json:"resource"`
	Name       string   `json:"name"`
	Pattern    string   `json:"pattern"`
	Host       string   `json:"host"`
	Operations []string `json:"operations"`
	Allow      bool     `json:"allow"`
	// Declared is whether a KafkaUser declares it. False says so only where the
	// KafkaUsers were all read (Rules.Users).
	Declared bool `json:"declared"`
}

// Principal is one of those the rules are about.
type Principal struct {
	Name string `json:"name"`
	// User is its KafkaUser, empty when none is known.
	User string `json:"user,omitempty"`
	// Super is whether the cluster's resource names it a super user, whom no
	// rule stops.
	Super bool   `json:"super,omitempty"`
	Rules []Rule `json:"rules"`
}

// Rules is POST /clusters/{namespace}/{name}/acls.
type Rules struct {
	Via Via `json:"via"`
	// Configured is whether the brokers check anything at all.
	Configured bool `json:"configured"`
	// Authorization is the kind the cluster's resource declares.
	Authorization string `json:"authorization,omitempty"`
	// SuperUsers are the principals that resource names, at most maxSupers.
	SuperUsers []string    `json:"superUsers"`
	SupersCut  bool        `json:"supersCut,omitempty"`
	Principals []Principal `json:"principals"`
	// Total counts the brokers' rules, one an operation, and Past those of them
	// that are not in Principals.
	Total int    `json:"total"`
	Past  int    `json:"past"`
	Users Source `json:"users"`
}

func (Kafka) acls(h extension.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var ask askedAs
		if !asks(r, &ask) || !ask.valid() {
			answer(w, Rules{}, badUser())
			return
		}
		inPlace(w, r, reading, func(r *http.Request) (Rules, *problem) { return readRules(r, h, ask.User) })
	})
}

func readRules(r *http.Request, h extension.Host, as string) (Rules, *problem) {
	t, l, p := reach(r, h, as)
	if p != nil {
		return Rules{}, p
	}
	out := Rules{Via: l.via(), Authorization: t.authorization, SuperUsers: t.superUsers, SupersCut: t.supersCut, Principals: []Principal{}}
	var said []declaredRule
	_, p = l.first(r.Context(), t, func(ctx context.Context, node Pod, b broker, _ metadata) error {
		var err error
		said, out.Configured, err = readACLs(ctx, b, kmsg.ACLResourceTypeAny)
		if errors.Is(err, kerr.ClusterAuthorizationFailed) {
			who := "The listener " + l.listener.Name
			if l.as != nil {
				who = "The KafkaUser " + l.as.user.Name
			}
			return problemf(http.StatusForbidden, CodeACLsForbidden, who+" may not read the ACLs: Kafka asks for Describe on the cluster.", nil)
		}
		return err
	})
	if p != nil {
		return Rules{}, p
	}
	users, source := readUsers(r, h, t)
	if source.State == "read" && slices.ContainsFunc(users, func(u User) bool { return u.cut }) {
		source.Complete, source.Note = false, "Not every rule they declare was looked at."
	}
	out.Users, out.Total = source, len(said)
	out.Principals, out.Past = principals(said, users, t.superUsers)
	return out, nil
}

// principals puts the rules under who they are about, the operations of one
// rule together, up to maxRules rows; past is how many it left out.
func principals(said []declaredRule, users []User, supers []string) (out []Principal, past int) {
	names := map[string]string{}
	declared := map[declaredRule]bool{}
	for _, u := range users {
		names[u.principal] = u.Name
		for _, d := range u.rules {
			declared[d] = true
		}
	}
	row := func(d declaredRule) declaredRule { d.operation = ""; return d }
	slices.SortFunc(said, func(a, b declaredRule) int {
		denied := func(d declaredRule) int {
			if d.allow {
				return 1
			}
			return 0
		}
		return cmp.Or(cmp.Compare(a.principal, b.principal), cmp.Compare(a.resource, b.resource), cmp.Compare(a.name, b.name),
			cmp.Compare(a.pattern, b.pattern), denied(a)-denied(b), cmp.Compare(a.host, b.host),
			// A rule declared in part is two rows.
			cmp.Compare(fmtBool(declared[b]), fmtBool(declared[a])), cmp.Compare(a.operation, b.operation))
	})
	out = []Principal{}
	rows := 0
	for i, d := range said {
		first := i == 0 || said[i-1].principal != d.principal
		if first || row(said[i-1]) != row(d) || declared[said[i-1]] != declared[d] {
			if rows == maxRules {
				return out, len(said) - i
			}
			rows++
			if first {
				out = append(out, Principal{Name: short(d.principal), User: names[d.principal], Super: slices.Contains(supers, short(d.principal)), Rules: []Rule{}})
			}
			at := &out[len(out)-1]
			at.Rules = append(at.Rules, Rule{Resource: d.resource, Name: short(d.name), Pattern: d.pattern, Host: short(d.host), Allow: d.allow, Declared: declared[d], Operations: []string{}})
		}
		rules := out[len(out)-1].Rules
		at := &rules[len(rules)-1]
		// The same rule twice is one: a broker keeps no two alike.
		if n := len(at.Operations); n == 0 || at.Operations[n-1] != d.operation {
			at.Operations = append(at.Operations, d.operation)
		}
	}
	return out, 0
}

func fmtBool(b bool) int {
	if b {
		return 1
	}
	return 0
}

// readACLs asks for every rule about one kind of resource, or any. on is false for a broker that has nothing to
// check them with, which is not a cluster without a rule.
func readACLs(ctx context.Context, b broker, about kmsg.ACLResourceType) (out []declaredRule, on bool, err error) {
	req := kmsg.NewPtrDescribeACLsRequest()
	req.ResourceType, req.ResourcePatternType = about, kmsg.ACLResourcePatternTypeAny
	req.Operation, req.PermissionType = kmsg.ACLOperationAny, kmsg.ACLPermissionTypeAny
	raw, err := b.ask(ctx, req)
	if err != nil {
		return nil, false, err
	}
	resp := raw.(*kmsg.DescribeACLsResponse)
	if err := refusedKafka(resp.ErrorCode); err != nil {
		if errors.Is(err, kerr.SecurityDisabled) {
			return nil, false, nil
		}
		return nil, false, err
	}
	for _, x := range resp.Resources {
		for _, a := range x.ACLs {
			out = append(out, declaredRule{principal: a.Principal, resource: named(resourceNames, x.ResourceType), name: x.ResourceName,
				pattern: named(patternNames, x.ResourcePatternType), host: a.Host, operation: named(operationNames, a.Operation),
				allow: a.PermissionType == kmsg.ACLPermissionTypeAllow})
		}
	}
	return out, true, nil
}

// The words a KafkaUser is written with.
var (
	resourceNames = map[kmsg.ACLResourceType]string{
		kmsg.ACLResourceTypeTopic: "topic", kmsg.ACLResourceTypeGroup: "group", kmsg.ACLResourceTypeCluster: "cluster",
		kmsg.ACLResourceTypeTransactionalId: "transactionalId", kmsg.ACLResourceTypeDelegationToken: "delegationToken", kmsg.ACLResourceTypeUser: "user",
	}
	patternNames = map[kmsg.ACLResourcePatternType]string{
		kmsg.ACLResourcePatternTypeLiteral: "literal", kmsg.ACLResourcePatternTypePrefixed: "prefix",
	}
	operationNames = map[kmsg.ACLOperation]string{
		kmsg.ACLOperationAll: "All", kmsg.ACLOperationRead: "Read", kmsg.ACLOperationWrite: "Write", kmsg.ACLOperationCreate: "Create",
		kmsg.ACLOperationDelete: "Delete", kmsg.ACLOperationAlter: "Alter", kmsg.ACLOperationDescribe: "Describe",
		kmsg.ACLOperationClusterAction: "ClusterAction", kmsg.ACLOperationDescribeConfigs: "DescribeConfigs",
		kmsg.ACLOperationAlterConfigs: "AlterConfigs", kmsg.ACLOperationIdempotentWrite: "IdempotentWrite",
		kmsg.ACLOperationCreateTokens: "CreateTokens", kmsg.ACLOperationDescribeTokens: "DescribeTokens",
		// The library has no name for this one yet.
		15: "TwoPhaseCommit",
	}
)

// named is a word for a value of Kafka's, a newer one included.
func named[T comparable](names map[T]string, v T) string {
	if name, ok := names[v]; ok {
		return name
	}
	return "unknown"
}

// authorizationOf is what the cluster's resource says of who may do what.
func authorizationOf(o map[string]any) (kind string, supers []string, cut bool) {
	list, _, _ := unstructured.NestedStringSlice(o, "spec", "kafka", "authorization", "superUsers")
	supers = []string{}
	for _, s := range first(maxSupers, list) {
		supers = append(supers, short("User:"+s))
	}
	return short(str(o, "spec", "kafka", "authorization", "type")), supers, len(list) > maxSupers
}

// openByDefault is whether the cluster's resource lets anyone do what no rule
// is about.
func openByDefault(o map[string]any) bool {
	config, _, _ := unstructured.NestedMap(o, "spec", "kafka", "config")
	return fmt.Sprint(config["allow.everyone.if.no.acl.found"]) == "true"
}
