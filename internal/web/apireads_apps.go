package web

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/apps"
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
	measured := false
	for _, pod := range s.Pods {
		if u, ok := usage[pod]; ok {
			measured = true
			cpu += u.CPUMillicores
			memory += u.MemoryBytes
		}
	}
	if measured {
		out.CPU, out.Memory = resources.CPUSize(cpu), resources.MemorySize(memory)
	}
	return out
}
