package launch

import (
	"log"

	"github.com/thonicdev/kubetower/internal/hotbars"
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
func disconnectHidden(clusters railConnections, bars *hotbars.Store, inCluster bool) []string {
	if inCluster || clusters == nil || bars == nil {
		return nil
	}
	var off []string
	for _, name := range bars.Arrangement(clusters.Contexts()).Hidden {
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
