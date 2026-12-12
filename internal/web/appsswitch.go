package web

import (
	"context"
	"fmt"
	"net/http"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/extras"
)

// The Applications page's switch, per cluster, off until it is turned on.
//
// Applications stays a page of the console, not an extra: it is in no
// catalogue and nothing registers it. Its switch is kept in the extras' store
// (extras.PageOn), pressed by whoever may press an extension's per-cluster
// switch - anyone on the desktop, under the server profile a person holding
// `use` on `extras.kubetower.dev/applications` - and recorded as that write
// is (administerUse). Where it is off, the menu has no entry, the page's
// address and its reads answer `not_enabled`, and nothing is read on the
// cluster's behalf.

// appsPagePattern is the Applications page's address, which the shell serves
// only where the page is on.
const appsPagePattern = "/c/{cluster}/" + appsNavKey

// appsEnabled is the one answer to whether Applications is on for cluster:
// the menu, the page's address and its reads all ask it, here or through
// api.AppsSwitch.
func (s *Server) appsEnabled(cluster string) bool {
	return s.extras != nil && s.extras.PageOn(cluster, extras.PageApplications)
}

// refuseAppsOff serves the page's address through next where Applications is
// on for the cluster it names, and answers `not_enabled` everywhere else - a
// cluster this console does not know included.
func (s *Server) refuseAppsOff(next http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.clusters != nil {
			if name, ok := s.clusters.Resolve(r.PathValue("cluster")); ok && s.appsEnabled(name) {
				next.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		api.AppsOff(w)
	}
}

// apiApps is api.AppsSwitch over the extras' store.
type apiApps struct{ s *Server }

func (a apiApps) AppsEnabled(cluster string) bool { return a.s.appsEnabled(cluster) }

func (a apiApps) AppsSetting(cluster string) api.AppsSetting {
	return api.AppsSetting{Enabled: a.s.appsEnabled(cluster), Writable: a.s.extensionSwitch()}
}

// SetAppsEnabled writes the switch on one cluster, under the extras' write
// lock, reviewed and recorded as an extension's per-cluster write is.
func (a apiApps) SetAppsEnabled(ctx context.Context, cluster string, enabled bool) error {
	a.s.extrasWrites.Lock()
	defer a.s.extrasWrites.Unlock()
	was := a.s.appsEnabled(cluster)
	err := a.s.administerUse(ctx, cluster, extras.PageApplications, fmt.Sprintf("enabled=%t, was %t", enabled, was),
		func() error {
			return a.s.extras.SetPage(cluster, extras.PageApplications, enabled)
		})
	return extensionWriteAnswer(err)
}
