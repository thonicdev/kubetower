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
	scope := r.groupScope(ctx, name, namespaces)
	if !ok {
		return r.customGroupPage(ctx, name, group, client, scope)
	}
	read, err := page(ctx, r.s.gate, client, scope, r.headingKinds(ctx, name)[group])
	if err != nil {
		return api.GroupPage{}, stateOf(err, api.Scope{Cluster: name, Verb: "list"})
	}
	return groupPageOf(name, read), nil
}

// groupScope is the namespaces a page counts in.
func (r apiReads) groupScope(ctx context.Context, name string, namespaces []string) resources.Scope {
	return resources.Scope{Chosen: namespaces, All: sync.OnceValue(func() []string {
		// Only a fresh reading may say that a person may list a kind nowhere.
		if held := r.s.namespaceAnswer(ctx, name); held.state() == namespacesListed {
			return held.names
		}
		return nil
	})}
}

// headingKinds is the kinds the menu lists, by heading: the console's, and the
// project's that discovery adds, ControllerRevisions for one.
func (r apiReads) headingKinds(ctx context.Context, name string) map[string][]overview.GroupKind {
	project, unserved, _ := r.s.projectNav(ctx, name)
	out := map[string][]overview.GroupKind{}
	for _, d := range resources.Kinds() {
		if q, ok := d.ListQuestion(); ok && !slices.Contains(unserved, d.Kind) {
			out[navKey(d.Group)] = append(out[navKey(d.Group)], overview.GroupKind{Slug: d.Kind, Question: q})
		}
	}
	for _, d := range project {
		out[navKey(d.Section)] = append(out[navKey(d.Section)], overview.GroupKind{Slug: d.Slug(), Question: definitionQuestion(d)})
	}
	return out
}

// customGroupPage is the page of Custom Resources, a tile per API group, or of one
// API group, a tile per kind. Both come from the definitions the menu holds, so
// the page has the menu's kinds and lists the definitions no second time.
func (r apiReads) customGroupPage(ctx context.Context, name, group string, client *cluster.Client, scope resources.Scope) (api.GroupPage, *api.Failure) {
	if group == navKey(customNavLabel) {
		definitions, _, known, fail := r.customDefinitions(ctx, name, client, func(string, string) bool { return true })
		if fail != nil {
			return api.GroupPage{}, fail
		}
		return groupPageOf(name, overview.DefinitionsGroup(definitions, known)), nil
	}
	read, fail := r.customKinds(ctx, name, client, scope, func(_, of string) bool { return of == group })
	if fail != nil {
		return api.GroupPage{}, fail
	}
	if len(read.Tiles) == 0 {
		return api.GroupPage{}, api.Fail(api.StateAbsent, api.CodeNotInstalled, "this cluster has no kinds in the API group "+group)
	}
	return groupPageOf(name, read), nil
}

// customKinds counts the custom resources wanted, each a slug and its API group.
func (r apiReads) customKinds(ctx context.Context, name string, client *cluster.Client, scope resources.Scope, wanted func(slug, group string) bool) (overview.Group, *api.Failure) {
	definitions, kinds, known, fail := r.customDefinitions(ctx, name, client, wanted)
	if fail != nil || len(kinds) == 0 {
		return overview.Group{}, fail
	}
	read, err := overview.CustomKindsGroup(ctx, r.s.gate, client, scope, kinds, definitions, known)
	if err != nil {
		return overview.Group{}, stateOf(err, api.Scope{Cluster: name, Verb: "list"})
	}
	return read, nil
}

// customDefinitions is the definitions the menu holds, of the kinds wanted that
// the person may list. known is whether the person may read their state.
func (r apiReads) customDefinitions(ctx context.Context, name string, client *cluster.Client, wanted func(slug, group string) bool) (definitions []overview.Definition, kinds []overview.GroupKind, known bool, fail *api.Failure) {
	served, err := r.s.custom.Definitions(ctx, client)
	if err != nil {
		return nil, nil, false, stateOf(err, api.Scope{Cluster: name, Resource: "customresourcedefinitions", Verb: "list"})
	}
	served, _ = r.s.listableDefinitions(ctx, name, thirdParty(served))
	for _, d := range served {
		if !wanted(d.Slug(), d.Group) {
			continue
		}
		definitions = append(definitions, overview.Definition{Name: d.Slug(), APIGroup: d.Group,
			Unready: d.Unready, NameConflict: d.NameConflict, Deleting: d.Deleting, Since: d.Since})
		kinds = append(kinds, overview.GroupKind{Slug: d.Slug(), Question: definitionQuestion(d)})
	}
	// The kinds are the menu's, and the state of their definitions the person's
	// to read or not.
	known = r.s.gate.Check(ctx, name, resources.ClusterScoped("apiextensions.k8s.io", "v1", "customresourcedefinitions").Attrs) == nil
	return definitions, kinds, known, nil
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
		kind := api.GroupKind{Total: tile.Total, More: tile.More, Note: tile.Note, Unread: tile.Unread, Wrong: make([]api.WrongCount, 0, len(tile.Wrong))}
		for _, wrong := range tile.Wrong {
			kind.Wrong = append(kind.Wrong, api.WrongCount{Count: wrong.Count, Word: wrong.Word, Tone: toneOf(wrong.Class)})
		}
		out.Kinds[tile.Slug] = api.Data(kind)
	}
	return out
}
