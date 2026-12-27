package web

// `GET /api/c/{cluster}/find`: the objects whose name holds what was typed in
// the box above the menu.
//
// One search reads findKinds and nothing else, findInFlight at a time, names
// only (resources.Names), at most resources.NamesRead of each, within
// findWait. Each kind is reviewed for the person before anything of it is
// named, and what they may not list is neither named nor counted: `more` is
// about their own matches. A kind that was not read is in NotRead with why.

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/resources"
	"github.com/thonicdev/kubetower/safego"
)

const (
	findWait     = 10 * time.Second
	findInFlight = 4
	// findShown is the most objects one answer names.
	findShown = 50
)

// findKinds is what a search reads, in the order equal matches are listed.
// Not Secrets, whose metadata can carry their values (`last-applied-
// configuration`), and not the kinds other objects make by the thousand.
var findKinds = []string{
	"deployments", "statefulsets", "daemonsets", "cronjobs", "jobs", "pods",
	"services", "ingresses", "configmaps", "persistentvolumeclaims", "namespaces", "nodes",
}

// findRank orders a match: the name itself, then a name it starts, then a name
// it is inside of. ok is false where it is not in the name.
func findRank(name, wanted string) (rank int, ok bool) {
	switch at := strings.Index(name, wanted); {
	case name == wanted:
		return 0, true
	case at == 0:
		return 1, true
	case at > 0:
		return 2, true
	}
	return 0, false
}

type foundObject struct {
	rank, kind int
	object     resources.Named
}

// FindObjects answers the operation for the person behind ctx. wanted is
// compared in lower case, which is what every Kubernetes name is in.
func (c apiClusters) FindObjects(ctx context.Context, name, wanted string) (api.Found, *api.Failure) {
	s := c.s
	client, err := s.clusters.Client(name)
	if err != nil {
		return api.Found{}, stateOf(err, api.Scope{Cluster: name, Verb: "list"})
	}
	wanted = strings.ToLower(wanted)
	ctx, cancel := context.WithTimeout(ctx, findWait)
	defer cancel()

	reader := resources.ReaderFor(s.gate, client)
	matches := make([][]foundObject, len(findKinds))
	failures := make([]error, len(findKinds))
	slots := make(chan struct{}, findInFlight)
	var wg sync.WaitGroup
	for i, slug := range findKinds {
		descriptor, _ := resources.Lookup(slug)
		question, _ := descriptor.ListQuestion()
		wg.Add(1)
		slots <- struct{}{}
		safego.Go("find: one kind", func() error {
			objects, _, err := resources.Names(ctx, reader, question)
			if err != nil {
				return err
			}
			for _, object := range objects {
				if rank, ok := findRank(object.Name, wanted); ok {
					matches[i] = append(matches[i], foundObject{rank: rank, kind: i, object: object})
				}
			}
			return nil
		}, func(err error) {
			failures[i] = err
			<-slots
			wg.Done()
		})
	}
	wg.Wait()

	out := foundOf(name, matches, failures)
	if len(out.NotRead) == len(findKinds) {
		// Nothing was read: the search failed, it did not find nothing.
		first := out.NotRead[0]
		return api.Found{}, &api.Failure{State: first.State, Reason: first.Reason}
	}
	return out, nil
}

// foundOf is the answer: the best matches first, findShown of them, and each
// kind that was not read with its reason.
func foundOf(cluster string, matches [][]foundObject, failures []error) api.Found {
	out := api.Found{Items: []api.FoundObject{}, NotRead: []api.FoundNotRead{}}
	var all []foundObject
	for i, slug := range findKinds {
		descriptor, _ := resources.Lookup(slug)
		if err := failures[i]; err != nil {
			failure := stateOf(err, api.Scope{Cluster: cluster, Verb: "list", Resource: slug})
			out.NotRead = append(out.NotRead, api.FoundNotRead{
				Kind: slug, Label: descriptor.Title, State: failure.State, Reason: failure.Reason,
			})
			continue
		}
		all = append(all, matches[i]...)
	}
	sort.Slice(all, func(i, j int) bool {
		a, b := all[i], all[j]
		switch {
		case a.rank != b.rank:
			return a.rank < b.rank
		case a.kind != b.kind:
			return a.kind < b.kind
		case a.object.Name != b.object.Name:
			return a.object.Name < b.object.Name
		}
		return a.object.Namespace < b.object.Namespace
	})
	if len(all) > findShown {
		all, out.More = all[:findShown], true
	}
	for _, m := range all {
		slug := findKinds[m.kind]
		descriptor, _ := resources.Lookup(slug)
		out.Items = append(out.Items, api.FoundObject{
			Kind: slug, Label: descriptor.Title, Namespace: m.object.Namespace,
			Ref: refOf(objectLink(cluster, slug, m.object.Namespace, m.object.Name, m.object.Name, "")),
		})
	}
	return out
}
