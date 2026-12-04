package argocd

import (
	"net/http"
	"net/url"

	"github.com/thonicdev/kubetower/extension"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// The Argo CD column of the console's lists. One read of the Applications, for
// the person, answers the whole list from their status.resources; nothing is
// read per row, and a row Argo CD does not manage has no answer (an empty
// cell). A Pod, a ReplicaSet or a Job is answered by its head (headCells).

// ColumnCell is one row's answer, in the core's ExtensionCell shape.
type ColumnCell struct {
	Text string `json:"text"`
	Tone string `json:"tone,omitempty"`
	Hint string `json:"hint,omitempty"`
	Href string `json:"href,omitempty"`
}

func (d Delivery) column(h extension.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cluster := r.PathValue("cluster")
		segment := r.URL.Query().Get("kind")
		if segment == "" {
			writeProblem(w, http.StatusBadRequest, CodeBadRequest, "The address names no kind.", nil)
			return
		}
		t, err := kindOf(r, h, cluster, segment)
		if kindProblem(w, segment, err) || unknownCluster(w, cluster, err) {
			return
		}
		if err != nil {
			writeProblem(w, http.StatusBadGateway, CodeKindUnresolved, "The cluster's kinds could not be read.", err)
			return
		}

		crd, ok := resolve(w, r, h, cluster, ApplicationKind, "Argo CD")
		if !ok {
			return
		}
		page, err := h.List(r, cluster, extension.ListQuery{GVR: crd.GVR()})
		if writeRefused(w, err, func(who string) string {
			return capital(who) + " may not list Argo CD's Applications."
		}) {
			return
		}
		if err != nil {
			writeProblem(w, http.StatusBadGateway, CodeListFailed, "The Applications could not be read.", err)
			return
		}

		managed := map[headKey]ColumnCell{}
		for i := range page.Items {
			app := applicationDetail(page.Items[i])
			for _, res := range app.Resources {
				key := headKey{group: res.Group, kind: res.Kind, namespace: res.Namespace, name: res.Name}
				cell := statusCell(res, app)
				// When two Applications name one object, the OutOfSync one wins.
				if prev, seen := managed[key]; !seen || prev.Tone != "warn" {
					managed[key] = cell
				}
			}
		}

		out := map[string]ColumnCell{}
		if heads, ok := headed[t.gvr.GroupResource()]; ok {
			cells, err := headCells(r, h, cluster, t, heads, managed)
			if writeRefused(w, err, func(who string) string {
				return capital(who) + " may not list " + segment + "."
			}) {
				return
			}
			if err != nil {
				writeProblem(w, http.StatusBadGateway, CodeListFailed, "The "+segment+" could not be read.", err)
				return
			}
			writeJSON(w, http.StatusOK, cells)
			return
		}
		for key, cell := range managed {
			if key.group != t.gvr.Group || key.kind != t.kind {
				continue
			}
			cell.Href = objectHref(cluster, segment, key.namespace, key.name) + "?tab=x.argocd.sync"
			out[key.row()] = cell
		}
		writeJSON(w, http.StatusOK, out)
	})
}

// objectHref is the object's page in the console.
func objectHref(cluster, segment, namespace, name string) string {
	path := "/c/" + url.PathEscape(cluster) + "/" + url.PathEscape(segment) + "/"
	if namespace != "" {
		path += url.PathEscape(namespace) + "/"
	}
	return path + url.PathEscape(name)
}

// statusCell is one resource's sync word as a cell: Synced, OutOfSync, prune,
// or managed when Argo CD gave no word.
func statusCell(res Resource, app ApplicationDetail) ColumnCell {
	cell := ColumnCell{Text: res.Status, Hint: "Application " + app.Namespace + "/" + app.Name}
	switch res.Status {
	case "Synced":
		cell.Tone = "ok"
	case "OutOfSync":
		cell.Tone = "warn"
	case "":
		cell.Text = "managed"
	}
	if res.RequiresPruning {
		cell.Text, cell.Tone = "prune", "warn"
		cell.Hint += ": no longer in git, Argo CD would delete it"
	}
	return cell
}

// headKey names an object as an Application's status.resources does.
type headKey struct{ group, kind, namespace, name string }

// row is the column's key for the object: `namespace/name`, or the name.
func (k headKey) row() string {
	if k.namespace == "" {
		return k.name
	}
	return k.namespace + "/" + k.name
}

// A Pod, a ReplicaSet and a Job are seldom in an Application's list: Argo CD
// lists what it applies, mostly their owners. Their cell is their head's - the
// Deployment, StatefulSet, DaemonSet, CronJob or Job at the top of their
// controller chain, or their own when an Application names them - read from at
// most three lists of metadata held in memory, never one read per row.
var (
	podsGVR        = schema.GroupVersionResource{Version: "v1", Resource: "pods"}
	replicaSetsGVR = schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "replicasets"}
	jobsGVR        = schema.GroupVersionResource{Group: "batch", Version: "v1", Resource: "jobs"}
)

// headed is, for each kind answered by its head, the owner lists to read.
var headed = map[schema.GroupResource][]schema.GroupVersionResource{
	podsGVR.GroupResource():        {replicaSetsGVR, jobsGVR},
	replicaSetsGVR.GroupResource(): nil,
	jobsGVR.GroupResource():        nil,
}

// headSegments is the console's address segment of each kind a head can be.
var headSegments = map[schema.GroupKind]string{
	{Group: "apps", Kind: "Deployment"}:  "deployments",
	{Group: "apps", Kind: "StatefulSet"}: "statefulsets",
	{Group: "apps", Kind: "DaemonSet"}:   "daemonsets",
	{Group: "apps", Kind: "ReplicaSet"}:  "replicasets",
	{Group: "batch", Kind: "CronJob"}:    "cronjobs",
	{Group: "batch", Kind: "Job"}:        "jobs",
	{Group: "", Kind: "Pod"}:             "pods",
}

// headCells answers each object of t by the first object of its controller
// chain, from the top, that an Application lists - the object itself last, so
// a Job or a Pod an Application names directly keeps its own cell, and a head
// above it still wins, unless an object of the chain below the head - the row
// itself or an owner - is to be pruned: Argo CD would delete it, which says
// more than its head's state. Only metadata is read
// (owner references), never the objects' bodies. An owner list that cannot be
// read, refused or failed, leaves blank the rows whose chain goes through it;
// only the kind's own list, refused, is the column's refusal.
func headCells(r *http.Request, h extension.Host, cluster string, t target, owners []schema.GroupVersionResource, managed map[headKey]ColumnCell) (map[string]ColumnCell, error) {
	out := map[string]ColumnCell{}
	if len(managed) == 0 {
		return out, nil
	}
	rows, err := h.List(r, cluster, extension.ListQuery{GVR: t.gvr, Columns: true})
	if err != nil {
		return nil, err
	}
	// Each owner read once: its controller, by kind, namespace and name.
	controllers := map[headKey]headKey{}
	unread := map[schema.GroupKind]bool{}
	for _, gvr := range owners {
		kind := map[string]string{"replicasets": "ReplicaSet", "jobs": "Job"}[gvr.Resource]
		page, err := h.List(r, cluster, extension.ListQuery{GVR: gvr, Columns: true})
		if err != nil {
			unread[schema.GroupKind{Group: gvr.Group, Kind: kind}] = true
			continue
		}
		for _, row := range page.Rows {
			if up, ok := controllerKey(row.Namespace, row.Owners); ok {
				controllers[headKey{group: gvr.Group, kind: kind, namespace: row.Namespace, name: row.Name}] = up
			}
		}
	}
	for _, row := range rows.Rows {
		self := headKey{group: t.gvr.Group, kind: t.kind, namespace: row.Namespace, name: row.Name}
		chain := []headKey{self}
		current, ok := controllerKey(row.Namespace, row.Owners)
		blind := false
		for hop := 0; ok && hop < 3; hop++ {
			chain = append(chain, current)
			if unread[schema.GroupKind{Group: current.group, Kind: current.kind}] {
				blind = true
				break
			}
			current, ok = controllers[current]
		}
		if blind {
			continue
		}
		// A prune anywhere below the head wins, the nearest first: Argo CD
		// would delete that object, which says more than its head's state.
		for j, link := range chain {
			if cell, found := managed[link]; found && cell.Text == "prune" {
				chain = chain[:j+1]
				break
			}
		}
		// From the top down: the head first, then what it owns, then the object.
		for j := len(chain) - 1; j >= 0; j-- {
			head := chain[j]
			cell, found := managed[head]
			if !found {
				continue
			}
			if j > 0 {
				application := cell.Hint
				cell.Text = "↑ " + head.kind + " · " + cell.Text
				cell.Hint = head.kind + " " + head.row() + " · " + application
			}
			if segment, known := headSegments[schema.GroupKind{Group: head.group, Kind: head.kind}]; known {
				cell.Href = objectHref(cluster, segment, head.namespace, head.name) + "?tab=x.argocd.sync"
			}
			out[self.row()] = cell
			break
		}
	}
	return out, nil
}

// controllerKey is the controlling owner among an object's references, as a
// headKey in the object's namespace.
func controllerKey(namespace string, refs []metav1.OwnerReference) (headKey, bool) {
	for _, ref := range refs {
		if ref.Controller == nil || !*ref.Controller {
			continue
		}
		gv, err := schema.ParseGroupVersion(ref.APIVersion)
		if err != nil {
			return headKey{}, false
		}
		return headKey{group: gv.Group, kind: ref.Kind, namespace: namespace, name: ref.Name}, true
	}
	return headKey{}, false
}
