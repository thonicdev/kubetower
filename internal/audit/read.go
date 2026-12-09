package audit

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"sort"
	"time"
)

// Reading the records back, for the console's audit view.
//
// The desktop keeps its records in a file nothing else writes to, so every
// whole line there is one write produced. A reader still checks each: a line
// is taken for a record only when it is one whole JSON object in the shape
// write produces: it begins with the record's first field, carries an id of
// newID's shape, a phase, an act and a time. Anything else - a line cut by a
// full disk, a note of records dropped - is passed over.

// recordPrefix is how every line write produces begins: Time is Record's first
// field.
var recordPrefix = []byte(`{"time":"`)

// idShape is newID's: 16 random bytes, hex.
var idShape = regexp.MustCompile(`^[0-9a-f]{32}$`)

// maxRecordLine is the longest line taken for a record. A record's fields are
// bounded (bound), so a written record is a few kibibytes at most even with
// every rune escaped; a longer line is somebody else's.
const maxRecordLine = 128 << 10

// Read is every record on r, in the order they were written. Lines that are
// not records are passed over. An error is r failing, never a line that is not
// a record.
func Read(r io.Reader) ([]Record, error) {
	reader := bufio.NewReaderSize(r, 64<<10)
	var out []Record
	var line []byte
	long := false
	for {
		chunk, err := reader.ReadSlice('\n')
		switch {
		case long:
			// The rest of a line already too long.
		case len(line)+len(chunk) > maxRecordLine:
			long, line = true, line[:0]
		default:
			line = append(line, chunk...)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if !long {
			if record, ok := parse(line); ok {
				out = append(out, record)
			}
		}
		line, long = line[:0], false
		if errors.Is(err, io.EOF) {
			return out, nil
		}
		if err != nil {
			return out, err
		}
	}
}

// parse is line as a record, or false.
func parse(line []byte) (Record, bool) {
	line = bytes.TrimRight(line, "\r\n")
	if !bytes.HasPrefix(line, recordPrefix) {
		return Record{}, false
	}
	var r Record
	if err := json.Unmarshal(line, &r); err != nil {
		return Record{}, false
	}
	if !idShape.MatchString(r.ID) || r.Act == "" {
		return Record{}, false
	}
	switch r.Phase {
	case Attempt, Outcome, Once:
	default:
		return Record{}, false
	}
	if _, err := time.Parse(time.RFC3339Nano, r.Time); err != nil {
		return Record{}, false
	}
	return r, true
}

// Entry is one act as its records tell it: the attempt's fields, with the
// outcome record's Outcome and Reason, or the single record of an act that
// only reads. Time is when the act began; Ended when its outcome was written,
// empty while there is none.
//
// Phase says which records were found: Once for a read, Attempt when no
// outcome was (a request that was sent), Outcome when the outcome was - with
// Joined when its attempt was too, and without it when the attempt was in a
// generation of the file no longer kept, when Time is the outcome's.
type Entry struct {
	Record
	Ended  string
	Joined bool
}

// Join is records as acts, newest first by the time each began: each attempt
// joined to its outcome on their id. records are in the order they were
// written, which is not the order of their times: the desktop's own records
// reach the file through a queue, behind records written at once. Acts that
// began at the same instant stay newest written first.
func Join(records []Record) []Entry {
	at := map[string]int{}
	var acts []Entry
	for _, r := range records {
		i, seen := at[r.ID]
		switch {
		case seen && r.Phase == Outcome && acts[i].Phase == Attempt:
			acts[i].Phase, acts[i].Joined = Outcome, true
			acts[i].Outcome, acts[i].Reason = r.Outcome, r.Reason
			acts[i].Ended = r.Time
		case seen:
			// A second record under one id that does not end an attempt: not
			// something write produces. The first stands.
		case r.Phase == Outcome:
			// Its attempt is not in what was read: the outcome repeats every
			// field of it, so it stands for the act.
			at[r.ID] = len(acts)
			acts = append(acts, Entry{Record: r, Ended: r.Time})
		default:
			at[r.ID] = len(acts)
			acts = append(acts, Entry{Record: r})
		}
	}
	for i, j := 0, len(acts)-1; i < j; i, j = i+1, j-1 {
		acts[i], acts[j] = acts[j], acts[i]
	}
	began := make(map[string]time.Time, len(acts))
	for _, act := range acts {
		// parse took only records whose time parses.
		began[act.ID], _ = time.Parse(time.RFC3339Nano, act.Time)
	}
	sort.SliceStable(acts, func(i, j int) bool { return began[acts[i].ID].After(began[acts[j].ID]) })
	return acts
}
