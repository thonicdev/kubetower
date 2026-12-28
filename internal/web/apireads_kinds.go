package web

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/overview"
)

// verdictNeeds is the lists a kind's verdict is read from besides its own: an
// Ingress has no backend when its Service is not there. They are read with the
// kind, so its tile says what the page of its heading says, and get no tile.
var verdictNeeds = map[string][]string{
	"services":               {"endpointslices"},
	"ingresses":              {"services"},
	"rolebindings":           {"roles", "clusterroles", "serviceaccounts"},
	"clusterrolebindings":    {"clusterroles", "serviceaccounts"},
	"persistentvolumeclaims": {"storageclasses"},
}

// KindFigures reads the tiles of the kinds asked for, wherever the menu lists
// them, by the functions of their headings' pages. Nothing else is listed but
// what their verdicts need. A kind that is not served is left out.
func (r apiReads) KindFigures(ctx context.Context, name string, slugs, namespaces []string) (api.KindFigures, *api.Failure) {
	if fail := freshRefusal(r.s, name, time.Now()); fail != nil {
		return api.KindFigures{}, fail
	}
	client, fail := r.client(name)
	if fail != nil {
		return api.KindFigures{}, fail
	}
	now := time.Now()
	out := api.KindFigures{CollectedAt: &now, Kinds: map[string]api.Value[api.GroupKind]{}}
	scope := r.groupScope(ctx, name, namespaces)
	var seen access.Visible
	keep := func(read overview.Group) {
		// Only the tiles asked for: a list read for a verdict is not one.
		read.Tiles = slices.DeleteFunc(read.Tiles, func(t overview.GroupTile) bool { return !slices.Contains(slugs, t.Slug) })
		for slug, kind := range groupPageOf(name, read).Kinds {
			out.Kinds[slug] = kind
		}
		seen.Narrowed = seen.Narrowed || read.Access.Narrowed
		seen.Unreviewed = seen.Unreviewed || read.Access.Unreviewed
	}
	// One heading after another, so a person with many favorites asks the cluster
	// for no more at once than one page does.
	filed := map[string]bool{}
	for heading, kinds := range r.headingKinds(ctx, name) {
		var asked []overview.GroupKind
		var needed []string
		for _, kind := range kinds {
			if slices.Contains(slugs, kind.Slug) {
				filed[kind.Slug] = true
				needed = append(append(needed, kind.Slug), verdictNeeds[kind.Slug]...)
			}
		}
		for _, kind := range kinds {
			if slices.Contains(needed, kind.Slug) {
				asked = append(asked, kind)
			}
		}
		if len(asked) == 0 {
			continue
		}
		page := groupPages[heading]
		if page == nil {
			page = overview.ClusterKinds
		}
		read, err := page(ctx, r.s.gate, client, scope, asked)
		if err != nil {
			return api.KindFigures{}, stateOf(err, api.Scope{Cluster: name, Verb: "list"})
		}
		keep(read)
	}
	// What is left is a custom resource, or no kind at all.
	custom := slices.DeleteFunc(slices.Clone(slugs), func(slug string) bool { return filed[slug] || !strings.Contains(slug, ".") })
	if len(custom) > 0 {
		read, fail := r.customKinds(ctx, name, client, scope, func(slug, _ string) bool { return slices.Contains(custom, slug) })
		if fail != nil {
			for _, slug := range custom {
				out.Kinds[slug] = api.ValueFailed[api.GroupKind](fail.State, fail.Reason)
			}
		} else {
			keep(read)
		}
	}
	out.AccessNote = groupAccessNote(seen)
	return out, nil
}
