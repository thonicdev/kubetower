package web

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/apps"
	"github.com/thonicdev/kubetower/internal/cluster"
)

// What the Applications section read is held for appsCacheTTL, per cluster,
// person (as the access reviews name them, access.Gate.Reviewer) and
// selection (extension.ReadCache): the list's and the page's 10 s polls share
// one read. The plan and the act of a Stop or a Start read the members now
// (findApp), never from here. A reading one of whose kinds failed this time
// is held only for appsUnsettledTTL. A Stop or a Start drops what was held
// for its cluster, and a read already running then is not kept, so the page
// next reads what it left.
const (
	appsCacheTTL     = 20 * time.Second
	appsUnsettledTTL = 5 * time.Second
	appsCacheEntries = 32
)

// appsCache is the Section's two holds: the reads, and the page's Stop and
// Start, whose reviews would otherwise run at every poll. **The verdicts are
// bound to the reading they were decided on**: each reading carries a stamp
// of its own, and the verdicts are held under it, so a reading read again
// never meets verdicts decided on an older one - whichever of the two holds
// dropped its entry first.
type appsCache struct {
	reads   *extension.ReadCache[heldReading]
	actions *extension.ReadCache[[]api.DetailAction]
	stamps  atomic.Uint64
}

// heldReading is one reading and its stamp.
type heldReading struct {
	apps.Discovery
	stamp uint64
}

func newAppsCache(now func() time.Time) *appsCache {
	return &appsCache{
		reads: extension.NewReadCache[heldReading](appsCacheEntries, appsCacheTTL, now).
			Keeping(func(h heldReading) bool { return settledDiscovery(h.Discovery) }, appsUnsettledTTL),
		actions: extension.NewReadCache[[]api.DetailAction](appsCacheEntries, appsCacheTTL, now).
			Keeping(settledActions, appsUnsettledTTL),
	}
}

// settledDiscovery is a reading whose kinds were each read, refused or too
// wide: what the next read would answer alike.
func settledDiscovery(d apps.Discovery) bool {
	for _, k := range d.Kinds {
		if k.State == apps.Failed || k.State == apps.Unreviewable {
			return false
		}
	}
	return true
}

// settledActions is Stop and Start with no refusal that says to try again.
func settledActions(actions []api.DetailAction) bool {
	for _, a := range actions {
		if a.Reason != nil && a.Reason.Retryable != nil && *a.Reason.Retryable {
			return false
		}
	}
	return true
}

// forgetApps drops what the Section holds for cluster.
func (s *Server) forgetApps(cluster string) {
	if s.appsHeld == nil {
		return
	}
	s.appsHeld.reads.Forget(cluster)
	s.appsHeld.actions.Forget(cluster)
}

// heldApps is read's answer for the person behind ctx, held in c under
// scope, or read now where nothing is held or nobody can be named.
func heldApps[V any](ctx context.Context, s *Server, c *extension.ReadCache[V], cluster, scope string, read func() (V, error)) (V, error) {
	person, ok := s.gate.Reviewer(ctx)
	if c == nil || !ok {
		return read()
	}
	return c.ReadAs(ctx, cluster, person, scope, read)
}

// pageReadsApart is how many namespaces are read one by one: beyond, one
// read across the cluster costs less than a read per namespace.
const pageReadsApart = 3

// maxReadsApart is the most namespaces read one by one after a read across
// the cluster found a kind too large: beyond, a namespace is to be chosen.
const maxReadsApart = 10

// tooWide is a selection too long to read one namespace at a time, after
// kinds were too large to read across the cluster.
type tooWide struct{ kinds string }

func (t *tooWide) Error() string {
	return "choose at most " + strconv.Itoa(maxReadsApart) + " namespaces: " + t.kinds +
		" across every namespace is more than the console reads at once"
}

// tooWideFailure is err as the answer's failure, when it is a tooWide.
func tooWideFailure(err error, scope api.Scope) *api.Failure {
	var wide *tooWide
	if !errors.As(err, &wide) {
		return nil
	}
	return api.Fail(api.StateUnreadable, api.CodeNotSupportedHere, wide.Error()).Within(scope)
}

// discoverSelection reads the selection's applications, held (appsCache):
// the cluster whole where there is no selection; each namespace apart while
// they are few; else the whole cluster at once, kept to those namespaces
// before anything is grouped, and apart after all, up to maxReadsApart, where
// a kind is too large to read across the cluster. detail adds the page's
// kinds (apps.Options.Detail).
//
// The reading's stamp is 0 where nothing holds it.
func (r apiReads) discoverSelection(ctx context.Context, name string, client *cluster.Client, selection []string, detail bool) (heldReading, error) {
	scope := "list"
	if detail {
		scope = "page"
	}
	var held *extension.ReadCache[heldReading]
	if r.s.appsHeld != nil {
		held = r.s.appsHeld.reads
	}
	return heldApps(ctx, r.s, held, name, scope+"|"+strings.Join(selection, ","), func() (heldReading, error) {
		d, err := r.readSelection(ctx, name, client, selection, detail)
		if err != nil || r.s.appsHeld == nil {
			return heldReading{Discovery: d}, err
		}
		return heldReading{Discovery: d, stamp: r.s.appsHeld.stamps.Add(1)}, nil
	})
}

func (r apiReads) readSelection(ctx context.Context, name string, client *cluster.Client, selection []string, detail bool) (apps.Discovery, error) {
	var clusterNamespaces []string
	if held := r.s.namespaceAnswer(ctx, name); held.state() == namespacesListed {
		clusterNamespaces = held.names
	}
	if len(selection) == 0 {
		return apps.Discover(ctx, r.s.gate, client, apps.Options{ClusterNamespaces: clusterNamespaces, Detail: detail})
	}
	if len(selection) > pageReadsApart {
		d, err := apps.Discover(ctx, r.s.gate, client,
			apps.Options{ClusterNamespaces: clusterNamespaces, Detail: detail, Only: selection})
		if err != nil {
			return apps.Discovery{}, err
		}
		wide := chooseNamespace(d.Kinds)
		if wide == "" {
			return apps.Merge([]apps.Discovery{d}), nil
		}
		if len(selection) > maxReadsApart {
			return apps.Discovery{}, &tooWide{kinds: wide}
		}
	}
	reads := make([]apps.Discovery, 0, len(selection))
	for _, namespace := range selection {
		d, err := apps.Discover(ctx, r.s.gate, client,
			apps.Options{Namespace: namespace, ClusterNamespaces: clusterNamespaces, Detail: detail})
		if err != nil {
			return apps.Discovery{}, err
		}
		reads = append(reads, d)
	}
	return apps.Merge(reads), nil
}
