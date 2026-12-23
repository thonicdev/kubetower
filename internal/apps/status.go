package apps

import (
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// This file reads what an application's card shows beside its members: how
// many of its workloads' pods are ready of how many wanted, whether it is
// stopped, where it is reached, when it was last deployed, and which of those
// could not be read. Every figure is the workloads' own status as the lists
// already read: nothing more is asked of the cluster.

// Health is an application's aggregated health.
type Health string

const (
	// Healthy: every workload read has the pods it wants, and nothing the
	// health is drawn from went unread.
	Healthy Health = "healthy"
	// Degraded: a workload has fewer ready pods than it wants and no rollout
	// accounts for it, a rollout failed, a pod of its own is not ready, or a
	// pod is crashing.
	Degraded Health = "degraded"
	// Progressing: nothing is degraded, and a workload is rolling out - its
	// pods short of those it wants on the way, never a fault.
	Progressing Health = "progressing"
	// Stopped: every Deployment and StatefulSet it has wants no pod.
	Stopped Health = "stopped"
	// Unknown: nothing read is degraded, but a part of it could not be read
	// (Status.Unread), so it is not known to be healthy.
	Unknown Health = "unknown"
)

// healthKinds are the kinds an application's health is read from: one not
// read leaves every application's health unknown, since its workloads of
// that kind are missing from it.
var healthKinds = []string{KindDeployment, KindStatefulSet, KindDaemonSet, KindCronJob, KindPod}

// IsWorkload is whether kind is one an application's health is read from.
func IsWorkload(kind string) bool {
	for _, k := range healthKinds {
		if k == kind {
			return true
		}
	}
	return false
}

// entryKinds are the kinds an entry point is read from.
var entryKinds = []string{KindIngress, KindHTTPRoute, KindService}

// Part is what an application's health could not be read from: a whole kind
// (Name empty), or one workload whose wanted count is unknown (the pods of a
// Deployment that was not read).
type Part struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
	// State and Note are the kind's read, where the part is a whole kind.
	State State  `json:"state,omitempty"`
	Note  string `json:"note,omitempty"`
}

// Entry is where an application is reached: an Ingress host, or a
// LoadBalancer Service's address and port.
type Entry struct {
	Text string `json:"text"`
	// Href is set for an Ingress host, the address a browser opens.
	Href string `json:"href,omitempty"`
	// Kind and Name are the object it was read from.
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// Status is what an application's card shows of it.
type Status struct {
	Health Health `json:"health"`
	// Workloads is how many workloads it has: Deployments, StatefulSets,
	// DaemonSets, CronJobs, bare Pods and the controllers whose pods stand
	// for them.
	Workloads int `json:"workloads"`
	// Ready and Desired are the pods its workloads have ready and want, over
	// the workloads whose wanted count was read (a CronJob has none).
	Ready   int `json:"ready"`
	Desired int `json:"desired"`
	// Unread is what its health could not be read from; set, a healthy
	// reading is Unknown.
	Unread []Part `json:"unread,omitempty"`
	// Entry is its first entry point: an Ingress host before a
	// LoadBalancer's address. Nil where it has none, or where none was read
	// and EntryUnread says why.
	Entry *Entry `json:"entry,omitempty"`
	// EntryUnread: no entry point was found, and Ingresses or Services were
	// not read, so it is not known to have none.
	EntryUnread bool `json:"entryUnread,omitempty"`
	// Deployed is the most recent of its workloads' last rollouts: a
	// Deployment's newest ReplicaSet (or, rolled back to an old one, when the
	// controller brought it back, with the exceptions and the limit of
	// signals.apply), a StatefulSet's or DaemonSet's newest
	// ControllerRevision, a bare pod's creation. Zero where none was read.
	// DeployedBy is the workload it was read from, "<Kind>/<name>".
	Deployed   time.Time `json:"deployed,omitzero"`
	DeployedBy string    `json:"deployedBy,omitempty"`
	// Pods is the pods its workloads run, "<namespace>/<name>": what its CPU
	// and memory are summed over.
	Pods []string `json:"pods,omitempty"`
	// Entries is every entry point, Entry first among them.
	Entries []Entry `json:"entries,omitempty"`
	// Rollouts, Certificates and Databases are what its page aggregates its
	// health over beside its pods: each workload's rollout, its cert-manager
	// Certificates and its CloudNativePG clusters (detail.go). The last two
	// are read for the page alone.
	Rollouts     []Check `json:"rollouts,omitempty"`
	Certificates []Check `json:"certificates,omitempty"`
	Databases    []Check `json:"databases,omitempty"`

	// The tallies Health is decided from, kept so that two readings of one
	// application (two namespaces) merge into one (Merge).
	scalable, scaledToZero int
	degraded               bool
	rolling                bool
	stopUnknown            bool
}

// run is what one workload's own object says of it.
type run struct {
	// counted: desired and ready were read, from the workload's status or from
	// its pods.
	counted         bool
	desired, ready  int
	scalable        bool // a Deployment or a StatefulSet: Stop scales it
	unknownDesired  bool // pods standing for a Deployment that was not read
	deployed        time.Time
	entries         []Entry
	pods            []string
	podsReadyNeeded bool // counted off pods: a pod not ready is degraded
	// crashing: a live pod of it cannot run - its container waits on a
	// crash loop, an image it cannot pull, a configuration it cannot make. A
	// rollout under way never excuses it.
	crashing bool
	// failed: its own controller says it is failing (a Job a pod of which
	// failed), however many of its pods are ready.
	failed bool
	// waiting is when each of its live pods not ready yet, none crashing,
	// was created; leaving is when each of its pods being deleted is due to
	// go. moved is its newest pod's creation or deletion: the last thing its
	// controller did to its pods. A zero time is one not known.
	waiting, leaving []time.Time
	moved            time.Time
}

// startBound is how long a pod may take to become ready before its being
// short is a fault rather than a start: a Deployment's own default
// progressDeadlineSeconds.
const startBound = 10 * time.Minute

// age is how long ago t was, at now: an unknown t (zero) is no age at all.
// A t ahead of now (a clock skewed against the cluster's) is a negative age,
// young until the skew and startBound have passed.
func age(now, t time.Time) time.Duration {
	if t.IsZero() {
		return 0
	}
	return now.Sub(t)
}

// later is the later of two times.
func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func replicas(n *int32) int {
	if n == nil {
		return 1
	}
	return int(*n)
}

func deploymentRun(d *appsv1.Deployment) run {
	return run{counted: true, scalable: true, desired: replicas(d.Spec.Replicas), ready: int(d.Status.ReadyReplicas)}
}

func statefulSetRun(s *appsv1.StatefulSet) run {
	return run{counted: true, scalable: true, desired: replicas(s.Spec.Replicas), ready: int(s.Status.ReadyReplicas)}
}

func daemonSetRun(d *appsv1.DaemonSet) run {
	return run{counted: true, desired: int(d.Status.DesiredNumberScheduled), ready: int(d.Status.NumberReady)}
}

// podRun is one pod as its own workload: it wants itself running and ready
// until it has finished.
//
// A pod that has finished - Succeeded, or Failed (evicted, say) - and that a
// controller owns wants nothing: the controller has replaced it, and it
// stays only until it is collected. A Failed pod no controller owns is its
// own workload, failed, and is wanted still; so is a Job's, which a Job
// does not replace once it gives up, and which is its only word where the
// Job itself was not read.
func podRun(p *corev1.Pod) run {
	r := run{counted: true, podsReadyNeeded: true, deployed: p.CreationTimestamp.Time,
		pods: []string{p.Namespace + "/" + p.Name}}
	switch p.Status.Phase {
	case corev1.PodSucceeded:
		return r
	case corev1.PodFailed:
		if c := metav1.GetControllerOf(p); c == nil || c.Kind == "Job" {
			r.desired = 1
		}
		return r
	}
	r.desired = 1
	for _, c := range p.Status.Conditions {
		if c.Type == corev1.PodReady && c.Status == corev1.ConditionTrue {
			r.ready = 1
		}
	}
	r.moved = p.CreationTimestamp.Time
	if p.DeletionTimestamp != nil {
		// On its way out, replaced by its controller once gone: whatever
		// it does meanwhile is not its workload's fault.
		r.leaving = []time.Time{p.DeletionTimestamp.Time}
		r.moved = later(r.moved, p.DeletionTimestamp.Time)
		return r
	}
	r.crashing = podCrashing(p)
	if r.ready == 0 && !r.crashing {
		r.waiting = []time.Time{p.CreationTimestamp.Time}
	}
	return r
}

// serviceEntries is a LoadBalancer's addresses, each with the first port.
func serviceEntries(s *corev1.Service) []Entry {
	if s.Spec.Type != corev1.ServiceTypeLoadBalancer {
		return nil
	}
	port := ""
	if len(s.Spec.Ports) > 0 {
		port = ":" + strconv.Itoa(int(s.Spec.Ports[0].Port))
	}
	var out []Entry
	for _, in := range s.Status.LoadBalancer.Ingress {
		host := in.Hostname
		if in.IP != "" {
			host = in.IP
		}
		if host != "" {
			out = append(out, Entry{Text: host + port, Kind: KindService, Name: s.Name})
		}
	}
	return out
}

// ingressEntries is an Ingress's hosts, https where a TLS entry covers the
// host. A wildcard host is shown and opens nothing; a path holding a regular
// expression is shown and the link opens the host's root.
func ingressEntries(in *networkingv1.Ingress) []Entry {
	var out []Entry
	seen := map[string]bool{}
	for _, rule := range in.Spec.Rules {
		if rule.Host == "" {
			continue
		}
		path := ""
		if rule.HTTP != nil && len(rule.HTTP.Paths) > 0 && rule.HTTP.Paths[0].Path != "/" {
			path = rule.HTTP.Paths[0].Path
		}
		text := rule.Host + path
		if seen[text] {
			continue
		}
		seen[text] = true
		e := Entry{Text: text, Kind: KindIngress, Name: in.Name}
		if !strings.Contains(rule.Host, "*") {
			scheme := "http://"
			if tlsCovers(in.Spec.TLS, rule.Host) {
				scheme = "https://"
			}
			e.Href = scheme + rule.Host
			if !strings.ContainsAny(path, regexChars) {
				e.Href += path
			}
		}
		out = append(out, e)
	}
	return out
}

// regexChars are what an ingress controller reads a path's regular
// expression by: a path holding one is no address.
const regexChars = `^$*+?()[]{}|\`

// tlsCovers is whether one of an Ingress's TLS entries serves host: one
// naming it, one whose wildcard covers it one label deep (*.example.com
// covers a.example.com, not a.b.example.com), or one naming no host, which
// the controller serves for every host of the Ingress.
func tlsCovers(tls []networkingv1.IngressTLS, host string) bool {
	for _, t := range tls {
		if len(t.Hosts) == 0 {
			return true
		}
		for _, h := range t.Hosts {
			if h == host {
				return true
			}
			if domain, ok := strings.CutPrefix(h, "*."); ok {
				if label, ok := strings.CutSuffix(host, "."+domain); ok && label != "" && !strings.Contains(label, ".") {
					return true
				}
			}
		}
	}
	return false
}

// absorb takes a pod into the workload that runs it.
func (o *object) absorb(p *object) {
	o.run.pods = append(o.run.pods, p.run.pods...)
	o.run.carry(p.run)
}

// carry takes a further pod's signals into the reading of its workload.
func (r *run) carry(p run) {
	r.crashing = r.crashing || p.crashing
	r.waiting = append(r.waiting, p.waiting...)
	r.leaving = append(r.leaving, p.leaving...)
	r.moved = later(r.moved, p.moved)
}

// stand makes a standing controller of its first pod's reading, or adds a
// further pod to it: the controller wants the pods that have not finished.
func (o *object) stand(p *object, first bool) {
	if first {
		o.run = p.run
		o.run.pods = append([]string(nil), p.run.pods...)
		// A pod's creation is not its controller's rollout: a scale makes
		// pods. Dated only by a rollout read beside it (signals.apply).
		o.run.deployed = time.Time{}
	} else {
		o.run.pods = append(o.run.pods, p.run.pods...)
		o.run.desired += p.run.desired
		o.run.ready += p.run.ready
		o.run.carry(p.run)
	}
	if o.kind == KindDeployment {
		// A Deployment that was not read: its pods are seen, how many it wants
		// is not.
		o.run.unknownDesired = true
	}
}

// statusOf is one application's status, from its objects. unread is the
// kinds whose read did not happen.
func statusOf(objects []*object, unread map[string]bool) Status {
	var s Status
	for _, o := range objects {
		switch {
		case o.kind == KindIngress || o.kind == KindService || o.kind == KindHTTPRoute:
			for _, e := range o.run.entries {
				s.Entry = better(s.Entry, e)
				s.Entries = append(s.Entries, e)
			}
			continue
		case !o.workload:
			continue
		}
		s.Workloads++
		r := o.run
		s.Pods = append(s.Pods, r.pods...)
		if r.deployed.After(s.Deployed) {
			s.Deployed, s.DeployedBy = r.deployed, o.kind+"/"+o.name
		}
		if r.unknownDesired {
			s.Unread = append(s.Unread, Part{Kind: o.kind, Name: o.name})
			s.stopUnknown = true
			continue
		}
		if !r.counted {
			continue
		}
		s.Desired += r.desired
		s.Ready += r.ready
		switch o.pods {
		case CheckFailing:
			s.degraded = true
		case CheckProgressing:
			s.rolling = true
		}
		// A gap nothing dates reads unknown, not on its way, and names the
		// revisions read: read in full, a StatefulSet's or a DaemonSet's
		// revisions always date it, so they were refused or narrowed away
		// from its namespace.
		if o.undated {
			if part := (Part{Kind: KindControllerRevision}); !slices.Contains(s.Unread, part) {
				s.Unread = append(s.Unread, part)
			}
		}
		if o.check != nil && o.check.State == CheckFailing {
			s.degraded = true
		}
		if r.scalable {
			s.scalable++
			if r.desired == 0 {
				s.scaledToZero++
			}
		}
	}
	for _, k := range healthKinds {
		if unread[k] {
			s.Unread = append(s.Unread, Part{Kind: k})
		}
	}
	if unread[KindDeployment] || unread[KindStatefulSet] {
		s.stopUnknown = true
	}
	if s.Entry == nil {
		for _, k := range entryKinds {
			if unread[k] {
				s.EntryUnread = true
			}
		}
	}
	sort.Strings(s.Pods)
	sortParts(s.Unread)
	sortEntries(s.Entries)
	s.Rollouts, s.Certificates, s.Databases = checksOf(objects)
	s.Health = s.health()
	return s
}

// settleStopped has an application stopped as a whole read stopped on its
// page too: a spec its controller has not read is not a failure there,
// neither in the rollouts the page lists nor in a member's check or pods.
// It changes this application's copies only: an object shared with another
// application keeps its reading there.
func settleStopped(app *App) {
	if app.Status.Health != Stopped {
		return
	}
	unobserved := func(c *Check) bool { return c != nil && c.Text == notObserved && c.State == CheckFailing }
	for i := range app.Status.Rollouts {
		if unobserved(&app.Status.Rollouts[i]) {
			app.Status.Rollouts[i].State = CheckProgressing
		}
	}
	for i := range app.Members {
		f := &app.Members[i].Facts
		if !unobserved(f.Check) {
			continue
		}
		c := *f.Check
		c.State = CheckProgressing
		f.Check = &c
		if f.Pods == CheckFailing {
			f.Pods = CheckProgressing
		}
	}
}

// sortEntries orders entry points as better ranks them: Ingresses, then
// HTTPRoutes, then Services, each by object name and text.
func sortEntries(entries []Entry) {
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if entryRank(a) != entryRank(b) {
			return entryRank(a) < entryRank(b)
		}
		return a.Name+" "+a.Text < b.Name+" "+b.Text
	})
}

func entryRank(e Entry) int {
	switch e.Kind {
	case KindIngress:
		return 0
	case KindHTTPRoute:
		return 1
	}
	return 2
}

// health decides from the tallies: stopped where every Deployment and
// StatefulSet wants nothing and none went unread, then degraded, then
// unknown where a part went unread, then healthy.
func (s Status) health() Health {
	switch {
	case s.scalable > 0 && s.scaledToZero == s.scalable && !s.stopUnknown:
		return Stopped
	case s.degraded:
		return Degraded
	case len(s.Unread) > 0:
		return Unknown
	case s.rolling:
		return Progressing
	}
	return Healthy
}

// better is the entry an application shows: an Ingress's before an
// HTTPRoute's before a Service's, then the first by object name and text.
func better(have *Entry, e Entry) *Entry {
	if have == nil {
		return &e
	}
	rank := entryRank
	if rank(e) != rank(*have) {
		if rank(e) < rank(*have) {
			return &e
		}
		return have
	}
	if e.Name+" "+e.Text < have.Name+" "+have.Text {
		return &e
	}
	return have
}

func sortParts(parts []Part) {
	sort.SliceStable(parts, func(i, j int) bool {
		a, b := parts[i], parts[j]
		if a.Kind != b.Kind {
			return kindRank(a.Kind) < kindRank(b.Kind)
		}
		return a.Name < b.Name
	})
}

// withParts adds parts to have, each kind and workload once: the state and
// note of a whole kind are named afterwards, once (withKindStates).
func withParts(have []Part, parts ...Part) []Part {
	type id struct{ kind, name string }
	seen := map[id]bool{}
	for _, p := range have {
		seen[id{p.Kind, p.Name}] = true
	}
	for _, p := range parts {
		if !seen[id{p.Kind, p.Name}] {
			seen[id{p.Kind, p.Name}] = true
			have = append(have, p)
		}
	}
	sortParts(have)
	return have
}

// unreadAnywhere is a merged application's reading once the kinds a namespace
// of the selection did not read are its own too: its members there of that
// kind would be missing from it, wherever else it was seen, so it is never
// healthy for them.
func (s Status) unreadAnywhere(unread map[string]bool) Status {
	for _, k := range healthKinds {
		if unread[k] {
			s.Unread = withParts(s.Unread, Part{Kind: k})
		}
	}
	if unread[KindDeployment] || unread[KindStatefulSet] {
		s.stopUnknown = true
	}
	if s.Entry == nil {
		for _, k := range entryKinds {
			s.EntryUnread = s.EntryUnread || unread[k]
		}
	}
	s.Health = s.health()
	return s
}

// merged is two readings of one application, from two namespaces.
func merged(a, b Status) Status {
	s := a
	s.Workloads += b.Workloads
	s.Ready += b.Ready
	s.Desired += b.Desired
	s.scalable += b.scalable
	s.scaledToZero += b.scaledToZero
	s.degraded = s.degraded || b.degraded
	s.rolling = s.rolling || b.rolling
	s.stopUnknown = s.stopUnknown || b.stopUnknown
	s.Pods = append(append([]string(nil), a.Pods...), b.Pods...)
	sort.Strings(s.Pods)
	s.Entries = append(append([]Entry(nil), a.Entries...), b.Entries...)
	sortEntries(s.Entries)
	s.Rollouts = append(append([]Check(nil), a.Rollouts...), b.Rollouts...)
	sortChecks(s.Rollouts)
	s.Certificates = append(append([]Check(nil), a.Certificates...), b.Certificates...)
	sortChecks(s.Certificates)
	s.Databases = append(append([]Check(nil), a.Databases...), b.Databases...)
	sortChecks(s.Databases)
	s.Unread = withParts(nil, append(append([]Part(nil), a.Unread...), b.Unread...)...)
	if b.Entry != nil {
		s.Entry = better(a.Entry, *b.Entry)
	}
	s.EntryUnread = s.Entry == nil && (a.EntryUnread || b.EntryUnread)
	if b.Deployed.After(s.Deployed) {
		s.Deployed, s.DeployedBy = b.Deployed, b.DeployedBy
	}
	s.Health = s.health()
	return s
}

// podsState is a counted workload's pods at now, by one rule:
//
//   - failing where a live pod crashes, whatever else is under way;
//   - all ready: progressing while a rollout replaces old pods, else ok;
//   - short: progressing while the shortfall is on its way, failing once
//     it is not.
//
// On its way, for a Deployment rolling out, is its own word: its Progressing
// condition, which fails at its own deadline. For a controller that has not
// yet seen its new spec, it is that, within startBound of the spec's last
// write: past it, the controller is down or wedged. Otherwise it is pods:
// those not ready yet and those being deleted, every one within startBound
// (of its creation, or of the time its deletion was due), at least as many
// as are missing. A
// StatefulSet or a DaemonSet rolling out deletes a pod before it makes its
// replacement, so while it rolls out a missing pod with no object yet is on
// its way too, as long as its controller last moved (a new revision, a pod
// made or deleted) within startBound. When nothing dates that last move,
// undated says so: neither on its way nor stuck is known.
func podsState(o *object, now time.Time) (state CheckState, undated bool) {
	r := o.run
	rolling := o.check != nil && o.check.State == CheckProgressing
	short := r.desired - r.ready
	switch {
	case r.crashing, r.failed:
		return CheckFailing, false
	case o.check != nil && o.check.Text == notObserved:
		// The controller has not read its new spec: bounded by when the
		// spec was written, so a controller down or wedged turns it
		// degraded, whatever it wants: a new DaemonSet's want is its
		// status's, 0 until read, and a workload scaled to 0 may still run
		// pods. Undated (age 0), it is on its way. Only an application that
		// is stopped as a whole reads stopped instead (settleStopped). Limit: an
		// edit that only removes fields does not move managedFields, so it is
		// dated by the write before it, and can read failing until the
		// controller reads it (seconds, when the controller runs).
		if age(now, o.specAt) >= startBound {
			o.check.State = CheckFailing
			return CheckFailing, false
		}
		return CheckProgressing, false
	case short <= 0 && rolling:
		return CheckProgressing, false
	case short <= 0:
		return CheckOK, false
	case o.kind == KindDeployment && rolling:
		return CheckProgressing, false
	}
	for _, t := range append(append([]time.Time(nil), r.waiting...), r.leaving...) {
		if age(now, t) >= startBound {
			return CheckFailing, false
		}
	}
	switch {
	case len(r.waiting)+len(r.leaving) >= short:
		return CheckProgressing, false
	case rolling && later(r.deployed, r.moved).IsZero():
		// A gap nothing dates - no revision read, no pod to date it: not
		// known to be on its way, nor to be stuck.
		return CheckProgressing, true
	case rolling && age(now, later(r.deployed, r.moved)) < startBound:
		return CheckProgressing, false
	}
	return CheckFailing, false
}

// crashReasons are the reasons a container waits on that it will not get
// past by itself.
var crashReasons = map[string]bool{
	"CrashLoopBackOff": true, "ImagePullBackOff": true, "ErrImagePull": true, "InvalidImageName": true,
	"CreateContainerConfigError": true, "CreateContainerError": true, "RunContainerError": true,
}

// podCrashing: a live pod one of whose containers waits on a crashReason.
func podCrashing(p *corev1.Pod) bool {
	for _, list := range [][]corev1.ContainerStatus{p.Status.InitContainerStatuses, p.Status.ContainerStatuses} {
		for _, c := range list {
			if c.State.Waiting != nil && crashReasons[c.State.Waiting.Reason] {
				return true
			}
		}
	}
	return false
}
