// Package mcpswitch keeps the Settings switch of `kubetower mcp`, the
// read-only MCP server a person's own assistant starts: off until the person
// turns it on, in the state directory, the desktop's only.
//
// The switch is the whole credential's life. The console mints an MCP code
// only while it is on (internal/auth), and every request of an MCP session is
// refused while it is off (internal/mcp/mcpgate). Turning it off also records
// when (OffAt), and internal/auth refuses every MCP session issued until then,
// so a credential handed out before does not come back when the switch is
// turned on again.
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

// FileName is the file in the state directory.
const FileName = "mcp.json"

// Store is the switch. Safe from any goroutine; a nil Store is off and keeps
// nothing.
type Store struct {
	path string
	say  *statefile.Complainer

	mu    sync.RWMutex
	on    bool
	offAt time.Time
	now   func() time.Time
}

type persisted struct {
	Enabled bool `json:"enabled"`
	// OffAt is when the switch was last turned off, in Unix seconds; 0 for
	// never.
	OffAt int64 `json:"offAt,omitempty"`
}

// New reads dir's file. An empty dir keeps the switch in memory only. A file
// that cannot be read, or does not hold a switch, reads as off: the safe state
// needs nothing to have been written.
func New(dir string, logf func(string, ...any)) *Store {
	s := &Store{say: statefile.NewComplainer(logf), now: time.Now}
	if dir = strings.TrimSpace(dir); dir != "" {
		s.path = filepath.Join(dir, FileName)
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

// Set turns the switch on or off, in memory first: a failed write
// (statefile.ErrNotSaved) leaves it in effect until the next start.
func (s *Store) Set(on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.on = on
	if !on {
		// A second past the previous switch-off at least, even in its own
		// second or with the clock set back: an MCP session opened between the
		// two is stamped past the first (internal/auth, mcpIssued), and the
		// second must revoke it.
		at := s.now()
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
