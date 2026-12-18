// Package apps groups a cluster's resources into applications.
//
// An application is what a person deployed as one thing: a Helm release, an
// Argo CD application, a set of workloads labelled as parts of one system. The
// cluster keeps no such object, so it is read off the labels and annotations
// the tools that deploy leave on what they create, in this order, highest
// first:
//
//  1. part-of: the label app.kubernetes.io/part-of.
//  2. instance: the label app.kubernetes.io/instance.
//  3. helm: the annotation meta.helm.sh/release-name, in the release's
//     namespace (meta.helm.sh/release-namespace).
//  4. argo: the label argocd.argoproj.io/instance, or the annotation
//     argocd.argoproj.io/tracking-id.
//  5. namespace: a workload nothing above claims belongs to its namespace.
//
// The first source an object carries is the one that places it, and names the
// application's Origin. A workload's own labels and annotations are read
// first; its pod template's labels only when it carries none of these keys.
// Two exceptions, both about one thing being read twice:
//
//   - Helm writes app.kubernetes.io/instance with the release's name on what
//     most charts create, so a release would otherwise read as an instance and
//     the objects a chart leaves unlabelled as a second application. An
//     instance is that release when the object names the release itself, or
//     when its name and namespace are those of a Helm release on the cluster:
//     one application, origin helm, in the release namespace.
//   - Services, ingresses, PersistentVolumeClaims and Secrets serve workloads:
//     beyond their own claim, they attach to the applications of the
//     workloads they serve (a Service by its pod selector, an Ingress through
//     its backends' Services, a claim or a Secret by the pod templates that
//     reference it). On the page of one application (Options.Detail), so do
//     an HTTPRoute through its backends' Services, a NetworkPolicy by its pod
//     selector and a Certificate through the Secret it writes. One that serves two applications is a member of both,
//     marked Shared, since stopping either touches what the other uses.
//
// Grouping is by workload: a supporting object that nothing claims and no
// workload uses is in no application; a namespace's leftovers would otherwise
// fill every namespace application with its service account tokens.
//
// A pod whose controller is none of the kinds read (a bare Job, a database
// operator's cluster, a rollout's ReplicaSet) is grouped as that controller
// (a Deployment's ReplicaSet as the Deployment),
// by the pod's own claim or else its namespace, so its application is not
// lost.
//
// Every name is within one namespace, a Helm release's within its release
// namespace: two tenants whose charts both say part-of=redis are two
// applications, since what is done to one application (Stop) must never
// reach the other's.
package apps

import (
	"sort"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/thonicdev/kubetower/internal/access"
)

// Origin is the source an application was read from.
type Origin string

// The five sources, highest first (Ranked).
const (
	PartOf    Origin = "part-of"
	Instance  Origin = "instance"
	Helm      Origin = "helm"
	Argo      Origin = "argo"
	Namespace Origin = "namespace"
)

// Ranked is the sources in the order they are tried.
var Ranked = []Origin{PartOf, Instance, Helm, Argo, Namespace}

func (o Origin) rank() int {
	for i, r := range Ranked {
		if r == o {
			return i
		}
	}
	return len(Ranked)
}

// The keys the sources are read from.
const (
	LabelPartOf         = "app.kubernetes.io/part-of"
	LabelInstance       = "app.kubernetes.io/instance"
	AnnotationRelease   = "meta.helm.sh/release-name"
	AnnotationReleaseNS = "meta.helm.sh/release-namespace"
	LabelArgo           = "argocd.argoproj.io/instance"
	AnnotationTracking  = "argocd.argoproj.io/tracking-id"
)

// Key names one application.
type Key struct {
	Origin Origin `json:"origin"`
	Name   string `json:"name"`
	// Namespace scopes the name: the object's namespace, or the release
	// namespace for Helm.
	Namespace string `json:"namespace,omitempty"`
}

// The kinds an application is made of.
const (
	KindDeployment  = "Deployment"
	KindStatefulSet = "StatefulSet"
	KindDaemonSet   = "DaemonSet"
	KindCronJob     = "CronJob"
	KindPod         = "Pod"
	KindService     = "Service"
	KindIngress     = "Ingress"
	KindPVC         = "PersistentVolumeClaim"
	KindSecret      = "Secret"
)

// Kinds is every kind read, in the order members are listed.
var Kinds = []string{KindDeployment, KindStatefulSet, KindDaemonSet, KindCronJob, KindPod,
	KindService, KindIngress, KindPVC, KindSecret, KindJob, KindReplicaSet, KindControllerRevision}

func kindRank(kind string) int {
	for i, k := range Kinds {
		if k == kind {
			return i
		}
	}
	for i, k := range DetailKinds {
		if k == kind {
			return len(Kinds) + i
		}
	}
	return len(Kinds) + len(DetailKinds)
}

// Via is how a member joined its application.
type Via string

const (
	// ViaClaim: its own labels or annotations name the application.
	ViaClaim Via = "claim"
	// ViaNamespace: nothing claims it, and it is a workload of the namespace.
	ViaNamespace Via = "namespace"
	// ViaSelector: a Service whose selector matches the application's pods, or
	// an Ingress routing to such a Service.
	ViaSelector Via = "selector"
	// ViaReference: a claim or a Secret a pod template of the application
	// references, or a CronJob sharing a claim with one of its workloads.
	ViaReference Via = "reference"
)

// Member is one object of an application.
type Member struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Via       Via    `json:"via"`
	// SharedWith is the other applications this object is a member of; set,
	// the object is Shared.
	SharedWith []Key `json:"sharedWith,omitempty"`
	// Facts is what the application's page shows of it beside its name
	// (detail.go).
	Facts Facts `json:"facts"`
	// Scalable is what Stop and Start read of a Deployment, a StatefulSet or
	// a CronJob (stop.go); nil on every other kind.
	Scalable *Scalable `json:"-"`
}

// Shared is an object that is a member of more than one application.
func (m Member) Shared() bool { return len(m.SharedWith) > 0 }

// App is one application.
type App struct {
	Key
	// Namespaces is where its members are, sorted.
	Namespaces []string `json:"namespaces"`
	// Members is what it is made of, by kind (Kinds), namespace and name.
	Members []Member `json:"members"`
	// Status is its health, its pods ready and wanted, its entry point and
	// its last rollout (status.go).
	Status Status `json:"status"`
}

// State is what became of the read of one kind.
type State string

const (
	// Read: the list was read; Narrowed when only the namespaces the person may
	// list are in it.
	Read State = "read"
	// Denied: the cluster says the person may not list this kind.
	Denied State = "denied"
	// Unreviewable: the review could not be made, and the rows were withheld.
	Unreviewable State = "unreviewable"
	// ChooseNamespace: the list across every namespace was too wide for the
	// console to narrow to the namespaces the person may list (Narrowed set),
	// or too large to read at once; read again with a namespace.
	ChooseNamespace State = "choose-namespace"
	// Failed: the read did not complete; Note says why.
	Failed State = "failed"
	// NarrowedAway is an application's part only, never a kind's read: the
	// kind was read narrowed, and the application's namespace left out.
	NarrowedAway State = "narrowed"
)

// KindRead is the read of one kind. A kind not Read is unknown, never empty:
// its objects are missing from every application, and the applications are
// drawn without them.
type KindRead struct {
	Kind     string `json:"kind"`
	State    State  `json:"state"`
	Narrowed bool   `json:"narrowed,omitempty"`
	Note     string `json:"note,omitempty"`
	// err is the failed read's own error, kept for a cluster that answered
	// nothing (allFailed).
	err error
}

// Discovery is a cluster's applications, and what was read to find them.
type Discovery struct {
	Cluster string `json:"cluster"`
	// Namespace is the one read; empty is every namespace.
	Namespace string `json:"namespace,omitempty"`
	Apps      []App  `json:"apps"`
	// Kinds is every kind's read, in Kinds' order.
	Kinds []KindRead `json:"kinds"`
	// Access is what the review did to the lists, merged.
	Access access.Visible `json:"-"`
}

// Unreadable is the kinds that were not read.
func (d Discovery) Unreadable() []KindRead {
	var out []KindRead
	for _, k := range d.Kinds {
		if k.State != Read {
			out = append(out, k)
		}
	}
	return out
}

// Find is the application named k, and whether it was found.
func (d Discovery) Find(k Key) (App, bool) {
	for _, a := range d.Apps {
		if a.Key == k {
			return a, true
		}
	}
	return App{}, false
}

// object is one object as the grouping reads it, whatever its kind.
type object struct {
	kind, namespace, name string
	labels, annotations   map[string]string
	// workload: one that runs pods, placed by its own claim or its namespace.
	workload bool
	// template is the labels of the pods it runs (a workload), selector what a
	// Service selects, backends the Services an Ingress routes to.
	template  map[string]string
	selector  map[string]string
	backends  []string
	secrets   []string // Secrets a pod template or an Ingress's TLS references
	claims    []string // PVCs a pod template references
	claimTpls []string // a StatefulSet's volumeClaimTemplates' names
	// ctrlKind and ctrlName are a pod's controller, empty for a bare pod;
	// podHash its pod-template-hash label (a Deployment's ReplicaSet).
	ctrlKind, ctrlName, podHash string
	// run is what a workload's own status says of it (status.go); pods its
	// pods' state, judged once at the time of the read (podsState).
	run  run
	pods CheckState
	// specAt is when its spec was last written (specWritten); undated, a
	// rollout gap of it that nothing dates (podsState).
	specAt  time.Time
	undated bool
	// signal is set on a ReplicaSet, ControllerRevision or Job, read for the
	// card only and never grouped (signals.go).
	signal *signal
	// rolled is when a Deployment's controller last brought a ReplicaSet to
	// the template, and which one (signals.go): a rollback reuses an old
	// ReplicaSet, whose creation time is not the rollback's.
	rolled rolled
	// The page's own reading of it (detail.go): the images its pods run, a
	// short state for a kind without pods, a NetworkPolicy's pod selector,
	// the Services an HTTPRoute sends to ("<namespace>/<name>"), a
	// Certificate's Secret, a database cluster's own reading.
	images   []string
	state    string
	hosts    []string
	policy   *metav1.LabelSelector
	routeTo  []string
	certFor  string
	check    *Check
	database *Check
	// scalable is what Stop and Start read of a Deployment, a StatefulSet or
	// a CronJob (stop.go).
	scalable *Scalable
}

func (o *object) id() string { return o.kind + "/" + o.namespace + "/" + o.name }

// claim is the application an object's own metadata names, and whether it
// names one. A workload's pod template is read only when its own metadata
// carries no key at all: a chart may label only the pods, but a key on the
// pods never outranks the workload's own.
func (o *object) claim() (Key, bool) {
	if k, ok := claimFrom(o.labels, o.annotations, o.namespace); ok {
		return k, true
	}
	return claimFrom(o.template, nil, o.namespace)
}

func claimFrom(labels, annotations map[string]string, ns string) (Key, bool) {
	get := func(m map[string]string, k string) string { return strings.TrimSpace(m[k]) }
	if v := get(labels, LabelPartOf); v != "" {
		return Key{Origin: PartOf, Name: v, Namespace: ns}, true
	}
	if v := get(labels, LabelInstance); v != "" {
		return Key{Origin: Instance, Name: v, Namespace: ns}, true
	}
	if k, ok := releaseOf(annotations, ns); ok {
		return k, true
	}
	if v := get(labels, LabelArgo); v != "" {
		return Key{Origin: Argo, Name: v, Namespace: ns}, true
	}
	if v := get(annotations, AnnotationTracking); v != "" {
		// <application>:<group>/<kind>:<namespace>/<name>
		if name, _, _ := strings.Cut(v, ":"); strings.TrimSpace(name) != "" {
			return Key{Origin: Argo, Name: strings.TrimSpace(name), Namespace: ns}, true
		}
	}
	return Key{}, false
}

// release is the Helm release an object's annotations name, whether or not
// a higher source places it.
func (o *object) release() (Key, bool) { return releaseOf(o.annotations, o.namespace) }

func releaseOf(annotations map[string]string, ns string) (Key, bool) {
	name := strings.TrimSpace(annotations[AnnotationRelease])
	if name == "" {
		return Key{}, false
	}
	if rns := strings.TrimSpace(annotations[AnnotationReleaseNS]); rns != "" {
		ns = rns
	}
	return Key{Origin: Helm, Name: name, Namespace: ns}, true
}

// selects is a Service selector matching a pod template: every pair present.
// An empty selector selects nothing (a Service without one has its endpoints
// written by hand).
func selects(selector, labels map[string]string) bool {
	if len(selector) == 0 || len(labels) == 0 {
		return false
	}
	for k, v := range selector {
		if got, ok := labels[k]; !ok || got != v {
			return false
		}
	}
	return true
}

// fromTemplate is a PVC a StatefulSet's volumeClaimTemplate made:
// <template>-<statefulset>-<ordinal>.
func fromTemplate(pvc string, sts *object) bool {
	for _, tpl := range sts.claimTpls {
		rest, ok := strings.CutPrefix(pvc, tpl+"-"+sts.name+"-")
		if !ok || rest == "" {
			continue
		}
		if strings.Trim(rest, "0123456789") == "" {
			return true
		}
	}
	return false
}

// group places every object and answers the applications, sorted. unread is
// the kinds whose read did not happen: a pod whose controller would be one of
// them is left out rather than grouped apart from a workload nobody saw.
// now is the time pods are aged against. narrowed is the kinds read only in
// the namespaces the person may list: where one holds no row, its absence
// there is not known.
func group(objects []*object, unread map[string]bool, now time.Time, narrowed map[string]bool) []App {
	objects, signals := signalsOf(objects)
	objects, databases := databasesOf(objects)
	objects = owners(objects, unread, narrowed)
	objects = withDatabases(objects, databases)
	signals.apply(objects)
	for _, o := range objects {
		if o.workload && o.run.counted && !o.run.unknownDesired {
			o.pods, o.undated = podsState(o, now)
		}
	}
	// The Helm releases on the cluster, read off every object that names one,
	// whatever places it: an instance of the same name and namespace is the
	// release.
	releases := map[Key]bool{}
	for _, o := range objects {
		if o.pageOnly() {
			continue // never names an application the list does not
		}
		if k, ok := o.release(); ok {
			releases[k] = true
		}
	}
	placed := func(o *object, k Key) Key {
		if k.Origin != Instance {
			return k
		}
		if r, ok := o.release(); ok && r.Name == k.Name {
			return r // its own release, wherever its namespace
		}
		if releases[Key{Origin: Helm, Name: k.Name, Namespace: k.Namespace}] {
			return Key{Origin: Helm, Name: k.Name, Namespace: k.Namespace}
		}
		return k
	}

	type membership struct {
		key Key
		via Via
	}
	member := map[string][]membership{}
	add := func(o *object, k Key, via Via) {
		for _, m := range member[o.id()] {
			if m.key == k {
				return
			}
		}
		member[o.id()] = append(member[o.id()], membership{key: k, via: via})
	}
	// claim is a claim found after the object was joined by reference or
	// selector: the claim is what it says it is.
	claim := func(o *object, k Key) {
		for i, m := range member[o.id()] {
			if m.key == k {
				member[o.id()][i].via = ViaClaim
				return
			}
		}
		member[o.id()] = append(member[o.id()], membership{key: k, via: ViaClaim})
	}
	type pageClaim struct {
		o *object
		k Key
	}
	var claims []pageClaim

	// Workloads first: each is placed by its own claim, or its namespace.
	byNamespace := map[string][]*object{}
	for _, o := range objects {
		if !o.workload {
			continue
		}
		byNamespace[o.namespace] = append(byNamespace[o.namespace], o)
		if o.kind == KindCronJob {
			continue // after the others: an unclaimed one may share their claims
		}
		if k, ok := o.claim(); ok {
			add(o, placed(o, k), ViaClaim)
		} else {
			add(o, Key{Origin: Namespace, Name: o.namespace, Namespace: o.namespace}, ViaNamespace)
		}
	}
	appsOf := func(o *object) []Key {
		var keys []Key
		for _, m := range member[o.id()] {
			keys = append(keys, m.key)
		}
		return keys
	}
	usesClaim := func(w *object, pvc string) bool {
		for _, c := range w.claims {
			if c == pvc {
				return true
			}
		}
		return w.kind == KindStatefulSet && fromTemplate(pvc, w)
	}
	// A CronJob nothing claims attaches to the applications whose workloads
	// mount a claim it mounts (a game server's backup job): stopping the
	// server must not leave its job writing to the volume.
	for _, o := range objects {
		if o.kind != KindCronJob {
			continue
		}
		if k, ok := o.claim(); ok {
			add(o, placed(o, k), ViaClaim)
			continue
		}
		for _, pvc := range o.claims {
			for _, w := range byNamespace[o.namespace] {
				if w.kind == KindCronJob || !usesClaim(w, pvc) {
					continue
				}
				for _, k := range appsOf(w) {
					add(o, k, ViaReference)
				}
			}
		}
		if len(member[o.id()]) == 0 {
			add(o, Key{Origin: Namespace, Name: o.namespace, Namespace: o.namespace}, ViaNamespace)
		}
	}

	// Services before Ingresses, which reach the workloads through them.
	services := map[string]*object{}
	for _, o := range objects {
		if o.kind != KindService {
			continue
		}
		services[o.namespace+"/"+o.name] = o
		if k, ok := o.claim(); ok {
			add(o, placed(o, k), ViaClaim)
		}
		for _, w := range byNamespace[o.namespace] {
			if selects(o.selector, w.template) {
				for _, k := range appsOf(w) {
					add(o, k, ViaSelector)
				}
			}
		}
	}
	for _, o := range objects {
		switch o.kind {
		case KindIngress:
			if k, ok := o.claim(); ok {
				add(o, placed(o, k), ViaClaim)
			}
			for _, name := range o.backends {
				if svc := services[o.namespace+"/"+name]; svc != nil {
					for _, k := range appsOf(svc) {
						add(o, k, ViaSelector)
					}
				}
			}
		case KindHTTPRoute:
			if k, ok := o.claim(); ok {
				claims = append(claims, pageClaim{o, k})
			}
			for _, id := range o.routeTo {
				if svc := services[id]; svc != nil {
					for _, k := range appsOf(svc) {
						add(o, k, ViaSelector)
					}
				}
			}
		case KindNetworkPolicy:
			if k, ok := o.claim(); ok {
				claims = append(claims, pageClaim{o, k})
			}
			for _, w := range byNamespace[o.namespace] {
				if policySelects(o.policy, w.template) {
					for _, k := range appsOf(w) {
						add(o, k, ViaSelector)
					}
				}
			}
		case KindPVC:
			if k, ok := o.claim(); ok {
				add(o, placed(o, k), ViaClaim)
			}
			for _, w := range byNamespace[o.namespace] {
				if usesClaim(w, o.name) {
					for _, k := range appsOf(w) {
						add(o, k, ViaReference)
					}
				}
			}
		}
	}
	// Secrets last: an Ingress's TLS Secret follows the Ingress.
	usedBy := map[string][]*object{}
	for _, user := range objects {
		if !user.workload && user.kind != KindIngress {
			continue
		}
		for _, s := range user.secrets {
			usedBy[user.namespace+"/"+s] = append(usedBy[user.namespace+"/"+s], user)
		}
	}
	for _, o := range objects {
		if o.kind != KindSecret {
			continue
		}
		if k, ok := o.claim(); ok {
			add(o, placed(o, k), ViaClaim)
		}
		for _, user := range usedBy[o.namespace+"/"+o.name] {
			for _, k := range appsOf(user) {
				add(o, k, ViaReference)
			}
		}
	}
	// A Certificate follows the Secret it writes: the applications whose
	// workloads or Ingresses use it, and those the Secret itself is in. A
	// database cluster no pod stands for is placed by its own claim alone.
	for _, o := range objects {
		switch {
		case o.kind == KindCertificate:
			if k, ok := o.claim(); ok {
				claims = append(claims, pageClaim{o, k})
			}
			if o.certFor == "" {
				continue
			}
			for _, user := range usedBy[o.namespace+"/"+o.certFor] {
				for _, k := range appsOf(user) {
					add(o, k, ViaReference)
				}
			}
			for _, m := range member[KindSecret+"/"+o.namespace+"/"+o.certFor] {
				add(o, m.key, ViaReference)
			}
		case o.kind == KindDatabase && !o.workload:
			if k, ok := o.claim(); ok {
				claims = append(claims, pageClaim{o, k})
			}
		}
	}
	// The page's own kinds join, by their claims, only applications the list
	// draws: the list's grouping is the page's, and a key the card links to
	// is found on the page. Placed as any claim, or as claimed where that
	// names no application the list draws (its own Helm release the list
	// never saw); otherwise left out.
	drawn := map[Key]bool{}
	for _, o := range objects {
		if o.pageOnly() {
			continue
		}
		for _, m := range member[o.id()] {
			drawn[m.key] = true
		}
	}
	for _, c := range claims {
		for _, k := range []Key{placed(c.o, c.k), c.k} {
			if drawn[k] {
				claim(c.o, k)
				break
			}
		}
	}

	apps := map[Key]*App{}
	held := map[Key][]*object{}
	for _, o := range objects {
		ms := member[o.id()]
		for _, m := range ms {
			app := apps[m.key]
			if app == nil {
				app = &App{Key: m.key}
				apps[m.key] = app
			}
			held[m.key] = append(held[m.key], o)
			mem := Member{Kind: o.kind, Namespace: o.namespace, Name: o.name, Via: m.via, Facts: factsOf(o)}
			for _, other := range ms {
				if other.key != m.key {
					mem.SharedWith = append(mem.SharedWith, other.key)
				}
			}
			sortKeys(mem.SharedWith)
			if o.scalable != nil {
				sc := *o.scalable
				sc.SharedWith = mem.SharedWith
				mem.Scalable = &sc
			}
			app.Members = append(app.Members, mem)
		}
	}
	out := make([]App, 0, len(apps))
	for _, app := range apps {
		app.Status = statusOf(held[app.Key], unread)
		settleStopped(app)
		seen := map[string]bool{}
		for _, m := range app.Members {
			if !seen[m.Namespace] {
				seen[m.Namespace] = true
				app.Namespaces = append(app.Namespaces, m.Namespace)
			}
		}
		sort.Strings(app.Namespaces)
		sortMembers(app.Members)
		out = append(out, *app)
	}
	sort.Slice(out, func(i, j int) bool { return less(out[i].Key, out[j].Key) })
	return out
}

// sortMembers orders members by kind (Kinds), namespace and name.
func sortMembers(members []Member) {
	sort.Slice(members, func(i, j int) bool {
		a, b := members[i], members[j]
		if a.Kind != b.Kind {
			if kindRank(a.Kind) != kindRank(b.Kind) {
				return kindRank(a.Kind) < kindRank(b.Kind)
			}
			return a.Kind < b.Kind
		}
		if a.Namespace != b.Namespace {
			return a.Namespace < b.Namespace
		}
		return a.Name < b.Name
	})
}

func less(a, b Key) bool {
	if a.Name != b.Name {
		return a.Name < b.Name
	}
	if a.Origin != b.Origin {
		return a.Origin.rank() < b.Origin.rank()
	}
	return a.Namespace < b.Namespace
}

func sortKeys(keys []Key) { sort.Slice(keys, func(i, j int) bool { return less(keys[i], keys[j]) }) }

// owners resolves pods. A pod a workload read here runs is that workload's,
// and is dropped; one whose covering kind was not read is dropped too (its
// workload is unknown, not absent). Any other controlled pod stands for its
// controller, once per controller: the pods of a bare Job, of a database
// operator's cluster, of a rollout's ReplicaSet.
func owners(objects []*object, unread, narrowed map[string]bool) []*object {
	read := map[string]*object{}
	deployed := map[string]bool{}
	for _, o := range objects {
		if o.kind != KindPod {
			read[o.kind+"/"+o.namespace+"/"+o.name] = o
		}
		if o.kind == KindDeployment {
			deployed[o.namespace] = true
		}
	}
	// gone says a Deployment is known not to exist: Deployments were read in
	// its namespace - across the cluster, or narrowed to namespaces this one
	// shows to be among by holding one - and it is not among them.
	gone := func(namespace, name string) bool {
		if unread[KindDeployment] || narrowed[KindDeployment] && !deployed[namespace] {
			return false
		}
		return read[KindDeployment+"/"+namespace+"/"+name] == nil
	}
	digits := func(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }
	// ownerOf is what a controlled pod stands for. A ReplicaSet named
	// <deployment>-<pod-template-hash> is that Deployment's unless the
	// Deployment is known to be gone (a person may list the pods of a
	// namespace whose Deployments they may not): every rollout generation is
	// the one Deployment. A gone Deployment's ReplicaSet is orphaned (a
	// delete with --cascade=orphan) and stands for itself. So does a
	// ReplicaSet without that label (an Argo Rollout's carries
	// rollouts-pod-template-hash), whatever its name starts with.
	ownerOf := func(p *object) (kind, name string) {
		if p.ctrlKind == "ReplicaSet" && p.podHash != "" {
			d, ok := strings.CutSuffix(p.ctrlName, "-"+p.podHash)
			if ok && d != "" && !gone(p.namespace, d) {
				return KindDeployment, d
			}
		}
		return p.ctrlKind, p.ctrlName
	}
	// covered is a pod of a workload read here; unknown, one whose workload
	// kind was not read, so it cannot be told from a pod of nothing read.
	// A Job named <cronjob>-<digits> next to that CronJob is the CronJob's,
	// as the CronJob controller names them; a bare Job named so is read as
	// the CronJob's too.
	// owner is the workload read here that covers the pod, if one does.
	covered := func(p *object, kind, name string) (owner *object, unknown bool) {
		switch kind {
		case KindDeployment:
			return read[kind+"/"+p.namespace+"/"+name], false
		case KindStatefulSet, KindDaemonSet:
			return read[kind+"/"+p.namespace+"/"+name], unread[kind]
		case "Job":
			for _, o := range objects {
				if o.kind == KindCronJob && o.namespace == p.namespace {
					if rest, ok := strings.CutPrefix(name, o.name+"-"); ok && digits(rest) {
						return o, false
					}
				}
			}
			return nil, unread[KindCronJob]
		}
		return nil, false
	}
	out := make([]*object, 0, len(objects))
	standing := map[string]*object{}
	for _, o := range objects {
		if o.kind != KindPod || o.ctrlKind == "" {
			out = append(out, o)
			continue
		}
		kind, name := ownerOf(o)
		if owner, unknown := covered(o, kind, name); owner != nil || unknown {
			if owner != nil {
				owner.absorb(o)
			}
			continue
		}
		id := kind + "/" + o.namespace + "/" + name
		if held := standing[id]; held != nil {
			held.secrets = union(held.secrets, o.secrets)
			held.claims = union(held.claims, o.claims)
			held.stand(o, false)
			continue
		}
		owner := *o
		owner.kind, owner.name = kind, name
		owner.ctrlKind, owner.ctrlName = "", ""
		owner.stand(o, true)
		standing[id] = &owner
		out = append(out, &owner)
	}
	return out
}

func union(a, b []string) []string {
	seen := map[string]bool{}
	for _, s := range a {
		seen[s] = true
	}
	for _, s := range b {
		if !seen[s] {
			seen[s] = true
			a = append(a, s)
		}
	}
	return a
}
