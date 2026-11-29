package events

import (
	"net/http"
	"strings"
	"time"

	"github.com/thonicdev/kubetower/extension"
)

// columnKinds is each list the Events column is drawn on, as the console's
// address spells it, with the Kubernetes kind it stands for.
var columnKinds = objectKinds

// ColumnEntry is one object's cell in the Events column: what the panel line
// says, for every object of a list at once.
type ColumnEntry struct {
	// Warnings is the Warning Events of the last hour on the object and what
	// it owns (a ReplicaSet's pods; a workload's ReplicaSets and pods).
	Warnings int `json:"warnings"`
	// LastChange is the most recent change to the object's workload, the
	// ConfigMaps it references or the nodes carrying its pods; null when none.
	LastChange *Change `json:"lastChange"`
	// LastChangeAgeSeconds is LastChange's age at GeneratedAt; null with it.
	LastChangeAgeSeconds *int64 `json:"lastChangeAgeSeconds"`
}

// Column is the answer of `GET /column?kind=`.
type Column struct {
	Kind        string    `json:"kind"`
	GeneratedAt time.Time `json:"generatedAt"`
	// Objects are keyed `namespace/name`: every object of the kind the
	// aggregate knows (its pods, its ReplicaSets and the workloads they name),
	// and any other one a Warning was about.
	Objects map[string]ColumnEntry `json:"objects"`
	Sources Sources                `json:"sources"`
	// Truncated and Complete are the aggregate's: a cap was hit, or the
	// person's read was narrowed or cut short (Note says why).
	Truncated bool   `json:"truncated"`
	Complete  bool   `json:"complete"`
	Note      string `json:"note,omitempty"`
}

// column answers `GET /column?kind=`: one cell per object of a list, read off
// the cluster-wide aggregate of the last hour - the one the page holds for
// every namespace at its default window, so a list and the page open together
// read the cluster once, and a list of 400 rows is one request, never 400.
func (e *Events) column(h extension.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cluster, segment := r.PathValue("cluster"), r.URL.Query().Get("kind")
		kind, ok := columnKinds[segment]
		if !ok {
			writeProblem(w, http.StatusBadRequest, CodeBadKind, `"`+segment+`" is not a kind this column is drawn on: `+kindList()+`.`, nil)
			return
		}
		a, err := e.aggregateFor(r, h, cluster, "", DefaultWindow, lineWindow)
		if err != nil {
			writeReadFailure(w, cluster, err)
			return
		}
		writeJSON(w, http.StatusOK, a.column(segment, kind))
	})
}

// column is every object of kind with its Warnings and its latest change.
func (a *aggregate) column(segment, kind string) Column {
	out := Column{Kind: segment, GeneratedAt: a.built, Objects: map[string]ColumnEntry{}, Sources: a.sources,
		Truncated: a.truncated, Complete: a.complete, Note: a.note}

	type tally struct {
		warnings int
		nodes    map[string]bool
	}
	by := map[string]*tally{}
	at := func(ns, name string) *tally {
		k := ns + "/" + name
		t := by[k]
		if t == nil {
			t = &tally{nodes: map[string]bool{}}
			by[k] = t
		}
		return t
	}

	// Every object of the kind the aggregate knows, so a quiet one reads 0.
	switch kind {
	case "Pod":
		for i := range a.pods {
			p := &a.pods[i]
			at(p.namespace, p.name)
		}
	case "ReplicaSet":
		for _, rs := range a.rsByKey {
			at(rs.namespace, rs.name)
		}
	case "Deployment":
		for _, rs := range a.rsByKey {
			if rs.deploy != "" {
				at(rs.namespace, rs.deploy)
			}
		}
	default:
		for i := range a.pods {
			if p := &a.pods[i]; p.workloadKind == kind {
				at(p.namespace, p.workloadNm)
			}
		}
	}

	// Each Warning group counts once, on the row it is about: as the panel
	// line's filter reads it (objectFilter.matchGroup).
	for _, g := range a.groups {
		var name string
		switch kind {
		case "Pod":
			if g.Kind == "Pod" {
				name = g.Name
			}
		case "ReplicaSet":
			if g.Kind == "ReplicaSet" || g.Kind == "Pod" {
				name = g.rs
			}
		default:
			if g.WorkloadKind == kind {
				name = g.WorkloadName
			}
		}
		if name == "" {
			continue
		}
		t := at(g.Namespace, name)
		if g.typ == "Warning" {
			t.warnings += g.Count
		}
		if g.Node != "" {
			t.nodes[g.Node] = true
		}
	}

	// The nodes carrying each row's pods, for a node's change.
	for i := range a.pods {
		p := &a.pods[i]
		if p.node == "" {
			continue
		}
		rs, wk, wn, _ := a.podOwner(p.namespace, p.name)
		var name string
		switch kind {
		case "Pod":
			name = p.name
		case "ReplicaSet":
			name = rs
		default:
			if wk == kind {
				name = wn
			}
		}
		if t := by[p.namespace+"/"+name]; name != "" && t != nil {
			t.nodes[p.node] = true
		}
	}

	// The newest change of each workload, ConfigMap and node: a.changes is
	// newest first, so the first one seen is kept.
	newest := map[string]*Change{}
	keep := func(k string, c *Change) {
		if _, ok := newest[k]; !ok {
			newest[k] = c
		}
	}
	for i := range a.changes {
		c := &a.changes[i]
		switch c.Kind {
		case ChangeConfig:
			keep("config/"+c.Namespace+"/"+c.Name, c)
		case ChangeNodeAdded, ChangeNodeNotRead:
			keep("node/"+c.Name, c)
		default:
			keep("workload/"+c.Namespace+"/"+c.ObjectKind+"/"+c.Name, c)
		}
	}
	later := func(best, c *Change) *Change {
		if c != nil && (best == nil || c.Time.After(best.Time)) {
			return c
		}
		return best
	}

	for k, t := range by {
		ns, name, _ := strings.Cut(k, "/")
		var wk, wn string
		switch kind {
		case "Pod":
			_, wk, wn, _ = a.podOwner(ns, name)
		case "ReplicaSet":
			wk, wn = a.rsWorkload(ns, name)
		default:
			wk, wn = kind, name
		}
		best := newest["workload/"+ns+"/"+wk+"/"+wn]
		if wk == "Deployment" {
			for cm := range a.deployConfigs[ns+"/"+wn] {
				best = later(best, newest["config/"+ns+"/"+cm])
			}
		}
		for node := range t.nodes {
			best = later(best, newest["node/"+node])
		}
		entry := ColumnEntry{Warnings: t.warnings}
		if best != nil {
			c := *best
			age := int64(a.built.Sub(c.Time) / time.Second)
			if age < 0 {
				age = 0
			}
			entry.LastChange, entry.LastChangeAgeSeconds = &c, &age
		}
		out.Objects[k] = entry
	}
	return out
}
