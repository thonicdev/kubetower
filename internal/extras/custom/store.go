package custom

import (
	"bytes"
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
//	<dir>/custom-extras.lock        held by the process writing the file above
const (
	DirName      = "extras"
	ManifestName = "manifest.json"
	FileName     = "custom-extras.json"
	// LockName is not FileName plus a suffix: statefile.Write sweeps every
	// `custom-extras.json.*` as a stranded temporary file.
	LockName = "custom-extras.lock"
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
	// StateReview is a proposal (Store.Propose) waiting for the person: shown
	// as "to review", never active and never loaded as an extra.
	StateReview State = "review"
)

// Origin is who wrote a proposal: the person's assistant, through
// `kubetower mcp`, or the person, from a file.
type Origin string

const (
	OriginClaude Origin = "claude"
	OriginFile   Origin = "file"
)

// valid is one of the origins above.
func (o Origin) valid() bool { return o == OriginClaude || o == OriginFile }

var (
	// ErrSameVersion refuses different bytes under a version already
	// installed: a version is never changed, an update is a new one.
	ErrSameVersion = errors.New("this version is installed with another content; an update is a new version")
	// ErrNotNewer refuses an update that is not a greater version than the
	// installed one and than the one held.
	ErrNotNewer = errors.New("an update is a greater version than the installed one, and than any held one")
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
	// ErrNoProposal is an act on a proposal that is not the one waiting.
	ErrNoProposal = errors.New("no such proposal is waiting for review")
	// ErrInstalled refuses a proposal of the version installed, or of the
	// update waiting for the person: those bytes are pinned already.
	ErrInstalled = errors.New("this version is already installed or waiting for confirmation")
	// ErrOrigin refuses a proposal whose origin is not one of the Origins.
	ErrOrigin = errors.New("a proposal comes from claude or from a file")
	// ErrTooManyProposals refuses an assistant's proposal of a new extra
	// while MaxProposals of its own are waiting for review.
	ErrTooManyProposals = errors.New("too many proposals from the assistant are waiting for review")
	// ErrFileProposal refuses an assistant's proposal over one the person
	// made from a file, still waiting for review.
	ErrFileProposal = errors.New("a proposal from a file is waiting for review for this extra")
	// ErrUnavailable is every call on a nil Store: there is none under the
	// server profile.
	ErrUnavailable = errors.New("custom extras are not available here")
)

// MaxProposals is the most proposals from the assistant that wait for review
// at once: one more of a new extra is refused until the person reviews,
// installs or dismisses one. The person's own, from a file, are not counted.
const MaxProposals = 32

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
	// Origin is who wrote the proposal the person accepted (Accept); empty
	// for an extra installed otherwise.
	Origin Origin `json:"origin,omitempty"`
}

type held struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

// proposal is a version proposed for the person to review, one per extra:
// written and pinned like an install, and never loaded as an extra.
type proposal struct {
	Version    string    `json:"version"`
	SHA256     string    `json:"sha256"`
	Origin     Origin    `json:"origin"`
	ProposedAt time.Time `json:"proposedAt"`
}

type stateDoc struct {
	Format int            `json:"format"`
	Extras map[string]pin `json:"extras"`
	// Proposals are by extra id. An older build ignores the key and keeps
	// nothing of it; that loses proposals, never installs one.
	Proposals map[string]proposal `json:"proposals,omitempty"`
}

// Extra is an installed extra, or a proposal, as Load finds it.
type Extra struct {
	ID          string    `json:"id"`
	Version     string    `json:"version"`
	SHA256      string    `json:"sha256"`
	InstalledAt time.Time `json:"installedAt"`
	State       State     `json:"state"`
	// Origin is who wrote a proposal; empty for an extra installed directly.
	Origin Origin `json:"origin,omitempty"`
	// ProposedAt is when a proposal was made, nil for an installed extra.
	ProposedAt *time.Time `json:"proposedAt,omitempty"`
	// Reasons says why it is not active, or not to review.
	Reasons []Reason `json:"reasons,omitempty"`
	// Manifest is set when State is active or disabled, and only then: the
	// file is the one pinned and validates. Only an active one is drawn.
	Manifest *Manifest `json:"manifest,omitempty"`
	// Proposed is a proposal's manifest, set when State is review, and only
	// then: what the person reviews, never what the console draws.
	Proposed *Manifest `json:"proposed,omitempty"`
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
	// seen is the state file's bytes as this process last read or wrote them,
	// nil when there was none: another process's write differs from it.
	seen []byte
	// unreadable is why the state file could not be read, nil when it could.
	unreadable error
	// parsed is each pinned file's manifest by its sha256: a file whose bytes
	// hash to a pin already parsed is not parsed again. Only pinned sums are
	// kept (Load drops the rest).
	parsed map[string]*Manifest
}

// Open reads the state file in dir. It never fails: a state file that cannot
// be read is said in the log, loads nothing and refuses installs, and is
// left as it is.
func Open(dir string, logf func(string, ...any)) *Store {
	s := &Store{
		dir:  dir,
		path: filepath.Join(dir, FileName),
		say:  statefile.NewComplainer(logf),
		doc:  stateDoc{Format: format, Extras: map[string]pin{}, Proposals: map[string]proposal{}},
	}
	raw, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s
	case err != nil:
		s.unreadable = err
	default:
		s.take(raw)
	}
	if s.unreadable != nil {
		s.say.Log("custom extras: %s cannot be read, none is loaded and none can be installed; "+
			"it is left as it is: %v", s.path, s.unreadable)
	}
	return s
}

// take makes raw, the state file's bytes (nil for none), the store's doc; one
// that cannot be read sets unreadable instead.
func (s *Store) take(raw []byte) {
	doc := stateDoc{Format: format}
	if raw != nil {
		if err := json.Unmarshal(raw, &doc); err != nil {
			s.unreadable = err
			return
		}
		if doc.Format > format {
			s.unreadable = fmt.Errorf("written by a newer build (format %d)", doc.Format)
			return
		}
	}
	if doc.Extras == nil {
		doc.Extras = map[string]pin{}
	}
	if doc.Proposals == nil {
		doc.Proposals = map[string]proposal{}
	}
	doc.Format = format
	s.doc = doc
	s.seen = raw
}

// acquire takes the state directory's lock against another process on it,
// and reads the state file again when that process wrote it since: every act
// that saves starts from the pins on disk, never from older ones it would
// write over. release lets the lock go. The caller holds mu, until release.
//
// The file unchanged, the doc in memory stays, so an act this process could
// not save is not lost to the next one. A file that cannot be read refuses
// this act alone; one damaged or written by a newer build, every act after it.
func (s *Store) acquire() (release func(), err error) {
	if s.unreadable != nil {
		return nil, fmt.Errorf("%w (%s): %v", ErrStateUnreadable, s.path, s.unreadable)
	}
	if err := os.MkdirAll(s.dir, statefile.DirPerm); err != nil {
		return nil, fmt.Errorf("%w: %s cannot be created (%v)", statefile.ErrNotSaved, s.dir, err)
	}
	lock := filepath.Join(s.dir, LockName)
	f, err := os.OpenFile(lock, os.O_RDWR|os.O_CREATE, statefile.FilePerm)
	if err != nil {
		return nil, fmt.Errorf("%w: %s cannot be opened (%v)", statefile.ErrNotSaved, lock, err)
	}
	if err := lockFile(f); err != nil {
		f.Close()
		return nil, fmt.Errorf("%w: %s cannot be locked (%v)", statefile.ErrNotSaved, lock, err)
	}
	release = func() {
		_ = unlockFile(f)
		f.Close()
	}
	raw, err := os.ReadFile(s.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		// It may pass, as another program holding the file on Windows does:
		// this act is refused, and the next one reads again.
		release()
		s.say.Once("custom extras: %s cannot be read, nothing is changed: %v", s.path, err)
		return nil, fmt.Errorf("%w (%s): %v", ErrStateUnreadable, s.path, err)
	}
	if !bytes.Equal(raw, s.seen) {
		s.take(raw)
	}
	if s.unreadable != nil {
		release()
		s.say.Log("custom extras: %s cannot be read, none is loaded and none can be installed; "+
			"it is left as it is: %v", s.path, s.unreadable)
		return nil, fmt.Errorf("%w (%s): %v", ErrStateUnreadable, s.path, s.unreadable)
	}
	return release, nil
}

// Unreadable is why the state file could not be read, wrapping
// ErrStateUnreadable; nil when it could, and for a nil Store. While it is
// not nil Load lists nothing, and that nothing is not an empty store: a
// caller that lists says this instead.
func (s *Store) Unreadable() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unreadable == nil {
		return nil
	}
	return fmt.Errorf("%w (%s): %v", ErrStateUnreadable, s.path, s.unreadable)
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
	release, err := s.acquire()
	if err != nil {
		return Extra{}, err
	}
	defer release()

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
		case current.Held != nil && current.Held.Version != m.Version && !Newer(m.Version, current.Held.Version):
			// Replacing the held update with an older one would let the held
			// version come back later with other bytes.
			return Extra{}, fmt.Errorf("%w: %s %s is held, %s is not greater", ErrNotNewer, m.ID,
				current.Held.Version, m.Version)
		}
	}
	// The proposal's own version is how it is accepted; one differing from
	// it only by case is the same folder on a case-insensitive disk.
	if p, ok := s.doc.Proposals[m.ID]; ok && sameButCase(m.Version, p.Version) {
		return Extra{}, fmt.Errorf("%w: %s %s is proposed as %s", ErrVersionCase, m.ID, m.Version, p.Version)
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
	// A proposal at this version has just been written over: it is the
	// installed extra's file now, and no longer a proposal.
	if p, ok := s.doc.Proposals[m.ID]; ok && p.Version == m.Version {
		delete(s.doc.Proposals, m.ID)
	}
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
	release, err := s.acquire()
	if err != nil {
		return Extra{}, err
	}
	defer release()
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
	err = s.save()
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
	release, err := s.acquire()
	if err != nil {
		return Extra{}, err
	}
	defer release()
	current, ok := s.doc.Extras[id]
	if !ok {
		return Extra{}, fmt.Errorf("%w: %s", ErrNotInstalled, id)
	}
	if current.Disabled == !on {
		return s.find(id), nil
	}
	current.Disabled = !on
	s.doc.Extras[id] = current
	err = s.save()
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
	release, err := s.acquire()
	if err != nil {
		return err
	}
	defer release()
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

// Accept installs the proposal of id the person reviewed, as their act:
// version and sha256 name the one they saw, so a proposal replaced in between
// is not installed in its place, and the file is checked against them again.
// Installing at the proposal's own version ends the proposal (Install). An
// update that reads more than the installed version is confirmed at once:
// the review showed its difference. The pin keeps who wrote it.
func (s *Store) Accept(id, version, sum string) (Extra, error) {
	if s == nil {
		return Extra{}, ErrUnavailable
	}
	s.mu.Lock()
	release, err := s.acquire()
	if err != nil {
		s.mu.Unlock()
		return Extra{}, err
	}
	p, ok := s.doc.Proposals[id]
	release()
	s.mu.Unlock()
	if !ok || p.Version != version || p.SHA256 != sum {
		return Extra{}, fmt.Errorf("%w: %s %s", ErrNoProposal, id, version)
	}
	if !idPattern.MatchString(id) {
		return Extra{}, fmt.Errorf("%w: %s", ErrNoProposal, id)
	}
	if _, ok := parseSemver(version); !ok {
		return Extra{}, fmt.Errorf("%w: %s %s", ErrNoProposal, id, version)
	}
	raw, err := readCapped(s.ManifestPath(id, version))
	if err != nil {
		return Extra{}, err
	}
	if Hash(raw) != sum {
		return Extra{}, fmt.Errorf("%w: %s %s", ErrModified, id, version)
	}
	e, err := s.Install(raw)
	if err != nil && e.ID == "" {
		return Extra{}, err
	}
	if e.Update != nil && e.Update.Version == version && e.Update.SHA256 == sum {
		if e, err = s.Confirm(id, version, sum); err != nil && e.ID == "" {
			return Extra{}, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	release, lerr := s.acquire()
	if lerr != nil {
		return s.find(id), lerr
	}
	defer release()
	current, ok := s.doc.Extras[id]
	if !ok || current.Version != version {
		return s.find(id), err
	}
	current.Origin = p.Origin
	s.doc.Extras[id] = current
	if serr := s.save(); serr != nil {
		err = serr
	}
	return s.find(id), err
}

// Discard drops the proposal of id at version, as the person's act, with its
// file unless an installed or held version shares it.
func (s *Store) Discard(id, version string) error {
	if s == nil {
		return ErrUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.acquire()
	if err != nil {
		return err
	}
	defer release()
	p, ok := s.doc.Proposals[id]
	if !ok || p.Version != version {
		return fmt.Errorf("%w: %s %s", ErrNoProposal, id, version)
	}
	delete(s.doc.Proposals, id)
	if err := s.save(); err != nil {
		s.doc.Proposals[id] = p
		return err
	}
	if !s.pinned(id, version) {
		s.removeManifest(id, version)
	}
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

// Load reads every installed extra and every proposal from disk, checking
// each file against its pin, in id order; an extra installed and proposed
// again is listed twice, the installed one first. Only an extra whose State
// is active carries a Manifest; a proposal's State is review at best, and its
// manifest is in Proposed. A state file that cannot be read lists nothing:
// Unreadable says so.
func (s *Store) Load() []Extra {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unreadable != nil {
		return nil
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(s.doc.Extras)+len(s.doc.Proposals))
	for id := range s.doc.Extras {
		seen[id] = true
		ids = append(ids, id)
	}
	for id := range s.doc.Proposals {
		if !seen[id] {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	s.keepParsed()
	out := make([]Extra, 0, len(ids))
	for _, id := range ids {
		if _, ok := s.doc.Extras[id]; ok {
			out = append(out, s.find(id))
		}
		if _, ok := s.doc.Proposals[id]; ok {
			out = append(out, s.findProposal(id))
		}
	}
	return out
}

// Propose validates a manifest and keeps it for the person to review: its
// bytes written to ManifestPath as they came, their sha256 pinned as the
// extra's proposal, with who wrote it. A proposal is never active and never
// loaded as an extra; Load lists it with State review. Installing it is the
// person's act, in the console, never this one's.
//
// One proposal per extra: a new one replaces the one before, whatever its
// version. A proposal of the version installed, or of the update waiting,
// is refused (ErrInstalled), and so is one that is not a greater version than
// the installed one and the held one (ErrNotNewer) or differs from one of them only by case
// (ErrVersionCase): it could never be installed.
func (s *Store) Propose(raw []byte, origin Origin) (Extra, error) {
	if s == nil {
		return Extra{}, ErrUnavailable
	}
	if !origin.valid() {
		return Extra{}, fmt.Errorf("%w: %q", ErrOrigin, origin)
	}
	m, err := Parse(raw)
	if err != nil {
		return Extra{}, err
	}
	sum := Hash(raw)

	s.mu.Lock()
	defer s.mu.Unlock()
	release, err := s.acquire()
	if err != nil {
		return Extra{}, err
	}
	defer release()
	if current, installed := s.doc.Extras[m.ID]; installed {
		switch {
		case current.Version == m.Version || (current.Held != nil && current.Held.Version == m.Version):
			return Extra{}, fmt.Errorf("%w: %s %s", ErrInstalled, m.ID, m.Version)
		case sameButCase(m.Version, current.Version) || (current.Held != nil && sameButCase(m.Version, current.Held.Version)):
			return Extra{}, fmt.Errorf("%w: %s %s", ErrVersionCase, m.ID, m.Version)
		case !Newer(m.Version, current.Version):
			return Extra{}, fmt.Errorf("%w: %s %s is installed, %s is not greater", ErrNotNewer, m.ID,
				current.Version, m.Version)
		case current.Held != nil && !Newer(m.Version, current.Held.Version):
			return Extra{}, fmt.Errorf("%w: %s %s is held, %s is not greater", ErrNotNewer, m.ID,
				current.Held.Version, m.Version)
		}
	}
	if before, ok := s.doc.Proposals[m.ID]; ok && origin == OriginClaude && before.Origin == OriginFile {
		return Extra{}, fmt.Errorf("%w: %s %s", ErrFileProposal, m.ID, before.Version)
	}
	if _, ok := s.doc.Proposals[m.ID]; !ok && origin == OriginClaude && s.proposedBy(OriginClaude) >= MaxProposals {
		return Extra{}, fmt.Errorf("%w: %d", ErrTooManyProposals, MaxProposals)
	}
	if before, ok := s.doc.Proposals[m.ID]; ok && sameButCase(m.Version, before.Version) {
		return Extra{}, fmt.Errorf("%w: %s %s is proposed as %s", ErrVersionCase, m.ID, m.Version, before.Version)
	}
	if before, ok := s.doc.Proposals[m.ID]; ok && before.Version == m.Version && before.SHA256 == sum &&
		before.Origin == origin {
		// The same proposal again: put back a file lost or changed since.
		if _, state, _ := s.read(m.ID, m.Version, sum); state == StateModified || state == StateMissing {
			if err := statefile.Write(s.ManifestPath(m.ID, m.Version), raw); err != nil {
				return Extra{}, err
			}
		}
		return s.findProposal(m.ID), nil
	}
	if err := statefile.Write(s.ManifestPath(m.ID, m.Version), raw); err != nil {
		return Extra{}, err
	}
	before, replaced := s.doc.Proposals[m.ID]
	s.doc.Proposals[m.ID] = proposal{Version: m.Version, SHA256: sum, Origin: origin, ProposedAt: time.Now().UTC()}
	if err = s.save(); err == nil && replaced && !strings.EqualFold(before.Version, m.Version) &&
		!s.pinned(m.ID, before.Version) {
		// The proposal replaced, at another version, leaves nothing behind.
		// Versions are compared regardless of case: on a case-insensitive
		// disk two that differ only by case are one folder, one file.
		s.removeManifest(m.ID, before.Version)
	}
	return s.findProposal(m.ID), err
}

// proposedBy is how many proposals of origin wait for review. The caller
// holds the lock.
func (s *Store) proposedBy(origin Origin) int {
	n := 0
	for _, p := range s.doc.Proposals {
		if p.Origin == origin {
			n++
		}
	}
	return n
}

// pinned says whether id's installed or held version is version, whatever
// the case: its file is not a proposal's to remove. The caller holds the lock.
func (s *Store) pinned(id, version string) bool {
	current, ok := s.doc.Extras[id]
	return ok && (strings.EqualFold(current.Version, version) ||
		(current.Held != nil && strings.EqualFold(current.Held.Version, version)))
}

// removeManifest deletes id's manifest at version and its folder once empty,
// saying in the log what could not be removed. The caller holds the lock.
func (s *Store) removeManifest(id, version string) {
	path := s.ManifestPath(id, version)
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		s.say.Log("custom extras: %s could not be removed: %v", path, err)
		return
	}
	_ = os.Remove(filepath.Dir(path))
}

// findProposal is id's proposal as the disk has it now. The caller holds the
// lock.
func (s *Store) findProposal(id string) Extra {
	p := s.doc.Proposals[id]
	at := p.ProposedAt
	e := Extra{ID: id, Version: p.Version, SHA256: p.SHA256, Origin: p.Origin, ProposedAt: &at}
	e.Proposed, e.State, e.Reasons = s.read(id, p.Version, p.SHA256)
	if e.State == StateActive {
		e.State = StateReview
	} else {
		e.Proposed = nil
	}
	return e
}

// find is id as the disk has it now. The caller holds the lock.
func (s *Store) find(id string) Extra {
	p := s.doc.Extras[id]
	e := Extra{ID: id, Version: p.Version, SHA256: p.SHA256, InstalledAt: p.InstalledAt, Origin: p.Origin}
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

// keepParsed drops every parsed manifest no pin names any more. The caller
// holds the lock.
func (s *Store) keepParsed() {
	if len(s.parsed) == 0 {
		return
	}
	pinned := map[string]bool{}
	for _, p := range s.doc.Extras {
		pinned[p.SHA256] = true
		if p.Held != nil {
			pinned[p.Held.SHA256] = true
		}
	}
	for _, p := range s.doc.Proposals {
		pinned[p.SHA256] = true
	}
	for sum := range s.parsed {
		if !pinned[sum] {
			delete(s.parsed, sum)
		}
	}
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
	if m, ok := s.parsed[sum]; ok {
		return m, StateActive, nil
	}
	m, err := Parse(raw)
	if err != nil {
		reasons := Reasons(err)
		if reasons == nil {
			reasons = []Reason{{Problem: err.Error()}}
		}
		return nil, StateInvalid, reasons
	}
	if s.parsed == nil {
		s.parsed = map[string]*Manifest{}
	}
	s.parsed[sum] = m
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
	raw = append(raw, '\n')
	if err := statefile.Write(s.path, raw); err != nil {
		s.say.Once("custom extras: %v", err)
		return err
	}
	s.seen = raw
	s.say.Clear()
	return nil
}
