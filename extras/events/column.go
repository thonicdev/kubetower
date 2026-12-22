package events

import (
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/safego"
)

// columnKinds is each list the Events column is drawn on, as the console's
// address spells it, with the Kubernetes kind it stands for.
var columnKinds = objectKinds

// ColumnEntry is one object's cell in the Events column: what the panel line
// says, for every object of a list at once.
type ColumnEntry struct {
	// State is "read"; "unreadable" when the person may not list Events in
	// the object's namespace, Warnings then saying nothing; or "partial" when
	// some of its Warnings were cut (MaxGroups), Warnings then a lower bound.
	State string `json:"state"`
	// Warnings is the Warning Events of the last hour on the object and what
	// it owns (a ReplicaSet's pods; a workload's ReplicaSets and pods).
	Warnings int `json:"warnings"`
	// FirstSeenAgeSeconds is, when a Warning counted first occurred before
	// the hour (its repeats are counted whole), the age of that first
	// occurrence at GeneratedAt; absent otherwise.
	FirstSeenAgeSeconds *int64 `json:"firstSeenAgeSeconds,omitempty"`
	// LastChange is the most recent change to the object's workload, the
	// ConfigMaps it references, an edit that concerns it or the nodes
	// carrying its pods; null when none.
	LastChange *Change `json:"lastChange"`
	// LastChangeAgeSeconds is LastChange's age at GeneratedAt; null with it.
	LastChangeAgeSeconds *int64 `json:"lastChangeAgeSeconds"`
	// ChangesPartial is true when a read the changes come from (ReplicaSets,
	// pods, ConfigMaps, nodes, the five kinds of edits) left the namespace
	// out: LastChange may then miss a more recent one.
	ChangesPartial bool `json:"changesPartial,omitempty"`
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

// Column entry states.
const (
	ColumnRead       = "read"
	ColumnUnreadable = "unreadable"
	ColumnPartial    = "partial"
)

// ownersMissing is whether a row of kind in ns may miss Warnings, or hold
// some not its own, because a read that ties them to it left ns out: a pod's
// own Warnings need the pods, whose UID tells them from an earlier pod's of
// the name (formerPod); a ReplicaSet and a workload reach their pods' through
// the pods (and a pod gone, by its name, through the ReplicaSets); a
// Deployment reaches its ReplicaSets' through the ReplicaSets.
func (a *aggregate) ownersMissing(kind, ns string) bool {
	switch kind {
	case "Pod":
		return a.gaps["pods"].has(ns)
	case "Deployment", "ReplicaSet":
		return a.gaps["pods"].has(ns) || a.gaps["replicasets"].has(ns)
	}
	return a.gaps["pods"].has(ns)
}

// changesMissing is whether a read the changes of a row of kind come from
// left ns out. **Only the reads that row draws from**: a gap in one it never
// reads ends nothing it could show, and a tooltip saying "not all read" there
// is a warning about nothing.
//
//   - ReplicaSets carry a Deployment's rollouts, and are how a ReplicaSet row
//     and a pod row reach their workload (rsWorkload, podOwner). A StatefulSet's
//     or DaemonSet's rollouts are its ControllerRevisions; a Job has none.
//   - ConfigMaps join the workloads whose template is read from a revision
//     (setConfigs): Deployments, StatefulSets and DaemonSets, and the ReplicaSet
//     and pod rows that resolve to one. Never a Job.
//   - The pods (the nodes carrying a row's pods, and an edit's selector), the
//     nodes and the five edit kinds reach every kind.
func (a *aggregate) changesMissing(kind, ns string) bool {
	if kind != "StatefulSet" && kind != "DaemonSet" && kind != "Job" && a.gaps["replicasets"].has(ns) {
		return true
	}
	if kind != "Job" && a.gaps["configmaps"].has(ns) {
		return true
	}
	// Nodes are not namespaced: only a refused or failed read leaves them out.
	if a.gaps["pods"].has(ns) || a.sources.Nodes.State != StateRead {
		return true
	}
	for _, k := range editKinds {
		if a.gaps[k.gvr.Resource].has(ns) {
			return true
		}
	}
	return false
}

// rowOf is the row of a kind's list a resolved group counts on, or "".
func rowOf(g *group, kind string) string {
	switch kind {
	case "Pod":
		if g.Kind == "Pod" {
			return g.Name
		}
	case "ReplicaSet":
		if g.Kind == "ReplicaSet" || g.Kind == "Pod" {
			return g.rs
		}
	default:
		if g.WorkloadKind == kind {
			return g.WorkloadName
		}
	}
	return ""
}

// formerPod is whether g is about an earlier pod of the name of a pod the
// aggregate holds: deleted and recreated within the hour (a StatefulSet's
// `db-0`). The pod's row and its panel line count only the current pod's.
func (a *aggregate) formerPod(g *group) bool {
	if g.Kind != "Pod" || g.uid == "" {
		return false
	}
	p := a.podByKey[g.Namespace+"/"+g.Name]
	return p != nil && p.uid != "" && p.uid != g.uid
}

// firstSeenAge is the age at built of first when it is before since, the
// window's start, else nil.
func firstSeenAge(first, since, built time.Time) *int64 {
	if first.IsZero() || !first.Before(since) {
		return nil
	}
	age := int64(built.Sub(first) / time.Second)
	return &age
}

// column is every object of kind with its Warnings and its latest change.
func (a *aggregate) column(segment, kind string) Column {
	out := Column{Kind: segment, GeneratedAt: a.built, Objects: map[string]ColumnEntry{}, Sources: a.sources,
		Truncated: a.truncated, Complete: a.complete, Note: a.note}

	type tally struct {
		warnings int
		// first is the earliest first occurrence of a Warning counted.
		first time.Time
		nodes map[string]bool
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
		name := rowOf(g, kind)
		if name == "" || (kind == "Pod" && a.formerPod(g)) {
			continue
		}
		t := at(g.Namespace, name)
		if g.typ == "Warning" {
			t.warnings += g.Count
			if t.first.IsZero() || g.FirstSeen.Before(t.first) {
				t.first = g.FirstSeen
			}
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
		case ChangeEdit:
			// Also on each workload it concerns.
			keep("workload/"+c.Namespace+"/"+c.ObjectKind+"/"+c.Name, c)
			for _, t := range a.editTargets[c.ID] {
				keep("workload/"+t, c)
			}
		default:
			keep("workload/"+c.Namespace+"/"+c.ObjectKind+"/"+c.Name, c)
		}
	}
	// The rows some of whose Warnings were cut, placed as a group would be.
	partial := map[string]bool{}
	for o := range a.dropped {
		g := &group{ObjectGroup: ObjectGroup{Kind: o.kind, Namespace: o.namespace, Name: o.name}}
		a.resolve(g)
		if name := rowOf(g, kind); name != "" {
			partial[o.namespace+"/"+name] = true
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
		for cm := range a.workloadConfigs[workloadKey(ns, wk, wn)] {
			best = later(best, newest["config/"+ns+"/"+cm])
		}
		for node := range t.nodes {
			best = later(best, newest["node/"+node])
		}
		entry := ColumnEntry{State: ColumnRead, Warnings: t.warnings,
			FirstSeenAgeSeconds: firstSeenAge(t.first, a.built.Add(-a.windowDur), a.built)}
		switch {
		case a.gaps["events"].left(ns):
			entry.State, entry.Warnings, entry.FirstSeenAgeSeconds = ColumnUnreadable, 0, nil
		case a.droppedAll || partial[k] || a.gaps["events"].unknown[ns] || a.ownersMissing(kind, ns):
			entry.State = ColumnPartial
		}
		entry.ChangesPartial = a.changesMissing(kind, ns) || a.targetsLeftOut(ns, wk, wn, best)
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

// MaxDropped is the most objects whose cut Warnings are remembered; past it,
// every row of the column is partial.
const MaxDropped = 50000

// droppedObject is an object one of whose Warning groups MaxGroups cut.
type droppedObject struct{ kind, namespace, name string }

// dropWarning remembers the object of a Warning whose group was cut.
func (a *aggregate) dropWarning(ev event) {
	if a.droppedAll {
		return
	}
	if a.dropped == nil {
		a.dropped = map[droppedObject]struct{}{}
	}
	o := droppedObject{ev.kind, ev.namespace, ev.name}
	if _, ok := a.dropped[o]; !ok && len(a.dropped) >= MaxDropped {
		a.droppedAll, a.dropped = true, nil
		return
	}
	a.dropped[o] = struct{}{}
}

// gap is where one source's read left namespaces out: all of them (refused,
// failed, or cut by a cap) or the ones named. When asked is set, only those
// namespaces were asked about, and any other counts as left out. unknown is
// the namespaces this build has no answer for: past its bound
// (ProbesPerBuild), not asked, or asked and the read failed without a
// refusal (a timeout, a 500). Neither readable nor refused, never read as
// whole.
type gap struct {
	all     bool
	ns      map[string]bool
	asked   map[string]bool
	unknown map[string]bool
}

// has is whether the read may have left ns out: left out, or not known.
func (g gap) has(ns string) bool { return g.left(ns) || g.unknown[ns] }

// left is whether the read left ns out: refused, failed or not asked about.
func (g gap) left(ns string) bool { return g.all || g.ns[ns] || (g.asked != nil && !g.asked[ns]) }

// forColumn is whether the aggregate is the one the column reads: every
// namespace, the default window.
func (a *aggregate) forColumn() bool { return a.namespace == "" && a.window == DefaultWindow }

// ProbeWorkers is how many namespaces findGaps asks about at once.
const ProbeWorkers = 6

// gapSources are the namespaced reads behind the column, each with its section.
func (a *aggregate) gapSources() []struct {
	gvr     schema.GroupVersionResource
	section Section
	cut     bool
} {
	return []struct {
		gvr     schema.GroupVersionResource
		section Section
		cut     bool
	}{
		{eventsGVR, a.sources.Events, false},
		{replicaSets, a.sources.ReplicaSets, a.rsCut},
		{podsGVR, a.sources.Pods, a.podsCut},
		{configMapsGVR, a.sources.ConfigMaps, false},
		{hpaGVR, a.sources.HPAs, false},
		{pdbGVR, a.sources.PDBs, false},
		{netpolGVR, a.sources.NetworkPolicies, false},
		{ingressGVR, a.sources.Ingresses, false},
		{servicesGVR, a.sources.Services, false},
	}
}

// findGaps says, per namespaced source, where its read left namespaces out. A
// refused, failed or capped read leaves out every one. An all-namespaces read
// that came back narrowed says that it was narrowed, not where. A namespace it
// returned a row from is one the person may list it in: a narrowed read keeps
// only those. Any other namespace the rows can be in (those of a pod, a
// ReplicaSet or a Warning seen) is answered from what the person's earlier
// builds were told (probes: ReadableTTL, RefusedTTL), else asked about with a
// one-object read, ProbeWorkers at a time and ProbesPerBuild at most per build:
// one object is enough to tell. A refused read marks the namespace; a failed
// one, like a namespace past the bound, leaves it unknown for this build, so
// its rows are never whole. Each build resumes where the person's previous one stopped,
// in gapSources' order then the namespaces', so no question waits more than
// ceil(questions / ProbesPerBuild) builds. Nothing is asked when every read
// was whole.
//
// The five edit kinds' gaps say whether a row's changes are whole, which only
// the column draws: they are asked about in the column's aggregate alone,
// which the page at its default window shares. Any other asks only about the
// Services where a kept Ingress sends to some, whose workloads need them; a
// namespace not asked about is left out.
func (a *aggregate) findGaps(r *http.Request, h extension.Host, cluster, ns string, rsList []*replicaSet,
	probes *probeCache) error {
	a.gaps = map[string]gap{}
	var narrowed []schema.GroupVersionResource
	for _, s := range a.gapSources() {
		switch {
		case s.section.State != StateRead || s.cut, ns != "" && !s.section.Complete:
			// A read of one namespace that came back short was cut, not
			// narrowed: it left that namespace out.
			a.gaps[s.gvr.Resource] = gap{all: true}
		case ns == "" && !s.section.Complete:
			narrowed = append(narrowed, s.gvr)
		}
	}
	if len(narrowed) == 0 {
		return nil
	}
	seen := map[string]bool{}
	for i := range a.pods {
		seen[a.pods[i].namespace] = true
	}
	for _, rs := range rsList {
		seen[rs.namespace] = true
	}
	for _, g := range a.groups {
		if g.Namespace != "" {
			seen[g.Namespace] = true
		}
	}
	for n := range a.editNamespaces {
		seen[n] = true
	}
	names := make([]string, 0, len(seen))
	for n := range seen {
		names = append(names, n)
	}
	sort.Strings(names)

	// A request with no one to key on neither reads nor holds an answer.
	person, keyed := extension.Person(r)
	if !keyed {
		probes = nil
	}
	keyOf := func(gvr schema.GroupVersionResource, n string) probeKey {
		return probeKey{cluster: cluster, person: person, resource: gvr.Resource, namespace: n}
	}
	// asked is, for a source asked about in some namespaces only, those.
	asked := func(gvr schema.GroupVersionResource) map[string]bool {
		if a.forColumn() || !isEditKind(gvr) {
			return nil
		}
		if gvr != servicesGVR {
			return map[string]bool{}
		}
		return a.ingressNamespaces
	}
	type job struct {
		gvr schema.GroupVersionResource
		ns  string
		// order places the question in a stable order: the source's place
		// in gapSources, then the namespace.
		order string
	}
	place := map[string]int{}
	for i, s := range a.gapSources() {
		place[s.gvr.Resource] = i
	}
	// The questions no answer is held for, in order.
	var open []job
	for _, gvr := range narrowed {
		g := gap{ns: map[string]bool{}, asked: asked(gvr), unknown: map[string]bool{}}
		a.gaps[gvr.Resource] = g
		for _, n := range names {
			if (g.asked != nil && !g.asked[n]) || a.rowsIn[gvr.Resource][n] {
				continue
			}
			if readable, ok := probes.answer(keyOf(gvr, n)); ok {
				if !readable {
					g.ns[n] = true
				}
				continue
			}
			open = append(open, job{gvr: gvr, ns: n, order: fmt.Sprintf("%02d\x00%s", place[gvr.Resource], n)})
		}
	}
	// ProbesPerBuild of them, from where the person's previous build stopped
	// and round to the start, so every question is asked within
	// ceil(len(open)/ProbesPerBuild) builds, whatever its place; the rest are
	// unknown for this build.
	owner := probeOwner{cluster: cluster, person: person}
	start := 0
	if after := probes.cursor(owner); after != "" {
		start = sort.Search(len(open), func(i int) bool { return open[i].order > after })
		if start == len(open) {
			start = 0
		}
	}
	var jobs []job
	for i := range open {
		j := open[(start+i)%len(open)]
		if len(jobs) >= ProbesPerBuild {
			a.gaps[j.gvr.Resource].unknown[j.ns] = true
			continue
		}
		jobs = append(jobs, j)
	}
	if len(jobs) > 0 {
		probes.resume(owner, jobs[len(jobs)-1].order)
	}

	var (
		mu    sync.Mutex
		wg    sync.WaitGroup
		fatal error
		slots = make(chan struct{}, ProbeWorkers)
	)
	mark := func(j job) {
		mu.Lock()
		a.gaps[j.gvr.Resource].ns[j.ns] = true
		mu.Unlock()
	}
	for _, j := range jobs {
		slots <- struct{}{}
		wg.Add(1)
		safego.Go("events: a namespace's read", func() error {
			if r.Context().Err() != nil {
				return r.Context().Err()
			}
			_, err := h.List(r, cluster, extension.ListQuery{GVR: j.gvr, Namespace: j.ns, Limit: 1})
			return err
		}, func(err error) {
			defer func() { <-slots; wg.Done() }()
			// However long the probes take, the next build resumes after them.
			probes.touch(owner)
			switch {
			case err == nil:
				probes.hold(keyOf(j.gvr, j.ns), true)
			case ends(r, err):
				mu.Lock()
				if fatal == nil {
					fatal = err
				}
				mu.Unlock()
			case refusal(err):
				mark(j)
				if errors.Is(err, extension.ErrDenied) {
					// The person's grants: held, as the next build would only
					// meet them again.
					probes.hold(keyOf(j.gvr, j.ns), false)
				}
			default:
				// A probe that timed out or answered 500 says nothing about
				// the person's grants: the namespace is unknown for this
				// build, as one past the bound is, and its rows read partial,
				// never unreadable. Nothing lasting either: the probe is not
				// held, and the build only for UnsettledTTL (settled), so a
				// request after that rebuilds rather than being served this
				// gap for the cache's lifetime, and the namespace is asked again in its turn of the
				// rotation (at most ceil(questions / ProbesPerBuild) builds).
				mu.Lock()
				a.gaps[j.gvr.Resource].unknown[j.ns] = true
				a.transient = true
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if fatal == nil && r.Context().Err() != nil {
		fatal = r.Context().Err()
	}
	return fatal
}

// isEditKind is whether gvr is one of the five edit kinds.
func isEditKind(gvr schema.GroupVersionResource) bool {
	for _, k := range editKinds {
		if k.gvr == gvr {
			return true
		}
	}
	return false
}

// refusal is a read refused for the person rather than one that failed
// (extension.Host: ErrDenied or ErrUnreviewable, wrapped).
func refusal(err error) bool {
	return errors.Is(err, extension.ErrDenied) || errors.Is(err, extension.ErrUnreviewable)
}

// settled is whether an aggregate may be held for the cache's lifetime
// (extension.ReadCache.Keeping): not when a section's read failed, or a
// namespace's probe did, other than by a refusal. A timeout or a 5xx is
// likely gone at the next read, and holding the answer would show the gap it
// left for 45 s to everybody polling; a refusal is the person's grants, which
// the next read would only meet again. The request that read it is still
// answered with it.
func (a *aggregate) settled() bool {
	if a.transient {
		return false
	}
	s := a.sources
	for _, sec := range []Section{s.Events, s.ReplicaSets, s.ControllerRevisions, s.Pods, s.ConfigMaps, s.Nodes,
		s.HPAs, s.PDBs, s.NetworkPolicies, s.Ingresses, s.Services} {
		if sec.State == StateFailed {
			return false
		}
	}
	return true
}
