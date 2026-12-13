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
	// AppsSetting is the switch as Settings draws it for the person ctx
	// carries.
	AppsSetting(ctx context.Context, cluster string) AppsSetting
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
	// Writable is whether the person asking may change it here: the write is
	// registered and, under the server profile, they hold `use` on it.
	Writable bool `json:"writable"`
	// Locked is why Writable is false, absent where it is true: AppsReplicas,
	// AppsEphemeral or AppsForbidden.
	Locked string `json:"locked,omitempty"`
}

// Why the Applications switch is not the person's to press (AppsSetting.Locked).
const (
	// AppsReplicas: the console runs as several replicas, so the write is not
	// registered.
	AppsReplicas = "replicas"
	// AppsEphemeral: the server profile with no state volume, so the write is
	// not registered.
	AppsEphemeral = "ephemeral"
	// AppsForbidden: under the server profile, the person asking does not hold
	// `use` on `extras.kubetower.dev/applications` there.
	AppsForbidden = "forbidden"
)

// AppsSettingWrite is the switch's write.
type AppsSettingWrite struct {
	Enabled *bool `json:"enabled"`
}

// appsOffDetail is the detail of the refusal of the Applications reads on a
// cluster where it is off.
const appsOffDetail = "Applications is not enabled on this cluster. Turn it on in Settings > General."

// appsOff answers a read of Applications on a cluster where it is off: a 404
// `not_enabled`, never an empty list.
func appsOff(w http.ResponseWriter) {
	WriteProblem(w, http.StatusNotFound, ProblemNotEnabled, "Not enabled", appsOffDetail)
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
	writeOK(w, a.deps.Apps.AppsSetting(r.Context(), name))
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
	writeOK(w, a.deps.Apps.AppsSetting(r.Context(), name))
}

// previewApp is an application's Stop or Start as a plan: every object it
// writes before and after, the ones it leaves alone and why. Refused on a
// cluster where Applications is off, before anything is read.
func (a *API) previewApp(w http.ResponseWriter, r *http.Request) {
	name, ok := a.cluster(w, r)
	if !ok {
		return
	}
	if !a.appsOn(name) {
		appsOff(w)
		return
	}
	key, ok := appKeyOf(w, r)
	if !ok {
		return
	}
	var body AppActRequest
	if !decode(w, r, maxBody, &body) {
		return
	}
	if body.Verb != "stop" && body.Verb != "start" {
		badRequest(w, "verb is stop or start")
		return
	}
	if !appNamespacesValid(w, body.Namespaces) {
		return
	}
	if !a.actsOrMissing(w) {
		return
	}
	body.Key = key
	facts, err := a.deps.Acts.PreviewApp(r.Context(), name, body)
	if err != nil {
		fail(w, err)
		return
	}
	a.answerPlan(w, r, &plan{kind: planApp, cluster: name, facts: facts, app: &body})
}

// runApp is the act: the plan re-derived and compared, as every act's, then
// each object written in turn. The token names the application; a token
// spent at another application's address is refused.
func (a *API) runApp(w http.ResponseWriter, r *http.Request) {
	name, ok := a.cluster(w, r)
	if !ok {
		return
	}
	if !a.appsOn(name) {
		appsOff(w)
		return
	}
	key, ok := appKeyOf(w, r)
	if !ok {
		return
	}
	var body ActRequest
	if !decode(w, r, maxBody, &body) {
		return
	}
	agreed, ok := a.spendConfirmed(w, r, body.Token, planApp, body.Confirmed, body.Force)
	if !ok || !a.sameCluster(w, agreed, name) {
		return
	}
	if agreed.app == nil || agreed.app.Key != key {
		planStale(w, ProblemPlanChanged, "this plan was made for another application", nil)
		return
	}
	if !a.actsOrMissing(w) {
		return
	}
	request := *agreed.app
	request.Precondition = agreed.facts.Precondition
	fresh, err := a.deps.Acts.PreviewApp(r.Context(), agreed.cluster, *agreed.app)
	if err == nil && !sameFacts(agreed.facts, fresh) {
		a.reissue(w, r, &plan{kind: planApp, cluster: agreed.cluster, facts: fresh, app: agreed.app},
			"the application changed since the plan was made")
		return
	}
	// A plan that can no longer be made is still the act's to answer: RunApp
	// decides again under the application's lock and writes the act's record
	// of the refusal, which an answer from here would leave unwritten. It
	// acts only on facts that still match the agreed pin.
	outcome, err := a.deps.Acts.RunApp(r.Context(), agreed.cluster, request)
	if err != nil {
		fail(w, err)
		return
	}
	writeOK(w, outcome)
}
