package api

import (
	"context"
	"net/http"
	"regexp"
	"time"

	"github.com/thonicdev/kubetower/internal/extras"
)

// CustomExtraStore is the custom extras of the desktop (internal/extras/custom):
// declarative pages the person's own assistant writes, or the person brings
// from a file (kept as proposals by CustomExtras), reviewed and installed in Settings › Extra and drawn by the
// console's engine. Nil under the server profile, and its routes are then
// not registered at all.
type CustomExtraStore interface {
	// List is every installed extra and every proposal, in id order.
	List() (CustomExtraList, error)
	// Install is the person's act on what they reviewed: the proposal of id
	// at version and sha256, or the update of id held for them. A proposal
	// that updates an installed extra is installed at once, its difference
	// having been shown. ErrNotFound when nothing of id matches both.
	Install(id, version, sha256 string) (CustomExtra, error)
	// SetEnabled turns an installed extra on or off. ErrNotFound for one not
	// installed.
	SetEnabled(id string, enabled bool) (CustomExtra, error)
	// Remove uninstalls id at version, or discards its proposal at that
	// version. ErrNotFound when neither is.
	Remove(id, version string) error
	// Draw is one view of an active extra on a cluster.
	Draw(ctx context.Context, cluster, id, view string) (CustomView, *Failure)
	// Preview is one Prometheus query of a draft manifest, by the query's
	// id, run on a cluster as a drawn view's is. Keeps nothing. Invalid for a
	// manifest the validator refuses, a query it does not declare and one past
	// a cap: nothing is then sent.
	Preview(ctx context.Context, cluster string, raw []byte, query string) (CustomPreview, *Failure)
}

// CustomExtraList is every custom extra.
type CustomExtraList struct {
	Items []CustomExtra `json:"items"`
}

// CustomExtra is one installed extra or one proposal.
type CustomExtra struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
	// Origin is who wrote it: `claude` or `file`; empty when not known.
	Origin string `json:"origin,omitempty"`
	SHA256 string `json:"sha256"`
	// State is active, disabled, review, modified, missing or invalid.
	State   string   `json:"state"`
	Reasons []string `json:"reasons,omitempty"`
	// InstalledAt is an installed extra's, ProposedAt a proposal's.
	InstalledAt *time.Time `json:"installedAt,omitempty"`
	ProposedAt  *time.Time `json:"proposedAt,omitempty"`
	// Manifest is what it reads and draws, where its file is the one pinned
	// and validates.
	Manifest *CustomManifest `json:"manifest,omitempty"`
	// Updates is the version installed that a proposal would replace, and
	// Diff what it would read that the installed one does not, or no longer.
	Updates string      `json:"updates,omitempty"`
	Diff    *CustomDiff `json:"diff,omitempty"`
	// Update is an update held until the person confirms what it adds.
	Update *CustomUpdate `json:"update,omitempty"`
}

// CustomUpdate is an update of an installed extra held for the person.
type CustomUpdate struct {
	Version  string          `json:"version"`
	SHA256   string          `json:"sha256"`
	State    string          `json:"state"`
	Reasons  []string        `json:"reasons,omitempty"`
	Manifest *CustomManifest `json:"manifest,omitempty"`
	Diff     CustomDiff      `json:"diff"`
}

// CustomManifest is a manifest's sources and views, as it declares them.
type CustomManifest struct {
	Queries []CustomQuery    `json:"queries"`
	Kinds   []CustomKind     `json:"kinds"`
	Views   []CustomViewDecl `json:"views"`
}

// CustomQuery is one PromQL source; Range and Step are a range query's.
type CustomQuery struct {
	ID    string `json:"id"`
	Query string `json:"query"`
	Range string `json:"range,omitempty"`
	Step  string `json:"step,omitempty"`
}

// CustomKind is one kind of object a manifest lists.
type CustomKind struct {
	ID        string `json:"id"`
	Group     string `json:"group,omitempty"`
	Version   string `json:"version"`
	Resource  string `json:"resource"`
	Namespace string `json:"namespace,omitempty"`
}

// CustomViewDecl is one view as a manifest declares it.
type CustomViewDecl struct {
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Widget        string   `json:"widget"`
	Source        string   `json:"source"`
	Columns       []string `json:"columns,omitempty"`
	LabelSelector string   `json:"labelSelector,omitempty"`
}

// CustomDiff is what an update adds to what is read, and what it drops.
type CustomDiff struct {
	AddedQueries   []CustomQuery `json:"addedQueries"`
	RemovedQueries []CustomQuery `json:"removedQueries"`
	AddedKinds     []CustomKind  `json:"addedKinds"`
	RemovedKinds   []CustomKind  `json:"removedKinds"`
}

// CustomInstall names what the person reviewed.
type CustomInstall struct {
	Version *string `json:"version"`
	SHA256  *string `json:"sha256"`
}

// CustomEnabled turns an installed extra on or off.
type CustomEnabled struct {
	Enabled *bool `json:"enabled"`
}

// CustomView is one view drawn: Prometheus series, placed for the widget, or
// a list of objects.
type CustomView struct {
	ID      string         `json:"id"`
	Title   string         `json:"title"`
	Widget  string         `json:"widget"`
	Series  []CustomSeries `json:"series"`
	Min     float64        `json:"min"`
	Max     float64        `json:"max"`
	Start   float64        `json:"start,omitempty"`
	End     float64        `json:"end,omitempty"`
	Columns []string       `json:"columns"`
	Rows    [][]string     `json:"rows"`
	Cut     bool           `json:"cut"`
	// Warnings are Prometheus's own: the answer may be partial, so no series
	// beside one is not "no data".
	Warnings []string `json:"warnings,omitempty"`
}

// CustomSeries is one series of a view.
type CustomSeries struct {
	Labels map[string]string `json:"labels"`
	Points []CustomPoint     `json:"points"`
}

// CustomPoint is one sample, placed in its view from 0 to 1.
type CustomPoint struct {
	T float64 `json:"t"`
	V float64 `json:"v"`
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// CustomPreview is what one query of a draft manifest answered: enough to see
// whether it answers and what its series are, not the data.
type CustomPreview struct {
	// Query is the query's id in the draft, and Kind how it was sent: an
	// `instant query` or a `range query`.
	Query string `json:"query"`
	Kind  string `json:"kind"`
	// Total is how many series Prometheus answered; Series the first of them.
	Total  int                   `json:"total"`
	Series []CustomPreviewSeries `json:"series"`
	Start  float64               `json:"start,omitempty"`
	End    float64               `json:"end,omitempty"`
	// Warnings are Prometheus's own: the answer may be partial, so no series
	// is then not a query that matches nothing.
	Warnings []string `json:"warnings,omitempty"`
}

// CustomPreviewSeries is one series: its labels, whether any was shortened or
// left out, how many finite samples it holds, and some of them spread over
// the window.
type CustomPreviewSeries struct {
	Labels    map[string]string    `json:"labels"`
	LabelsCut bool                 `json:"labelsCut,omitempty"`
	Samples   int                  `json:"samples"`
	Points    []CustomPreviewPoint `json:"points"`
}

// CustomPreviewPoint is one sample: Unix seconds and the value.
type CustomPreviewPoint struct {
	T float64 `json:"t"`
	V float64 `json:"v"`
}

// customIDPattern is an extra's id or a view's: the extras' key pattern, as
// the manifest's validator holds them to it.
var customIDPattern = extras.KeyPattern

// customVersionPattern bounds a version named in a path to the characters
// of a semantic version; the store decides whether it is one.
var customVersionPattern = regexp.MustCompile(`^[0-9A-Za-z.+-]{1,128}$`)

func (a *API) customID(w http.ResponseWriter, r *http.Request) (string, bool) {
	id := r.PathValue("id")
	if !customIDPattern.MatchString(id) {
		badRequest(w, "a custom extra's id is 2 to 40 lower-case letters, digits or inner hyphens")
		return "", false
	}
	return id, true
}

func (a *API) listCustomExtras(w http.ResponseWriter, _ *http.Request) {
	out, err := a.deps.CustomExtraStore.List()
	if err != nil {
		fail(w, err)
		return
	}
	if out.Items == nil {
		out.Items = []CustomExtra{}
	}
	writeOK(w, out)
}

func (a *API) installCustomExtra(w http.ResponseWriter, r *http.Request) {
	id, ok := a.customID(w, r)
	if !ok {
		return
	}
	var body CustomInstall
	if !decode(w, r, maxBody, &body) || !requireAll(w, "version", body.Version, "sha256", body.SHA256) {
		return
	}
	out, err := a.deps.CustomExtraStore.Install(id, *body.Version, *body.SHA256)
	if err != nil {
		fail(w, err)
		return
	}
	consoleWrite(r, "custom extra %s %s installed (sha256 %s)", out.ID, out.Version, out.SHA256)
	writeOK(w, out)
}

func (a *API) setCustomExtraEnabled(w http.ResponseWriter, r *http.Request) {
	id, ok := a.customID(w, r)
	if !ok {
		return
	}
	var body CustomEnabled
	if !decode(w, r, maxBody, &body) || !requireAll(w, "enabled", body.Enabled) {
		return
	}
	out, err := a.deps.CustomExtraStore.SetEnabled(id, *body.Enabled)
	if err != nil {
		fail(w, err)
		return
	}
	consoleWrite(r, "custom extra %s turned %s", id, onOff(*body.Enabled))
	writeOK(w, out)
}

func (a *API) removeCustomExtra(w http.ResponseWriter, r *http.Request) {
	id, ok := a.customID(w, r)
	if !ok {
		return
	}
	version := r.PathValue("version")
	if !customVersionPattern.MatchString(version) {
		badRequest(w, "a version is required")
		return
	}
	if err := a.deps.CustomExtraStore.Remove(id, version); err != nil {
		fail(w, err)
		return
	}
	consoleWrite(r, "custom extra %s %s removed", id, version)
	writeNoContent(w)
}

func (a *API) getCustomView(w http.ResponseWriter, r *http.Request) {
	name, ok := a.cluster(w, r)
	if !ok {
		return
	}
	id, ok := a.customID(w, r)
	if !ok {
		return
	}
	view := r.PathValue("view")
	if !customIDPattern.MatchString(view) {
		badRequest(w, "a view's id is 2 to 40 lower-case letters, digits or inner hyphens")
		return
	}
	// The page's id for this opening of the view: a view opened again is
	// recorded again (extras.WithOpening).
	out, f := a.deps.CustomExtraStore.Draw(extras.WithOpening(r.Context(), r.URL.Query().Get("opening")), name, id, view)
	if f.Invalid() {
		badRequest(w, f.Reason.Message)
		return
	}
	if f == nil {
		if out.Series == nil {
			out.Series = []CustomSeries{}
		}
		if out.Columns == nil {
			out.Columns = []string{}
		}
		if out.Rows == nil {
			out.Rows = [][]string{}
		}
	}
	writeOK(w, valueOf(out, f))
}

// previewCustomQuery runs one query of the draft in the body. A POST for the
// body's sake: it reads, and keeps nothing.
func (a *API) previewCustomQuery(w http.ResponseWriter, r *http.Request) {
	name, ok := a.cluster(w, r)
	if !ok {
		return
	}
	query := r.URL.Query().Get("query")
	if !customIDPattern.MatchString(query) {
		badRequest(w, "query names one of the manifest's Prometheus queries, by its id")
		return
	}
	raw, ok := customManifest(w, r)
	if !ok {
		return
	}
	out, f := a.deps.CustomExtraStore.Preview(r.Context(), name, raw, query)
	if f.Invalid() {
		badRequest(w, f.Reason.Message)
		return
	}
	if f == nil && out.Series == nil {
		out.Series = []CustomPreviewSeries{}
	}
	writeOK(w, valueOf(out, f))
}
