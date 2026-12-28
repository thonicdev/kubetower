package overview

import (
	"context"
	"time"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/resources"
)

const definitionsSlug = "customresourcedefinitions.apiextensions.k8s.io"

// Definition is what a page says of a kind the cluster defines.
type Definition struct {
	// Name is the definition's own, `certificates.cert-manager.io`.
	Name     string
	APIGroup string
	// Unready is why the kind is not established; empty where it is.
	Unready string
	// NameConflict is why one of its names was refused, the kind served all the same.
	NameConflict string
	Deleting     bool
	Since        time.Time
}

// DefinitionsGroup is the page of the menu's Custom Resources heading: a tile per
// API group, with how many kinds it holds. known is whether the person may list
// the definitions, whose state is told to nobody else.
func DefinitionsGroup(definitions []Definition, known bool) Group {
	out := Group{Collected: time.Now(), Partial: !known}
	at := map[string]int{}
	found := map[string][]Trouble{}
	for _, d := range definitions {
		i, seen := at[d.APIGroup]
		if !seen {
			i = len(out.Tiles)
			at[d.APIGroup] = i
			out.Tiles = append(out.Tiles, GroupTile{Slug: d.APIGroup})
		}
		out.Tiles[i].Total++
		if row, wrong := definitionTrouble(d, out.Collected); known && wrong {
			found[d.APIGroup] = append(found[d.APIGroup], row)
			out.Trouble = append(out.Trouble, row)
		}
	}
	for i := range out.Tiles {
		out.Tiles[i].Wrong = byWord(found[out.Tiles[i].Slug], rowWord)
	}
	sortTrouble(out.Trouble)
	return out
}

// CustomKindsGroup is the page of one API group: a count of each of its kinds,
// and what is wrong with their definitions.
func CustomKindsGroup(ctx context.Context, gate *access.Gate, client *cluster.Client, scope resources.Scope, kinds []GroupKind,
	definitions []Definition, known bool) (Group, error) {
	g, err := readGroup(ctx, gate, client, scope, kinds, func(resources.Reader, string) map[string]groupList { return nil })
	if err != nil {
		return Group{}, err
	}
	g.Partial = !known
	for _, d := range definitions {
		row, wrong := definitionTrouble(d, g.Collected)
		if !known || !wrong {
			continue
		}
		g.Trouble = append(g.Trouble, row)
		if i, ok := g.at[d.Name]; ok {
			g.Tiles[i].Wrong = byWord([]Trouble{row}, rowWord)
		}
	}
	return g.done(), nil
}

func definitionTrouble(d Definition, now time.Time) (Trouble, bool) {
	row := Trouble{Kind: "CustomResourceDefinition", Slug: definitionsSlug, Name: d.Name}
	switch {
	case d.Deleting:
		row.Word, row.Detail, row.Class = "being deleted", "Deleting", ClassWarn
	case d.Unready != "":
		row.Word, row.Detail, row.Class = "not established", d.Unready, ClassBad
	case d.NameConflict != "":
		row.Word, row.Detail, row.Class = "name conflict", d.NameConflict, ClassWarn
	default:
		return Trouble{}, false
	}
	return dated(row, d.Since, now), true
}
