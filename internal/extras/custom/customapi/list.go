package customapi

import (
	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/extras/custom"
)

// List is every installed extra and every proposal of store, in id order, as
// the API draws them: Settings' list, and what `kubetower mcp` reads of it.
// A state file that cannot be read is an error (custom.ErrStateUnreadable),
// never an empty list: nothing listed would read as nothing installed.
func List(store *custom.Store) (api.CustomExtraList, error) {
	if err := store.Unreadable(); err != nil {
		return api.CustomExtraList{}, err
	}
	all := store.Load()
	installed := map[string]custom.Extra{}
	for _, e := range all {
		if e.State != custom.StateReview {
			installed[e.ID] = e
		}
	}
	out := api.CustomExtraList{Items: make([]api.CustomExtra, 0, len(all))}
	for _, e := range all {
		out.Items = append(out.Items, Extra(e, installed))
	}
	return out, nil
}

// Extra is one extra as the API draws it. installed holds the installed
// extras by id, for a proposal's difference; nil skips it.
func Extra(e custom.Extra, installed map[string]custom.Extra) api.CustomExtra {
	out := api.CustomExtra{
		ID: e.ID, Name: e.ID, Version: e.Version, Origin: string(e.Origin), SHA256: e.SHA256,
		State: string(e.State), Reasons: reasonsOf(e.Reasons),
	}
	if !e.InstalledAt.IsZero() {
		at := e.InstalledAt
		out.InstalledAt = &at
	}
	if e.ProposedAt != nil {
		at := *e.ProposedAt
		out.ProposedAt = &at
	}
	m := e.Manifest
	if e.State == custom.StateReview {
		m = e.Proposed
		if before, ok := installed[e.ID]; ok {
			out.Updates = before.Version
			d := diffOf(custom.Compare(before.Manifest, m))
			out.Diff = &d
		}
	}
	if m != nil {
		out.Name = m.Name
		out.Manifest = manifestOf(m)
	}
	if u := e.Update; u != nil {
		out.Update = &api.CustomUpdate{
			Version: u.Version, SHA256: u.SHA256, State: string(u.State), Reasons: reasonsOf(u.Reasons),
			Diff: diffOf(u.Diff),
		}
		if u.Manifest != nil {
			out.Update.Manifest = manifestOf(u.Manifest)
		}
	}
	return out
}

func reasonsOf(reasons []custom.Reason) []string {
	if len(reasons) == 0 {
		return nil
	}
	out := make([]string, len(reasons))
	for i, r := range reasons {
		out[i] = r.String()
	}
	return out
}

func manifestOf(m *custom.Manifest) *api.CustomManifest {
	out := &api.CustomManifest{
		Queries: queriesOf(m.Sources.Prometheus),
		Kinds:   kindsOf(m.Sources.Kinds),
		Views:   make([]api.CustomViewDecl, 0, len(m.Views)),
	}
	for _, v := range m.Views {
		out.Views = append(out.Views, api.CustomViewDecl{
			ID: v.ID, Title: v.Title, Widget: string(v.Widget), Source: v.Source,
			Columns: v.Columns, LabelSelector: v.LabelSelector,
		})
	}
	return out
}

func queriesOf(qs []custom.PromQuery) []api.CustomQuery {
	out := make([]api.CustomQuery, 0, len(qs))
	for _, q := range qs {
		out = append(out, api.CustomQuery{ID: q.ID, Query: q.Query, Range: q.Range, Step: q.Step})
	}
	return out
}

func kindsOf(ks []custom.Kind) []api.CustomKind {
	out := make([]api.CustomKind, 0, len(ks))
	for _, k := range ks {
		out = append(out, api.CustomKind{ID: k.ID, Group: k.Group, Version: k.Version, Resource: k.Resource, Namespace: k.Namespace})
	}
	return out
}

func diffOf(d custom.Diff) api.CustomDiff {
	return api.CustomDiff{
		AddedQueries: queriesOf(d.AddedQueries), RemovedQueries: queriesOf(d.RemovedQueries),
		AddedKinds: kindsOf(d.AddedKinds), RemovedKinds: kindsOf(d.RemovedKinds),
	}
}

// Preview is what a draft's query answered, as the API hands it over.
func Preview(p custom.Preview) api.CustomPreview {
	out := api.CustomPreview{Query: p.Query, Kind: string(p.Kind), Total: p.Total, Start: p.Start, End: p.End, Warnings: p.Warnings,
		Series: make([]api.CustomPreviewSeries, 0, len(p.Series))}
	for _, s := range p.Series {
		points := make([]api.CustomPreviewPoint, len(s.Points))
		for i, at := range s.Points {
			points[i] = api.CustomPreviewPoint{T: at.T, V: at.V}
		}
		out.Series = append(out.Series, api.CustomPreviewSeries{Labels: s.Labels, LabelsCut: s.LabelsCut, Samples: s.Samples, Points: points})
	}
	return out
}
