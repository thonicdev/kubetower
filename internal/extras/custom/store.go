package custom

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/thonicdev/kubetower/internal/statefile"
)

// Where a custom extra lives, under the state directory:
//
//	<dir>/extras/<id>/<version>/manifest.json
//	<dir>/custom-extras.json        which version of each is installed, and its sha256
const (
	DirName      = "extras"
	ManifestName = "manifest.json"
	FileName     = "custom-extras.json"
)

// format is the state file's format; a newer one is left alone (Store.Load).
const format = 1

// State is where an installed extra, or an update waiting for the person,
// stands at load.
type State string

const (
	// StateActive is loaded: the file is the one installed and it validates.
	StateActive State = "active"
	// StateHeld is an update that reads something the installed version did
	// not; it waits for the person to confirm it (Store.Confirm).
	StateHeld State = "held"
	// StateModified is a file whose sha256 is not the one pinned at install.
	// It is refused, never loaded.
	StateModified State = "modified"
	// StateMissing is a pinned version whose file is gone or unreadable.
	StateMissing State = "missing"
	// StateInvalid is a pinned file that does not validate any more - a build
	// with another contract range - or a pin the state file names wrongly.
	StateInvalid State = "invalid"
	// StateDisabled is an installed extra the person turned off (Store.Enable):
	// its file is the one pinned and validates, and nothing of it is drawn,
	// listed in the menu or sent.
	StateDisabled State = "disabled"
)

var (
	// ErrSameVersion refuses different bytes under a version already
	// installed: a version is never changed, an update is a new one.
	ErrSameVersion = errors.New("this version is installed with another content; an update is a new version")
	// ErrNotNewer refuses an update that is not a greater version than the
	// installed one.
	ErrNotNewer = errors.New("an update is a greater version than the installed one")
	// ErrVersionCase refuses a version differing only by case from the
	// installed one or the held one (1.0.0-RC, 1.0.0-rc): on a filesystem
	// that ignores case both are one directory, and the second would
	// overwrite the first's pinned file.
	ErrVersionCase = errors.New("a version differing only by case from another of this extra")
	// ErrNothingHeld is a confirmation with no matching update waiting.
	ErrNothingHeld = errors.New("no such update is waiting for confirmation")
	// ErrModified refuses a file whose sha256 is not the one pinned.
	ErrModified = errors.New("the file was changed after it was pinned")
	// ErrStateUnreadable refuses every install while the state file cannot
	// be read: writing would replace the pins it holds.
	ErrStateUnreadable = errors.New("the custom extras' state file cannot be read")
	// ErrNotInstalled is an act on an extra that is not installed.
	ErrNotInstalled = errors.New("no such custom extra is installed")
	// ErrUnavailable is every call on a nil Store: there is none under the
	// server profile.
	ErrUnavailable = errors.New("custom extras are not available here")
)

// pin is one installed extra in the state file.
type pin struct {
	Version     string    `json:"version"`
	SHA256      string    `json:"sha256"`
	InstalledAt time.Time `json:"installedAt"`
	// Held is an update waiting for the person.
	Held *held `json:"held,omitempty"`
	// Disabled is the person's Disable: kept pinned, never drawn. An older
	// build ignores the key and loads the extra.
	Disabled bool `json:"disabled,omitempty"`
}

type held struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

type stateDoc struct {
	Format int            `json:"format"`
	Extras map[string]pin `json:"extras"`
}

// Extra is an installed extra as Load finds it.
type Extra struct {
	ID          string    `json:"id"`
	Version     string    `json:"version"`
	SHA256      string    `json:"sha256"`
	InstalledAt time.Time `json:"installedAt"`
	State       State     `json:"state"`
	// Reasons says why it is not active.
	Reasons []Reason `json:"reasons,omitempty"`
	// Manifest is set when State is active or disabled, and only then: the
	// file is the one pinned and validates. Only an active one is drawn.
	Manifest *Manifest `json:"manifest,omitempty"`
	// Update is a version waiting for the person, nil when none is.
	Update *Update `json:"update,omitempty"`
}

// Update is a version of an installed extra that waits for the person: its
// State is held, or what went wrong with its file since.
type Update struct {
	Version  string    `json:"version"`
	SHA256   string    `json:"sha256"`
	State    State     `json:"state"`
	Reasons  []Reason  `json:"reasons,omitempty"`
	Manifest *Manifest `json:"manifest,omitempty"`
	// Diff is against the installed version: what the person confirms.
	Diff Diff `json:"diff"`
}

// Store is the custom extras installed in one state directory. Nil is a
// Store too, the server profile's: it holds nothing and installs nothing.
type Store struct {
	dir  string
	path string
	say  *statefile.Complainer

	mu  sync.Mutex
	doc stateDoc
	// unreadable is why the state file could not be read, nil when it could.
	unreadable error
}

// Open reads the state file in dir. It never fails: a state file that cannot
// be read is said in the log, loads nothing and refuses installs, and is
// left as it is.
func Open(dir string, logf func(string, ...any)) *Store {
	s := &Store{
		dir:  dir,
		path: filepath.Join(dir, FileName),
		say:  statefile.NewComplainer(logf),
		doc:  stateDoc{Format: format, Extras: map[string]pin{}},
	}
	raw, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s
	case err != nil:
		s.unreadable = err
	default:
		var doc stateDoc
		if err := json.Unmarshal(raw, &doc); err != nil {
			s.unreadable = err
		} else if doc.Format > format {
			s.unreadable = fmt.Errorf("written by a newer build (format %d)", doc.Format)
		} else {
			if doc.Extras == nil {
				doc.Extras = map[string]pin{}
			}
			doc.Format = format
			s.doc = doc
		}
	}
	if s.unreadable != nil {
		s.say.Log("custom extras: %s cannot be read, none is loaded and none can be installed; "+
			"it is left as it is: %v", s.path, s.unreadable)
	}
	return s
}

// Path is the state file.
func (s *Store) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

// ManifestPath is where a version's manifest is kept. id and version must
// already have been validated: they become path segments.
func (s *Store) ManifestPath(id, version string) string {
	return filepath.Join(s.dir, DirName, id, version, ManifestName)
}

// Hash is the sha256 pinned for a manifest's bytes, in hex.
func Hash(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Install validates a manifest and installs it, as the person's act: the
// first version of an extra, or an update of an installed one. Its bytes are
// written to ManifestPath as they came, and their sha256 is pinned in the
// state file.
//
// An update that reads nothing the installed version did not replaces it. One
// that does is held: written and pinned as waiting, with the difference, and
// loaded only once the person confirms it (Confirm); the installed version
// stays active meanwhile. A later update replaces a held one.
//
// A failure to save the state file wraps statefile.ErrNotSaved: the install
// is in effect in this process and gone at the next start.
func (s *Store) Install(raw []byte) (Extra, error) {
	if s == nil {
		return Extra{}, ErrUnavailable
	}
	m, err := Parse(raw)
	if err != nil {
		return Extra{}, err
	}
	sum := Hash(raw)

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unreadable != nil {
		return Extra{}, fmt.Errorf("%w (%s): %v", ErrStateUnreadable, s.path, s.unreadable)
	}

	current, installed := s.doc.Extras[m.ID]
	if installed {
		switch {
		case current.Version == m.Version && current.SHA256 == sum:
			// The same bytes again: a file lost or changed since is put back,
			// which is how the person repairs a modified or missing extra.
			if _, state, _ := s.read(m.ID, current.Version, current.SHA256); state == StateModified || state == StateMissing {
				if err := statefile.Write(s.ManifestPath(m.ID, m.Version), raw); err != nil {
					return Extra{}, err
				}
			}
			return s.find(m.ID), nil
		case current.Version == m.Version:
			return Extra{}, fmt.Errorf("%w: %s %s", ErrSameVersion, m.ID, m.Version)
		case current.Held != nil && current.Held.Version == m.Version && current.Held.SHA256 != sum:
			return Extra{}, fmt.Errorf("%w: %s %s is held with another content", ErrSameVersion, m.ID, m.Version)
		case sameButCase(m.Version, current.Version) || (current.Held != nil && sameButCase(m.Version, current.Held.Version)):
			return Extra{}, fmt.Errorf("%w: %s %s", ErrVersionCase, m.ID, m.Version)
		case !Newer(m.Version, current.Version):
			return Extra{}, fmt.Errorf("%w: %s %s is installed, %s is not greater", ErrNotNewer, m.ID,
				current.Version, m.Version)
		}
	}

	if err := statefile.Write(s.ManifestPath(m.ID, m.Version), raw); err != nil {
		return Extra{}, err
	}

	next := pin{Version: m.Version, SHA256: sum, InstalledAt: time.Now().UTC()}
	if installed {
		// A disabled extra stays disabled across an update.
		next.Disabled = current.Disabled
		// Against the installed version as it is on disk now: one that was
		// modified or lost counts as reading nothing, so everything the
		// update reads is shown to the person.
		before, _, _ := s.read(m.ID, current.Version, current.SHA256)
		if Compare(before, m).Widens() {
			current.Held = &held{Version: m.Version, SHA256: sum}
			next = current
		}
	}
	s.doc.Extras[m.ID] = next
	err = s.save()
	return s.find(m.ID), err
}

// Confirm installs the held update of id, as the person's act, once they have
// seen its difference: version and sha256 name the one they saw, so an update
// replaced in between is not confirmed in its place. The file is checked
// against its pin again first.
func (s *Store) Confirm(id, version, sum string) (Extra, error) {
	if s == nil {
		return Extra{}, ErrUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unreadable != nil {
		return Extra{}, fmt.Errorf("%w (%s): %v", ErrStateUnreadable, s.path, s.unreadable)
	}
	current, ok := s.doc.Extras[id]
	if !ok || current.Held == nil || current.Held.Version != version || current.Held.SHA256 != sum {
		return Extra{}, fmt.Errorf("%w: %s %s", ErrNothingHeld, id, version)
	}
	if _, state, reasons := s.read(id, version, sum); state != StateActive {
		if state == StateModified {
			return Extra{}, fmt.Errorf("%w: %s %s", ErrModified, id, version)
		}
		return Extra{}, &InvalidError{Reasons: reasons}
	}
	s.doc.Extras[id] = pin{Version: version, SHA256: sum, InstalledAt: time.Now().UTC(), Disabled: current.Disabled}
	err := s.save()
	return s.find(id), err
}

// Enable turns an installed extra on or off, as the person's act. Off, its
// pin stays and its file is still checked; nothing of it is drawn, listed in
// the menu or sent until it is turned on again.
func (s *Store) Enable(id string, on bool) (Extra, error) {
	if s == nil {
		return Extra{}, ErrUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unreadable != nil {
		return Extra{}, fmt.Errorf("%w (%s): %v", ErrStateUnreadable, s.path, s.unreadable)
	}
	current, ok := s.doc.Extras[id]
	if !ok {
		return Extra{}, fmt.Errorf("%w: %s", ErrNotInstalled, id)
	}
	if current.Disabled == !on {
		return s.find(id), nil
	}
	current.Disabled = !on
	s.doc.Extras[id] = current
	err := s.save()
	return s.find(id), err
}

// Remove uninstalls an extra, as the person's act: its pin goes first, then
// the files of its installed version and of an update waiting for it. A file
// that cannot be deleted is left unpinned, and an unpinned file is never read.
func (s *Store) Remove(id string) error {
	if s == nil {
		return ErrUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unreadable != nil {
		return fmt.Errorf("%w (%s): %v", ErrStateUnreadable, s.path, s.unreadable)
	}
	current, ok := s.doc.Extras[id]
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotInstalled, id)
	}
	delete(s.doc.Extras, id)
	if err := s.save(); err != nil {
		s.doc.Extras[id] = current
		return err
	}
	versions := []string{current.Version}
	if current.Held != nil {
		versions = append(versions, current.Held.Version)
	}
	s.forget(id, versions...)
	return nil
}

// forget deletes the files of id's versions named, and its directory once it
// is empty. Only paths a pin named properly are touched. The caller holds the
// lock.
func (s *Store) forget(id string, versions ...string) {
	if !idPattern.MatchString(id) {
		return
	}
	for _, v := range versions {
		if _, ok := parseSemver(v); !ok {
			continue
		}
		dir := filepath.Dir(s.ManifestPath(id, v))
		if err := os.RemoveAll(dir); err != nil {
			s.say.Log("custom extras: %s is unpinned and could not be deleted: %v", dir, err)
		}
	}
	// Only once empty: another version's file may still be there.
	_ = os.Remove(filepath.Join(s.dir, DirName, id))
}

// Load reads every installed extra from disk, checking each file against its
// pin, in id order. Only an extra whose State is active carries a Manifest.
func (s *Store) Load() []Extra {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unreadable != nil {
		return nil
	}
	ids := make([]string, 0, len(s.doc.Extras))
	for id := range s.doc.Extras {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]Extra, 0, len(ids))
	for _, id := range ids {
		out = append(out, s.find(id))
	}
	return out
}

// find is id as the disk has it now. The caller holds the lock.
func (s *Store) find(id string) Extra {
	p := s.doc.Extras[id]
	e := Extra{ID: id, Version: p.Version, SHA256: p.SHA256, InstalledAt: p.InstalledAt}
	e.Manifest, e.State, e.Reasons = s.read(id, p.Version, p.SHA256)
	if e.State == StateActive && p.Disabled {
		e.State = StateDisabled
	}
	if p.Held != nil {
		u := &Update{Version: p.Held.Version, SHA256: p.Held.SHA256}
		u.Manifest, u.State, u.Reasons = s.read(id, p.Held.Version, p.Held.SHA256)
		if u.State == StateActive {
			u.State = StateHeld
		}
		u.Diff = Compare(e.Manifest, u.Manifest)
		e.Update = u
	}
	if e.State != StateActive && e.State != StateDisabled {
		e.Manifest = nil
	}
	if e.Update != nil && e.Update.State != StateHeld {
		e.Update.Manifest = nil
	}
	return e
}

// read is one pinned version from disk: its manifest when the file is the one
// pinned and validates, and otherwise why not. Nothing is read from a path the
// pin does not name properly: the state file is a file too.
func (s *Store) read(id, version, sum string) (*Manifest, State, []Reason) {
	if !idPattern.MatchString(id) {
		return nil, StateInvalid, []Reason{{Path: "id", Problem: fmt.Sprintf("the state file names %q, which is not an id", id)}}
	}
	if _, ok := parseSemver(version); !ok {
		return nil, StateInvalid, []Reason{{Path: "version", Problem: fmt.Sprintf(
			"the state file names %q, which is not a version", version)}}
	}
	path := s.ManifestPath(id, version)
	raw, err := readCapped(path)
	if err != nil {
		return nil, StateMissing, []Reason{{Problem: err.Error()}}
	}
	if got := Hash(raw); got != sum {
		return nil, StateModified, []Reason{{Problem: fmt.Sprintf(
			"%s has sha256 %s; %s was pinned at install", path, got, sum)}}
	}
	m, err := Parse(raw)
	if err != nil {
		reasons := Reasons(err)
		if reasons == nil {
			reasons = []Reason{{Problem: err.Error()}}
		}
		return nil, StateInvalid, reasons
	}
	return m, StateActive, nil
}

// readCapped reads a manifest, never more than one byte beyond the cap: that
// byte is enough for Parse to refuse it.
func readCapped(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, MaxManifestBytes+1))
}

// sameButCase says two different versions name one directory where case is
// ignored.
func sameButCase(a, b string) bool { return a != b && strings.EqualFold(a, b) }

// save writes the state file. The caller holds the lock.
func (s *Store) save() error {
	raw, err := json.MarshalIndent(s.doc, "", "  ")
	if err != nil {
		return err
	}
	if err := statefile.Write(s.path, append(raw, '\n')); err != nil {
		s.say.Once("custom extras: %v", err)
		return err
	}
	s.say.Clear()
	return nil
}
