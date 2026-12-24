package kafka

import (
	"context"
	"slices"

	"github.com/twmb/franz-go/pkg/kmsg"
)

// describing are the operations that let a principal see a topic: Kafka takes
// each of them for Describe.
var describing = []string{"All", "Describe", "Read", "Write", "Delete", "Alter"}

// seesTopics is whether the brokers name every topic there is to whoever asks.
// They leave out those an ACL hides and say nothing of it, so it is worked out
// from the rules, and false whenever that cannot be done.
func seesTopics(ctx context.Context, b broker, t target, l *link) bool {
	switch t.authorization {
	case "":
		return true
	case "simple":
	default:
		// Another authorizer decides by more than Kafka's rules.
		return false
	}
	who := "User:ANONYMOUS"
	if l.as != nil {
		who = l.as.user.principal
	}
	if slices.Contains(t.superUsers, short(who)) {
		return true
	}
	ctx, cancel := context.WithTimeout(ctx, quorumBudget)
	defer cancel()
	rules, on, err := readACLs(ctx, b, kmsg.ACLResourceTypeTopic)
	if err != nil {
		return false
	}
	return !on || describesAll(rules, who, t.openByDefault)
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
