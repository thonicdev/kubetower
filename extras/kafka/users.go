package kafka

import (
	"net/http"
	"slices"
	"sort"
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/thonicdev/kubetower/extension"
)

// What a listener asks for that this console can give.
const (
	authScram = "scram-sha-512"
	authCert  = "tls"
)

// User is one KafkaUser of a Kafka cluster.
type User struct {
	Name string `json:"name"`
	// Auth is the authentication it is declared with, empty for none.
	Auth  string `json:"auth,omitempty"`
	Ready bool   `json:"ready"`
	// Listener is the one it can be used on, empty for none.
	Listener string `json:"listener,omitempty"`
	// principal is what Kafka calls it, and secret where the operator put its
	// credentials.
	principal, secret string
	rules             []declaredRule
	// cut is whether it declares more rules than are kept.
	cut bool
}

// declaredRule is one operation of one rule, as a KafkaUser declares it and as
// a broker gives it.
type declaredRule struct {
	principal, resource, name, pattern, host, operation string
	allow                                               bool
}

// userOf reads a KafkaUser of cluster; ok is false for any other's.
func userOf(o *unstructured.Unstructured, cluster string) (User, bool) {
	if o.GetLabels()[labelCluster] != cluster {
		return User{}, false
	}
	u := User{Name: o.GetName(), Auth: short(str(o.Object, "spec", "authentication", "type")), secret: str(o.Object, "status", "secret")}
	name := str(o.Object, "status", "username")
	if name == "" {
		if name = u.Name; strings.HasPrefix(u.Auth, authCert) {
			name = "CN=" + name
		}
	}
	u.principal = "User:" + name
	for _, c := range objects(o.Object, "status", "conditions") {
		if str(c, "type") == "Ready" {
			u.Ready = str(c, "status") == "True"
		}
	}
	for _, rule := range objects(o.Object, "spec", "authorization", "acls") {
		d := declaredRule{principal: u.principal, resource: str(rule, "resource", "type"), name: str(rule, "resource", "name"),
			pattern: str(rule, "resource", "patternType"), host: str(rule, "host"), allow: str(rule, "type") != "deny"}
		if d.resource == "cluster" {
			d.name = clusterResource
		}
		if d.pattern == "" {
			d.pattern = "literal"
		}
		if d.host == "" {
			d.host = "*"
		}
		operations, _, _ := unstructured.NestedStringSlice(rule, "operations")
		if one := str(rule, "operation"); one != "" {
			operations = append(operations, one)
		}
		for _, d.operation = range operations {
			if len(u.rules) == maxUserRules {
				u.cut = true
				return u, true
			}
			u.rules = append(u.rules, d)
		}
	}
	return u, true
}

// readUsers is every KafkaUser of the cluster the person may list, by name.
func readUsers(r *http.Request, h extension.Host, t target) ([]User, Source) {
	c := t.Cluster.Cluster
	page, source := listKind(r, h, r.PathValue("cluster"), t.registry, UserKind,
		extension.ListQuery{Namespace: c.Namespace, LabelSelector: labelCluster + "=" + c.Name, Limit: maxUsers})
	out := []User{}
	for i := range page.Items {
		if u, ok := userOf(&page.Items[i], c.Name); ok {
			if l := listenerFor(c.Listeners, u.Auth); l != nil {
				u.Listener = l.Name
			}
			out = append(out, u)
		}
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Name < out[b].Name })
	return out, source
}

// readUser is the KafkaUser of that name, where it is this cluster's.
func readUser(r *http.Request, h extension.Host, t target, name string) (User, *problem) {
	c := t.Cluster.Cluster
	page, source := listKind(r, h, r.PathValue("cluster"), t.registry, UserKind,
		extension.ListQuery{Namespace: c.Namespace, FieldSelector: "metadata.name=" + name, Limit: 1})
	switch source.State {
	case "refused":
		return User{}, problemf(http.StatusForbidden, CodeUserUnread, "You may not read the KafkaUsers of "+c.Namespace+".", nil)
	case "failed":
		p := problemf(http.StatusBadGateway, CodeListFailed, "The KafkaUser "+name+" could not be read.", nil)
		p.Detail = source.Note
		return User{}, p
	}
	for i := range page.Items {
		o := &page.Items[i]
		if o.GetNamespace() != c.Namespace || o.GetName() != name {
			continue
		}
		if u, ok := userOf(o, c.Name); ok {
			return u, nil
		}
	}
	return User{}, problemf(http.StatusNotFound, CodeNoSuchUser, "This Kafka cluster has no KafkaUser "+name+" you may read.", nil)
}

// Why no credentials are sent to a listener that asks for some.
const (
	// refusedPlain: without TLS, whoever answers would be given enough to look
	// for the password on their own.
	refusedPlain = "unencrypted"
	// refusedUnverified: nothing is published to check the brokers with.
	refusedUnverified = "unverified"
	// refusedKind: an authentication this console does not have.
	refusedKind = "unsupported"
	// refusedPort: a port the operator's own components use.
	refusedPort = "reserved"
)

// refusedFor is why a listener's credentials are not sent, empty when they may
// be. One that asks for none is refused for its port alone.
func refusedFor(l Listener) string {
	switch {
	case l.Port == controlPort || l.Port == replicationPort:
		return refusedPort
	case l.Auth == "":
		return ""
	case l.Auth != authScram && l.Auth != authCert:
		return refusedKind
	case !l.TLS:
		return refusedPlain
	case rootsOf(l) == nil:
		return refusedUnverified
	}
	return ""
}

var refusedText = map[string]string{
	refusedPlain:      "is not encrypted",
	refusedUnverified: "has no certificate to check its brokers with",
	refusedKind:       "asks for an authentication this console does not have",
	refusedPort:       "is on a port of Kafka's own components",
}

// listenerFor is the listener a user of that authentication is used on, an
// internal one first; nil for none.
func listenerFor(list []Listener, auth string) *Listener {
	var best *Listener
	for i, l := range list {
		if l.Auth == "" || l.Auth != auth || l.Port <= 0 || l.Refused != "" {
			continue
		}
		if best == nil || (l.Type == "internal" && best.Type != "internal") {
			best = &list[i]
		}
	}
	return best
}

// noListener says why no listener can be used: which one, and what it lacks.
func noListener(list []Listener) *problem {
	why := []string{}
	for _, l := range list {
		if text := refusedText[l.Refused]; text != "" && len(why) < 3 {
			why = append(why, l.Name+" "+text)
		}
	}
	if len(why) == 0 {
		return problemf(http.StatusConflict, CodeNoOpenListener, "This Kafka cluster has no listener this console can use.", nil)
	}
	return problemf(http.StatusConflict, CodeNoOpenListener, "No listener can be used: "+strings.Join(why, "; ")+".", nil)
}

// needsUser is whether some listener opens with a KafkaUser.
func needsUser(list []Listener) bool {
	return slices.ContainsFunc(list, func(l Listener) bool { return l.Auth != "" && l.Refused == "" && l.Port > 0 })
}
