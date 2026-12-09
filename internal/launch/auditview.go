package launch

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/audit"
)

// auditTrail is the audit view's reader: the records this console wrote, read
// back where it can read them.
//
//   - **The desktop** writes them to its process log (auditLog, mcpAuditLog),
//     one JSON line each among the log's other lines, so they are read back
//     from that file and the one previous generation it keeps (logfile.go).
//   - **The server profile** writes them to stdout, which leaves the pod as it
//     is written and which this process cannot read back. Its answer says so
//     and lists nothing: an empty list there would read as "nothing was done".
type auditTrail struct {
	inCluster bool
	// dir is the state directory, where the log is (logToFile).
	dir func() string
}

func (t auditTrail) AuditTrail(_ context.Context) api.AuditTrail {
	if t.inCluster {
		return api.AuditTrail{State: api.AuditStdout}
	}
	path := filepath.Join(t.dir(), logFileName)
	var records []audit.Record
	// The previous generation first: records are joined in the order written.
	for _, file := range []string{path + ".1", path} {
		read, err := readRecords(file)
		if err != nil {
			return api.AuditTrail{State: api.AuditUnreadable, Reason: err.Error()}
		}
		records = append(records, read...)
	}
	acts := audit.Join(records)
	trail := api.AuditTrail{State: api.AuditKept, Acts: make([]api.AuditAct, 0, min(len(acts), api.AuditLimit))}
	if len(acts) > api.AuditLimit {
		acts, trail.Truncated = acts[:api.AuditLimit], true
	}
	for _, act := range acts {
		trail.Acts = append(trail.Acts, auditAct(act))
	}
	return trail
}

// readRecords is the records in one generation of the log. A file that is not
// there holds none: a console that has not written its log yet, or never set
// one aside.
func readRecords(path string) ([]audit.Record, error) {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		// The cause without the path: the file's name says which.
		var at *fs.PathError
		if errors.As(err, &at) {
			err = at.Err
		}
		return nil, fmt.Errorf("%s could not be opened: %w", filepath.Base(path), err)
	}
	defer func() { _ = file.Close() }()
	records, err := audit.Read(file)
	if err != nil {
		return nil, fmt.Errorf("%s could not be read: %w", filepath.Base(path), err)
	}
	return records, nil
}

// auditAct is one act as the API answers it.
func auditAct(e audit.Entry) api.AuditAct {
	recorded := api.AuditBoth
	switch e.Phase {
	case audit.Once:
		recorded = api.AuditOnce
	case audit.Attempt:
		recorded = api.AuditAttempt
	}
	source := api.AuditFromConsole
	if e.MCP || e.Act == audit.MCP {
		source = api.AuditFromMCP
	}
	return api.AuditAct{
		ID: e.ID, Time: e.Time, Ended: e.Ended, Recorded: recorded, Source: source, Act: e.Act,
		Who: e.Who, Via: e.Via, OnBehalfOf: e.OnBehalfOf, Tool: e.Tool,
		Cluster: e.Cluster, Verb: e.Verb, Group: e.Group, Resource: e.Resource, Subresource: e.Subresource,
		Namespace: e.Namespace, Name: e.Name, Key: e.Key, Extension: e.Extension, Change: e.Change, Target: e.Target,
		DryRun: e.DryRun, Force: e.Force,
		Decision: e.Decision, Outcome: e.Outcome, Reason: e.Reason,
	}
}
