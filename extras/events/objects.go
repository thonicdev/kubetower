package events

import (
	"net/http"
	"sort"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/thonicdev/kubetower/extension"
)

// This file reads the edits of five kinds that decide how a workload's pods
// are scaled, disrupted, reached or filtered: HorizontalPodAutoscalers,
// PodDisruptionBudgets, NetworkPolicies, Ingresses and Services. Each one's
// latest write is read from managedFields, as a ConfigMap's is; a write to
// the status alone (the autoscaler's, the disruption controller's, a load
// balancer's) is not an edit and is skipped. What the edit concerns is the
// workload it names (an autoscaler's scale target) or the workloads whose live
// pods its selector matches (a budget's, a policy's, a Service's, and an
// Ingress's through its backend Services).

var (
	hpaGVR      = schema.GroupVersionResource{Group: "autoscaling", Version: "v2", Resource: "horizontalpodautoscalers"}
	pdbGVR      = schema.GroupVersionResource{Group: "policy", Version: "v1", Resource: "poddisruptionbudgets"}
	netpolGVR   = schema.GroupVersionResource{Group: "networking.k8s.io", Version: "v1", Resource: "networkpolicies"}
	ingressGVR  = schema.GroupVersionResource{Group: "networking.k8s.io", Version: "v1", Resource: "ingresses"}
	servicesGVR = schema.GroupVersionResource{Version: "v1", Resource: "services"}
)

// MaxEdits is the most edits of the five kinds kept, newest first, before the
// pods are matched against them.
const MaxEdits = 500

// MaxUnconcernedEdits is the most edits that concern no workload the
// timeline keeps; like an unreferenced ConfigMap, they explain nothing.
const MaxUnconcernedEdits = 100

// MaxEditProbes is the most namespaces asked apart, per read, when an
// all-namespaces read of the pods or the Services was narrowed (editGaps).
const MaxEditProbes = 50

// MaxTargets is the most workloads a change names in the answer; TargetCount
// says how many there are.
const MaxTargets = 20

// edit is the latest write to one object of the five kinds.
type edit struct {
	kind, namespace, name, manager string
	at                             time.Time
	// target is an autoscaler's scale target, "<kind>/<name>".
	target string
	// sel is a budget's, a policy's or a Service's pod selector; nil selects
	// nothing (a Service without one, a budget whose selector is null).
	sel labels.Selector
	// backends are an Ingress's Services.
	backends []string
}

// latestWrite is the time of an object's latest managedFields entry that
// wrote more than its status, and the manager behind it.
func latestWrite(u *unstructured.Unstructured) (at time.Time, manager string) {
	fields, _ := sub(u.Object, "metadata")["managedFields"].([]any)
	for _, f := range fields {
		fm, _ := f.(map[string]any)
		if statusOnly(fm) {
			continue
		}
		if t := ts(str(fm, "time")); t.After(at) {
			at, manager = t, str(fm, "manager")
		}
	}
	return at, manager
}

// statusOnly is a managedFields entry for the status subresource, or, from an
// API server that does not name the subresource, one whose fields are the
// status and nothing else.
func statusOnly(fm map[string]any) bool {
	if str(fm, "subresource") == "status" {
		return true
	}
	v := sub(fm, "fieldsV1")
	if len(v) != 1 {
		return false
	}
	_, ok := v["f:status"]
	return ok
}

// selectorOf reads a metav1.LabelSelector out of its map. A null one selects
// nothing, an empty one everything (a PodDisruptionBudget's and a
// NetworkPolicy's rules); one that does not parse selects nothing.
func selectorOf(m map[string]any, present bool) labels.Selector {
	if !present {
		return nil
	}
	ls := &metav1.LabelSelector{}
	if ml, ok := m["matchLabels"].(map[string]any); ok {
		ls.MatchLabels = map[string]string{}
		for k, v := range ml {
			s, _ := v.(string)
			ls.MatchLabels[k] = s
		}
	}
	if exprs, ok := m["matchExpressions"].([]any); ok {
		for _, e := range exprs {
			em, _ := e.(map[string]any)
			req := metav1.LabelSelectorRequirement{Key: str(em, "key"), Operator: metav1.LabelSelectorOperator(str(em, "operator"))}
			if vals, ok := em["values"].([]any); ok {
				for _, v := range vals {
					s, _ := v.(string)
					req.Values = append(req.Values, s)
				}
			}
			ls.MatchExpressions = append(ls.MatchExpressions, req)
		}
	}
	sel, err := metav1.LabelSelectorAsSelector(ls)
	if err != nil {
		return nil
	}
	return sel
}

// readEdit reads one object of the five kinds: its latest write and what it
// concerns. Nothing else of it is kept.
func readEdit(kind string, u *unstructured.Unstructured) edit {
	e := edit{kind: kind, namespace: u.GetNamespace(), name: u.GetName()}
	e.at, e.manager = latestWrite(u)
	spec := sub(u.Object, "spec")
	switch kind {
	case "HorizontalPodAutoscaler":
		ref := sub(spec, "scaleTargetRef")
		if k, n := str(ref, "kind"), str(ref, "name"); k != "" && n != "" {
			e.target = k + "/" + n
		}
	case "PodDisruptionBudget":
		m, ok := spec["selector"].(map[string]any)
		e.sel = selectorOf(m, ok)
	case "NetworkPolicy":
		m, ok := spec["podSelector"].(map[string]any)
		e.sel = selectorOf(m, ok)
	case "Service":
		if m, ok := spec["selector"].(map[string]any); ok && len(m) > 0 {
			set := labels.Set{}
			for k, v := range m {
				s, _ := v.(string)
				set[k] = s
			}
			e.sel = labels.SelectorFromSet(set)
		}
	case "Ingress":
		seen := map[string]bool{}
		add := func(backend map[string]any) {
			if n := str(sub(backend, "service"), "name"); n != "" && !seen[n] {
				seen[n] = true
				e.backends = append(e.backends, n)
			}
		}
		add(sub(spec, "defaultBackend"))
		rules, _ := spec["rules"].([]any)
		for _, r := range rules {
			rm, _ := r.(map[string]any)
			paths, _ := sub(rm, "http")["paths"].([]any)
			for _, p := range paths {
				pm, _ := p.(map[string]any)
				add(sub(pm, "backend"))
			}
		}
		sort.Strings(e.backends)
	}
	return e
}

// holder is a selector whose matching pods are wanted: a recent edit's own,
// or a Service an Ingress edited in the window sends to.
type holder struct {
	sel labels.Selector
	// owners are the matching pods' owners: "rs:<replicaset>" or
	// "<kind>/<name>", resolved to workloads once the ReplicaSets are known.
	owners map[string]bool
}

// editReads is what the five reads hand to the pods' walk and to the changes.
type editReads struct {
	edits []*edit
	// holders is, by namespace, the selectors to match pods against, by
	// "<kind>/<name>".
	holders map[string]map[string]*holder
	// gapAll and gaps say, per read the workloads come from ("pods",
	// "services"), that it left out every namespace or these ones.
	gapAll map[string]bool
	gaps   map[string]map[string]bool
}

// gap is whether the read named left the namespace out.
func (o *editReads) gap(resource, ns string) bool {
	return o.gapAll[resource] || o.gaps[resource][ns]
}

// editGaps finds where the pods' and the Services' reads left out a namespace
// an edit's workloads are looked for in. A read refused, failed, or cut short
// in one namespace leaves out all of them. An all-namespaces read narrowed
// to the namespaces the person may list is asked again in each namespace of
// an edit, for one object: refused there, that namespace is left out.
func (a *aggregate) editGaps(r *http.Request, h extension.Host, cluster, ns string, o *editReads) error {
	if o == nil {
		return nil
	}
	o.gapAll, o.gaps = map[string]bool{}, map[string]map[string]bool{}
	need := map[string]map[string]bool{"pods": {}, "services": {}}
	for _, e := range o.edits {
		switch {
		case e.kind == "Ingress" && len(e.backends) > 0:
			need["pods"][e.namespace], need["services"][e.namespace] = true, true
		case e.sel != nil:
			need["pods"][e.namespace] = true
		}
	}
	for _, s := range []struct {
		resource string
		gvr      schema.GroupVersionResource
		section  Section
	}{{"pods", podsGVR, a.sources.Pods}, {"services", servicesGVR, a.sources.Services}} {
		if whole(s.section) || len(need[s.resource]) == 0 {
			continue
		}
		if s.section.State != StateRead || ns != "" {
			o.gapAll[s.resource] = true
			continue
		}
		names := make([]string, 0, len(need[s.resource]))
		for n := range need[s.resource] {
			names = append(names, n)
		}
		sort.Strings(names)
		o.gaps[s.resource] = map[string]bool{}
		for i, n := range names {
			if i >= MaxEditProbes {
				o.gaps[s.resource][n] = true
				continue
			}
			_, err := h.List(r, cluster, extension.ListQuery{GVR: s.gvr, Namespace: n, Limit: 1})
			if err != nil && ends(r, err) {
				return err
			}
			if err != nil {
				o.gaps[s.resource][n] = true
			}
		}
	}
	return nil
}

func (o *editReads) hold(ns, key string, sel labels.Selector) {
	if sel == nil {
		return
	}
	if o.holders[ns] == nil {
		o.holders[ns] = map[string]*holder{}
	}
	if o.holders[ns][key] == nil {
		o.holders[ns][key] = &holder{sel: sel, owners: map[string]bool{}}
	}
}

// seePod files a pod's owner under every selector of its namespace that
// matches its labels.
func (o *editReads) seePod(u *unstructured.Unstructured, p *podInfo) {
	if o == nil {
		return
	}
	hs := o.holders[p.namespace]
	if len(hs) == 0 {
		return
	}
	set := labels.Set(u.GetLabels())
	owner := "Pod/" + p.name
	switch {
	case p.rs != "":
		owner = "rs:" + p.rs
	case p.workloadKind != "":
		owner = p.workloadKind + "/" + p.workloadNm
	}
	for _, h := range hs {
		if h.sel.Matches(set) {
			h.owners[owner] = true
		}
	}
}

// editKinds are the five reads, in the order they are made: Ingresses before
// Services, whose selectors an Ingress edited in the window needs.
var editKinds = []struct {
	kind string
	gvr  schema.GroupVersionResource
}{
	{"HorizontalPodAutoscaler", hpaGVR},
	{"PodDisruptionBudget", pdbGVR},
	{"NetworkPolicy", netpolGVR},
	{"Ingress", ingressGVR},
	{"Service", servicesGVR},
}

// readEdits lists the five kinds, walked page by page, and keeps the edits of
// the window and the selectors the pods are matched against. A refused list
// marks its source and is no edit, never an empty one.
func (a *aggregate) readEdits(r *http.Request, h extension.Host, cluster, ns string, since time.Time) (*editReads, error) {
	cutoff := since.Add(-correlationWindow)
	o := &editReads{holders: map[string]map[string]*holder{}}
	// wanted is the Services an Ingress of the window sends to.
	wanted := map[string]bool{}
	for _, k := range editKinds {
		var kept []*edit
		page, err := h.List(r, cluster, extension.ListQuery{GVR: k.gvr, Namespace: ns,
			Each: func(u unstructured.Unstructured) error {
				e := readEdit(k.kind, &u)
				recent := !e.at.Before(cutoff)
				if recent {
					kept = append(kept, &e)
				}
				if k.kind == "Service" && (recent || wanted[e.namespace+"/"+e.name]) {
					o.hold(e.namespace, "Service/"+e.name, e.sel)
				}
				return nil
			}})
		if err != nil && ends(r, err) {
			return nil, err
		}
		a.sources.setEdits(k.kind, sectionOf(page.Complete, page.Note, err))
		for _, e := range kept {
			switch {
			case e.kind == "Ingress":
				for _, b := range e.backends {
					wanted[e.namespace+"/"+b] = true
				}
			case e.kind != "Service":
				o.hold(e.namespace, e.kind+"/"+e.name, e.sel)
			}
		}
		o.edits = append(o.edits, kept...)
	}
	if len(o.edits) > MaxEdits {
		sort.SliceStable(o.edits, func(i, j int) bool { return o.edits[i].at.After(o.edits[j].at) })
		o.edits = o.edits[:MaxEdits]
		a.truncated = true
	}
	return o, nil
}

// setEdits files one of the five reads under its source.
func (s *Sources) setEdits(kind string, sec Section) {
	switch kind {
	case "HorizontalPodAutoscaler":
		s.HPAs = sec
	case "PodDisruptionBudget":
		s.PDBs = sec
	case "NetworkPolicy":
		s.NetworkPolicies = sec
	case "Ingress":
		s.Ingresses = sec
	case "Service":
		s.Services = sec
	}
}

func whole(s Section) bool { return s.State == StateRead && s.Complete }

// editChanges is the edits as changes, each with the workloads it concerns;
// the full list of those is kept in editTargets for the correlation.
func (a *aggregate) editChanges(o *editReads) []Change {
	if o == nil {
		return nil
	}
	a.editTargets = map[string][]string{}
	var out []Change
	for _, e := range o.edits {
		id := changeID(ChangeEdit, e.namespace, e.kind+"/"+e.name, e.at.Unix())
		set := map[string]bool{}
		partial := false
		fromHolder := func(key string) {
			h := o.holders[e.namespace][key]
			if h == nil {
				return
			}
			for owner := range h.owners {
				if rs, ok := strings.CutPrefix(owner, "rs:"); ok {
					k, n := a.rsWorkload(e.namespace, rs)
					set[k+"/"+n] = true
				} else {
					set[owner] = true
				}
			}
		}
		switch e.kind {
		case "HorizontalPodAutoscaler":
			if e.target != "" {
				set[e.target] = true
			}
		case "Ingress":
			for _, b := range e.backends {
				fromHolder("Service/" + b)
			}
			partial = len(e.backends) > 0 && (o.gap("pods", e.namespace) || o.gap("services", e.namespace))
		default:
			fromHolder(e.kind + "/" + e.name)
			partial = e.sel != nil && o.gap("pods", e.namespace)
		}
		targets := make([]string, 0, len(set))
		for t := range set {
			targets = append(targets, t)
		}
		sort.Strings(targets)
		keys := make([]string, len(targets))
		for i, t := range targets {
			keys[i] = e.namespace + "/" + t
		}
		a.editTargets[id] = keys
		c := Change{ID: id, Kind: ChangeEdit, ObjectKind: e.kind, Namespace: e.namespace, Name: e.name, Time: e.at,
			Manager: e.manager, TargetCount: len(targets), TargetsPartial: partial,
			Referenced: len(targets) > 0 || partial}
		if len(targets) > MaxTargets {
			targets = targets[:MaxTargets]
		}
		if len(targets) > 0 {
			c.Targets = targets
		}
		out = append(out, c)
	}
	return out
}

// concerns is whether an edit concerns the workload: it is that object, or
// one of the workloads it names or selects.
func (a *aggregate) concerns(c *Change, ns, kind, name string) bool {
	if c.ObjectKind == kind && c.Name == name {
		return true
	}
	key := workloadKey(ns, kind, name)
	for _, t := range a.editTargets[c.ID] {
		if t == key {
			return true
		}
	}
	return false
}
