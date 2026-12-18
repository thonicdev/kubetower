package web

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/apps"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/metrics"
	"github.com/thonicdev/kubetower/internal/resources"
)

// The Applications section: the cluster's workloads grouped as what a person
// deployed as one thing (internal/apps), each with its health, its pods ready
// and wanted, its entry point, what it uses and its last rollout. Core
// navigation beside Helm, not an extra: it only groups lists the console
// already reads.
const (
	appsNavKey   = "apps"
	appsNavLabel = "Applications"
)

// appsNavGroup is Applications in the menu: a top-level entry, not a
// heading, at the head of the menu. Its link is marked namespaced, as Helm's
// is: the list is read by namespace, so the menu carries a namespace chosen
// on another list to it.
func appsNavGroup(cluster string) api.NavGroup {
	return api.NavGroup{Key: appsNavKey, Label: appsNavLabel, Entry: true, Items: refsOf([]navLink{{
		Label:      appsNavLabel,
		Href:       clusterPath(cluster) + "/" + appsNavKey,
		Namespaced: true,
	}})}
}

// Applications reads every namespace of the selection, or the cluster's
// whole when there is none, with the person's own rights (apps.Discover), and
// merges the reads: a Helm release over two selected namespaces is one
// application.
func (r apiReads) Applications(ctx context.Context, name string, namespaces []string) (api.AppReading, *api.Failure) {
	selection := make([]string, 0, len(namespaces))
	for _, namespace := range namespaces {
		if namespace != "" && !slices.Contains(selection, namespace) {
			selection = append(selection, namespace)
		}
	}
	scope := api.Scope{Cluster: name, Namespace: strings.Join(selection, ","), Resource: "apps", Verb: "list"}
	client, fail := r.client(name)
	if fail != nil {
		return api.AppReading{}, fail.Within(scope)
	}
	var clusterNamespaces []string
	if held := r.s.namespaceAnswer(ctx, name); held.state() == namespacesListed {
		clusterNamespaces = held.names
	}
	asked := selection
	if len(asked) == 0 {
		asked = []string{""}
	}
	reads := make([]apps.Discovery, 0, len(asked))
	for _, namespace := range asked {
		d, err := apps.Discover(ctx, r.s.gate, client, apps.Options{Namespace: namespace, ClusterNamespaces: clusterNamespaces})
		if err != nil {
			return api.AppReading{}, stateOf(err, scope)
		}
		reads = append(reads, d)
	}
	d := apps.Merge(reads)
	if wide := chooseNamespace(d.Kinds); wide != "" {
		// Too large, or too wide to narrow, across every namespace: the
		// applications drawn from the rest would be missing that kind's
		// workloads everywhere. A namespace is chosen instead.
		return api.AppReading{}, api.Fail(api.StateUnreadable, api.CodeNotSupportedHere,
			"choose a namespace: "+wide+" across every namespace is more than the console reads at once").Within(scope)
	}
	if fail := noWorkloadRead(d.Kinds); fail != nil {
		return api.AppReading{}, fail.Within(scope)
	}
	usage := r.appUsage(ctx, name, selection)
	now := time.Now()
	out := api.AppReading{Apps: make([]api.AppSummary, 0, len(d.Apps))}
	for _, a := range d.Apps {
		out.Apps = append(out.Apps, appSummaryOf(a, usage, now))
	}
	var narrowed []string
	for _, k := range d.Kinds {
		if k.State != apps.Read {
			out.Unread = append(out.Unread, api.AppPart{Kind: k.Kind, State: string(k.State), Note: k.Note})
		} else if k.Narrowed {
			narrowed = append(narrowed, k.Kind)
		}
	}
	if len(narrowed) > 0 {
		out.AccessNote = "You may not list " + joinWords(narrowed) +
			" in every namespace, so this shows only the namespaces where you may."
	}
	return out, nil
}

// chooseNamespace names the kinds read across every namespace that asked for
// a namespace, or "".
func chooseNamespace(kinds []apps.KindRead) string {
	var wide []string
	for _, k := range kinds {
		// A kind read for the card only costs a date, never the list.
		if k.State == apps.ChooseNamespace && !apps.IsSignal(k.Kind) {
			wide = append(wide, k.Kind)
		}
	}
	if len(wide) == 0 {
		return ""
	}
	return joinWords(wide)
}

// noWorkloadRead is the list's failure when not one kind of workload was
// read: no application can be drawn, so none is drawn as missing. Every one
// refused is the person's denial, as another list's.
func noWorkloadRead(kinds []apps.KindRead) *api.Failure {
	var refused, other []string
	for _, k := range kinds {
		if !apps.IsWorkload(k.Kind) {
			continue
		}
		switch k.State {
		case apps.Read:
			return nil
		case apps.Denied:
			refused = append(refused, k.Kind)
		default:
			other = append(other, k.Kind+" "+string(k.State))
		}
	}
	if len(refused)+len(other) == 0 {
		return nil
	}
	if len(other) == 0 {
		return api.Unreadable("you may not list " + joinWords(refused))
	}
	return api.Fail(api.StateUnreadable, api.CodeUnclassified, "no workload could be read: "+joinWords(append(refused, other...)))
}

// appUsage is what every pod of the selection is using, keyed
// "<namespace>/<name>", or nil where nothing measured it: an application's
// CPU and memory are then drawn as a dash, never as a zero.
func (r apiReads) appUsage(ctx context.Context, name string, selection []string) map[string]metrics.Usage {
	if r.s.usage == nil {
		return nil
	}
	if len(selection) == 0 {
		all, err := r.s.usage.PodUsage(ctx, name, "")
		if err != nil {
			return nil
		}
		return all
	}
	out := map[string]metrics.Usage{}
	for _, namespace := range selection {
		one, err := r.s.usage.PodUsage(ctx, name, namespace)
		if err != nil {
			continue
		}
		for pod, u := range one {
			out[metrics.Key(namespace, pod)] = u
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// appSummaryOf is one application as the list draws it. Its CPU and memory
// are its pods' measured figures summed, absent where none of its pods was
// measured.
func appSummaryOf(a apps.App, usage map[string]metrics.Usage, now time.Time) api.AppSummary {
	s := a.Status
	out := api.AppSummary{
		Name: a.Name, Origin: string(a.Origin), Namespace: a.Namespace, Namespaces: a.Namespaces,
		Health: string(s.Health), Workloads: s.Workloads, Ready: s.Ready, Desired: s.Desired,
		EntryUnread: s.EntryUnread, DeployedBy: s.DeployedBy,
	}
	if out.Namespaces == nil {
		out.Namespaces = []string{}
	}
	for _, p := range s.Unread {
		out.Unread = append(out.Unread, api.AppPart{Kind: p.Kind, Name: p.Name, State: string(p.State), Note: p.Note})
	}
	if s.Entry != nil {
		out.Entry = &api.AppEntry{Text: s.Entry.Text, Href: s.Entry.Href, Kind: s.Entry.Kind, Name: s.Entry.Name}
	}
	if !s.Deployed.IsZero() {
		at := s.Deployed
		out.DeployedAt = &at
		out.DeployedAge = resources.ShortDuration(now.Sub(at))
	}
	var cpu, memory int64
	measured := 0
	for _, pod := range s.Pods {
		if u, ok := usage[pod]; ok {
			measured++
			cpu += u.CPUMillicores
			memory += u.MemoryBytes
		}
	}
	if measured > 0 {
		out.CPU, out.Memory = resources.CPUSize(cpu), resources.MemorySize(memory)
		if measured < len(s.Pods) {
			// Summed over the pods measured only: said, never passed off
			// as the whole.
			out.Measured, out.Pods = &measured, ptrTo(len(s.Pods))
		}
	}
	return out
}

// Application reads the page of one application with the person's own
// rights: in the namespace that scopes its name and the ones the query adds,
// with the kinds the page alone shows (apps.Options.Detail). Its card is the
// list's (appSummaryOf); beside it, every member with what it is, the parts
// its health is aggregated over, and every entry point.
//
// Not found is `absent` only where every kind it would be read from was read:
// otherwise its workloads may be the ones not read, and it is `unreadable`.
func (r apiReads) Application(ctx context.Context, q api.AppQuery) (api.AppDetail, *api.Failure) {
	key := apps.Key{Origin: apps.Origin(q.Key.Origin), Name: q.Key.Name, Namespace: q.Key.Namespace}
	selection := []string{q.Key.Namespace}
	for _, namespace := range q.Namespaces {
		if namespace != "" && !slices.Contains(selection, namespace) {
			selection = append(selection, namespace)
		}
	}
	scope := api.Scope{Cluster: q.Cluster, Namespace: strings.Join(selection, ","), Resource: "apps", Name: q.Key.Name, Verb: "get"}
	client, fail := r.client(q.Cluster)
	if fail != nil {
		return api.AppDetail{}, fail.Within(scope)
	}
	d, err := r.pageDiscovery(ctx, q.Cluster, client, selection)
	if err != nil {
		return api.AppDetail{}, stateOf(err, scope)
	}
	if fail := noWorkloadRead(d.Kinds); fail != nil {
		return api.AppDetail{}, fail.Within(scope)
	}
	app, found := d.Find(key)
	if !found {
		var unread []string
		for _, k := range d.Kinds {
			if k.State != apps.Read && apps.IsWorkload(k.Kind) {
				unread = append(unread, k.Kind)
			}
		}
		if len(unread) > 0 {
			return api.AppDetail{}, api.Fail(api.StateUnreadable, api.CodeReadDenied,
				"no such application among what could be read: "+joinWords(unread)+" not read").Within(scope)
		}
		return api.AppDetail{}, api.Fail(api.StateAbsent, api.CodeNoSuchObject,
			"no application "+q.Key.Name+" ("+q.Key.Origin+") in "+strings.Join(selection, ", ")).Within(scope)
	}
	out := api.AppDetail{
		App:        appSummaryOf(app, r.appUsage(ctx, q.Cluster, usageScope(app.Namespaces)), time.Now()),
		Components: make([]api.AppComponent, 0, len(app.Members)),
		Entries:    make([]api.AppEntry, 0, len(app.Status.Entries)),
	}
	for _, m := range app.Members {
		out.Components = append(out.Components, appComponentOf(m))
	}
	for _, e := range app.Status.Entries {
		out.Entries = append(out.Entries, api.AppEntry{Text: e.Text, Href: e.Href, Kind: e.Kind, Name: e.Name})
	}
	out.Health = appHealthOf(app, d.Kinds)
	out.Actions = r.s.appActions(ctx, q.Cluster, app, d.Kinds)
	var narrowed []string
	for _, k := range d.Kinds {
		switch {
		case apps.IsSignal(k.Kind):
		case k.State != apps.Read:
			out.Unread = append(out.Unread, api.AppPart{Kind: k.Kind, State: string(k.State), Note: k.Note})
		case k.Narrowed:
			narrowed = append(narrowed, k.Kind)
		}
	}
	if len(narrowed) > 0 {
		out.AccessNote = "You may not list " + joinWords(narrowed) +
			" in every namespace, so this shows only the namespaces where you may."
	}
	return out, nil
}

// pageReadsApart is how many namespaces the page reads one by one: beyond,
// one read across the cluster costs less than a read per namespace.
const pageReadsApart = 3

// pageDiscovery reads the page's namespaces: each apart while they are few,
// else the whole cluster at once, kept to those namespaces before anything
// is grouped - and apart after all where a kind is too large to read across
// the cluster.
func (r apiReads) pageDiscovery(ctx context.Context, name string, client *cluster.Client, selection []string) (apps.Discovery, error) {
	if len(selection) > pageReadsApart {
		var clusterNamespaces []string
		if held := r.s.namespaceAnswer(ctx, name); held.state() == namespacesListed {
			clusterNamespaces = held.names
		}
		d, err := apps.Discover(ctx, r.s.gate, client,
			apps.Options{ClusterNamespaces: clusterNamespaces, Detail: true, Only: selection})
		if err != nil || chooseNamespace(d.Kinds) == "" {
			return apps.Merge([]apps.Discovery{d}), err
		}
	}
	reads := make([]apps.Discovery, 0, len(selection))
	for _, namespace := range selection {
		d, err := apps.Discover(ctx, r.s.gate, client, apps.Options{Namespace: namespace, Detail: true})
		if err != nil {
			return apps.Discovery{}, err
		}
		reads = append(reads, d)
	}
	return apps.Merge(reads), nil
}

// usageScope is the namespaces an application's usage is asked in: its own
// while they are few, every namespace at once beyond.
func usageScope(namespaces []string) []string {
	if len(namespaces) > pageReadsApart {
		return nil
	}
	return namespaces
}

// appResources is each kind an application holds as the console's addresses
// spell it. A kind not here has no page in the console, and is drawn
// without a link.
var appResources = map[string]string{
	apps.KindDeployment: "deployments", apps.KindStatefulSet: "statefulsets", apps.KindDaemonSet: "daemonsets",
	apps.KindCronJob: "cronjobs", apps.KindPod: "pods", apps.KindJob: "jobs", apps.KindReplicaSet: "replicasets",
	apps.KindService: "services", apps.KindIngress: "ingresses", apps.KindPVC: "persistentvolumeclaims",
	apps.KindSecret: "secrets", apps.KindNetworkPolicy: "networkpolicies",
	apps.KindHTTPRoute:   apps.HTTPRouteResource.Resource + "." + apps.HTTPRouteResource.Group,
	apps.KindCertificate: apps.CertificateResource.Resource + "." + apps.CertificateResource.Group,
}

// appComponentOf is one member as the page draws it. A Secret is its name
// and nothing else: no member's facts carry a value.
func appComponentOf(m apps.Member) api.AppComponent {
	f := m.Facts
	c := api.AppComponent{
		Kind: m.Kind, Namespace: m.Namespace, Name: m.Name, Resource: appResources[m.Kind], Via: string(m.Via),
		Images: f.Images, Chart: f.Chart, State: f.State, Hosts: f.Hosts,
	}
	// A pod's controller named Cluster is a CloudNativePG cluster only where
	// one was read for it.
	if m.Kind == apps.KindDatabase && f.Check != nil && f.Check.Kind == apps.KindDatabase {
		c.Resource = apps.DatabaseResource.Resource + "." + apps.DatabaseResource.Group
	}
	if f.Counted {
		ready, desired := f.Ready, f.Desired
		c.Ready, c.Desired, c.Pods = &ready, &desired, string(f.Pods)
	}
	for _, k := range m.SharedWith {
		c.SharedWith = append(c.SharedWith, api.AppKey{Origin: string(k.Origin), Namespace: k.Namespace, Name: k.Name})
	}
	if f.Check != nil {
		item := checkItemOf(*f.Check)
		c.Check = &item
	}
	return c
}

func checkItemOf(c apps.Check) api.AppCheckItem {
	return api.AppCheckItem{Kind: c.Kind, Namespace: c.Namespace, Name: c.Name, State: string(c.State), Text: c.Text}
}

// The parts an application's health is aggregated over, and the kinds each
// is read from: one of them not read leaves the part unreadable.
var appHealthParts = []struct {
	part  string
	kinds []string
}{
	{"pods", nil}, // the card's own reading (apps.Status.Unread)
	{"rollouts", []string{apps.KindDeployment, apps.KindStatefulSet, apps.KindDaemonSet}},
	{"certificates", []string{apps.KindCertificate}},
	// A cluster is found through its pods: pods not read hide it too.
	{"databases", []string{apps.KindDatabase, apps.KindPod}},
}

// appHealthOf is the four parts of an application's health: its pods as its
// card reads them, then each rollout, Certificate and database cluster, each
// part with the kinds it could not be read from.
func appHealthOf(app apps.App, kinds []apps.KindRead) []api.AppCheck {
	s := app.Status
	byKind := map[string]apps.KindRead{}
	for _, k := range kinds {
		byKind[k.Kind] = k
	}
	out := make([]api.AppCheck, 0, len(appHealthParts))
	for _, p := range appHealthParts {
		c := api.AppCheck{Part: p.part, Items: []api.AppCheckItem{}}
		var items []apps.Check
		switch p.part {
		case "pods":
			c.Health = string(s.Health)
			for _, m := range app.Members {
				if !m.Facts.Counted {
					continue
				}
				c.Items = append(c.Items, api.AppCheckItem{Kind: m.Kind, Namespace: m.Namespace, Name: m.Name,
					State: string(m.Facts.Pods), Text: strconv.Itoa(m.Facts.Ready) + "/" + strconv.Itoa(m.Facts.Desired)})
			}
			for _, u := range s.Unread {
				c.Unread = append(c.Unread, api.AppPart{Kind: u.Kind, Name: u.Name, State: string(u.State), Note: u.Note})
			}
		case "rollouts":
			items = s.Rollouts
		case "certificates":
			items = s.Certificates
		case "databases":
			items = s.Databases
		}
		for _, item := range items {
			c.Items = append(c.Items, checkItemOf(item))
		}
		for _, kind := range p.kinds {
			if k, ok := byKind[kind]; ok && k.State != apps.Read {
				c.Unread = append(c.Unread, api.AppPart{Kind: k.Kind, State: string(k.State), Note: k.Note})
			}
		}
		out = append(out, c)
	}
	return out
}

func ptrTo[T any](v T) *T { return &v }
