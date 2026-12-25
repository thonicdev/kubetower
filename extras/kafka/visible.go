package kafka

import (
	"context"
	"slices"

	"github.com/twmb/franz-go/pkg/kmsg"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// describing are the operations that let a principal see a topic: Kafka takes
// each of them for Describe.
var describing = []string{"All", "Describe", "Read", "Write", "Delete", "Alter"}

// seesTopics is whether the brokers name every topic there is to whoever asks.
// They leave out those an ACL hides and say nothing of it, so it is worked out
// from the rules, and false whenever that cannot be done. Whether anything is
// checked at all is the brokers' to say. What only the cluster's resource
// tells, its super users among it, is believed once the operator has carried
// it out (settled).
func seesTopics(ctx context.Context, b broker, t target, l *link) bool {
	if t.authorization != "" && t.authorization != "simple" {
		// Another authorizer decides by more than Kafka's rules.
		return false
	}
	who := "User:ANONYMOUS"
	if l.as != nil {
		who = l.as.user.principal
	}
	believed := t.settled && t.authorization == "simple"
	if believed && slices.Contains(t.superUsers, short(who)) {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, quorumBudget)
	defer cancel()
	rules, on, err := readACLs(ctx, b, kmsg.ACLResourceTypeTopic)
	if err != nil {
		return false
	}
	return !on || believed && describesAll(rules, who, t.openByDefault)
}

// settled is whether the operator has carried out the resource as it is
// written: its last reconciliation was of this generation and ended well, and
// none is held back.
func settled(o *unstructured.Unstructured, health Health) bool {
	seen, _, _ := unstructured.NestedInt64(o.Object, "status", "observedGeneration")
	return health == HealthReady && seen == o.GetGeneration() && o.GetAnnotations()["strimzi.io/pause-reconciliation"] != "true"
}

// describesAll is whether these rules, all those about topics, let who see
// every topic: one allows it on all of them from anywhere, and none denies it
// on any. open is a cluster that lets anyone do what no rule is about.
func describesAll(rules []declaredRule, who string, open bool) bool {
	allowed := open && len(rules) == 0
	for _, r := range rules {
		if r.principal != who && r.principal != "User:*" {
			continue
		}
		if !r.allow {
			if r.operation == "All" || r.operation == "Describe" {
				return false
			}
			continue
		}
		if r.name == "*" && r.pattern == "literal" && r.host == "*" && slices.Contains(describing, r.operation) {
			allowed = true
		}
	}
	return allowed
}
