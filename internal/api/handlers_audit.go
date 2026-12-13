package api

import (
	"context"
	"net/http"
)

// AuditTrail is what the console's audit view lists: the acts its audit
// records tell of, newest first, where this console can read them back.
type AuditTrail struct {
	// State says where the records are, and tells an empty trail from one that
	// could not be read:
	//
	//   - `kept`: read back from this console's audit file. Acts may be empty.
	//   - `unreadable`: the file could not be opened when the console started,
	//     or could not be read now. Reason says why.
	//   - `stdout`: the server profile, whose records go to standard output and
	//     leave the pod as they are written; this process cannot read them back,
	//     so Acts is empty whatever was recorded.
	State string `json:"state"`
	// Reason is why a trail is unreadable, in a sentence. Empty otherwise.
	Reason string `json:"reason,omitempty"`
	// MCPBroken is why the log of `kubetower mcp` stopped writing, in a
	// sentence, beside any State: every read of `kubetower mcp` is refused
	// until the console restarts. Empty while it writes.
	MCPBroken string `json:"mcpBroken,omitempty"`
	// Acts are the acts, newest first, at most AuditLimit of them.
	Acts []AuditAct `json:"acts"`
	// Truncated is whether older acts were read and left out past AuditLimit.
	Truncated bool `json:"truncated"`
}

// The values of AuditTrail.State.
const (
	AuditKept       = "kept"
	AuditUnreadable = "unreadable"
	AuditStdout     = "stdout"
)

// AuditLimit is the most acts one answer lists: the newest.
const AuditLimit = 2000

// The values of AuditAct.Source.
const (
	// AuditFromConsole is an act made from the console's own pages.
	AuditFromConsole = "console"
	// AuditFromMCP is an act made for a session of `kubetower mcp`: its
	// requests, and what the console did on their behalf.
	AuditFromMCP = "mcp"
)

// AuditAct is one act: its attempt and outcome records joined on their id, or
// the single record of a read. Every field is a record's, named as the record
// names it (internal/audit), but Source, Ended and Recorded.
type AuditAct struct {
	ID string `json:"id"`
	// Time is when the act began: its attempt, or its single record; its
	// outcome's when only that is kept.
	Time string `json:"time"`
	// Ended is when its outcome was recorded. Empty while there is none.
	Ended string `json:"ended,omitempty"`
	// Recorded is which records were found: `once` for a read of
	// `kubetower mcp`, `both` for an attempt and its outcome, `attempt` for an
	// attempt with no outcome yet - a request that was sent - and `outcome` for
	// an outcome whose attempt is no longer kept, when Time is the outcome's.
	Recorded string `json:"recorded"`
	// Source is where the act came from: the console's pages, or
	// `kubetower mcp`.
	Source string `json:"source"`
	Act    string `json:"act"`

	Who        string `json:"who"`
	Via        string `json:"via"`
	OnBehalfOf string `json:"onBehalfOf,omitempty"`
	Tool       string `json:"tool,omitempty"`

	Cluster     string `json:"cluster"`
	Verb        string `json:"verb"`
	Group       string `json:"group,omitempty"`
	Resource    string `json:"resource"`
	Subresource string `json:"subresource,omitempty"`
	Namespace   string `json:"namespace"`
	Name        string `json:"name"`
	Key         string `json:"key,omitempty"`
	Extension   string `json:"extension,omitempty"`
	Change      string `json:"change,omitempty"`
	Target      string `json:"target,omitempty"`
	// Operation is the ID of the act this one is part of: an application's
	// Stop or Start (act `app`), on each write it made.
	Operation string `json:"operation,omitempty"`
	DryRun    bool   `json:"dryRun,omitempty"`
	Force     bool   `json:"force,omitempty"`

	Decision string `json:"decision"`
	Outcome  string `json:"outcome,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

// The values of AuditAct.Recorded.
const (
	AuditOnce    = "once"
	AuditBoth    = "both"
	AuditAttempt = "attempt"
	AuditOutcome = "outcome"
)

// AuditReader reads the trail back.
type AuditReader interface {
	AuditTrail(ctx context.Context) AuditTrail
}

func (a *API) getAuditTrail(w http.ResponseWriter, r *http.Request) {
	trail := a.deps.Audit.AuditTrail(r.Context())
	if trail.Acts == nil {
		trail.Acts = []AuditAct{}
	}
	writeOK(w, trail)
}
