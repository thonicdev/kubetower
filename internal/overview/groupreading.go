package overview

import (
	"context"
	"fmt"
	"slices"
	"time"

	corev1 "k8s.io/api/core/v1"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/resources"
)

// groupReading is a heading's page being read: the lists the page grades, whole,
// and a count of every other kind.
type groupReading struct {
	Group
	r     resources.Reader
	scope resources.Scope
	kinds []GroupKind
	seen  []access.Visible
	at    map[string]int
}

// groupList is one kind read whole. read fills what the page grades, and held is
// how many of them are in the namespaces shown, once every list has answered.
type groupList struct {
	read func() (access.Visible, error)
	held func() int
}

// groupInFlight is how many kinds a page reads at once, as many as the menu does
// (occupancyInFlight in internal/web): an API group may hold dozens, and the page
// is read again every few seconds while it is open.
const groupInFlight = 8

// readGroup reads the kinds of a page. lists is given the one namespace asked
// for, empty for every one, and answers the kinds read whole, by slug.
func readGroup(ctx context.Context, gate *access.Gate, client *cluster.Client, scope resources.Scope, kinds []GroupKind,
	lists func(r resources.Reader, namespace string) map[string]groupList) (*groupReading, error) {
	if client == nil || client.Clients == nil {
		return nil, fmt.Errorf("no client for this cluster")
	}
	g := &groupReading{Group: Group{Collected: time.Now(), Tiles: make([]GroupTile, len(kinds))},
		r: resources.ReaderFor(gate, client), scope: scope, kinds: kinds,
		seen: make([]access.Visible, len(kinds)), at: make(map[string]int, len(kinds))}
	namespace := ""
	if len(scope.Chosen) == 1 {
		namespace = scope.Chosen[0]
	}
	whole := lists(g.r, namespace)
	tasks, slots := make([]task, 0, len(kinds)), make(chan struct{}, groupInFlight)
	for i, kind := range kinds {
		tile, visible := &g.Tiles[i], &g.seen[i]
		tile.Slug = kind.Slug
		g.at[kind.Slug] = i
		read := func() {
			tile.Total, tile.More, *visible, tile.Err = resources.CountObjects(ctx, g.r, kind.Question, scope)
		}
		if list, ok := whole[kind.Slug]; ok {
			read = func() { *visible, tile.Err = list.read() }
		}
		tasks = append(tasks, guard(&tile.Err, "the list of "+kind.Slug, func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			read()
		}))
	}
	gather(tasks...)
	held := make(map[string]int, len(whole))
	for slug, list := range whole {
		held[slug] = list.held()
	}
	g.settle(ctx, g.r, scope, kinds, g.seen, held, nil)
	return g, nil
}

// ClusterKinds is the figures of the Cluster heading's kinds, whose page is not a
// group's: the Nodes graded as the cluster's page grades them, the others counted.
func ClusterKinds(ctx context.Context, gate *access.Gate, client *cluster.Client, scope resources.Scope, kinds []GroupKind) (Group, error) {
	var nodes []corev1.Node
	g, err := readGroup(ctx, gate, client, scope, kinds, func(r resources.Reader, _ string) map[string]groupList {
		return map[string]groupList{"nodes": shown(&nodes, scope, nil, func() (list []corev1.Node, _ access.Visible, err error) {
			list, err = listNodes(ctx, r)
			return list, access.Visible{}, err
		})}
	})
	if err != nil {
		return Group{}, err
	}
	g.answered("nodes", func(t *GroupTile) []Trouble {
		var found []Trouble
		for i := range nodes {
			if nodeHealthy(&nodes[i]) {
				continue
			}
			status, class := nodeStatus(&nodes[i])
			if class == ClassOK {
				// Ready, and under pressure: about to evict something.
				status, class = notableConditions(&nodes[i])[0].Type, ClassWarn
			}
			found = append(found, Trouble{Kind: "Node", Name: nodes[i].Name, Detail: status, Word: status, Class: class})
		}
		t.Total, t.Wrong = len(nodes), byWord(found, rowWord)
		return found
	})
	return g.done(), nil
}

// shown is a list of a page: read by list, kept to the namespaces chosen.
func shown[T any](into *[]T, scope resources.Scope, namespaceOf func(*T) string, list func() ([]T, access.Visible, error)) groupList {
	return groupList{
		read: func() (seen access.Visible, err error) {
			*into, seen, err = list()
			return seen, err
		},
		held: func() int {
			if namespaceOf != nil && len(scope.Chosen) > 1 {
				*into = within(*into, scope.Chosen, namespaceOf)
			}
			return len(*into)
		},
	}
}

// answered runs fill for a kind that is on the page and was read.
func (g *groupReading) answered(slug string, fill func(*GroupTile) []Trouble) {
	if i, ok := g.at[slug]; ok && g.Tiles[i].Err == nil {
		g.Trouble = append(g.Trouble, fill(&g.Tiles[i])...)
	}
}

// unread is a kind this page could not read.
func (g *groupReading) unread(slug string) bool {
	i, ok := g.at[slug]
	return !ok || g.Tiles[i].Err != nil
}

// knows is whether a list can be believed when it holds nothing for an object of
// namespace: it was read, for that namespace. holds is the namespaces it has
// something in, which is all that is certain of a list that was narrowed.
func (g *groupReading) knows(slug, namespace string, holds map[string]bool) bool {
	if g.unread(slug) || (namespace != "" && len(g.scope.Chosen) > 0 && !slices.Contains(g.scope.Chosen, namespace)) {
		return false
	}
	return !g.seen[g.at[slug]].Filtered() || holds[namespace]
}

// done is the page, worst first.
func (g *groupReading) done() Group {
	sortTrouble(g.Trouble)
	return g.Group
}
