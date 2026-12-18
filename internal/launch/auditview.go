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
//     read of `kubetower mcp` is refused: the answer says so (mcpBroken, what
//     broke it) beside whatever it says of the file, which is still listed
//     when it can be read and still unreadable when it cannot.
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

func (t auditTrail) AuditTrail(ctx context.Context) api.AuditTrail {
	if t.inCluster {
		return api.AuditTrail{State: api.AuditStdout}
	}
	trail := t.read(ctx)
	if err := t.mcp.Broken(); err != nil {
		trail.MCPBroken = err.Error()
	}
	return trail
}

// auditReads lets one read of the audit file run at a time: each holds up to
// twice readCap of raw bytes, and nothing else bounds how many requests ask.
var auditReads = make(chan struct{}, 1)

// read is what the audit file says, without the state of the MCP log.
func (t auditTrail) read(ctx context.Context) api.AuditTrail {
	if err := t.opened(); err != nil {
		return api.AuditTrail{State: api.AuditUnreadable, Reason: err.Error()}
	}
	select {
	case auditReads <- struct{}{}:
		defer func() { <-auditReads }()
	case <-ctx.Done():
		return api.AuditTrail{State: api.AuditUnreadable, Reason: "the read waited for another and was stopped: " + ctx.Err().Error()}
	}
	records, cut, err := readGenerations(filepath.Join(t.dir(), auditFileName))
	if err != nil {
		return api.AuditTrail{State: api.AuditUnreadable, Reason: err.Error()}
	}
	acts := audit.Join(records)
	trail := api.AuditTrail{State: api.AuditKept, Acts: make([]api.AuditAct, 0, min(len(acts), api.AuditLimit)), Truncated: cut}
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
//
// A generation past readCap is read from its end, from the first whole record
// there: the newest records, which are the ones listed, and cut says older
// ones were left out.
func readGenerations(path string) (records []audit.Record, cut bool, err error) {
	names := []string{path + ".1", path}
	for range readTries {
		files, err := openGenerations(names)
		if err != nil {
			return nil, false, err
		}
		if !stillAt(names, files) {
			closeAll(files)
			continue
		}
		raws, cut, err := readAll(names, files)
		closeAll(files)
		if err != nil {
			return nil, false, err
		}
		for i, raw := range raws {
			read, err := decodeRecords(bytes.NewReader(raw))
			if err != nil {
				return nil, false, fmt.Errorf("%s could not be read: %w", filepath.Base(names[i]), err)
			}
			records = append(records, read...)
		}
		return records, cut, nil
	}
	return nil, false, fmt.Errorf("%s was being set aside on every read", filepath.Base(path))
}

// openGenerations opens the two generations; a variable so that a test can set
// one aside before they are read.
var openGenerations = openAll

// decodeRecords decodes one generation's records; a variable so that a test can
// see what is still open while it runs.
var decodeRecords = audit.Read

// readCap is the most one generation is read of: its cap. A file that grew
// past it - a desktop sink whose rotation kept failing, a file written before
// the cap held - is read from its end.
const readCap = logSizeCap

// readAll is the bytes of each file opened, nil where none was, and whether
// one was read from its end only.
func readAll(names []string, files []*os.File) (raws [][]byte, cut bool, err error) {
	raws = make([][]byte, len(files))
	for i, file := range files {
		if file == nil {
			continue
		}
		raw, end, err := readEnd(file)
		if err != nil {
			// The cause without the path, as openAll says it.
			var at *fs.PathError
			if errors.As(err, &at) {
				err = at.Err
			}
			return nil, false, fmt.Errorf("%s could not be read: %w", filepath.Base(names[i]), err)
		}
		raws[i], cut = raw, cut || end
	}
	return raws, cut, nil
}

// readEnd is at most readCap bytes of file: all of it, or its last readCap
// bytes from the first whole line there, and end true.
func readEnd(file *os.File) (raw []byte, end bool, err error) {
	info, err := file.Stat()
	if err != nil {
		return nil, false, err
	}
	if size := info.Size(); size > readCap {
		if _, err := file.Seek(size-readCap, io.SeekStart); err != nil {
			return nil, false, err
		}
		end = true
	}
	raw, err = io.ReadAll(io.LimitReader(file, readCap))
	if err != nil {
		return nil, false, err
	}
	if end {
		// The first line is a record's tail.
		if at := bytes.IndexByte(raw, '\n'); at >= 0 {
			raw = raw[at+1:]
		} else {
			raw = nil
		}
	}
	return raw, end, nil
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
		Operation: e.Operation, DryRun: e.DryRun, Force: e.Force,
		Decision: e.Decision, Outcome: e.Outcome, Reason: e.Reason,
	}
}
