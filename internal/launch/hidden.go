package launch

import (
	"log"

	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/columns"
	"github.com/thonicdev/kubetower/internal/extras"
	"github.com/thonicdev/kubetower/internal/hotbars"
	"github.com/thonicdev/kubetower/internal/nameplates"
)

// railConnections is what disconnectHidden needs of the cluster manager.
type railConnections interface {
	Contexts() []string
	Disconnect(context string) error
}

// disconnectHidden disconnects, at startup, every context the operator took
// off the rail. Remove on the rail is a hide and a disconnect, but only the
// hide is kept on disk: without this a restart would ask a removed cluster
// again at every background round, for a tile nobody sees.
//
// The local profile only: under the server profile a disconnect would be
// every person's, and the rail's connection acts do not exist there.
// openRail opens the preferences, then leaves every cluster taken off the rail
// as Remove left it: not asked.
func openRail(clusters *cluster.Manager, inCluster bool) (*hotbars.Store, *columns.Store, *nameplates.Store, *extras.Store) {
	bars, cols, plates, xtra := openPreferences(clusters, inCluster)
	disconnectHidden(clusters, bars, inCluster)
	// The same for a context a later read of the kubeconfig brings: a console
	// opened before its kubeconfig was there knows none of them yet.
	if !inCluster {
		clusters.OnAdded(func(contexts []string) {
			disconnectRemoved(clusters, bars, contexts)
			xtra.ClustersKnown(clusters.Contexts())
		})
	}
	return bars, cols, plates, xtra
}

func disconnectHidden(clusters railConnections, bars *hotbars.Store, inCluster bool) []string {
	if inCluster || clusters == nil || bars == nil {
		return nil
	}
	return disconnectRemoved(clusters, bars, clusters.Contexts())
}

// disconnectRemoved disconnects those of contexts that are off the rail.
func disconnectRemoved(clusters railConnections, bars *hotbars.Store, contexts []string) []string {
	var off []string
	for _, name := range bars.Removed(contexts) {
		if err := clusters.Disconnect(name); err != nil {
			log.Printf("[kubetower] %s is off the rail and could not be disconnected: %v", name, err)
			continue
		}
		off = append(off, name)
	}
	if len(off) > 0 {
		log.Printf("[kubetower] %d cluster(s) off the rail left disconnected: %v", len(off), off)
	}
	return off
}
