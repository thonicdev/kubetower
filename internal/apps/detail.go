package apps

import (
	"sort"
	"strconv"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// This file reads what the page of one application shows beyond its card:
// what each member is (its images, its chart, a short state), the rollout of
// each workload, and the kinds read for the page alone - NetworkPolicies,
// HTTPRoutes, cert-manager Certificates and CloudNativePG clusters. The list
// never reads those four (Options.Detail), so the cards cost nothing more.

// The kinds read for the page of one application only.
const (
	KindNetworkPolicy = "NetworkPolicy"
	KindHTTPRoute     = "HTTPRoute"
	KindCertificate   = "Certificate"
	// KindDatabase is a CloudNativePG cluster: the kind its pods' controller
	// is named by, so the pods of one read stand for it as they do unread.
	KindDatabase = "Cluster"
)

// pageOnly: an object of a kind only the page reads (DetailKinds), a
// database cluster no pod stands for included. It joins applications and
// never makes, renames or re-origins one.
func (o *object) pageOnly() bool {
	switch o.kind {
	case KindNetworkPolicy, KindHTTPRoute, KindCertificate:
		return true
	case KindDatabase:
		return !o.workload
	}
	return false
}

// DetailKinds is every kind read for the page alone, in the order they are
// read.
var DetailKinds = []string{KindNetworkPolicy, KindHTTPRoute, KindCertificate, KindDatabase}

// The custom kinds' resources. A cluster that does not serve one has none of
// it: the read is an empty answer, not a failed one.
var (
	HTTPRouteResource = schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "httproutes"}
	// HTTPRouteVersions are the versions an HTTPRoute is read at, the first
	// served: v1beta1 is the Gateway API before 1.0.
	HTTPRouteVersions = []schema.GroupVersionResource{HTTPRouteResource,
		{Group: "gateway.networking.k8s.io", Version: "v1beta1", Resource: "httproutes"}}
	CertificateResource = schema.GroupVersionResource{Group: "cert-manager.io", Version: "v1", Resource: "certificates"}
	DatabaseResource    = schema.GroupVersionResource{Group: "postgresql.cnpg.io", Version: "v1", Resource: "clusters"}
)

// LabelChart is the label Helm charts put their name and version in.
const LabelChart = "helm.sh/chart"

// CheckState is what one item of an application's health says of itself.
type CheckState string

const (
	// CheckOK: it is what it should be.
	CheckOK CheckState = "ok"
	// CheckProgressing: on its way there (a rollout under way, a certificate
	// being issued).
	CheckProgressing CheckState = "progressing"
	// CheckFailing: it is not, and is not on its way.
	CheckFailing CheckState = "failing"
)

// Check is one item an application's health is aggregated over, beside its
// pods: a workload's rollout, a Certificate, a database cluster.
type Check struct {
	Kind      string     `json:"kind"`
	Namespace string     `json:"namespace"`
	Name      string     `json:"name"`
	State     CheckState `json:"state"`
	// Text is the item's own words: "2/3 updated", "Ready", the cluster's
	// phase.
	Text string `json:"text,omitempty"`
}

// Facts is what the page shows of a member beside its name.
type Facts struct {
	// Images are the images a workload's pods run, its containers' in order.
	Images []string `json:"images,omitempty"`
	// Chart is the member's helm.sh/chart label, "<chart>-<version>".
	Chart string `json:"chart,omitempty"`
	// Counted: Ready and Desired are a workload's pods ready and wanted.
	Counted bool `json:"counted,omitempty"`
	Ready   int  `json:"ready,omitempty"`
	Desired int  `json:"desired,omitempty"`
	// Pods is how a counted workload's pods stand: failing where one is
	// crashing, they are short with no rollout to explain it, or its
	// controller has not read its spec past startBound; progressing during a
	// rollout (podsState).
	Pods CheckState `json:"pods,omitempty"`
	// State is a short reading of a kind without pods: a Service's type, a
	// claim's phase and size, a CronJob's schedule, a policy's directions, a
	// Certificate's readiness, a database cluster's instances.
	State string `json:"state,omitempty"`
	// Hosts are an Ingress's or an HTTPRoute's hostnames.
	Hosts []string `json:"hosts,omitempty"`
	// Check is the item's part of the health: a rollout, a Certificate, a
	// database cluster.
	Check *Check `json:"check,omitempty"`
}

func factsOf(o *object) Facts {
	if o.kind == KindSecret {
		// A Secret is its name: nothing of its metadata leaves, labels and
		// annotations included - last-applied-configuration carries its
		// data in clear.
		return Facts{}
	}
	f := Facts{Images: o.images, Chart: strings.TrimSpace(o.labels[LabelChart]), State: o.state, Hosts: o.hosts}
	if o.workload && o.run.counted && !o.run.unknownDesired {
		f.Counted, f.Ready, f.Desired = true, o.run.ready, o.run.desired
		f.Pods = o.pods
	}
	switch {
	case o.database != nil:
		f.Check = o.database
	case o.check != nil:
		f.Check = o.check
	}
	return f
}

// imagesOf is the images a pod spec's containers run, each once, in order.
func imagesOf(spec *corev1.PodSpec) []string {
	var out []string
	seen := map[string]bool{}
	for _, c := range spec.Containers {
		if c.Image != "" && !seen[c.Image] {
			seen[c.Image] = true
			out = append(out, c.Image)
		}
	}
	return out
}

// The rollouts: whether a workload runs its latest template everywhere.

func deploymentRollout(d *appsv1.Deployment) *Check {
	c := &Check{Kind: KindDeployment, Namespace: d.Namespace, Name: d.Name, State: CheckOK}
	want := int32(replicas(d.Spec.Replicas))
	rolling := false
	for _, cond := range d.Status.Conditions {
		if cond.Type != appsv1.DeploymentProgressing {
			continue
		}
		if cond.Status == corev1.ConditionFalse && cond.Reason == "ProgressDeadlineExceeded" {
			c.State, c.Text = CheckFailing, "progress deadline exceeded"
			return c
		}
		// The controller's own word that a new ReplicaSet is being brought
		// up: a first rollout too, whose pods are all of the new template.
		rolling = cond.Status == corev1.ConditionTrue && rolloutReasons[cond.Reason]
	}
	switch {
	case d.Spec.Paused:
		// Held by hand: it goes no further until resumed, so it is not on
		// its way anywhere.
		c.Text = "paused"
	case d.Generation > d.Status.ObservedGeneration:
		c.State, c.Text = CheckProgressing, notObserved
	case d.Status.UpdatedReplicas < want:
		c.State, c.Text = CheckProgressing, updated(d.Status.UpdatedReplicas, want)
	case d.Status.Replicas > d.Status.UpdatedReplicas:
		c.State, c.Text = CheckProgressing, strconv.Itoa(int(d.Status.Replicas-d.Status.UpdatedReplicas))+" old"
	case rolling && d.Status.AvailableReplicas < want:
		c.State, c.Text = CheckProgressing, strconv.Itoa(int(d.Status.AvailableReplicas))+"/"+strconv.Itoa(int(want))+" available"
	}
	return c
}

// notObserved is a rollout's text while its controller has not yet read
// the spec it was given (generation ahead of observedGeneration).
const notObserved = "not yet observed"

// rolloutReasons are the Progressing condition's reasons while a Deployment
// brings a ReplicaSet up; NewReplicaSetAvailable is the one at rest.
var rolloutReasons = map[string]bool{"NewReplicaSetCreated": true, "FoundNewReplicaSet": true, "ReplicaSetUpdated": true}

func statefulSetRollout(s *appsv1.StatefulSet) *Check {
	c := &Check{Kind: KindStatefulSet, Namespace: s.Namespace, Name: s.Name, State: CheckOK}
	want := int32(replicas(s.Spec.Replicas))
	switch {
	case s.Generation > s.Status.ObservedGeneration:
		c.State, c.Text = CheckProgressing, notObserved
	case s.Spec.UpdateStrategy.Type == appsv1.OnDeleteStatefulSetStrategyType:
		// Pods are replaced by hand: an old revision is not a rollout under way.
	case s.Status.UpdatedReplicas < want-partition(s):
		c.State, c.Text = CheckProgressing, updated(s.Status.UpdatedReplicas, want-partition(s))
	case partition(s) > 0 && s.Status.UpdatedReplicas < want:
		// Held at its partition: the pods below it keep the old revision
		// until the partition is lowered.
		c.Text = "partition " + strconv.Itoa(int(partition(s)))
	}
	return c
}

// partition is how many of a StatefulSet's pods its rolling update leaves on
// the old revision, at most all of them.
func partition(s *appsv1.StatefulSet) int32 {
	u := s.Spec.UpdateStrategy.RollingUpdate
	if u == nil || u.Partition == nil || *u.Partition <= 0 {
		return 0
	}
	return min(*u.Partition, int32(replicas(s.Spec.Replicas)))
}

func daemonSetRollout(d *appsv1.DaemonSet) *Check {
	c := &Check{Kind: KindDaemonSet, Namespace: d.Namespace, Name: d.Name, State: CheckOK}
	switch {
	case d.Generation > d.Status.ObservedGeneration:
		c.State, c.Text = CheckProgressing, notObserved
	case d.Status.UpdatedNumberScheduled < d.Status.DesiredNumberScheduled:
		c.State, c.Text = CheckProgressing, updated(d.Status.UpdatedNumberScheduled, d.Status.DesiredNumberScheduled)
	}
	return c
}

func updated(n, of int32) string {
	return strconv.Itoa(int(n)) + "/" + strconv.Itoa(int(of)) + " updated"
}

// The states of the kinds without pods.

func serviceState(s *corev1.Service) string {
	t := string(s.Spec.Type)
	if t == "" {
		t = string(corev1.ServiceTypeClusterIP)
	}
	return t
}

func claimState(p *corev1.PersistentVolumeClaim) string {
	phase := string(p.Status.Phase)
	if size, ok := p.Status.Capacity[corev1.ResourceStorage]; ok {
		if phase == "" {
			return size.String()
		}
		return phase + " · " + size.String()
	}
	return phase
}

func ingressHosts(in *networkingv1.Ingress) []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range in.Spec.Rules {
		if r.Host != "" && !seen[r.Host] {
			seen[r.Host] = true
			out = append(out, r.Host)
		}
	}
	return out
}

func fromNetworkPolicy(p *networkingv1.NetworkPolicy) *object {
	o := meta(KindNetworkPolicy, &p.ObjectMeta)
	sel := p.Spec.PodSelector
	o.policy = &sel
	types := make([]string, 0, len(p.Spec.PolicyTypes))
	for _, t := range p.Spec.PolicyTypes {
		types = append(types, string(t))
	}
	if len(types) == 0 {
		types = append(types, string(networkingv1.PolicyTypeIngress))
	}
	o.state = strings.Join(types, ", ")
	return o
}

// policySelects is a NetworkPolicy's pod selector matching a pod template.
// An empty selector selects every pod of its namespace; one that does not
// parse selects none.
func policySelects(sel *metav1.LabelSelector, template map[string]string) bool {
	s, err := metav1.LabelSelectorAsSelector(sel)
	if err != nil {
		return false
	}
	return s.Matches(labels.Set(template))
}

// unstructuredMeta is an unstructured object's metadata as the grouping
// reads it.
func unstructuredMeta(kind string, u *unstructured.Unstructured) *object {
	m := metav1.ObjectMeta{Namespace: u.GetNamespace(), Name: u.GetName(), Labels: u.GetLabels(),
		Annotations: u.GetAnnotations()}
	return meta(kind, &m)
}

func fromHTTPRoute(u *unstructured.Unstructured) *object {
	o := unstructuredMeta(KindHTTPRoute, u)
	hosts, _, _ := unstructured.NestedStringSlice(u.Object, "spec", "hostnames")
	o.hosts = hosts
	rules, _, _ := unstructured.NestedSlice(u.Object, "spec", "rules")
	seen := map[string]bool{}
	path := ""
	for i, r := range rules {
		rule, _ := r.(map[string]any)
		if i == 0 {
			matches, _, _ := unstructured.NestedSlice(rule, "matches")
			if len(matches) > 0 {
				if m, ok := matches[0].(map[string]any); ok {
					if v, _, _ := unstructured.NestedString(m, "path", "value"); v != "/" {
						path = v
					}
				}
			}
		}
		refs, _, _ := unstructured.NestedSlice(rule, "backendRefs")
		for _, ref := range refs {
			b, _ := ref.(map[string]any)
			kind, _, _ := unstructured.NestedString(b, "kind")
			group, _, _ := unstructured.NestedString(b, "group")
			if (kind != "" && kind != KindService) || group != "" {
				continue
			}
			name, _, _ := unstructured.NestedString(b, "name")
			ns, _, _ := unstructured.NestedString(b, "namespace")
			if ns == "" {
				ns = o.namespace
			}
			if id := ns + "/" + name; name != "" && !seen[id] {
				seen[id] = true
				o.routeTo = append(o.routeTo, id)
			}
		}
	}
	for _, h := range hosts {
		e := Entry{Text: h + path, Kind: KindHTTPRoute, Name: o.name}
		if !strings.Contains(h, "*") {
			// A route does not say whether its gateway listens with TLS; the
			// address opened is https, which a gateway serving a hostname
			// almost always does.
			e.Href = "https://" + h
			if !strings.ContainsAny(path, regexChars) {
				e.Href += path
			}
		}
		o.run.entries = append(o.run.entries, e)
	}
	return o
}

func fromCertificate(u *unstructured.Unstructured) *object {
	o := unstructuredMeta(KindCertificate, u)
	o.certFor, _, _ = unstructured.NestedString(u.Object, "spec", "secretName")
	c := &Check{Kind: KindCertificate, Namespace: o.namespace, Name: o.name, State: CheckProgressing, Text: "Issuing"}
	conditions, _, _ := unstructured.NestedSlice(u.Object, "status", "conditions")
	for _, raw := range conditions {
		cond, _ := raw.(map[string]any)
		if t, _, _ := unstructured.NestedString(cond, "type"); t != "Ready" {
			continue
		}
		status, _, _ := unstructured.NestedString(cond, "status")
		reason, _, _ := unstructured.NestedString(cond, "reason")
		switch status {
		case "True":
			c.State, c.Text = CheckOK, "Ready"
		case "False":
			c.State, c.Text = CheckFailing, "Not ready"
			if reason != "" {
				c.Text += ": " + reason
			}
		}
	}
	o.check = c
	o.state = c.Text
	return o
}

// healthyPhase is the phase CloudNativePG writes on a cluster at rest.
const healthyPhase = "Cluster in healthy state"

func fromDatabase(u *unstructured.Unstructured) *object {
	o := unstructuredMeta(KindDatabase, u)
	instances, _, _ := unstructured.NestedInt64(u.Object, "spec", "instances")
	ready, _, _ := unstructured.NestedInt64(u.Object, "status", "readyInstances")
	phase, _, _ := unstructured.NestedString(u.Object, "status", "phase")
	c := &Check{Kind: KindDatabase, Namespace: o.namespace, Name: o.name, State: CheckOK,
		Text: strconv.FormatInt(ready, 10) + "/" + strconv.FormatInt(instances, 10)}
	switch {
	case phase == "" && ready == 0:
		// Nothing written by the operator yet: a cluster being created.
		c.State = CheckProgressing
	case ready < instances && phase != healthyPhase && phase != "":
		c.State = CheckProgressing
		if strings.Contains(strings.ToLower(phase), "fail") {
			c.State = CheckFailing
		}
	case ready < instances:
		c.State = CheckFailing
	case phase != "" && phase != healthyPhase:
		c.State = CheckProgressing
	}
	if phase != "" {
		c.Text += " · " + phase
	}
	o.database = c
	o.state = c.Text
	return o
}

// databasesOf takes the database clusters read out of objects, by id.
func databasesOf(objects []*object) ([]*object, map[string]*object) {
	dbs := map[string]*object{}
	out := objects[:0:0]
	for _, o := range objects {
		if o.kind == KindDatabase && o.database != nil {
			dbs[o.id()] = o
			continue
		}
		out = append(out, o)
	}
	return out, dbs
}

// withDatabases gives each database cluster read to the object its pods
// stand for, so it is a member of exactly the applications its pods are
// placed in, read or not. A cluster with no pod standing for it is a
// supporting object, placed by its own claim alone.
func withDatabases(objects []*object, dbs map[string]*object) []*object {
	for _, o := range objects {
		if db := dbs[o.id()]; db != nil && o.workload {
			o.database, o.state = db.database, db.state
			delete(dbs, o.id())
		}
	}
	ids := make([]string, 0, len(dbs))
	for id := range dbs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		objects = append(objects, dbs[id])
	}
	return objects
}

// checksOf is an application's rollouts, Certificates and database
// clusters, each in its kind's order.
func checksOf(objects []*object) (rollouts, certificates, databases []Check) {
	for _, o := range objects {
		switch {
		case o.database != nil:
			databases = append(databases, *o.database)
		case o.check != nil && o.kind == KindCertificate:
			certificates = append(certificates, *o.check)
		case o.check != nil && o.workload:
			rollouts = append(rollouts, *o.check)
		}
	}
	for _, list := range [][]Check{rollouts, certificates, databases} {
		sortChecks(list)
	}
	return rollouts, certificates, databases
}

func sortChecks(list []Check) {
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if a.Kind != b.Kind {
			return kindRank(a.Kind) < kindRank(b.Kind)
		}
		if a.Namespace != b.Namespace {
			return a.Namespace < b.Namespace
		}
		return a.Name < b.Name
	})
}
