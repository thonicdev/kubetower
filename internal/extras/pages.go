package extras

import (
	"errors"
	"fmt"
)

// A core page that is off until it is turned on, per cluster.
//
// Applications is a page of the console, not an extra: it is in no
// catalogue, KT_EXTRAS does not name it, and nothing registers it. What it
// shares with the extras is how its switch is kept - in this store's file,
// beside theirs, so "what KubeTower writes to disk" stays one file - and,
// in internal/web, who may press it and how the change is recorded.
//
// One answer per cluster: a cluster that never chose is off.

// PageApplications is the Applications page's key in the file, and the
// resource its `use` is reviewed on under the server profile.
const PageApplications = "applications"

// pageKeys is every page this build keeps a switch for.
var pageKeys = map[string]bool{PageApplications: true}

// ErrUnknownPage is what SetPage answers for a page this build keeps no
// switch for.
var ErrUnknownPage = errors.New("no such page")

// PageOn reports whether page is on for cluster. A page never chosen there
// is off, and so is one this build keeps no switch for.
func (s *Store) PageOn(cluster, page string) bool {
	if !pageKeys[page] {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.pages[cluster][page]
}

// SetPage turns page on or off for cluster, and writes the file. Both
// answers are recorded, as Set records them. A change that took effect and
// could not be written is statefile.ErrNotSaved.
func (s *Store) SetPage(cluster, page string, on bool) error {
	if !pageKeys[page] {
		return fmt.Errorf("%w: %q", ErrUnknownPage, page)
	}
	if cluster == "" {
		return fmt.Errorf("%s is kept per cluster and no cluster was named, so there is nothing to set", page)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.prepareLocked(); err != nil {
		return err
	}
	s.pages[cluster] = putBool(s.pages[cluster], page, on)
	return s.persistLocked()
}
