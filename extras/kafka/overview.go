package kafka

import (
	"encoding/json"
	"net/http"
	"slices"
	"sort"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/thonicdev/kubetower/extension"
)

// Overview is GET /.
type Overview struct {
	// Complete is false when the clusters were cut short or narrowed for the
	// person; Note says which.
	Complete bool      `json:"complete"`
	Note     string    `json:"note,omitempty"`
	Clusters []Summary `json:"clusters"`
	Pools    Source    `json:"pools"`
}

// Cluster is GET /clusters/{namespace}/{name}: what Kubernetes says of it,
// before any broker is asked.
type Cluster struct {
	Cluster  Summary `json:"cluster"`
	Nodes    []Pod   `json:"nodes"`
	NodeRead Source  `json:"nodeRead"`
	Pools    Source  `json:"pools"`
	// Listener is the one the brokers are asked through without a user; nil when
	// there is none.
	Listener *Listener `json:"listener"`
	// Users are the KafkaUsers that fit a listener, whether or not the person
	// may read their Secret: nothing tells without reading it. UserRead is
	// absent where no listener takes one.
	Users    []User `json:"users"`
	UserRead Source `json:"userRead"`
}

var healthOrder = map[Health]int{HealthNotReady: 0, HealthUnknown: 1, HealthPaused: 2, HealthReady: 3}

func (Kafka) overview(h extension.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inPlace(w, r, listing, func(r *http.Request) (Overview, *problem) { return readOverview(r, h, r.PathValue("cluster")) })
	})
}

func readOverview(r *http.Request, h extension.Host, cluster string) (Overview, *problem) {
	registry, crd, p := kindOf(r, h, cluster)
	if p != nil {
		return Overview{}, p
	}
	page, err := h.List(r, cluster, extension.ListQuery{GVR: crd.GVR(), Limit: maxClusters})
	if err != nil {
		return Overview{}, listProblem(err)
	}
	pools, source := readPools(r, h, cluster, registry, "", "")
	out := Overview{Complete: page.Complete, Note: page.Note, Pools: source, Clusters: make([]Summary, 0, len(page.Items))}
	for i := range page.Items {
		o := &page.Items[i]
		out.Clusters = append(out.Clusters, light(summarise(o, pools[key(o.GetNamespace(), o.GetName())], known(source))))
	}
	sort.SliceStable(out.Clusters, func(a, b int) bool {
		x, y := out.Clusters[a], out.Clusters[b]
		if healthOrder[x.Health] != healthOrder[y.Health] {
			return healthOrder[x.Health] < healthOrder[y.Health]
		}
		return key(x.Namespace, x.Name) < key(y.Namespace, y.Name)
	})
	return out, nil
}

// maxSummary is the share of the list's answer each cluster may take, with some
// left for what is around them.
const maxSummary = maxSent / 4 * 3 / maxClusters

// light is a cluster as the list sends it: one with more to say than its share
// goes without its lists, and says so.
func light(s Summary) Summary {
	if raw, err := json.Marshal(s); err != nil || len(raw) > maxSummary {
		s.Listeners, s.Pools, s.Warnings, s.Cut = []Listener{}, []Pool{}, []string{}, []string{"listeners", "node pools", "warnings"}
	}
	return s
}

// known is whether counts made from this read are the whole truth.
func known(s Source) bool { return s.State == "read" && s.Complete }

func listProblem(err error) *problem {
	if p := refused(err, "Strimzi is installed on this cluster, and you may not list its Kafka clusters."); p != nil {
		return p
	}
	return problemf(http.StatusBadGateway, CodeListFailed, "Strimzi's Kafka clusters could not be listed.", err)
}

func readPools(r *http.Request, h extension.Host, cluster string, registry extension.CRDRegistry, namespace, owner string) (map[string][]Pool, Source) {
	q := extension.ListQuery{Namespace: namespace, Limit: maxPools}
	if owner != "" {
		q.LabelSelector = labelCluster + "=" + owner
	}
	page, source := listKind(r, h, cluster, registry, PoolKind, q)
	out := map[string][]Pool{}
	for i := range page.Items {
		o := &page.Items[i]
		at := key(o.GetNamespace(), o.GetLabels()[labelCluster])
		out[at] = append(out[at], poolOf(o))
	}
	for _, list := range out {
		sort.Slice(list, func(a, b int) bool { return list[a].Name < list[b].Name })
	}
	return out, source
}

// target is one Kafka cluster and its nodes, as a route starts from it.
type target struct {
	Cluster
	registry extension.CRDRegistry
	// What the resource says of who may do what (authorizationOf).
	authorization string
	superUsers    []string
	supersCut     bool
	openByDefault bool
	// settled is whether the brokers run as the resource says (settled).
	settled bool
}

func readTarget(r *http.Request, h extension.Host) (target, *problem) {
	cluster, namespace, name := r.PathValue("cluster"), r.PathValue("namespace"), r.PathValue("name")
	registry, crd, p := kindOf(r, h, cluster)
	if p != nil {
		return target{}, p
	}
	page, err := h.List(r, cluster, extension.ListQuery{GVR: crd.GVR(), Namespace: namespace, FieldSelector: "metadata.name=" + name, Limit: 1})
	if err != nil {
		return target{}, listProblem(err)
	}
	var found *unstructured.Unstructured
	for i := range page.Items {
		if page.Items[i].GetNamespace() == namespace && page.Items[i].GetName() == name {
			found = &page.Items[i]
		}
	}
	if found == nil {
		return target{}, problemf(http.StatusNotFound, CodeNotFound, "There is no Kafka cluster "+key(namespace, name)+" you may read.", nil)
	}
	pools, source := readPools(r, h, cluster, registry, namespace, name)
	t := target{registry: registry}
	t.Pools = source
	t.Cluster.Cluster = summarise(found, pools[key(namespace, name)], known(source))
	t.authorization, t.superUsers, t.supersCut = authorizationOf(found.Object)
	t.openByDefault = openByDefault(found.Object)
	t.settled = settled(found, t.Cluster.Cluster.Health)
	t.Listener = openListener(t.Cluster.Cluster.Listeners)

	pods, err := h.List(r, cluster, extension.ListQuery{GVR: podsGVR, Namespace: namespace, LabelSelector: labelCluster + "=" + name, Limit: maxPods})
	t.NodeRead, t.Nodes = sourceOf("pods", pods, err), []Pod{}
	for i := range pods.Items {
		if pod, ok := podOf(&pods.Items[i], name); ok {
			t.Nodes = append(t.Nodes, pod)
		}
	}
	sort.Slice(t.Nodes, func(a, b int) bool { return t.Nodes[a].ID < t.Nodes[b].ID })
	return t, nil
}

// openListener is the listener the brokers are asked through: one that asks
// for no credentials, an internal one first, then one whose TLS can be
// checked.
func openListener(list []Listener) *Listener {
	rank := func(l Listener) int {
		n := 0
		if l.Type != "internal" {
			n += 2
		}
		if l.TLS && len(l.authorities) == 0 {
			n++
		}
		return n
	}
	var best *Listener
	for i, l := range list {
		if l.Auth == "" && l.Port > 0 && l.Refused == "" && (best == nil || rank(l) < rank(*best)) {
			best = &list[i]
		}
	}
	return best
}

func (Kafka) cluster(h extension.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inPlace(w, r, listing, func(r *http.Request) (Cluster, *problem) {
			t, p := readTarget(r, h)
			if p != nil {
				return Cluster{}, p
			}
			t.Users, t.UserRead = []User{}, Source{State: "absent"}
			if needsUser(t.Cluster.Cluster.Listeners) {
				t.Users, t.UserRead = readUsers(r, h, t)
				t.Users = slices.DeleteFunc(t.Users, func(u User) bool { return u.Listener == "" })
			}
			return t.Cluster, nil
		})
	})
}
