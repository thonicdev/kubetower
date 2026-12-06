package web

import (
	"context"
	"log"

	"github.com/thonicdev/kubetower/internal/api"
)

// The rail's connection menu: Disconnect, Connect and Reconnect on one
// cluster (internal/cluster/connection.go holds the state). Routed on the
// local profile only (internal/api's router).

// disconnectedReason is the entry's reason while the operator keeps a cluster
// disconnected: `unreachable`, because nothing is asked, and its own code, so
// the rail says disconnected and not down.
func disconnectedReason(name string) *api.Reason {
	r := api.Because(api.CodeClusterDisconnected,
		"disconnected from this console: nothing is sent to it until it is connected again").
		Retry(false).In(api.Scope{Cluster: name})
	return &r
}

// stampDisconnected writes the disconnected verdict on an entry, in place of
// whatever the probe last found.
func stampDisconnected(entry *api.Cluster) {
	entry.State, entry.Reason = api.StateUnreachable, disconnectedReason(entry.Name)
	entry.Remedy, entry.CheckedAt = nil, nil
}

func (c apiClusters) Connection(ctx context.Context, name string, act api.ConnectionAct) (api.Cluster, *api.Failure) {
	s := c.s
	if s.clusters == nil {
		return api.Cluster{}, api.Absent("this build has no cluster manager")
	}
	if s.inCluster {
		// The router does not route it there; a second answer, in case.
		return api.Cluster{}, api.Fail(api.StateForbidden, api.CodeNotSupportedHere,
			"a cluster is not disconnected under the server profile: it would be every person's")
	}
	// Taken before anything is dropped: a Remove from another tab that lands
	// between the Disconnect and the Connect below is stamped after it, and
	// its mark is kept.
	var stamp uint64
	if s.bars != nil {
		stamp = s.bars.Stamp()
	}
	switch act {
	case api.ActDisconnect, api.ActReconnect:
		if err := s.clusters.Disconnect(name); err != nil {
			return api.Cluster{}, api.Fail(api.StateAbsent, api.CodeNoSuchKind, err.Error()).
				Within(api.Scope{Cluster: name})
		}
		log.Printf("[kubetower] %s disconnected", name)
	case api.ActConnect:
	default:
		return api.Cluster{}, api.InvalidRequest("no such connection act: " + string(act))
	}
	if act == api.ActDisconnect {
		return c.entry(ctx, name)
	}
	// A Remove from another tab sends its own Disconnect after its mark. Landed
	// between the Disconnect above and the Connect below, it would be undone:
	// the cluster connected again while hidden and marked removed, until the
	// next start. So a mark written since stamp keeps the cluster disconnected,
	// checked before the Connect and again after it, for a Remove that lands
	// during the Connect itself.
	if c.removedSince(name, stamp) {
		return c.keptRemoved(ctx, name)
	}
	if err := s.clusters.Connect(name); err != nil {
		// Connected all the same, from the kubeconfig in use.
		log.Printf("[kubetower] %s: %v", name, err)
	}
	if c.removedSince(name, stamp) {
		if err := s.clusters.Disconnect(name); err != nil {
			log.Printf("[kubetower] %s: %v", name, err)
		}
		return c.keptRemoved(ctx, name)
	}
	log.Printf("[kubetower] %s connected from scratch", name)
	// Connected again is no longer removed: the next start asks it too. A mark
	// written since stamp is a Remove made while this ran, and stays.
	if s.bars != nil {
		if err := s.bars.Unremove(name, stamp); err != nil {
			log.Printf("[kubetower] %s: %v", name, err)
		}
	}
	// Probed now, as Refresh does: the person who pressed Connect is waiting
	// to see whether it answers.
	return c.Probe(ctx, name)
}

// removedSince reports whether a Remove marked name after stamp.
func (c apiClusters) removedSince(name string, stamp uint64) bool {
	return c.s.bars != nil && c.s.bars.RemovedSince(name, stamp)
}

// keptRemoved is the answer to a connect a Remove overtook: the cluster stays
// disconnected and its entry says so.
func (c apiClusters) keptRemoved(ctx context.Context, name string) (api.Cluster, *api.Failure) {
	log.Printf("[kubetower] %s was removed while it connected: left disconnected", name)
	return c.entry(ctx, name)
}

// entry is one cluster's entry as List draws it.
func (c apiClusters) entry(ctx context.Context, name string) (api.Cluster, *api.Failure) {
	entries, fail := c.List(ctx)
	if fail != nil {
		return api.Cluster{}, fail
	}
	for _, entry := range entries {
		if entry.Name == name {
			return entry, nil
		}
	}
	return api.Cluster{}, api.Fail(api.StateAbsent, api.CodeNoSuchKind,
		"this console is not configured for a cluster called "+name).Within(api.Scope{Cluster: name})
}

// forgetCluster drops what this server holds for one cluster, for
// Manager.OnDisconnect: the CRD catalog, the namespace list, the menu's
// verdicts, the probe's answer and the metrics discovery. What is keyed by a
// client's generation (the REST mappers) misses on its own once the client is
// rebuilt.
func (s *Server) forgetCluster(name string) {
	s.custom.Forget(name)
	s.namespaces.forget(name)
	s.menuAccess.forget(name)
	if h, ok := s.health.(interface{ Forget(string) }); ok {
		h.Forget(name)
	}
	if u, ok := s.usage.(interface{ Forget(string) }); ok {
		u.Forget(name)
	}
}

// forget drops one cluster's namespace list.
func (c *namespaceCache) forget(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.held, name)
}

// forget drops one cluster's menu verdicts. A renewal still running for the
// old slot writes into that slot, which is no longer the cluster's.
func (a *menuAccess) forget(name string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.slots, name)
}
