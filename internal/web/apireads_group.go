package web

import (
	"context"
	"time"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/overview"
	"github.com/thonicdev/kubetower/internal/resources"
)

// groupPages are the headings that have a page, by menu key.
var groupPages = map[string]func(context.Context, *access.Gate, *cluster.Client, []string, []overview.GroupKind) (overview.Group, error){
	"workloads": overview.WorkloadsGroup,
	"network":   overview.NetworkGroup,
}

// GroupPage reads the page of one of the menu's headings, for the kinds the
// menu lists under it. Nothing reads it but the page, while it is open.
func (r apiReads) GroupPage(ctx context.Context, name, group string, namespaces []string) (api.GroupPage, *api.Failure) {
	page, ok := groupPages[group]
	if !ok {
		return api.GroupPage{}, api.Fail(api.StateAbsent, api.CodeNotInstalled, "this heading has no page of its own")
	}
	if fail := freshRefusal(r.s, name, time.Now()); fail != nil {
		return api.GroupPage{}, fail
	}
	client, fail := r.client(name)
	if fail != nil {
		return api.GroupPage{}, fail
	}
	var kinds []overview.GroupKind
	for _, d := range resources.Kinds() {
		if q, ok := d.ListQuestion(); ok && navKey(d.Group) == group {
			kinds = append(kinds, overview.GroupKind{Slug: d.Kind, Question: q})
		}
	}
	// And the project's kinds discovery adds under the heading, ControllerRevisions
	// for one: they are rows of the menu like the others.
	project, _, _ := r.s.projectNav(ctx, name)
	for _, d := range project {
		if navKey(d.Section) == group {
			kinds = append(kinds, overview.GroupKind{Slug: d.Slug(), Question: definitionQuestion(d)})
		}
	}
	read, err := page(ctx, r.s.gate, client, namespaces, kinds)
	if err != nil {
		return api.GroupPage{}, stateOf(err, api.Scope{Cluster: name, Verb: "list"})
	}
	return groupPageOf(name, read), nil
}

// groupPageOf puts each kind in its own envelope, so a refused list is a refused
// tile and not an empty one.
func groupPageOf(name string, read overview.Group) api.GroupPage {
	collected := read.Collected
	out := api.GroupPage{
		CollectedAt: &collected,
		Kinds:       make(map[string]api.Value[api.GroupKind], len(read.Tiles)),
		Trouble:     api.Items(troubleEntries(name, read.Trouble)),
		AccessNote:  overviewAccessNote(read.Access),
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
