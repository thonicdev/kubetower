// Package customapi is the custom extras' store as internal/api sees it:
// the contract, the validator and the proposals, translated to the API's
// types. internal/api knows nothing of internal/extras/custom; this is the
// one place that knows both.
package customapi

import (
	"errors"
	"fmt"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/extras/custom"
	"github.com/thonicdev/kubetower/internal/fieldpath"
	"github.com/thonicdev/kubetower/internal/statefile"
)

// Store is api.CustomExtras over a custom.Store.
type Store struct{ store *custom.Store }

// New is the API's view of store. A nil store is nil: under the server
// profile there is none, and the routes are then not registered.
func New(store *custom.Store) api.CustomExtras {
	if store == nil {
		return nil
	}
	return Store{store: store}
}

// Schema is the contract this build loads.
func (Store) Schema() api.CustomExtraSchema {
	widgets := make([]api.CustomExtraWidget, 0, len(custom.Widgets))
	for _, w := range custom.Widgets {
		draws, _ := w.Draws()
		widgets = append(widgets, api.CustomExtraWidget{Widget: string(w), Draws: string(draws)})
	}
	return api.CustomExtraSchema{
		Contract:    custom.Contract,
		MinContract: custom.MinContract,
		MaxContract: custom.MaxContract,
		Schema:      custom.Schema(),
		Widgets:     widgets,
		Caps: api.CustomExtraCaps{
			ManifestBytes: custom.MaxManifestBytes,
			MaxRange:      custom.FormatDuration(custom.MaxRange),
			MinStep:       custom.FormatDuration(custom.MinStep),
			MaxPoints:     custom.MaxPoints,
			QueryBytes:    custom.MaxQueryLength,
			Sources:       custom.MaxSources,
			Views:         custom.MaxViews,
			Columns:       fieldpath.MaxFields,
			SelectorBytes: custom.MaxSelectorLength,
			NameLength:    custom.MaxNameLength,
		},
	}
}

// Check validates raw and keeps nothing.
func (Store) Check(raw []byte) api.CustomExtraCheck {
	m, err := custom.Parse(raw)
	if err != nil {
		return api.CustomExtraCheck{Reasons: reasons(err)}
	}
	return api.CustomExtraCheck{Valid: true, ID: m.ID, Version: m.Version, Reasons: []api.CustomExtraReason{}}
}

// Propose keeps raw as a proposal, never installed.
func (s Store) Propose(raw []byte, byAssistant bool) (api.CustomExtraProposal, error) {
	origin := custom.OriginFile
	if byAssistant {
		origin = custom.OriginClaude
	}
	e, err := s.store.Propose(raw, origin)
	switch {
	case errors.Is(err, custom.ErrInvalid):
		return api.CustomExtraProposal{}, fmt.Errorf("%w: %v", api.ErrInvalid, err)
	case errors.Is(err, custom.ErrInstalled), errors.Is(err, custom.ErrNotNewer), errors.Is(err, custom.ErrVersionCase),
		errors.Is(err, custom.ErrTooManyProposals), errors.Is(err, custom.ErrFileProposal):
		return api.CustomExtraProposal{}, fmt.Errorf("%w: %v", api.ErrConflict, err)
	case errors.Is(err, statefile.ErrNotSaved) && e.ID != "":
		// Kept in this process, its pin lost at the next start. A manifest
		// that could not be written at all is kept nowhere: the default arm.
		return proposal(e), fmt.Errorf("%w: %v", api.ErrNotSaved, err)
	case err != nil:
		return api.CustomExtraProposal{}, err
	}
	return proposal(e), nil
}

// Skill is the SKILL.md this build ships.
func (Store) Skill() []byte { return custom.Skill() }

func proposal(e custom.Extra) api.CustomExtraProposal {
	out := api.CustomExtraProposal{ID: e.ID, Version: e.Version, SHA256: e.SHA256, State: string(e.State),
		Origin: string(e.Origin)}
	if e.Proposed != nil {
		out.Name = e.Proposed.Name
	}
	if e.ProposedAt != nil {
		out.ProposedAt = *e.ProposedAt
	}
	return out
}

func reasons(err error) []api.CustomExtraReason {
	found := custom.Reasons(err)
	if found == nil {
		return []api.CustomExtraReason{{Problem: err.Error()}}
	}
	out := make([]api.CustomExtraReason, len(found))
	for i, r := range found {
		out[i] = api.CustomExtraReason{Path: r.Path, Problem: r.Problem}
	}
	return out
}
