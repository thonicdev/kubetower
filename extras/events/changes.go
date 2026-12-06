package events

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// correlationWindow is how long after a change an Event may first be seen and
// still be related to it.
const correlationWindow = 30 * time.Minute

// scaleSettle is how long after a ReplicaSet's creation a ScalingReplicaSet
// Event on it still reads as the rollout's own work (a rolling update scales
// the new one up and the old one down, step by step) rather than a scaling.
const scaleSettle = 10 * time.Minute

// MaxUnreferencedConfigs is the most ConfigMap edits no workload uses that the
// timeline keeps; they explain nothing and only the page's "all changes"
// filter shows them.
const MaxUnreferencedConfigs = 100

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

var scalingMessage = regexp.MustCompile(`^Scaled (up|down) replica set (\S+) from (\d+) to (\d+)`)

// parseScaling reads "Scaled up replica set web-5d8f from 3 to 6".
func parseScaling(ev event) (scalingEvent, bool) {
	m := scalingMessage.FindStringSubmatch(ev.message)
	if m == nil {
		return scalingEvent{}, false
	}
	from, _ := strconv.Atoi(m[3])
	to, _ := strconv.Atoi(m[4])
	return scalingEvent{namespace: ev.namespace, deployment: ev.name, rs: m[2], from: from, to: to, at: ev.last,
		message: clip(ev.message, 200)}, true
}

// step is one numbered revision of a workload's pod template: a Deployment's
// ReplicaSet, a StatefulSet's or DaemonSet's ControllerRevision.
type step struct {
	name    string
	number  int64
	created time.Time
	// current is when the revision became the current template, where that
	// is known and later than its creation: a ControllerRevision the
	// controller renumbered when its template came back. Zero otherwise.
	current time.Time
	images  []string
}

// at is when a rollout onto s happened: when it became current, or its
// creation.
func (s step) at() time.Time {
	if s.current.After(s.created) {
		return s.current
	}
	return s.created
}

// sortSteps orders one workload's revisions by number, then creation: the last
// is the current template.
func sortSteps(list []step) {
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].number != list[j].number {
			return list[i].number < list[j].number
		}
		return list[i].created.Before(list[j].created)
	})
}

// rollouts are one workload's rollouts and rollbacks, from its revisions in
// number order (sortSteps). Each is a rollout dated by when it became current
// (step.at: its creation, unless it was renumbered later), except a revision
// created before the one under it: an older template took the next number, a
// rollback. It keeps its creation date, so backAt dates it; a rollback with no
// known time is left off. back names the rolled-back-to revisions.
//
// A renumbered revision with no predecessor read (the one it replaced was
// pruned, or the workload rolled forward again onto a template it had left)
// cannot be told from a rollout, and is one, dated at the renumbering rather
// than at a creation that may be days old.
func rollouts(kind, ns, owner string, list []step, cutoff time.Time, backAt func(step) time.Time) (out []Change, back []string) {
	for i, s := range list {
		var prev *step
		if i > 0 {
			prev = &list[i-1]
		}
		if prev != nil && s.created.Before(prev.created) {
			back = append(back, s.name)
			if at := backAt(s); !at.IsZero() && !at.Before(cutoff) {
				out = append(out, Change{ID: workloadChangeID(ChangeRollback, ns, kind, owner, s.number),
					Kind: ChangeRollback, ObjectKind: kind, Namespace: ns, Name: owner, Time: at,
					Revision: s.number, ImagesBefore: prev.images, ImagesAfter: s.images})
			}
			continue
		}
		if s.at().Before(cutoff) {
			continue
		}
		c := Change{ID: workloadChangeID(ChangeRollout, ns, kind, owner, s.number), Kind: ChangeRollout,
			ObjectKind: kind, Namespace: ns, Name: owner, Time: s.at(), Revision: s.number, ImagesAfter: s.images}
		if prev != nil {
			c.ImagesBefore = prev.images
		}
		out = append(out, c)
	}
	return out, back
}

// workloadKey is how the changes index a workload: "<namespace>/<kind>/<name>".
func workloadKey(ns, kind, name string) string { return ns + "/" + kind + "/" + name }

// deriveChanges is every change the aggregate knows of, newest first, from the
// ReplicaSets and ControllerRevisions (rollouts and rollbacks), the Events
// kept while ingesting (scaling, rescale, NotReady), the ConfigMaps, the
// nodes and the edits of the five kinds (objects.go).
func (a *aggregate) deriveChanges(b *builder, rsList []*replicaSet, revs []*controllerRevision, configs []configChange, nodes []nodeAdded) {
	cutoff := b.since.Add(-correlationWindow)
	byDeploy := map[string][]*replicaSet{}
	for _, rs := range rsList {
		if rs.deploy != "" {
			byDeploy[rs.namespace+"/"+rs.deploy] = append(byDeploy[rs.namespace+"/"+rs.deploy], rs)
		}
	}
	a.workloadConfigs = map[string]map[string]bool{}
	rolledBack := map[string]bool{}
	current := map[string]*replicaSet{}
	var out []Change

	keys := make([]string, 0, len(byDeploy))
	for k := range byDeploy {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		list := byDeploy[key]
		steps := make([]step, len(list))
		for i, rs := range list {
			steps[i] = step{name: rs.name, number: rs.revision, created: rs.created, images: rs.images}
		}
		sortSteps(steps)
		ns, deploy := list[0].namespace, list[0].deploy
		cur := a.rsByKey[ns+"/"+steps[len(steps)-1].name]
		current[key] = cur
		a.setConfigs(workloadKey(ns, "Deployment", deploy), cur.configs)
		changes, back := rollouts("Deployment", ns, deploy, steps, cutoff, func(s step) time.Time {
			// The time is the Event that scaled the old ReplicaSet back up.
			var at time.Time
			for _, sc := range b.scaling {
				if sc.namespace == ns && sc.rs == s.name && sc.to > sc.from && sc.at.After(at) {
					at = sc.at
				}
			}
			return at
		})
		out = append(out, changes...)
		for _, name := range back {
			rolledBack[ns+"/"+name] = true
		}
	}

	// A StatefulSet's or DaemonSet's revisions: the same walk. A rollback, and
	// a rollout onto a renumbered revision, is dated by the controller's last
	// write of the revision, which gave it the next number.
	byOwner := map[string][]*controllerRevision{}
	for _, cr := range revs {
		if cr.kind != "" {
			k := workloadKey(cr.namespace, cr.kind, cr.owner)
			byOwner[k] = append(byOwner[k], cr)
		}
	}
	for k, list := range byOwner {
		byOwner[k] = latestOwner(list)
		forgetAdoptions(byOwner[k])
	}
	keys = keys[:0]
	a.revisionOwners = map[string]bool{}
	for k := range byOwner {
		a.revisionOwners[k] = true
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		list := byOwner[key]
		byName := make(map[string]*controllerRevision, len(list))
		steps := make([]step, len(list))
		for i, cr := range list {
			byName[cr.name] = cr
			steps[i] = step{name: cr.name, number: cr.revision, created: cr.created, current: cr.renumbered, images: cr.images}
		}
		sortSteps(steps)
		first := list[0]
		a.setConfigs(key, byName[steps[len(steps)-1].name].configs)
		changes, _ := rollouts(first.kind, first.namespace, first.owner, steps, cutoff, func(s step) time.Time {
			if at := byName[s.name].renumbered; at.After(s.created) {
				return at
			}
			return time.Time{}
		})
		out = append(out, changes...)
	}

	// Scaling: only on the Deployment's current ReplicaSet and only once the
	// rollout that made it has had time to settle.
	for _, s := range b.scaling {
		rs := a.rsByKey[s.namespace+"/"+s.rs]
		if rs == nil || rs.deploy != s.deployment || rolledBack[rs.namespace+"/"+rs.name] ||
			current[rs.namespace+"/"+rs.deploy] != rs || s.at.Before(rs.created.Add(scaleSettle)) || s.at.Before(cutoff) {
			continue
		}
		out = append(out, Change{ID: changeID(ChangeScaling, s.namespace, s.deployment, s.at.Unix()), Kind: ChangeScaling,
			ObjectKind: "Deployment", Namespace: s.namespace, Name: s.deployment, Time: s.at, Detail: s.message})
	}
	for _, c := range b.rescales {
		if !c.Time.Before(cutoff) {
			out = append(out, c)
		}
	}
	out = append(out, b.notReady...)
	for _, n := range nodes {
		out = append(out, Change{ID: changeID(ChangeNodeAdded, "", n.name, n.at.Unix()), Kind: ChangeNodeAdded,
			ObjectKind: "Node", Name: n.name, Time: n.at})
	}

	used := map[string]bool{}
	for key, set := range a.workloadConfigs {
		ns, _, _ := strings.Cut(key, "/")
		for c := range set {
			used[ns+"/"+c] = true
		}
	}
	for _, c := range configs {
		out = append(out, Change{ID: changeID(ChangeConfig, c.namespace, c.name, c.at.Unix()), Kind: ChangeConfig,
			ObjectKind: "ConfigMap", Namespace: c.namespace, Name: c.name, Time: c.at, Manager: c.manager,
			Referenced: used[c.namespace+"/"+c.name]})
	}
	out = append(out, a.editChanges(b.edits)...)

	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].Time.Equal(out[j].Time) {
			return out[i].Time.After(out[j].Time)
		}
		return out[i].ID < out[j].ID
	})
	seen := map[string]bool{}
	unreferenced, unconcerned := 0, 0
	for _, c := range out {
		if seen[c.ID] {
			continue
		}
		seen[c.ID] = true
		if c.Kind == ChangeConfig && !c.Referenced {
			if unreferenced++; unreferenced > MaxUnreferencedConfigs {
				a.truncated = true
				continue
			}
		}
		if c.Kind == ChangeEdit && !c.Referenced {
			if unconcerned++; unconcerned > MaxUnconcernedEdits {
				a.truncated = true
				continue
			}
		}
		if len(a.changes) >= MaxChanges {
			a.truncated = true
			break
		}
		a.changes = append(a.changes, c)
	}
	a.followTruncation(out)
}

// followTruncation keeps targetsCut to the edits changes still carries, and
// files every edit of out the caps dropped in droppedEdits with each workload
// it concerns: a workload the dropped edit named would otherwise lose it
// without reading partial, and one it did not name would read partial for a
// change no longer in the answer. A workload with a kept change newer than
// the dropped edit misses nothing (targetsLeftOut).
func (a *aggregate) followTruncation(out []Change) {
	if !a.truncated || len(a.editTargets) == 0 {
		return
	}
	kept := make(map[string]bool, len(a.changes))
	for i := range a.changes {
		kept[a.changes[i].ID] = true
	}
	for ns, ids := range a.targetsCut {
		left := ids[:0]
		for _, id := range ids {
			if kept[id] {
				left = append(left, id)
			}
		}
		a.targetsCut[ns] = left
	}
	a.droppedEdits = map[string][]editReach{}
	for i := range out {
		c := &out[i]
		if c.Kind != ChangeEdit || kept[c.ID] {
			continue
		}
		r, cut := a.cutReach[c.ID]
		if cut {
			delete(a.cutReach, c.ID)
		} else {
			named := a.editTargets[c.ID]
			if len(named) == 0 {
				continue
			}
			r = editReach{at: c.Time, all: make(map[string]bool, len(named))}
			for _, t := range named {
				r.all[t] = true
			}
		}
		a.droppedEdits[c.Namespace] = append(a.droppedEdits[c.Namespace], r)
	}
}

// latestOwner keeps, of one name's revisions, those of the owner UID whose
// newest revision is the latest. A StatefulSet deleted and recreated under its
// name leaves the old one's revisions until garbage collection takes them;
// walked with the new one's, they would number and date its rollouts against
// a template it never ran. The newest is the live one: the old owner writes
// nothing more.
func latestOwner(list []*controllerRevision) []*controllerRevision {
	newest := map[string]time.Time{}
	for _, cr := range list {
		at := cr.created
		if cr.renumbered.After(at) {
			at = cr.renumbered
		}
		if at.After(newest[cr.ownerUID]) {
			newest[cr.ownerUID] = at
		}
	}
	if len(newest) < 2 {
		return list
	}
	keep, best := "", time.Time{}
	for uid, at := range newest {
		if at.After(best) || (at.Equal(best) && uid > keep) {
			keep, best = uid, at
		}
	}
	out := list[:0:0]
	for _, cr := range list {
		if cr.ownerUID == keep {
			out = append(out, cr)
		}
	}
	return out
}

// adoptionSpread is how close two revisions' last writes must be to read as
// one adoption: the controller patches them one after another, within a
// second or two, where two renumberings are a rollout apart.
const adoptionSpread = 5 * time.Second

// forgetAdoptions drops the write time of the revisions one owner wrote
// together, so they are dated at their creation again. A StatefulSet deleted
// with --cascade=orphan and recreated adopts every revision it finds by
// rewriting its owner reference, which moves the time of the very entry a
// renumbering moves (the controller's, which owns the number); the controller
// renumbers one revision per rollout. A single revision adopted alone (a
// history limit of 0 or 1) cannot be told from a renumbering and stays dated
// at that write.
func forgetAdoptions(list []*controllerRevision) {
	var together []*controllerRevision
	for i, a := range list {
		if !a.renumbered.After(a.created) {
			continue
		}
		for j, b := range list {
			if i == j || !b.renumbered.After(b.created) {
				continue
			}
			if d := a.renumbered.Sub(b.renumbered); d < adoptionSpread && d > -adoptionSpread {
				together = append(together, a)
				break
			}
		}
	}
	for _, cr := range together {
		cr.renumbered = time.Time{}
	}
}

// rsWorkload is the workload a ReplicaSet belongs to: its Deployment, or
// itself when it has none (or is not known).
func (a *aggregate) rsWorkload(ns, rs string) (kind, name string) {
	if r := a.rsByKey[ns+"/"+rs]; r != nil && r.deploy != "" {
		return "Deployment", r.deploy
	}
	return "ReplicaSet", rs
}

// podOwner is a pod's ReplicaSet and workload, from the pod when it is still
// there. A pod that is gone (its Events outlive it) is placed by its name:
// `<replicaset>-<suffix>`, or a StatefulSet's or DaemonSet's whose revisions
// were read.
func (a *aggregate) podOwner(ns, name string) (rs, wk, wn, node string) {
	if p := a.podByKey[ns+"/"+name]; p != nil {
		switch {
		case p.rs != "":
			wk, wn = a.rsWorkload(ns, p.rs)
			return p.rs, wk, wn, p.node
		case p.workloadKind != "":
			return "", p.workloadKind, p.workloadNm, p.node
		}
		return "", "Pod", name, p.node
	}
	if i := strings.LastIndexByte(name, '-'); i > 0 {
		if _, ok := a.rsByKey[ns+"/"+name[:i]]; ok {
			wk, wn = a.rsWorkload(ns, name[:i])
			return name[:i], wk, wn, ""
		}
		if kind := a.revisionOwnerOf(ns, name[:i], name[i+1:]); kind != "" {
			return "", kind, name[:i], ""
		}
	}
	return "", "Pod", name, ""
}

// revisionOwnerOf is the StatefulSet or DaemonSet named owner whose gone pod
// had this name suffix, or empty. A StatefulSet names its pods
// `<name>-<ordinal>`, a DaemonSet `<name>-<random suffix>`: an ordinal is a
// StatefulSet's when one of that name was read, and anything else a
// DaemonSet's.
//
// **One case goes the wrong way**: with a StatefulSet and a DaemonSet of one
// name in one namespace, a gone DaemonSet pod whose random suffix happens to
// be all digits (`agent-24567`) is placed on the StatefulSet. It is misplaced,
// never dropped, and rare: the suffix is five characters of an alphabet of 27,
// 7 of them digits, so about (7/27)^5, some 0.1 % of such pods. A pod still
// there is placed by its owner reference, never by its name.
func (a *aggregate) revisionOwnerOf(ns, owner, suffix string) string {
	if ordinal(suffix) && a.revisionOwners[workloadKey(ns, "StatefulSet", owner)] {
		return "StatefulSet"
	}
	if a.revisionOwners[workloadKey(ns, "DaemonSet", owner)] {
		return "DaemonSet"
	}
	return ""
}

// ordinal is a StatefulSet pod's ordinal: decimal digits, no leading zero.
func ordinal(s string) bool {
	if s == "" || (len(s) > 1 && s[0] == '0') {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// resolve fills a group's workload and node.
func (a *aggregate) resolve(g *group) {
	switch g.Kind {
	case "Pod":
		g.rs, g.WorkloadKind, g.WorkloadName, g.Node = a.podOwner(g.Namespace, g.Name)
	case "ReplicaSet":
		g.rs = g.Name
		g.WorkloadKind, g.WorkloadName = a.rsWorkload(g.Namespace, g.Name)
	case "Node":
		g.WorkloadKind, g.WorkloadName, g.Node = "Node", g.Name, g.Name
	default:
		g.WorkloadKind, g.WorkloadName = g.Kind, g.Name
	}
}

// correlate relates each group to the most recent change that precedes it:
// the same workload, a ConfigMap the workload references, an edit that
// concerns the workload, or the node carrying its pods - and the group's first seen no later than thirty minutes after the
// change. It is a correlation in time.
func (a *aggregate) correlate() {
	byWorkload := map[string][]*Change{}
	byConfig := map[string][]*Change{}
	byNode := map[string][]*Change{}
	for i := range a.changes {
		c := &a.changes[i]
		switch c.Kind {
		case ChangeConfig:
			byConfig[c.Namespace+"/"+c.Name] = append(byConfig[c.Namespace+"/"+c.Name], c)
		case ChangeNodeAdded, ChangeNodeNotRead:
			byNode[c.Name] = append(byNode[c.Name], c)
		case ChangeEdit:
			// The object itself (its own Events), and every workload it concerns.
			k := workloadKey(c.Namespace, c.ObjectKind, c.Name)
			byWorkload[k] = append(byWorkload[k], c)
			for _, t := range a.editTargets[c.ID] {
				byWorkload[t] = append(byWorkload[t], c)
			}
		default:
			k := workloadKey(c.Namespace, c.ObjectKind, c.Name)
			byWorkload[k] = append(byWorkload[k], c)
		}
	}
	for _, g := range a.groups {
		var best *Change
		consider := func(list []*Change) {
			for _, c := range list {
				if c.Time.After(g.FirstSeen) || g.FirstSeen.Sub(c.Time) > correlationWindow {
					continue
				}
				if best == nil || c.Time.After(best.Time) {
					best = c
				}
			}
		}
		consider(byWorkload[workloadKey(g.Namespace, g.WorkloadKind, g.WorkloadName)])
		for cm := range a.workloadConfigs[workloadKey(g.Namespace, g.WorkloadKind, g.WorkloadName)] {
			consider(byConfig[g.Namespace+"/"+cm])
		}
		if g.Node != "" {
			consider(byNode[g.Node])
		}
		if best != nil {
			g.Since = best.ID
		}
	}
}
