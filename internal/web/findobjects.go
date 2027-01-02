package web

// `GET /api/c/{cluster}/find`: the objects whose name holds what was typed in
// the box above the menu.
//
// One search reads findKinds and nothing else, findInFlight at a time, names
// only (resources.Names), at most resources.NamesRead of each, within
// findWait. Each kind is reviewed for the person before anything of it is
// named, and what they may not list is neither named nor counted: `more` is
// about their own matches. A kind that was not read, or not in every namespace,
// is in NotRead with why; what was read of it is still answered.
//
// What a search read answers the same person's next ones for half a minute, on
// the same connection, and the searches have a share of the cluster's requests
// (resources.NameHold).

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/resources"
	"github.com/thonicdev/kubetower/safego"
)

const (
	findWait     = 10 * time.Second
	findInFlight = 4
	// findNowhereWait bounds the question asked once every kind was read: which
	// kinds the person may list in no namespace (sayNowhere).
	findNowhereWait = time.Second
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

// foundKind is what one kind answered: its matches, and the failure to say.
// partial is a failure that left out a part of the kind and not all of it.
type foundKind struct {
	matches []foundObject
	failure *api.Failure
	partial bool
	// nowhere is set where nothing of the kind is theirs, so that whether they
	// may list it in any namespace is still to be asked.
	nowhere *access.Visible
}

// errConnectionChanged is a search whose cluster was connected again, or whose
// context now names another server: it reads nothing more of the old one.
var errConnectionChanged = errors.New("the connection to this cluster changed during the search")

// stillOn says whether client is the one this context is read through now.
func (s *Server) stillOn(name string, client *cluster.Client) error {
	now, err := s.clusters.Client(name)
	if err == nil && now != client {
		return errConnectionChanged
	}
	return err
}

// unreadKind is why a kind was not read. The console's own two reasons are not
// the cluster failing to answer.
func unreadKind(err error, scope api.Scope) *api.Failure {
	if errors.Is(err, errConnectionChanged) || errors.Is(err, resources.ErrNamesFull) {
		return api.Fail(api.StateUnreadable, api.CodeUnclassified, err.Error()).Within(scope).Retryable()
	}
	return stateOf(err, scope)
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
	kinds := make([]foundKind, len(findKinds))
	slots := make(chan struct{}, findInFlight)
	var wg sync.WaitGroup
	for i, slug := range findKinds {
		descriptor, _ := resources.Lookup(slug)
		question, _ := descriptor.ListQuestion()
		wg.Add(1)
		slots <- struct{}{}
		safego.Go("find: one kind", func() error {
			if err := s.stillOn(name, client); err != nil {
				return err
			}
			objects, seen, err := s.names.Names(ctx, reader, question)
			if err != nil {
				return cmp.Or(s.stillOn(name, client), err)
			}
			if len(objects) == 0 && seen.Narrowed && !seen.Unreviewed {
				kinds[i].nowhere = &seen
			}
			for _, object := range objects {
				if rank, ok := findRank(object.Name, wanted); ok {
					kinds[i].matches = append(kinds[i].matches, foundObject{rank: rank, kind: i, object: object})
				}
			}
			if seen.Unreviewed {
				kinds[i].partial = true
				kinds[i].failure = api.Fail(api.StateUnreadable, api.CodeAccessUnreviewable,
					"A namespace whose access review could not be made is left out.").
					Within(api.Scope{Cluster: name, Verb: "list", Resource: slug}).Retryable()
			}
			return nil
		}, func(err error) {
			if err != nil {
				kinds[i] = foundKind{failure: unreadKind(err, api.Scope{Cluster: name, Verb: "list", Resource: slug})}
			}
			<-slots
			wg.Done()
		})
	}
	wg.Wait()
	s.sayNowhere(ctx, name, client.Context, kinds)
	// What was found before the connection changed is the old server's.
	if err := s.stillOn(name, client); err != nil {
		return api.Found{}, unreadKind(err, api.Scope{Cluster: name, Verb: "list"})
	}

	if !slices.ContainsFunc(kinds, func(k foundKind) bool { return k.failure == nil || k.partial }) {
		// Nothing was read: the search failed, it did not find nothing.
		return api.Found{}, kinds[0].failure
	}
	return foundOf(name, kinds), nil
}

// sayNowhere refuses the kinds of which nothing is the person's and which they
// may list in no namespace. That is asked of every namespace, so only once every
// kind was read, where it takes no review from one still searched, and within
// findNowhereWait: a kind not settled by then is not said this time. What was
// answered is held, so the next search goes further.
func (s *Server) sayNowhere(ctx context.Context, name, reviewed string, kinds []foundKind) {
	ctx, cancel := context.WithTimeout(ctx, findNowhereWait)
	defer cancel()
	for i, kind := range kinds {
		if kind.nowhere == nil || ctx.Err() != nil {
			continue
		}
		if _, err := (apiReads{s: s}).listableIn(ctx, name, reviewed, *kind.nowhere, nil); err != nil {
			kinds[i] = foundKind{failure: stateOf(err, api.Scope{Cluster: name, Verb: "list", Resource: findKinds[i]})}
		}
	}
}

// foundOf is the answer: the best matches first, findShown of them, and each
// kind that was not read, or not whole, with its reason.
func foundOf(cluster string, kinds []foundKind) api.Found {
	out := api.Found{Items: []api.FoundObject{}, NotRead: []api.FoundNotRead{}}
	var all []foundObject
	for i, slug := range findKinds {
		if failure := kinds[i].failure; failure != nil {
			descriptor, _ := resources.Lookup(slug)
			out.NotRead = append(out.NotRead, api.FoundNotRead{
				Kind: slug, Label: descriptor.Title, Partial: kinds[i].partial, State: failure.State, Reason: failure.Reason,
			})
		}
		all = append(all, kinds[i].matches...)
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
