package api

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/thonicdev/kubetower/internal/identity"
)

// Custom extras: a manifest of the data an extra reads and the views that
// draw it, written by the person or their assistant and installed on their
// own machine (internal/extras/custom). These routes are the half that
// `kubetower mcp` reaches: the contract, the validator, and a proposal kept for
// the person to review. **None of them installs.** Desktop only: Deps.CustomExtras
// is nil under the server profile, and the routes are then not registered.

// CustomExtras is the custom extras' contract and proposals.
type CustomExtras interface {
	// Schema is the contract this build loads.
	Schema() CustomExtraSchema
	// Check validates a manifest's bytes and keeps nothing.
	Check(raw []byte) CustomExtraCheck
	// Propose keeps a manifest's bytes as a proposal, written by the person's
	// assistant (byAssistant) or by the person. A refused manifest wraps
	// ErrInvalid, a version that could never be installed ErrConflict, a
	// proposal kept in this process only ErrNotSaved.
	Propose(raw []byte, byAssistant bool) (CustomExtraProposal, error)
	// Skill is the SKILL.md the console ships for an assistant.
	Skill() []byte
}

// CustomExtraSchema is the contract: its JSON Schema, the widget catalogue
// and the caps.
type CustomExtraSchema struct {
	Contract    int `json:"contract"`
	MinContract int `json:"minContract"`
	MaxContract int `json:"maxContract"`
	// Schema is the manifest's JSON Schema (draft 2020-12), as the console
	// enforces it.
	Schema  json.RawMessage     `json:"schema"`
	Widgets []CustomExtraWidget `json:"widgets"`
	Caps    CustomExtraCaps     `json:"caps"`
}

// CustomExtraWidget is one widget of the catalogue and the kind of source it
// draws.
type CustomExtraWidget struct {
	Widget string `json:"widget"`
	Draws  string `json:"draws"`
}

// CustomExtraCaps bounds what one manifest can make the console read or draw.
type CustomExtraCaps struct {
	ManifestBytes int    `json:"manifestBytes"`
	MaxRange      string `json:"maxRange"`
	MinStep       string `json:"minStep"`
	MaxPoints     int    `json:"maxPoints"`
	QueryBytes    int    `json:"queryBytes"`
	Sources       int    `json:"sources"`
	Views         int    `json:"views"`
	Columns       int    `json:"columns"`
	SelectorBytes int    `json:"selectorBytes"`
	NameLength    int    `json:"nameLength"`
}

// CustomExtraReason is one thing wrong with a manifest: where, and what.
type CustomExtraReason struct {
	// Path is the field, `views[2].source`; empty for the file as a whole.
	Path    string `json:"path,omitempty"`
	Problem string `json:"problem"`
}

// CustomExtraCheck is the validator's answer: valid, or every reason not.
type CustomExtraCheck struct {
	Valid bool `json:"valid"`
	// ID and Version are the manifest's, when it is valid.
	ID      string              `json:"id,omitempty"`
	Version string              `json:"version,omitempty"`
	Reasons []CustomExtraReason `json:"reasons"`
}

// CustomExtraProposal is a proposal kept for the person to review.
type CustomExtraProposal struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	// State is `review`: to review, never active.
	State      string    `json:"state"`
	Origin     string    `json:"origin"`
	ProposedAt time.Time `json:"proposedAt"`
}

// The custom extras' addresses.
const (
	CustomExtrasPath         = "/api/extras/custom"
	CustomExtraSchemaPath    = "/api/extras/custom/schema"
	CustomExtraValidatePath  = "/api/extras/custom/validate"
	CustomExtraProposalsPath = "/api/extras/custom/proposals"
	CustomExtraSkillPath     = "/api/extras/custom/skill"
)

// CustomExtraPreviewPath is where a draft's query is run on a cluster, as the
// router reads it and, the cluster named, as `kubetower mcp` and its gate
// spell it.
const CustomExtraPreviewPath = "/api/c/{cluster}/extras/custom/preview"

// maxCustomManifest is what is read of a manifest's body: more than any
// manifest the validator accepts, so the validator says it is too large.
const maxCustomManifest = 128 << 10

func (a *API) getCustomExtraSchema(w http.ResponseWriter, _ *http.Request) {
	writeOK(w, a.deps.CustomExtras.Schema())
}

// customManifest is the request's body, the manifest's bytes as sent.
func customManifest(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxCustomManifest))
	if err != nil {
		badRequest(w, "the body could not be read: "+err.Error())
		return nil, false
	}
	return raw, true
}

func (a *API) validateCustomExtra(w http.ResponseWriter, r *http.Request) {
	raw, ok := customManifest(w, r)
	if !ok {
		return
	}
	writeOK(w, a.deps.CustomExtras.Check(raw))
}

func (a *API) proposeCustomExtra(w http.ResponseWriter, r *http.Request) {
	raw, ok := customManifest(w, r)
	if !ok {
		return
	}
	who, _ := identity.From(r.Context())
	out, err := a.deps.CustomExtras.Propose(raw, who.MCP)
	if err != nil {
		fail(w, err)
		return
	}
	consoleWrite(r, "custom extra %s %s proposed (%s), to review", out.ID, out.Version, out.Origin)
	writeOK(w, out)
}

// downloadCustomExtraSkill is SKILL.md, as a file to save.
func (a *API) downloadCustomExtraSkill(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="SKILL.md"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(a.deps.CustomExtras.Skill())
}
