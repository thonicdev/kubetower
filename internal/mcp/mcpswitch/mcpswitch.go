// Package mcpswitch keeps the Settings switch of `kubetower mcp`, the
// read-only MCP server a person's own assistant starts: off until the person
// turns it on, in the state directory, the desktop's only.
//
// The switch is the whole credential's life. The console mints an MCP code
// only while it is on (internal/auth), and every request of an MCP session is
// refused while it is off (internal/mcp/mcpgate), so turning it off ends every MCP
// session at once, with nothing to revoke one by one.
package mcpswitch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/thonicdev/kubetower/internal/statefile"
)

// FileName is the file in the state directory.
const FileName = "mcp.json"

// Store is the switch. Safe from any goroutine; a nil Store is off and keeps
// nothing.
type Store struct {
	path string
	say  *statefile.Complainer

	mu sync.RWMutex
	on bool
}

type persisted struct {
	Enabled bool `json:"enabled"`
}

// New reads dir's file. An empty dir keeps the switch in memory only. A file
// that cannot be read, or does not hold a switch, reads as off: the safe state
// needs nothing to have been written.
func New(dir string, logf func(string, ...any)) *Store {
	s := &Store{say: statefile.NewComplainer(logf)}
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
	if s.path == "" {
		return nil
	}
	raw, _ := json.Marshal(persisted{Enabled: on})
	if err := statefile.Write(s.path, raw); err != nil {
		s.say.Once("mcp: %v", err)
		return err
	}
	s.say.Clear()
	return nil
}
