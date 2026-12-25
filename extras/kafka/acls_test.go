package kafka

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/twmb/franz-go/pkg/kerr"
	"github.com/twmb/franz-go/pkg/kfake"
	"github.com/twmb/franz-go/pkg/kmsg"

	"github.com/thonicdev/kubetower/extension"
)

func readACLRoute(t *testing.T, h *fakeHost, body string) Rules {
	t.Helper()
	return decode[Rules](t, serve(h, http.MethodPost, demo+"/acls", body))
}

func aclDoc(kind, name, pattern string, operations ...any) map[string]any {
	r := map[string]any{"type": kind, "name": name}
	if pattern != "" {
		r["patternType"] = pattern
	}
	return map[string]any{"resource": r, "operations": operations}
}

func TestTheRulesAreReadByPrincipal(t *testing.T) {
	topic, group := kmsg.ACLResourceTypeTopic, kmsg.ACLResourceTypeGroup
	g := openScram(t, 1, kfake.EnableACLs(), kfake.User("SCRAM-SHA-512", "billing", "x",
		kfake.ACL{Resource: topic, Name: "orders", Operation: kmsg.ACLOperationRead, Allow: true},
		kfake.ACL{Resource: topic, Name: "orders", Operation: kmsg.ACLOperationDescribe, Allow: true},
		kfake.ACL{Resource: topic, Name: "orders", Operation: kmsg.ACLOperationWrite, Allow: true},
		kfake.ACL{Resource: topic, Name: "secret-", Pattern: kmsg.ACLResourcePatternTypePrefixed, Operation: kmsg.ACLOperationAll},
		kfake.ACL{Resource: group, Name: "billing", Operation: kmsg.ACLOperationRead, Allow: true, Host: "10.0.0.7"},
		kfake.ACL{Resource: kmsg.ACLResourceTypeCluster, Name: clusterResource, Operation: kmsg.ACLOperationDescribe, Allow: true}),
		kfake.User("SCRAM-SHA-512", "stranger", "x", kfake.ACL{Resource: topic, Name: "*", Operation: kmsg.ACLOperationRead, Allow: true}))
	deny := aclDoc("topic", "secret-", "prefix", "All")
	deny["type"] = "deny"
	host := aclDoc("group", "billing", "literal", "Read")
	host["host"] = "10.0.0.7"
	g.host.objects["kafkausers"] = append(g.host.objects["kafkausers"], userDoc("billing", authScram, map[string]any{"authorization": map[string]any{
		"type": "simple", "acls": []any{aclDoc("topic", "orders", "", "Read", "Describe"), deny, host,
			map[string]any{"resource": map[string]any{"type": "cluster"}, "operation": "Describe"}}}}))
	g.host.objects["kafkas"][0]["spec"].(map[string]any)["kafka"].(map[string]any)["authorization"] = map[string]any{"type": "simple", "superUsers": []any{"CN=root", "stranger"}}

	got := readACLRoute(t, g.host, asReader)
	if !got.Configured || got.Authorization != "simple" || !slices.Equal(got.SuperUsers, []string{"User:CN=root", "User:stranger"}) || got.Total != 7 || got.Past != 0 || got.Users.State != "read" || !got.Users.Complete {
		t.Errorf("read %+v", got)
	}
	want := []Principal{
		{Name: "User:billing", User: "billing", Rules: []Rule{
			{"cluster", clusterResource, "literal", "*", []string{"Describe"}, true, true},
			{"group", "billing", "literal", "10.0.0.7", []string{"Read"}, true, true},
			{"topic", "orders", "literal", "*", []string{"Describe", "Read"}, true, true},
			{"topic", "orders", "literal", "*", []string{"Write"}, true, false},
			{"topic", "secret-", "prefix", "*", []string{"All"}, false, true},
		}},
		{Name: "User:stranger", Super: true, Rules: []Rule{{"topic", "*", "literal", "*", []string{"Read"}, true, false}}},
	}
	if a, b := fmt.Sprintf("%+v", got.Principals), fmt.Sprintf("%+v", want); a != b {
		t.Errorf("read\n%s, want\n%s", a, b)
	}
}

// Nothing checked, nothing allowed and nothing shown are three answers.
func TestNoRuleIsNotNoAuthorization(t *testing.T) {
	if got := readACLRoute(t, openRig(t, 1).host, ""); got.Configured || len(got.Principals) != 0 {
		t.Errorf("without authorization: %+v", got)
	}
	g := openScram(t, 1, kfake.EnableACLs(), kfake.User("SCRAM-SHA-512", "guest", marker))
	if got := readACLRoute(t, g.host, asReader); !got.Configured || got.Total != 0 || got.Principals == nil {
		t.Errorf("without a rule: %+v", got)
	}
	g.host.objects["kafkausers"] = []map[string]any{userDoc("guest", authScram, nil)}
	g.host.secrets = map[string]string{"shop/guest#password": marker}
	rec := serve(g.host, http.MethodPost, demo+"/acls", `{"user":"guest"}`)
	refusedWith(t, rec, http.StatusForbidden, CodeACLsForbidden)
	if !strings.Contains(rec.Body.String(), "guest") {
		t.Errorf("said %s", rec.Body)
	}
}

// aclAnswer is n rules, a principal for every each of them.
func aclAnswer(n, each int, principal string) *kmsg.DescribeACLsResponse {
	resp := kmsg.NewPtrDescribeACLsResponse()
	x := kmsg.NewDescribeACLsResponseResource()
	x.ResourceType, x.ResourceName, x.ResourcePatternType = kmsg.ACLResourceTypeTopic, "orders", kmsg.ACLResourcePatternTypeLiteral
	for i := range n {
		a := kmsg.NewDescribeACLsResponseResourceACL()
		a.Principal, a.Host = fmt.Sprintf(principal, i/each), fmt.Sprint(i%each)
		a.Operation, a.PermissionType = kmsg.ACLOperationRead, kmsg.ACLPermissionTypeAllow
		x.ACLs = append(x.ACLs, a)
	}
	resp.Resources = append(resp.Resources, x)
	return resp
}

func aclHost(t *testing.T, resp kmsg.Response) *fakeHost {
	return strimzi(1, []string{rawBroker(t, map[int16]kmsg.Response{3: described(1, 0), 29: resp})})
}

func TestTheRulesHaveACeiling(t *testing.T) {
	for _, n := range []int{maxRules, maxRules + 1} {
		got := readACLRoute(t, aclHost(t, aclAnswer(n, 100, "User:%d")), "")
		rows := 0
		for _, p := range got.Principals {
			rows += len(p.Rules)
		}
		if rows != maxRules || got.Total != n || got.Past != n-maxRules {
			t.Errorf("of %d rules: %d rows, %d in all, %d past", n, rows, got.Total, got.Past)
		}
	}
	// The largest answer taken, and what it takes to read.
	h := aclHost(t, aclAnswer(100_000, 1, "%d"))
	var got Rules
	peak, _ := heapDuring(func() { got = readACLRoute(t, h, "") })
	if got.Total != 100_000 || got.Past != 95_000 {
		t.Errorf("%d in all, %d past", got.Total, got.Past)
	}
	if peak > 60<<20 {
		t.Errorf("%d MiB at the worst", peak>>20)
	}
	refusedWith(t, serve(aclHost(t, aclAnswer(100_000, 1, "User:%020d")), http.MethodPost, demo+"/acls", ""), http.StatusBadGateway, CodeTooLarge)
}

func TestTheUsersHaveACeiling(t *testing.T) {
	many := []any{}
	for i := range maxUserRules + 1 {
		many = append(many, aclDoc("topic", fmt.Sprint(i), "", "Read"))
	}
	h := aclHost(t, aclAnswer(1, 1, "User:%d"))
	h.objects["kafkausers"] = []map[string]any{userDoc("reader", authScram, map[string]any{"authorization": map[string]any{"acls": many[1:]}})}
	if got := readACLRoute(t, h, ""); !got.Users.Complete {
		t.Errorf("at the ceiling: %+v", got.Users)
	}
	h.objects["kafkausers"] = []map[string]any{userDoc("reader", authScram, map[string]any{"authorization": map[string]any{"acls": many}})}
	if got := readACLRoute(t, h, ""); got.Users.Complete || got.Users.Note == "" {
		t.Errorf("past it: %+v", got.Users)
	}
	h.listErr["kafkausers"] = extension.ErrDenied
	if got := readACLRoute(t, h, ""); got.Users.State != "refused" || got.Total != 1 {
		t.Errorf("without the users: %+v", got)
	}
	supers := []any{}
	for i := range maxSupers + 1 {
		supers = append(supers, fmt.Sprint(i))
	}
	h.objects["kafkas"][0]["spec"].(map[string]any)["kafka"].(map[string]any)["authorization"] = map[string]any{"type": "simple", "superUsers": supers}
	if got := readACLRoute(t, h, ""); len(got.SuperUsers) != maxSupers || !got.SupersCut {
		t.Errorf("%d super users, cut %v", len(got.SuperUsers), got.SupersCut)
	}
}

// A value of Kafka's this console does not know is said to be one, and the
// refusals it does know are not taken for an absence.
func TestAnUnknownRuleIsNotLeftOut(t *testing.T) {
	resp := aclAnswer(1, 1, "User:%d")
	resp.Resources[0].ResourceType, resp.Resources[0].ACLs[0].Operation = 99, 98
	raw, _ := json.Marshal(readACLRoute(t, aclHost(t, resp), "").Principals)
	if !strings.Contains(string(raw), `"resource":"unknown"`) || !strings.Contains(string(raw), `["unknown"]`) {
		t.Errorf("read %s", raw)
	}
	bad := kmsg.NewPtrDescribeACLsResponse()
	bad.ErrorCode, bad.ErrorMessage = kerr.UnsupportedVersion.Code, kmsg.StringPtr("x")
	refusedWith(t, serve(aclHost(t, bad), http.MethodPost, demo+"/acls", ""), http.StatusBadGateway, CodeKafkaRefused)
}
