// Package storage is the Storage Inspector extra: what storage the cluster
// holds, what of it is orphaned, what is filling up and what a snapshot backs,
// behind its own per-cluster switch.
//
// It is read-only. No route writes, and no answer offers a delete or a resize:
// an orphan links to its object's own page, where the console's verbs live.
//
// Every read goes through the Host, reviewed for the person behind the
// request: `List` for the PersistentVolumes, PersistentVolumeClaims,
// StorageClasses, Pods, StatefulSets and the snapshot kinds, `Definitions` to
// tell a snapshot kind that is not installed from one that cannot be read, and
// `Usage` for the kubelets' volume figures (`stats/summary` through the node
// proxy). No Secret is read. The page starts no goroutine.
//
// What one read comes to is held for CacheTTL, per cluster, person and
// namespace (extension.ReadCache): the Overview's tile, the page and the
// claim and pod tabs, and every viewer polling them, make one read of the
// cluster per time to live, never served to another person. A read one of
// whose parts failed is held only for UnsettledTTL, and a read its request
// left is no answer at all.
//
// Absent and unreadable stay two answers wherever both can happen: the
// snapshot kinds not installed against installed and refused, and a claim no
// kubelet measured against a claim nothing mounts.
package storage

import (
	"net/http"
	"time"

	"github.com/thonicdev/kubetower/extension"
)

// Key is `storage`: the page's URL segment, the KT_EXTRAS name and the key
// the per-cluster switch is stored under.
const Key = "storage"

// Storage is the extension `cmd/kubetower` registers. Between requests it
// holds its reads, for CacheTTL.
type Storage struct {
	cache *extension.ReadCache[*reading]
}

// The cache: how long one read is served, and how many are held.
const (
	CacheTTL     = 60 * time.Second
	CacheEntries = 32
	// UnsettledTTL is how long a reading a part of which failed this time
	// is served (extension.ReadCache.Keeping): to the requests made
	// together, so a failure that lasts is read once per it rather than at
	// every request, and short enough that the next visit reads again.
	UnsettledTTL = 5 * time.Second
)

// New is the constructor `cmd/kubetower` calls.
func New() Storage {
	cache := extension.NewReadCache[*reading](CacheEntries, CacheTTL, func() time.Time { return now() })
	return Storage{cache: cache.Keeping((*reading).settled, UnsettledTTL)}
}

// read is the reading of ns in cluster for the person behind r: the one held
// while fresh, the one another request is making, or read now. A Storage
// with no cache (the zero value) reads every time.
func (s Storage) read(r *http.Request, h extension.Host, cluster, ns string) (*reading, error) {
	if s.cache == nil {
		return read(r, h, cluster, ns, now())
	}
	return s.cache.Read(r, cluster, ns, func() (*reading, error) { return read(r, h, cluster, ns, now()) })
}

func (Storage) Key() string   { return Key }
func (Storage) Label() string { return "Storage Inspector" }

// Summary is the catalog entry.
func (Storage) Summary() string {
	return "See the cluster's volumes, claims and storage classes, which of them are orphaned, " +
		"how full each claim is and when it was last snapshotted. Read-only."
}

// Needs is what the cluster must grant.
func (Storage) Needs() string {
	return "the right to list PersistentVolumes, PersistentVolumeClaims, StorageClasses, Pods and StatefulSets; " +
		"nodes/proxy for how full each claim is; and the snapshot kinds when they are installed"
}

// Legacy is empty: the key has never been anything else.
func (Storage) Legacy() []string { return nil }

// Routes are reads only, so every one is a GET.
func (s Storage) Routes(h extension.Host) []extension.Route {
	return []extension.Route{
		{Method: http.MethodGet, Pattern: "/{$}", Handler: s.overviewHandler(h)},
		// The Storage tab in a PersistentVolumeClaim's panel.
		{Method: http.MethodGet, Pattern: "/claim/{namespace}/{name}", Handler: s.claimHandler(h)},
		// The Storage tab in a Pod's panel: the claims it mounts.
		{Method: http.MethodGet, Pattern: "/pod/{namespace}/{name}", Handler: s.podHandler(h)},
	}
}
