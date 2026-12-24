package kafka

import (
	"net/http"
	"testing"

	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"
)

// The brokers say nothing of a topic an ACL hides: the page is told that some
// may be, unless the rules show that none is.
func TestTopicsAnACLMayHide(t *testing.T) {
	topic, read := kmsg.ACLResourceTypeTopic, kmsg.ACLOperationRead
	cluster := kfake.ACL{Resource: kmsg.ACLResourceTypeCluster, Name: clusterResource, Operation: kmsg.ACLOperationDescribe, Allow: true}
	one := kfake.ACL{Resource: topic, Name: "orders", Operation: read, Allow: true}
	every := kfake.ACL{Resource: topic, Name: "*", Operation: read, Allow: true}
	never := kfake.ACL{Resource: topic, Name: "orders", Operation: kmsg.ACLOperationDescribe}
	simple := map[string]any{"type": "simple"}
	for name, c := range map[string]struct {
		authorization map[string]any
		rules         []kfake.ACL
		hidden, asked bool
		topics        int
	}{
		"one topic":                 {simple, []kfake.ACL{one}, true, true, 1},
		"one, and the rules":        {simple, []kfake.ACL{one, cluster}, true, true, 1},
		"every topic":               {simple, []kfake.ACL{every, cluster}, false, true, 3},
		"every one, rules unread":   {simple, []kfake.ACL{every}, true, true, 3},
		"every one but one":         {simple, []kfake.ACL{every, never, cluster}, true, true, 2},
		"no topic":                  {simple, nil, true, true, 0},
		"a super user":              {map[string]any{"type": "simple", "superUsers": []any{"guest"}}, []kfake.ACL{every}, false, false, 3},
		"another authorizer":        {map[string]any{"type": "custom", "superUsers": []any{"guest"}}, []kfake.ACL{every, cluster}, true, false, 3},
		"no authorization declared": {nil, []kfake.ACL{every}, false, false, 3},
	} {
		t.Run(name, func(t *testing.T) {
			g := openScram(t, 1, kfake.EnableACLs(), kfake.User("SCRAM-SHA-512", "guest", marker, c.rules...))
			g.host.objects["kafkausers"] = []map[string]any{userDoc("guest", authScram, nil)}
			g.host.secrets = map[string]string{"shop/guest#password": marker}
			if c.authorization != nil {
				g.host.objects["kafkas"][0]["spec"].(map[string]any)["kafka"].(map[string]any)["authorization"] = c.authorization
			}
			got := decode[State](t, serve(g.host, http.MethodPost, demo+"/brokers", `{"user":"guest"}`))
			if got.Hidden != c.hidden || len(got.Topics) != c.topics || got.Topics == nil {
				t.Errorf("hidden %v, %d topics", got.Hidden, len(got.Topics))
			}
			if asked := g.received()[29] > 0; asked != c.asked {
				t.Errorf("the rules were asked for: %v", asked)
			}
		})
	}
}

func TestWhoSeesEveryTopic(t *testing.T) {
	rule := func(principal, name, pattern, host, operation string, allow bool) declaredRule {
		return declaredRule{principal: principal, resource: "topic", name: name, pattern: pattern, host: host, operation: operation, allow: allow}
	}
	all := rule("User:me", "*", "literal", "*", "Describe", true)
	for name, c := range map[string]struct {
		rules []declaredRule
		open  bool
		want  bool
	}{
		"no rule":                 {nil, false, false},
		"no rule, open":           {nil, true, true},
		"another's rule, open":    {[]declaredRule{rule("User:you", "orders", "literal", "*", "Read", true)}, true, false},
		"allowed":                 {[]declaredRule{all}, false, true},
		"everyone allowed":        {[]declaredRule{rule("User:*", "*", "literal", "*", "All", true)}, false, true},
		"another allowed":         {[]declaredRule{rule("User:you", "*", "literal", "*", "All", true)}, false, false},
		"from one host":           {[]declaredRule{rule("User:me", "*", "literal", "10.0.0.7", "Read", true)}, false, false},
		"a prefix":                {[]declaredRule{rule("User:me", "a", "prefix", "*", "Read", true)}, false, false},
		"a prefix that is a star": {[]declaredRule{rule("User:me", "*", "prefix", "*", "Read", true)}, false, false},
		"settings alone":          {[]declaredRule{rule("User:me", "*", "literal", "*", "DescribeConfigs", true)}, false, false},
		"denied one":              {[]declaredRule{all, rule("User:me", "pay", "prefix", "*", "All", false)}, false, false},
		"denied to all, one host": {[]declaredRule{all, rule("User:*", "pay", "literal", "10.0.0.7", "Describe", false)}, false, false},
		"another denied":          {[]declaredRule{all, rule("User:you", "*", "literal", "*", "All", false)}, false, true},
		"denied to write":         {[]declaredRule{all, rule("User:me", "*", "literal", "*", "Write", false)}, false, true},
	} {
		if got := describesAll(c.rules, "User:me", c.open); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	for value, want := range map[any]bool{"true": true, true: true, "false": false, nil: false} {
		o := map[string]any{"spec": map[string]any{"kafka": map[string]any{"config": map[string]any{"allow.everyone.if.no.acl.found": value}}}}
		if openByDefault(o) != want {
			t.Errorf("%v is %v", value, !want)
		}
	}
	if openByDefault(map[string]any{}) {
		t.Error("open without a word of it")
	}
}
