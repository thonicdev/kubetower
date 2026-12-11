package launch

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/audit"
)

// auditTrail is the audit view's reader: the records this console wrote, read
// back where it can read them.
//
//   - **The desktop** writes them to its audit file (auditLog, mcpAuditLog,
//     auditfile.go), which nothing else writes to, so they are read back from
//     that file and the one previous generation it keeps. A file that could
//     not be opened at start is answered unreadable: the records went nowhere,
//     which is not the same answer as none.
//     Once a record of `kubetower mcp` could not be written, the log those
//     records go through is broken until the console restarts, and every
//     read of `kubetower mcp` is refused: the view says so (broken), with
//     what broke it, and still lists what the file holds.
//   - **The server profile** writes them to stdout, which leaves the pod as it
//     is written and which this process cannot read back. Its answer says so
//     and lists nothing: an empty list there would read as "nothing was done".
type auditTrail struct {
	inCluster bool
	// dir is the state directory, where the audit file is.
	dir func() string
	// opened is nil while the audit file is open, and why not otherwise
	// (auditFileState).
	opened func() error
	// mcp is the log the records of `kubetower mcp` go through, the one its
	// gate refuses a read on (mcpAuditLog); nil where there is none.
	mcp *audit.Log
}

func (t auditTrail) AuditTrail(_ context.Context) api.AuditTrail {
	if t.inCluster {
		return api.AuditTrail{State: api.AuditStdout}
	}
	if err := t.opened(); err != nil {
		return api.AuditTrail{State: api.AuditUnreadable, Reason: err.Error()}
	}
	records, err := readGenerations(filepath.Join(t.dir(), auditFileName))
	if err != nil {
		// Broken first: that every read of `kubetower mcp` is refused is the
		// answer the person came for; why the file is unreadable follows it.
		if broken := t.mcp.Broken(); broken != nil {
			return api.AuditTrail{State: api.AuditBroken, Reason: broken.Error() + "; " + err.Error()}
		}
		return api.AuditTrail{State: api.AuditUnreadable, Reason: err.Error()}
	}
	acts := audit.Join(records)
	trail := api.AuditTrail{State: api.AuditKept, Acts: make([]api.AuditAct, 0, min(len(acts), api.AuditLimit))}
	if err := t.mcp.Broken(); err != nil {
		trail.State, trail.Reason = api.AuditBroken, err.Error()
	}
	if len(acts) > api.AuditLimit {
		acts, trail.Truncated = acts[:api.AuditLimit], true
	}
	for _, act := range acts {
		trail.Acts = append(trail.Acts, auditAct(act))
	}
	return trail
}

// readTries is how many times a read is begun again when the file was set
// aside while it was being opened.
const readTries = 3

// readGenerations is the records in the file at path and its previous
// generation, previous first: records are joined in the order written.
//
// Both are opened before either is read, and then still have to be the files
// at those names: a file set aside between the two opens would otherwise move
// its records to the name already opened, and the answer would miss them.
// When it was, the read begins again; an open file keeps its records whatever
// becomes of its name, so what is read after that check is one consistent
// pair. Still moving after readTries, it is an error rather than a partial
// answer.
//
// **Each file is read whole and closed before any record is decoded**: while
// one is open, a rotation that lands cannot replace audit.log.1 on Windows,
// whatever the file shares, and the strict file then refuses every read of
// `kubetower mcp` until a restart. Read, not decoded, it is held for the time
// of one read of at most readCap bytes.
func readGenerations(path string) ([]audit.Record, error) {
	names := []string{path + ".1", path}
	for range readTries {
		files, err := openAll(names)
		if err != nil {
			return nil, err
		}
		if !stillAt(names, files) {
			closeAll(files)
			continue
		}
		raws, err := readAll(names, files)
		closeAll(files)
		if err != nil {
			return nil, err
		}
		var records []audit.Record
		for i, raw := range raws {
			read, err := decodeRecords(bytes.NewReader(raw))
			if err != nil {
				return nil, fmt.Errorf("%s could not be read: %w", filepath.Base(names[i]), err)
			}
			records = append(records, read...)
		}
		return records, nil
	}
	return nil, fmt.Errorf("%s was being set aside on every read", filepath.Base(path))
}

// decodeRecords decodes one generation's records; a variable so that a test can
// see what is still open while it runs.
var decodeRecords = audit.Read

// readCap is the most one generation is read of. The strict file is set aside
// before it passes logSizeCap; twice that leaves room for a file written
// before the cap held, and bounds what an outsized one costs.
const readCap = 2 * logSizeCap

// readAll is the bytes of each file opened, nil where none was.
func readAll(names []string, files []*os.File) ([][]byte, error) {
	raws := make([][]byte, len(files))
	for i, file := range files {
		if file == nil {
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(file, readCap+1))
		if err != nil {
			// The cause without the path, as openAll says it.
			var at *fs.PathError
			if errors.As(err, &at) {
				err = at.Err
			}
			return nil, fmt.Errorf("%s could not be read: %w", filepath.Base(names[i]), err)
		}
		if int64(len(raw)) > readCap {
			return nil, fmt.Errorf("%s is larger than %d bytes", filepath.Base(names[i]), int64(readCap))
		}
		raws[i] = raw
	}
	return raws, nil
}

// openAll opens each name in turn; a file that is not there is nil, a
// generation not written yet.
func openAll(names []string) ([]*os.File, error) {
	files := make([]*os.File, len(names))
	for i, name := range names {
		file, err := openShared(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			closeAll(files)
			// The cause without the path: the file's name says which.
			var at *fs.PathError
			if errors.As(err, &at) {
				err = at.Err
			}
			return nil, fmt.Errorf("%s could not be opened: %w", filepath.Base(name), err)
		}
		files[i] = file
	}
	return files, nil
}

// stillAt is whether each name still names the file opened under it, or is
// still absent where none was.
func stillAt(names []string, files []*os.File) bool {
	for i, name := range names {
		now, err := os.Stat(name)
		if files[i] == nil {
			if !errors.Is(err, fs.ErrNotExist) {
				return false
			}
			continue
		}
		opened, statErr := files[i].Stat()
		if err != nil || statErr != nil || !os.SameFile(now, opened) {
			return false
		}
	}
	return true
}

func closeAll(files []*os.File) {
	for _, file := range files {
		if file != nil {
			_ = file.Close()
		}
	}
}

// auditAct is one act as the API answers it.
func auditAct(e audit.Entry) api.AuditAct {
	recorded := api.AuditBoth
	switch {
	case e.Phase == audit.Once:
		recorded = api.AuditOnce
	case e.Phase == audit.Attempt:
		recorded = api.AuditAttempt
	case !e.Joined:
		recorded = api.AuditOutcome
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
