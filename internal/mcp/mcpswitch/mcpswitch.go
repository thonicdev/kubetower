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
// in between. This holds for one console.
package mcpswitch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/thonicdev/kubetower/internal/statefile"
)

// FileName is the switch's file in the state directory.
const FileName = "mcp.json"

// IssuedFileName is the file of the latest second an MCP session was stamped.
// Apart from the switch's: it is written at each sign-in, which never writes
// the switch.
const IssuedFileName = "mcp-issued.json"

// Store is the switch. Safe from any goroutine; a nil Store is off and keeps
// nothing.
type Store struct {
	path       string
	issuedPath string
	// say speaks of the switch's file, sayIssued of the stamps': one failing
	// does not silence the other.
	say, sayIssued *statefile.Complainer

	// Now is the clock a switch-off reads: time.Now, but in a test.
	Now func() time.Time

	mu    sync.RWMutex
	on    bool
	offAt time.Time
	// lastIssued is the latest second a session was stamped, before a restart
	// included once its file is read (readIssued).
	lastIssued time.Time
}

type persisted struct {
	Enabled bool `json:"enabled"`
	// OffAt is when the switch was last turned off, in Unix seconds; 0 for
	// never.
	OffAt int64 `json:"offAt,omitempty"`
}

type persistedIssued struct {
	// IssuedAt is the latest stamp, in Unix seconds.
	IssuedAt int64 `json:"issuedAt"`
}

// New reads dir's file. An empty dir keeps the switch in memory only. A file
// that cannot be read, or does not hold a switch, reads as off: the safe state
// needs nothing to have been written.
func New(dir string, logf func(string, ...any)) *Store {
	s := &Store{say: statefile.NewComplainer(logf), sayIssued: statefile.NewComplainer(logf), Now: time.Now}
	if dir = strings.TrimSpace(dir); dir != "" {
		s.path = filepath.Join(dir, FileName)
		s.issuedPath = filepath.Join(dir, IssuedFileName)
	}
	s.load()
	return s
}

func (s *Store) load() {
	if s.path == "" {
		return
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		if !os.IsNotExist(err) {
			s.say.Log("mcp: %s could not be read (%v); the MCP server is off", s.path, err)
		}
		return
	}
	var file persisted
	if err := json.Unmarshal(raw, &file); err != nil {
		s.say.Log("mcp: %s is not usable; the MCP server is off", s.path)
		return
	}
	s.on = file.Enabled
	if file.OffAt > 0 {
		s.offAt = time.Unix(file.OffAt, 0)
	}
}

// OffAt is when the switch was last turned off, the zero time for never.
func (s *Store) OffAt() time.Time {
	if s == nil {
		return time.Time{}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.offAt
}

// Enabled is whether the switch is on.
func (s *Store) Enabled() bool {
	if s == nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.on
}

// Issue is the second an MCP session opened at now is stamped issued, and
// false while the switch is off. The stamp is past the last switch-off's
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
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.on {
		return time.Time{}, false
	}
	stamp := now.Truncate(time.Second)
	if floor := s.offAt.Truncate(time.Second).Add(time.Second); !s.offAt.IsZero() && stamp.Before(floor) {
		stamp = floor
	}
	s.readIssued()
	if stamp.After(s.lastIssued) {
		s.lastIssued = stamp
		if s.issuedPath != "" {
			raw, _ := json.Marshal(persistedIssued{IssuedAt: stamp.Unix()})
			if err := statefile.Write(s.issuedPath, raw); err != nil {
				s.sayIssued.Once("mcp: %v", err)
			} else {
				s.sayIssued.Clear()
			}
		}
	}
	return stamp, true
}

// readIssued brings lastIssued up to what the state directory holds. Called
// with the lock held.
func (s *Store) readIssued() {
	if s.issuedPath == "" {
		return
	}
	raw, err := os.ReadFile(s.issuedPath)
	if os.IsNotExist(err) {
		return
	}
	var file persistedIssued
	if err == nil {
		err = json.Unmarshal(raw, &file)
	}
	if err != nil {
		s.sayIssued.Once("mcp: %s could not be read: %v", s.issuedPath, err)
		return
	}
	if at := time.Unix(file.IssuedAt, 0); file.IssuedAt > 0 && at.After(s.lastIssued) {
		s.lastIssued = at
	}
}

// Set turns the switch on or off, in memory first: a failed write
// (statefile.ErrNotSaved) leaves it in effect until the next start.
func (s *Store) Set(on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.on = on
	if !on {
		// No earlier than the latest session stamped, and a second past the
		// previous switch-off at least, even in its own second or with the
		// clock set back: this switch-off must revoke every session opened
		// before it (Issue).
		at := s.Now()
		s.readIssued()
		if at.Before(s.lastIssued) {
			at = s.lastIssued
		}
		if !s.offAt.IsZero() {
			if floor := s.offAt.Truncate(time.Second).Add(time.Second); at.Before(floor) {
				at = floor
			}
		}
		s.offAt = at
	}
	if s.path == "" {
		return nil
	}
	file := persisted{Enabled: on}
	if !s.offAt.IsZero() {
		file.OffAt = s.offAt.Unix()
	}
	raw, _ := json.Marshal(file)
	if err := statefile.Write(s.path, raw); err != nil {
		s.say.Once("mcp: %v", err)
		return err
	}
	s.say.Clear()
	return nil
}
