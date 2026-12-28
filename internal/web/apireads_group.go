package web

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/overview"
	"github.com/thonicdev/kubetower/internal/resources"
)

// groupPages are the headings that have a page, by menu key.
var groupPages = map[string]func(context.Context, *access.Gate, *cluster.Client, resources.Scope, []overview.GroupKind) (overview.Group, error){
	"workloads":      overview.WorkloadsGroup,
	"network":        overview.NetworkGroup,
	"configuration":  overview.ConfigurationGroup,
	"access-control": overview.AccessControlGroup,
	"storage":        overview.StorageGroup,
}

// GroupPage reads the page of one of the menu's headings, for the kinds the
// menu lists under it. Nothing reads it but the page, while it is open.
func (r apiReads) GroupPage(ctx context.Context, name, group string, namespaces []string) (api.GroupPage, *api.Failure) {
	page, ok := groupPages[group]
	// The page of Custom Resources, or of one of its API groups: a domain name,
	// which no heading's key is.
	if custom := group == navKey(customNavLabel) || strings.Contains(group, "."); !ok && !custom {
		return api.GroupPage{}, api.Fail(api.StateAbsent, api.CodeNotInstalled, "this heading has no page of its own")
	}
	if fail := freshRefusal(r.s, name, time.Now()); fail != nil {
		return api.GroupPage{}, fail
	}
	client, fail := r.client(name)
	if fail != nil {
		return api.GroupPage{}, fail
	}
	scope := resources.Scope{Chosen: namespaces, All: sync.OnceValue(func() []string {
		// Only a fresh reading may say that a person may list a kind nowhere.
		if held := r.s.namespaceAnswer(ctx, name); held.state() == namespacesListed {
			return held.names
		}
		return nil
	})}
	if !ok {
		return r.customGroupPage(ctx, name, group, client, scope)
	}
	project, unserved, _ := r.s.projectNav(ctx, name)
	var kinds []overview.GroupKind
	for _, d := range resources.Kinds() {
		if q, ok := d.ListQuestion(); ok && navKey(d.Group) == group && !slices.Contains(unserved, d.Kind) {
			kinds = append(kinds, overview.GroupKind{Slug: d.Kind, Question: q})
		}
	}
	// And the project's kinds discovery adds under the heading, ControllerRevisions
	// for one: they are rows of the menu like the others.
	for _, d := range project {
		if navKey(d.Section) == group {
			kinds = append(kinds, overview.GroupKind{Slug: d.Slug(), Question: definitionQuestion(d)})
		}
	}
	read, err := page(ctx, r.s.gate, client, scope, kinds)
	if err != nil {
		return api.GroupPage{}, stateOf(err, api.Scope{Cluster: name, Verb: "list"})
	}
	return groupPageOf(name, read), nil
}

// customGroupPage is the page of Custom Resources, a tile per API group, or of one
// API group, a tile per kind. Both come from the definitions the menu holds, so
// the page has the menu's kinds and lists the definitions no second time.
func (r apiReads) customGroupPage(ctx context.Context, name, group string, client *cluster.Client, scope resources.Scope) (api.GroupPage, *api.Failure) {
	served, err := r.s.custom.Definitions(ctx, client)
	if err != nil {
		return api.GroupPage{}, stateOf(err, api.Scope{Cluster: name, Resource: "customresourcedefinitions", Verb: "list"})
	}
	served, _ = r.s.listableDefinitions(ctx, name, thirdParty(served))
	whole := group == navKey(customNavLabel)
	var definitions []overview.Definition
	var kinds []overview.GroupKind
	for _, d := range served {
		if !whole && d.Group != group {
			continue
		}
		definitions = append(definitions, overview.Definition{Name: d.Slug(), APIGroup: d.Group,
			Unready: d.Unready, NameConflict: d.NameConflict, Deleting: d.Deleting, Since: d.Since})
		kinds = append(kinds, overview.GroupKind{Slug: d.Slug(), Question: definitionQuestion(d)})
	}
	// The kinds are the menu's, and the state of their definitions the person's
	// to read or not.
	known := r.s.gate.Check(ctx, name, resources.ClusterScoped("apiextensions.k8s.io", "v1", "customresourcedefinitions").Attrs) == nil
	if whole {
		return groupPageOf(name, overview.DefinitionsGroup(definitions, known)), nil
	}
	if len(kinds) == 0 {
		return api.GroupPage{}, api.Fail(api.StateAbsent, api.CodeNotInstalled, "this cluster has no kinds in the API group "+group)
	}
	read, err := overview.CustomKindsGroup(ctx, r.s.gate, client, scope, kinds, definitions, known)
	if err != nil {
		return api.GroupPage{}, stateOf(err, api.Scope{Cluster: name, Verb: "list"})
	}
	return groupPageOf(name, read), nil
}

// groupAccessNote is overviewAccessNote for a page that holds counts and no
// events or nodes.
func groupAccessNote(seen access.Visible) string {
	switch {
	case seen.Narrowed:
		return "You may not list every kind of this page in every namespace: such a kind is counted in those where you may."
	case seen.Unreviewed:
		return "A namespace whose access review could not be made is left out of what this page counts."
	}
	return ""
}

// groupPageOf puts each kind in its own envelope, so a refused list is a refused
// tile and not an empty one.
func groupPageOf(name string, read overview.Group) api.GroupPage {
	collected := read.Collected
	out := api.GroupPage{
		CollectedAt: &collected,
		Kinds:       make(map[string]api.Value[api.GroupKind], len(read.Tiles)),
		Trouble:     api.Items(troubleEntries(name, read.Trouble)),
		Partial:     read.Partial,
		AccessNote:  groupAccessNote(read.Access),
	}
	for _, tile := range read.Tiles {
		if fail := stateOf(tile.Err, api.Scope{Cluster: name, Resource: tile.Slug, Verb: "list"}); fail != nil {
			out.Kinds[tile.Slug] = api.ValueFailed[api.GroupKind](fail.State, fail.Reason)
			continue
		}
		kind := api.GroupKind{Total: tile.Total, More: tile.More, Note: tile.Note, Wrong: make([]api.WrongCount, 0, len(tile.Wrong))}
		for _, wrong := range tile.Wrong {
			kind.Wrong = append(kind.Wrong, api.WrongCount{Count: wrong.Count, Word: wrong.Word, Tone: toneOf(wrong.Class)})
		}
		out.Kinds[tile.Slug] = api.Data(kind)
	}
	return out
}
