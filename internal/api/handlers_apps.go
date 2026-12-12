package api

import (
	"context"
	"errors"
	"net/http"
)

// AppsSwitch is the Applications page's switch, one per cluster: off on a
// cluster where nobody turned it on. Applications is a page of the console,
// not an extension, and its switch is kept, reviewed and recorded as an
// extension's per-cluster write is.
type AppsSwitch interface {
	// AppsEnabled is the one answer to whether Applications is on for
	// cluster: the menu, the page's route and every read of it ask it.
	AppsEnabled(cluster string) bool
	// AppsSetting is the switch as Settings draws it.
	AppsSetting(cluster string) AppsSetting
	// SetAppsEnabled turns it on or off on cluster. Under the server profile
	// it is reviewed for the person ctx carries and recorded in the audit log,
	// as an extension's per-cluster write is: ErrRefused, ErrUnreviewable,
	// ErrUnrecorded; ErrNotSaved for a change in effect that could not be
	// kept.
	SetAppsEnabled(ctx context.Context, cluster string, enabled bool) error
}

// AppsSetting is the Applications switch on one cluster.
type AppsSetting struct {
	// Enabled is whether the page is on there. Off until it is turned on.
	Enabled bool `json:"enabled"`
	// Writable is whether this console keeps the choice: false with several
	// replicas or no state volume, where the write is not registered.
	Writable bool `json:"writable"`
}

// AppsSettingWrite is the switch's write.
type AppsSettingWrite struct {
	Enabled *bool `json:"enabled"`
}

// AppsOffDetail is the detail of the refusal of the Applications page and
// of its reads on a cluster where it is off.
const AppsOffDetail = "Applications is not enabled on this cluster. Turn it on in Settings > General."

// AppsOff answers a request about Applications on a cluster where it is off:
// a 404 `not_enabled`, never an empty list. Exported so the page's route
// (internal/web) answers in this API's shape and code.
func AppsOff(w http.ResponseWriter) {
	WriteProblem(w, http.StatusNotFound, ProblemNotEnabled, "Not enabled", AppsOffDetail)
}

// appsOn is whether Applications is on for cluster. No switch at all is off:
// the safe state needs nothing running.
func (a *API) appsOn(cluster string) bool {
	return a.deps.Apps != nil && a.deps.Apps.AppsEnabled(cluster)
}

func (a *API) getAppsSetting(w http.ResponseWriter, r *http.Request) {
	name, ok := a.cluster(w, r)
	if !ok {
		return
	}
	writeOK(w, a.deps.Apps.AppsSetting(name))
}

func (a *API) setAppsSetting(w http.ResponseWriter, r *http.Request) {
	name, ok := a.cluster(w, r)
	if !ok {
		return
	}
	var body AppsSettingWrite
	if !decode(w, r, maxBody, &body) || !requireAll(w, "enabled", body.Enabled) {
		return
	}
	if err := a.deps.Apps.SetAppsEnabled(r.Context(), name, *body.Enabled); err != nil {
		if errors.Is(err, ErrNotSaved) {
			consoleWrite(r, "applications on %q set enabled=%t, not saved", name, *body.Enabled)
		}
		fail(w, err)
		return
	}
	consoleWrite(r, "applications on %q set enabled=%t", name, *body.Enabled)
	writeOK(w, a.deps.Apps.AppsSetting(name))
}
