// Package mcpswitch keeps the Settings switch of `kubetower mcp`, the
// read-only MCP server a person's own assistant starts: off until the person
// turns it on, in the state directory, the desktop's only.
//
// The switch is the whole credential's life. The console mints an MCP code
// only while it is on (internal/auth), and every request of an MCP session is
// refused while it is off (internal/mcp/mcpgate). Turning it off also records
// when (OffAt), and internal/auth refuses every MCP session issued until then,
// so a credential handed out before does not come back when the switch is
// turned on again. The latest second a session was stamped (Issue) is kept too,
// in a file of its own: a switch-off is never earlier than it, so it revokes
// every session stamped before it, the clock set back or the console restarted
// in between.
//
// That file also holds the second of the last switch-off.
//
// The state directory may serve several consoles. The switch is one for all of
// them: its files are read and written under a lock held between processes, and
// each console follows them (refresh).
package mcpswitch

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/thonicdev/kubetower/internal/statefile"
)

// FileName is the switch's file in the state directory.
const FileName = "mcp.json"

// IssuedFileName is the file of the latest second an MCP session was stamped or
// the switch turned off. Apart from the switch's: it is written at each sign-in,
// which never writes the switch.
const IssuedFileName = "mcp-issued.json"

// LockFileName is the file a console holds locked while it reads and writes the
// two others. It stays, empty.
const LockFileName = "mcp.lock"

// settledAfter is how long the switch's file has been seen with one time and
// size before they are taken for unchanged content: two writes closer than a
// file system tells apart may carry the same time. Counted here, not from the
// file's own time, which another machine's clock may have set.
const settledAfter = 2 * time.Second

// lastSecond is the end of the year 9999, the latest second either file holds.
const lastSecond = 253402300799

// Store is the switch. Safe from any goroutine; a nil Store is off and keeps
// nothing.
type Store struct {
	path       string
	issuedPath string
	lockPath   string
	// say speaks of writing the switch's file, sayRead of reading it, sayIssued
	// of the stamps' file and sayLock of the lock: one failing does not silence
	// another.
	say, sayRead, sayIssued, sayLock *statefile.Complainer

	// Now is the clock a switch-off reads: time.Now, but in a test.
	Now func() time.Time

	mu    sync.Mutex
	on    bool
	offAt time.Time
	// seen is the switch's file as last read or written, nil before either;
	// seenTime and seenSize are the file's, seenSince when they were first seen,
	// and settled whether they are enough to tell that it has not changed since
	// (settledAfter).
	seen      []byte
	seenTime  time.Time
	seenSize  int64
	seenSince time.Time
	settled   bool
	// unusable is a file that cannot be read, or holds no switch: the switch is
	// off until it can, or is set.
	unusable bool
	// offUnsaved is a switch-off made here over an unusable file and not saved:
	// that file back, the switch stays off (refresh).
	offUnsaved bool
	// lastIssued is the latest second a session was stamped or the switch turned
	// off, before a restart included once its file is read (readIssued).
	lastIssued time.Time
	// savedIssued is the second that file holds, zero for none: it is written
	// until it holds lastIssued.
	savedIssued time.Time
}

type persisted struct {
	// Enabled is nil in a file that does not say.
	Enabled *bool `json:"enabled"`
	// OffAt is when the switch was last turned off, in Unix seconds; 0 for
	// never.
	OffAt int64 `json:"offAt,omitempty"`
	// Write is another text at each write, so that a console tells a switch set
	// again from the one it has read. Earlier versions write none.
	Write string `json:"write,omitempty"`
}

type persistedIssued struct {
	// IssuedAt is the latest stamp or switch-off, in Unix seconds.
	IssuedAt int64 `json:"issuedAt"`
}

// New reads dir's file. An empty dir keeps the switch in memory only. A file
// that cannot be read, or does not hold a switch, reads as off: the safe state
// needs nothing to have been written.
func New(dir string, logf func(string, ...any)) *Store {
	s := &Store{say: statefile.NewComplainer(logf), sayRead: statefile.NewComplainer(logf),
		sayIssued: statefile.NewComplainer(logf), sayLock: statefile.NewComplainer(logf), Now: time.Now}
	if dir = strings.TrimSpace(dir); dir != "" {
		s.path = filepath.Join(dir, FileName)
		s.issuedPath = filepath.Join(dir, IssuedFileName)
		s.lockPath = filepath.Join(dir, LockFileName)
	}
	s.refresh()
	return s
}

// refresh brings the switch up to its file, read again when its time or size
// changed. Unchanged, it costs one os.Stat. Called with s.mu held; the file is
// replaced whole, so reading it needs no other lock. The file as it was last
// seen changes nothing: a switch set here whose write failed stands until the
// file says something else, or is written again and says off. So does a
// switch-off made while the file could not be read, over what the file says once
// it can, unless that holds a later one.
//
// While the file cannot be read, or is missing where there was one, the switch
// is off and the last switch-off stays as it was: requests are refused until the
// file can be read, and the sessions still standing then go on.
func (s *Store) refresh() {
	if s.path == "" {
		return
	}
	info, statErr := os.Stat(s.path)
	if statErr == nil && s.settled && info.ModTime().Equal(s.seenTime) && info.Size() == s.seenSize {
		return
	}
	readAt := time.Now()
	raw, err := os.ReadFile(s.path)
	if os.IsNotExist(err) && s.neverWritten() {
		return
	}
	changed := s.seen == nil || !bytes.Equal(raw, s.seen)
	var file persisted
	if err == nil {
		if err = json.Unmarshal(raw, &file); err == nil && !file.valid() {
			err = errors.New("it holds no switch")
		}
	}
	if err != nil {
		s.unusable, s.settled = true, false
		s.sayRead.Once("mcp: %s could not be read (%v); the MCP server is off", s.path, err)
		return
	}
	if s.unusable {
		s.unusable = false
		s.sayRead.Clear()
	}
	again := statErr != nil || !info.ModTime().Equal(s.seenTime) || info.Size() != s.seenSize
	// Taken before the read: a file replaced in between is read again.
	if again {
		s.seenSince = readAt
	}
	if s.settled = statErr == nil; s.settled {
		s.seenTime, s.seenSize = info.ModTime(), info.Size()
		s.settled = readAt.Sub(s.seenSince) > settledAfter
	}
	stays := s.offUnsaved && file.OffAt <= s.offAt.Unix()
	s.offUnsaved = false
	if !changed {
		s.on = s.on && (*file.Enabled || !again)
		return
	}
	s.seen, s.on = raw, *file.Enabled && !stays
	if at := time.Unix(file.OffAt, 0); file.OffAt > 0 && at.After(s.offAt) {
		s.offAt = at
	}
}

// read is refresh from the file itself, whatever its time and size. Called with
// the lock (locked) and s.mu held.
func (s *Store) read() {
	s.settled = false
	s.refresh()
}

// valid is whether the file says where the switch stands, with a date that is
// one: 0 to the end of the year 9999.
func (p persisted) valid() bool {
	return p.Enabled != nil && p.OffAt >= 0 && p.OffAt <= lastSecond
}

// neverWritten is whether the file is missing because none was written yet.
func (s *Store) neverWritten() bool {
	if s.seen != nil || s.unusable {
		return false
	}
	_, err := os.Stat(s.issuedPath)
	return s.on || os.IsNotExist(err)
}

// locked takes the state directory's lock, so that one console at a time reads
// and writes the switch and the stamp, and answers what lets it go. Taken
// before s.mu, which a wait for another console then never holds. Where there
// is no lock to be had the files are written all the same: err is why.
func (s *Store) locked() (release func(), err error) {
	if s.lockPath == "" {
		return func() {}, nil
	}
	release, err = statefile.Lock(s.lockPath)
	if err != nil {
		return func() {}, err
	}
	return release, nil
}

// written says once that a file was written with no lock held, err being why.
func (s *Store) written(err error) {
	if err != nil {
		s.sayLock.Once("mcp: written without a lock: %v", err)
	}
}

// OffAt is when the switch was last turned off, the zero time for never.
func (s *Store) OffAt() time.Time {
	if s == nil {
		return time.Time{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	return s.offAt
}

// Enabled is whether the switch is on.
func (s *Store) Enabled() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	return s.on && !s.unusable
}

// Issue is the second an MCP session opened at now is stamped issued, and
// false while the switch is off, or once no second is left. The stamp is past the last switch-off's
// second, so the session opens, and is kept under the same lock, so whichever
// switch-off comes next is at that second or later and revokes it (Set),
// whatever the clock does. After a switch-off made while the clock was ahead
// the stamp is later than now; internal/auth bounds that session's life by the
// clock instead.
//
// A stamp that cannot be written is kept in memory: it then binds this
// process's switch-offs, and not those after a restart.
func (s *Store) Issue(now time.Time) (time.Time, bool) {
	if s == nil {
		return time.Time{}, false
	}
	release, unlocked := s.locked()
	defer release()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.read()
	if !s.on || s.unusable {
		return time.Time{}, false
	}
	stamp := now.Truncate(time.Second)
	if floor := s.offAt.Truncate(time.Second).Add(time.Second); !s.offAt.IsZero() && stamp.Before(floor) {
		stamp = floor
	}
	// A switch-off past the last second there is could not revoke it.
	if stamp.Unix() > lastSecond {
		return time.Time{}, false
	}
	s.readIssued()
	s.keepIssued(stamp, unlocked)
	return stamp, true
}

// keepIssued makes at the latest second kept, unless a later one is, and writes
// it unless the file has it: a write that failed is made again by the next act.
// Called with the lock and s.mu held, after readIssued.
func (s *Store) keepIssued(at time.Time, unlocked error) {
	if at.After(s.lastIssued) {
		s.lastIssued = at
	}
	if s.issuedPath == "" || !s.lastIssued.After(s.savedIssued) {
		return
	}
	raw, _ := json.Marshal(persistedIssued{IssuedAt: s.lastIssued.Unix()})
	if err := statefile.Write(s.issuedPath, raw); err != nil {
		s.sayIssued.Once("mcp: %v", err)
		return
	}
	s.savedIssued = s.lastIssued
	s.sayIssued.Clear()
	s.written(unlocked)
}

// readIssued brings lastIssued up to what the state directory holds. Called
// with the lock held.
func (s *Store) readIssued() {
	if s.issuedPath == "" {
		return
	}
	s.savedIssued = time.Time{}
	raw, err := os.ReadFile(s.issuedPath)
	if os.IsNotExist(err) {
		return
	}
	var file persistedIssued
	if err == nil {
		if err = json.Unmarshal(raw, &file); err == nil && (file.IssuedAt < 0 || file.IssuedAt > lastSecond) {
			err = errors.New("it holds no date")
		}
	}
	if err != nil {
		s.sayIssued.Once("mcp: %s could not be read: %v", s.issuedPath, err)
		return
	}
	if file.IssuedAt > 0 {
		s.savedIssued = time.Unix(file.IssuedAt, 0)
	}
	if s.savedIssued.After(s.lastIssued) {
		s.lastIssued = s.savedIssued
	}
}

// Set turns the switch on or off, in memory first: a failed write
// (statefile.ErrNotSaved) leaves it in effect until the next start. The file is
// read first, under the lock.
//
// Over a file that cannot be read, turning the switch on starts the switch anew,
// and the log says so. Where that file cannot be replaced either the switch
// stays off, nothing is changed, and the error is no ErrNotSaved.
func (s *Store) Set(on bool) error {
	release, unlocked := s.locked()
	defer release()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.read()
	s.readIssued()
	wasOn, wasOffAt := s.on, s.offAt
	if !on || s.unusable {
		// No earlier than the latest session stamped, and a second past the
		// previous switch-off at least, even in its own second or with the
		// clock set back: this switch-off must revoke every session opened
		// before it (Issue).
		at := s.Now()
		if at.Before(s.lastIssued) {
			at = s.lastIssued
		}
		if !s.offAt.IsZero() {
			if floor := s.offAt.Truncate(time.Second).Add(time.Second); at.Before(floor) {
				at = floor
			}
		}
		// Nor in the latest second kept, over a file that cannot be read: what
		// another console sets after a switch-off made here holds a later one,
		// and is followed (refresh).
		if s.unusable && !s.lastIssued.IsZero() {
			if floor := s.lastIssued.Truncate(time.Second).Add(time.Second); at.Before(floor) {
				at = floor
			}
		}
		if last := time.Unix(lastSecond, 0); at.After(last) {
			at = last
		}
		s.offAt = at
	}
	s.on = on
	if s.path == "" {
		return nil
	}
	file := persisted{Enabled: &on, Write: rand.Text()}
	if !s.offAt.IsZero() {
		file.OffAt = s.offAt.Unix()
		s.keepIssued(time.Unix(file.OffAt, 0), unlocked)
	}
	raw, _ := json.Marshal(file)
	if err := statefile.Write(s.path, raw); err != nil {
		if on && s.unusable {
			s.on, s.offAt = wasOn, wasOffAt
			err = fmt.Errorf("%s can be neither read nor replaced, the MCP server stays off: %s",
				s.path, strings.TrimPrefix(err.Error(), statefile.ErrNotSaved.Error()+": "))
		}
		if !on {
			s.offUnsaved = s.unusable
		}
		s.say.Once("mcp: %v", err)
		return err
	}
	if on && s.unusable {
		s.say.Log("mcp: %s was replaced; the switch starts anew", s.path)
	}
	s.seen, s.unusable, s.offUnsaved = raw, false, false
	s.say.Clear()
	s.sayRead.Clear()
	s.written(unlocked)
	return nil
}
