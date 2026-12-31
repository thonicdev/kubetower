// Package extras is one question asked four times: which of the pages that are
// not resource kinds does this installation want?
//
// The Delivery Center, right-sizing, scheduled-job health and the Redis viewer
// are all *additive*. None of them is part of what a Kubernetes console
// has to be, each of them reads custom resources or metrics that most clusters
// do not serve, and each of them costs a heading in a menu that is already long.
// So **every one is off until somebody turns it on, on every profile**, and
// this package is the one place that knows whether a given one is on, and keeps
// the settings each one offers.
//
// **One switch per extension, for every cluster.** Turning a page on is a
// preference of the tool, not of a cluster: on, it is on for every cluster the
// kubeconfig holds, including one added later. Whether it can *run* on a given
// cluster is a different question, answered by the cluster itself - what the
// extension requires is served there and the person may read it - and asked by
// `internal/web`, never stored here. A setting is kept once for every cluster
// too, unless it says it is per cluster (Setting.PerCluster): one that writes
// to the cluster or acts on its workloads, or an address that differs from one
// cluster to the next.
//
// It is its own package for the reason `internal/nodeshell`, `internal/hotbars`,
// `internal/columns` and `internal/nameplates` are theirs: it is a decision of
// the operator's, it outlives any one page, it is written to the state
// directory, and keeping every such thing in a package of its own is what makes
// "this is all KubeTower writes to disk" a sentence somebody can check by listing
// a directory rather than by reading code.
//
// # Two ways to decide, and why compose wins
//
// There are two ways an extra gets turned on, and they answer two different
// questions.
//
//   - `KT_EXTRAS` in the deployment's environment answers "what does this
//     *deployment* run?". It is declarative, it is in version control beside
//     the rest of the stack, and redeploying reproduces it.
//   - The switches on the Settings page's Extra tab answer "what does the person
//     at this console want to look at today?". **Every extra is off until
//     somebody turns it on**: the tab lists every extra the build carries with
//     a button to turn it on, so a page nobody chose is one click away rather
//     than in front of everybody.
//
// **Under the server profile (`--incluster`) KT_EXTRAS is the whole answer**:
// the chart's values say which extras this installation runs, every switch is
// drawn read-only, and an extra the values do not name is off and refuses every
// write (ErrNotInValues). The verb `use` on `extras.kubetower.dev/<key>` turns
// nothing on: it decides, per person and per cluster, whether the extension is
// available there, which is `internal/web`'s question.
//
// On the desktop and in a container, when both speak about the same extra,
// **the deployment wins, per extra**. Not a global mode switch: an
// installation that pins the Delivery Center on because the platform team
// requires it has said nothing about whether this operator wants right-sizing,
// and a mode switch would make it say so by accident. What the variable does
// not mention stays the operator's to choose.
//
// A pinned extra is still *drawn* on the settings page — on or off as the
// deployment set it, with no switch, and labeled with where the decision came
// from. A switch that silently refuses to move is how an operator concludes the
// page is broken; one that says "the deployment decided this" sends them to the
// place that did.
//
// # What this package does not know
//
// It knows keys and nothing else: not what a Redis key is, not what Argo
// CD serves, not what a page looks like. `internal/web` owns the routes and the
// menu, and asks this only "is this key on?". That is what keeps the extras
// removable one at a time.
package extras

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/thonicdev/kubetower/internal/statefile"
)

// FileName is the setting, inside the state directory, beside the four files the
// other stores keep.
const FileName = "extras.json"

// EnvExtras is the deployment's say. See ParseEnv for the grammar and Store for
// what it wins over.
const EnvExtras = "KT_EXTRAS"

// A page that was published under an older key carries the old spelling in
// `Extra.Legacy`, and Register folds it into the alias map in catalogue.go.
//
// **The failure this exists to prevent is silent.** Drop an alias and an
// operator who had the page on gets it back off after an upgrade, with no error
// and nothing on the page saying why; a `KT_EXTRAS=<old key>` in a compose file
// becomes "which is not an extra"; and a bookmark 404s. None of those reads as a
// rename — they read as the feature having been removed.
//
// They are one-way on purpose. Nothing writes an old spelling back: `adopt`
// folds it to the new key on read, so the next save of `extras.json` is in the
// new vocabulary and the alias becomes dead weight rather than a second
// permanent name for the same page.

// Canonical turns a key that arrived from a file, an environment variable or a
// URL into the key this build uses.
//
// An unrecognized key is returned unchanged rather than rejected, because the
// caller's own Known() check is what decides whether a key is real — two places
// answering that question is how they come to disagree.
func Canonical(key string) string {
	mu.RLock()
	defer mu.RUnlock()
	if to, ok := legacy[key]; ok {
		return to
	}
	return key
}

// LegacyOf is every earlier key the extra key was published under, sorted, or
// none. The `use` review asks about them too (internal/web), so a ClusterRole
// written for an old name keeps granting the page after it is renamed.
func LegacyOf(key string) []string {
	mu.RLock()
	defer mu.RUnlock()
	var out []string
	for old, to := range legacy {
		if to == key {
			out = append(out, old)
		}
	}
	sort.Strings(out)
	return out
}

// Extra is one of them, as the settings page needs to draw it.
type Extra struct {
	// Key is the stable identifier — also the page's URL segment.
	Key string
	// Label is what the menu and the settings page call it.
	Label string
	// Summary is one sentence saying what turning it on adds, because a
	// checkbox reading "argocd" tells an operator who has not used it nothing.
	Summary string
	// Needs names what the cluster must be running for the page to say anything
	// useful. Drawn beside the switch: an operator turning a page on against a
	// cluster that does not run what it reads gets an honest empty page, and
	// being told why *before* the click is cheaper than after.
	Needs string
	// Legacy is every earlier key this page was published under. Register folds
	// each one onto Key, so a stored extras.json, a bookmark and a KT_EXTRAS
	// line written against the old spelling keep working. One-way: nothing ever
	// writes an old key back.
	Legacy []string
	// Settings is what the extension offers beyond its switch
	// (extension.Configurable), in the order the tile draws them.
	Settings []Setting
	// Requires is what a cluster must serve for it to run there
	// (extension.Requirer); empty where it reads what every cluster serves.
	Requires []Requirement
}

// Requirement is one thing an extension needs of a cluster: at least one of
// Any served (extension.Requirement).
type Requirement struct {
	Any []GroupResource
}

// GroupResource is a resource by its API group and plural name, "" being the
// core group.
type GroupResource struct {
	Group, Resource string
}

// String is the resource as an operator types it: `plural.group`, or the
// plural alone in the core group.
func (g GroupResource) String() string {
	if g.Group == "" {
		return g.Resource
	}
	return g.Resource + "." + g.Group
}

// Setting is one boolean an extra offers, as the store needs to know it: its
// key, its words, and its value where nobody has chosen. See
// extension.Setting, which it is copied from at registration.
type Setting struct {
	Key     string
	Label   string
	Summary string
	Default bool

	// Text, Placeholder, Env and Check are a line of text's
	// (extension.Setting.Text).
	Text        bool
	Placeholder string
	Choices     []Choice
	Env         string
	Check       func(string) error
	// PerCluster keeps a value per cluster (extension.Setting.PerCluster);
	// otherwise there is one for every cluster.
	PerCluster bool
}

// Choice is one value a choice setting accepts (extension.Choice).
type Choice struct {
	Value string
	Label string
}

// Catalog is the extras in menu order.
//
// Returns a copy, because the caller is a template and a template that could
// mutate the catalog would change what every other page draws.
func Catalogue() []Extra {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]Extra, len(catalogue))
	copy(out, catalogue)
	// The settings too: a shallow copy shares their backing array, and a caller
	// that wrote to one would change every later answer.
	for i := range out {
		out[i].Settings = append([]Setting(nil), out[i].Settings...)
		out[i].Requires = append([]Requirement(nil), out[i].Requires...)
	}
	return out
}

// setting returns one setting an extra declares. Callers hold no lock.
func setting(key, name string) (Setting, bool) {
	e, ok := lookup(key)
	if !ok {
		return Setting{}, false
	}
	for _, one := range e.Settings {
		if one.Key == name {
			return one, true
		}
	}
	return Setting{}, false
}

// Known reports whether a key is one of them.
//
// Every entry point checks it. An unknown key must never be stored: extras.json
// is hand-editable, and a typo silently kept would be an extra that can be
// turned on in a file and never off on the page.
func Known(key string) bool {
	mu.RLock()
	defer mu.RUnlock()
	return indexOf(key) >= 0
}

// lookup returns the catalog entry for a key.
func lookup(key string) (Extra, bool) {
	mu.RLock()
	defer mu.RUnlock()
	if i := indexOf(key); i >= 0 {
		return catalogue[i], true
	}
	return Extra{}, false
}

// State is one extra as the settings page draws it: what it is, whether it is
// on, and whether the operator is allowed to change that.
type State struct {
	Extra
	// On is the answer in effect, for every cluster — the resolved one,
	// KT_EXTRAS included.
	On bool
	// Pinned means the deployment decided — KT_EXTRAS, or under InCluster the
	// chart's values — so there is no switch. Drawn, not hidden: see the
	// package comment on why a pinned extra still appears.
	Pinned bool
	// Allowed is false only under InCluster, for an extra the chart's values
	// (KT_EXTRAS) do not name: listed, off, and every write about it refused.
	Allowed bool
	// Note is what to say beside a disabled switch, and it is empty for the
	// ordinary case.
	Note string
	// Values is each of Extra.Settings as it stands — on the cluster asked
	// about for a per-cluster one, else the one value for every cluster — in
	// the same order: what KT_EXTRA_SETTINGS pins, what was chosen, or the
	// setting's default.
	Values []bool
	// SettingsPinned is, in the same order, whether KT_EXTRA_SETTINGS decides
	// each one - or, for a line of text, whether its Env is set - drawn with no
	// control on the Settings page.
	SettingsPinned []bool
	// Texts is, in the same order, each text setting's value, as Values is,
	// empty where nothing is set and for a checkbox.
	Texts []string
}

// formatGlobal is the `format` every file this build writes carries: one
// choice per extension in `extensions`, settings kept once in `shared` and
// `sharedTexts`, and per cluster in `settings` and `texts` only for a setting
// that says so (Setting.PerCluster).
//
// A file without it, or with an older one, is converted once at start-up and
// rewritten (migrate); one already in it is left alone.
const formatGlobal = 3

// stored is the file's shape.
//
// A map rather than a list of enabled keys, because the difference between "off"
// and "never mentioned" has to survive a round trip: an operator who turns
// something off has said something, and a future default that flipped to on
// would otherwise silently override them.
type stored struct {
	// Format is formatGlobal on every file this build writes.
	Format int `json:"format,omitempty"`

	// Extensions is extension -> the choice made, for every cluster. Both
	// answers are written: false is "turned off", and an extension absent is
	// "never chosen", which is off.
	Extensions map[string]bool `json:"extensions,omitempty"`

	// Shared is extension -> setting -> the value chosen for every cluster,
	// for a setting kept once. A setting absent is at its default.
	Shared map[string]map[string]bool `json:"shared,omitempty"`
	// SharedTexts is the same for a line of text. Empty is never written.
	SharedTexts map[string]map[string]string `json:"sharedTexts,omitempty"`

	// Settings is cluster -> extra -> setting -> the value chosen there, for
	// a setting kept per cluster. Before formatGlobal every setting was kept
	// here; migrate moves those kept once into Shared.
	Settings map[string]map[string]map[string]bool `json:"settings,omitempty"`
	// Texts is the same for the settings that are a line of text. An empty
	// value is never written.
	Texts map[string]map[string]map[string]string `json:"texts,omitempty"`

	// On is the per-cluster format (2, and the ticks-only one before it):
	// cluster -> extra -> choice. Read once by migrate. **Never written.**
	On map[string]map[string]bool `json:"on,omitempty"`
	// Enabled and Off are the oldest format, a global switch with per-cluster
	// exclusions. Read once by migrate. **Never written.**
	Enabled map[string]bool            `json:"enabled,omitempty"`
	Off     map[string]map[string]bool `json:"off,omitempty"`
}

// ParseEnv reads KT_EXTRAS.
//
// The grammar is a comma-separated list, each item either `key` (meaning on) or
// `key=value` where value is any of on/off, true/false, yes/no, 1/0. Case and
// surrounding space are ignored, because this is written by a person in a YAML
// file and `KT_EXTRAS=security, argocd=off` is what they will write.
//
// It returns what it understood and the complaints separately rather than an
// error, and the caller logs them: an environment variable is not a place an
// operator sees a refusal, and refusing to start over a typo in an optional page
// would take the whole console away over one misspelled word. The same bargain
// nodeshell.defaultFromEnv is on.
func ParseEnv(value string) (map[string]bool, []string) {
	pinned := map[string]bool{}
	var complaints []string

	for _, item := range strings.Split(value, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		key, raw, hasValue := strings.Cut(item, "=")
		key = Canonical(strings.ToLower(strings.TrimSpace(key)))
		if !Known(key) {
			// Worded from the catalog rather than around it, because a
			// console with nothing registered has an **empty** catalog and
			// "names \"x\", which is not an extra; the 0 are " is not a
			// sentence. A build with no extras says so, which is the actual
			// answer to why KT_EXTRAS did nothing.
			if keys := Keys(); len(keys) == 0 {
				complaints = append(complaints, fmt.Sprintf("%s names %q, and this build of "+
					"KubeTower carries no extra pages at all", EnvExtras, key))
			} else {
				complaints = append(complaints, fmt.Sprintf("%s names %q, which is not an extra; "+
					"the %d are %s", EnvExtras, key, len(keys), strings.Join(keys, ", ")))
			}
			continue
		}
		on := true
		if hasValue {
			parsed, ok := parseBool(raw)
			if !ok {
				// The switch named is the deployment's, because it is the one that
				// exists on every profile - this runs before anything knows whether
				// the process is one of several replicas, which have no other.
				complaints = append(complaints, fmt.Sprintf("%s sets %s=%q, which is neither on nor off, "+
					"so it pins nothing and the per-cluster choice decides. To pin it, write %s=on or "+
					"%s=off in %s %s and restart KubeTower", EnvExtras, key, strings.TrimSpace(raw),
					key, key, EnvExtras, WhereSet))
				continue
			}
			on = parsed
		}
		pinned[key] = on
	}
	return pinned, complaints
}

// parseBool accepts the spellings a person writes in a compose file.
func parseBool(raw string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "on", "true", "yes", "1", "enabled":
		return true, true
	case "off", "false", "no", "0", "disabled":
		return false, true
	}
	return false, false
}

// Keys is the four keys in menu order, for a message that has to list them.
func Keys() []string {
	mu.RLock()
	defer mu.RUnlock()
	out := make([]string, 0, len(catalogue))
	for _, e := range catalogue {
		out = append(out, e.Key)
	}
	return out
}

// Store is the resolved answer: what the deployment pinned, what the operator
// chose, and the file the second of those lives in.
type Store struct {
	// path is empty when there is nowhere to persist to. A supported state and
	// not an error — the choices then live as long as the process, which is what
	// a test wants and is better than refusing to start.
	path string
	// say is the log, and the once-only half of it. See statefile.Complainer.
	say *statefile.Complainer
	// refusals is the same log, its once-only half kept for a change refused
	// over an unread file: a write that then fails is still said. Cleared once
	// the file is read or replaced.
	refusals *statefile.Complainer

	// pinned is what KT_EXTRAS said, on the desktop and in a container. Empty
	// under InCluster. Read-only after New: an environment variable does not
	// change under a running process, and making it immutable is what lets
	// Enabled read it without the lock.
	pinned map[string]bool

	// inCluster is the InCluster option, and allowed what KT_EXTRAS names there:
	// the extras this installation runs. Read-only after New, for the reason
	// pinned is. Nil allowed - every profile but InCluster - is every extra.
	inCluster bool
	allowed   map[string]bool

	// pinnedSettings is what KT_EXTRA_SETTINGS said, extra -> setting ->
	// value. Read-only after New, for the reason pinned is.
	pinnedSettings map[string]map[string]bool

	mu sync.RWMutex
	// on[key] — see stored.Extensions.
	on map[string]bool
	// shared[key][setting] and sharedTexts — see stored.Shared.
	shared      map[string]map[string]bool
	sharedTexts map[string]map[string]string
	// settings[cluster][key][setting] and texts — see stored.Settings.
	settings map[string]map[string]map[string]bool
	texts    map[string]map[string]map[string]string

	// The kept maps are what the file says about extensions this build does
	// not carry: never honored, written back unchanged, so a binary that no
	// longer carries an extra keeps the operator's choices for the one that
	// does again.
	keptOn          map[string]bool
	keptShared      map[string]map[string]bool
	keptSharedTexts map[string]map[string]string
	keptSettings    map[string]map[string]map[string]bool
	keptTexts       map[string]map[string]map[string]string

	// seen is the file as it was last read or written here, nil before either:
	// a change is made on what the file holds since (rereadLocked). seenAs is
	// the file it was, which tells it from another where it cannot be read.
	seen   []byte
	seenAs os.FileInfo

	// aside is a file this build could not read - unparsable, or written by
	// a newer build - which the first write keeps beside it (keepUnreadable)
	// before it replaces it. Nil once kept, or when there was none.
	aside []byte

	// unread says the file is there and could not be read at all, so what it
	// holds is not known: no change is taken until prepareLocked has read it or
	// set it aside. The choices in memory are those of an empty file at a start,
	// and those it last held where it could be read before.
	unread bool

	// movedTo is the name prepareLocked set an unread file aside under, until
	// persistLocked has written the new one or put it back. movedFor is why, and
	// movedOver the choices there were before the change (document).
	movedTo   string
	movedFor  error
	movedOver []byte

	// perCluster is a per-cluster file converted at start-up whose copy
	// (keepPerCluster) could not be written: the first write keeps it
	// before it replaces the file, or refuses. Nil once kept.
	perCluster []byte

	// awaits is the AwaitClusters option. waiting says the file is in a
	// per-cluster format, read with no cluster known: it is converted, and any
	// change taken, once ClustersKnown says which there are.
	awaits, waiting bool

	// clusters is what the kubeconfig held when this store was opened, or the
	// first it held since (ClustersKnown), in its order: a file in a per-cluster format gives each setting kept once the
	// value of the first of them that set one (migrate).
	clusters []string
}

// Option adjusts New.
type Option func(*Store)

// InCluster is the server profile's reading of KT_EXTRAS: the chart's values
// naming the extras this installation runs. `key` or `key=on` turns it on for
// every cluster; `key=off`, or a key the variable does not name, leaves it off
// and refuses every write about it (ErrNotInValues). Every switch is the
// deployment's then, and none can be moved in Settings.
func InCluster() Option { return func(s *Store) { s.inCluster = true } }

// AwaitClusters is for a console that may start before its kubeconfig lists a
// cluster: a file in a per-cluster format is left as it is until ClustersKnown,
// since the conversion is made once and rests on the clusters there are.
func AwaitClusters() Option { return func(s *Store) { s.awaits = true } }

// ClustersKnown gives the clusters to a store opened with none, and converts
// the file that waited for them. Nothing after the first ones.
func (s *Store) ClustersKnown(clusters []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.clusters) > 0 || len(clusters) == 0 {
		return
	}
	s.clusters = clusters
	if !s.waiting {
		return
	}
	s.waiting = false
	if err := s.load(); err != nil {
		s.say.Log("cannot read %s: %v", s.path, err)
	}
}

// New opens the store in dir, which may be empty, and reads KT_EXTRAS.
//
// It never fails, for the reason nodeshell.New does not: a state directory that
// cannot be read is a forgotten preference, not a console that will not start.
//
// clusters is the contexts the kubeconfig holds, in its order. A file in a
// per-cluster format is converted against it (migrate).
func New(dir string, clusters []string, logf func(string, ...any), opts ...Option) *Store {
	s := &Store{
		say:      statefile.NewComplainer(logf),
		refusals: statefile.NewComplainer(logf),
		clusters: clusters,
	}
	s.forget()
	for _, opt := range opts {
		opt(s)
	}

	pinned, complaints := ParseEnv(os.Getenv(EnvExtras))
	if s.inCluster {
		// What the chart's values name is on; the rest is off. Nothing is a
		// pin in the desktop's sense: Pinned answers for every extra there.
		s.allowed = map[string]bool{}
		for key, on := range pinned {
			if on {
				s.allowed[key] = true
			}
		}
		pinned = map[string]bool{}
	}
	s.pinned = pinned
	pinnedSettings, settingComplaints := ParseSettingsEnv(os.Getenv(EnvExtraSettings))
	s.pinnedSettings = pinnedSettings
	for _, c := range append(complaints, settingComplaints...) {
		// Not Once: each complaint is about a different word in the variable, and
		// collapsing them would hide the second typo behind the first.
		s.say.Log("extras: %s", c)
	}

	if dir == "" {
		return s
	}
	s.path = filepath.Join(dir, FileName)
	s.mu.Lock()
	defer s.mu.Unlock()
	// A file that is not there is the ordinary first run, and the ordinary
	// first run is nothing chosen: the default answers.
	switch err := s.load(); {
	case os.IsNotExist(err):
		// A stop between setting a file aside and writing the new one, or a
		// write that failed there, leaves this.
		s.sayKept("is not there")
	case err != nil:
		s.say.Log("cannot read %s, no extra is enabled; it is not replaced unless it is set aside first: %v", s.path, err)
	case s.aside != nil && len(s.aside) == 0:
		// A stop while a file set aside was put back leaves this (moveToFree).
		s.sayKept("is empty")
	}
	return s
}

// sayKept says, where an earlier file is kept beside this one, under which name.
func (s *Store) sayKept(state string) {
	if _, err := os.Lstat(filepath.Join(filepath.Dir(s.path), UnreadableName)); err == nil {
		s.say.Log("%s %s, no extra is enabled; an earlier one is kept as %s, or under a dated name "+
			"beside it", s.path, state, UnreadableName)
	}
}

// forget empties every choice. Callers hold mu, or own s alone.
func (s *Store) forget() {
	s.on = map[string]bool{}
	s.shared = map[string]map[string]bool{}
	s.sharedTexts = map[string]map[string]string{}
	s.settings = map[string]map[string]map[string]bool{}
	s.texts = map[string]map[string]map[string]string{}

	s.keptOn = map[string]bool{}
	s.keptShared = map[string]map[string]bool{}
	s.keptSharedTexts = map[string]map[string]string{}
	s.keptSettings = map[string]map[string]map[string]bool{}
	s.keptTexts = map[string]map[string]map[string]string{}
}

// Dir is where the setting is kept: KT_STATE_DIR, or a per-user path when
// nothing says otherwise. The same resolution as the four stores beside it, so
// all of KubeTower's state is in one directory.
func Dir() string { return statefile.Dir() }

// Path is the file, or empty when there is none. The startup log says it out
// loud, because "my extras came back" is otherwise diagnosed by guesswork.
func (s *Store) Path() string { return s.path }

// IsInCluster reports whether KT_EXTRAS was read as the installation's values
// rather than as pins (InCluster).
func (s *Store) IsInCluster() bool { return s.inCluster }

// Allowed reports whether this installation may turn an extra on: always, but
// under InCluster for an extra the chart's values (KT_EXTRAS) do not name.
func (s *Store) Allowed(key string) bool {
	return s.allowed == nil || s.allowed[key]
}

// readState reads the file. A variable so that a test can fail a read that no
// mode refuses, as an input error does.
var readState = os.ReadFile

// writeState writes the file, and renameFile renames one: variables so that a
// test can fail a write or a rename as a full disk or a network does.
var (
	writeState = statefile.Write
	renameFile = os.Rename
)

// unreadFor is whether a read that failed for err leaves a file that is there.
// Where a parent is not a directory, there is none to lose either.
func unreadFor(err error) bool {
	return !os.IsNotExist(err) && !errors.Is(err, syscall.ENOTDIR)
}

// seenIs is whether as is still the file last read or written here: each write
// makes a new one.
func (s *Store) seenIs(as os.FileInfo) bool {
	return as != nil && s.seenAs != nil && os.SameFile(as, s.seenAs) &&
		as.Size() == s.seenAs.Size() && as.ModTime().Equal(s.seenAs.ModTime())
}

// load takes the choices from the file, and returns the error of a read that
// failed, its absence included. Callers hold mu.
func (s *Store) load() error {
	as, _ := os.Stat(s.path) // before the read: a file replaced in between is another
	raw, err := readState(s.path)
	s.unread = false
	if err != nil {
		s.unread = unreadFor(err)
		return err
	}
	s.waiting = false
	s.seen, s.seenAs = raw, as
	var doc stored
	if err := json.Unmarshal(raw, &doc); err != nil {
		s.aside = raw
		s.say.Log("%s is unreadable, no extra is enabled; it is left as it is until a switch is pressed, "+
			"and then kept as %s, or under a dated name if that one is taken: %v", s.path, UnreadableName, err)
		return nil
	}
	switch {
	case doc.Format > formatGlobal:
		s.aside = raw
		s.say.Log("%s was written by a newer build (format %d), no extra is enabled; it is left as it is "+
			"until a switch is pressed, and then kept as %s, or under a dated name if that one is taken",
			s.path, doc.Format, UnreadableName)
	case doc.Format == formatGlobal:
		// The current format wins outright, and is left alone.
		s.forget()
		s.adopt(doc)
	default:
		s.forget()
		s.migrate(doc, raw)
	}
	return nil
}

// UnreadableName is where a state file this build could not read is kept,
// in the same directory, when it is first replaced. Not `extras.json.*`:
// statefile sweeps `extras.json.<digits>` as a crashed write's leftovers, and
// versions up to 0.9.1 every such name. Where that name is
// taken, by the copy of an earlier one, the file is kept as
// `extras.unreadable.<time>.json` (UTC, datedLayout), and the log names it.
const UnreadableName = "extras.unreadable.json"

const unreadablePrefix = "extras.unreadable."

// ErrFileUnread refuses a change while the file is there, cannot be read and
// cannot be set aside or replaced. Not statefile.ErrNotSaved: nothing was changed.
var ErrFileUnread = errors.New(FileName + " cannot be read, so nothing was changed")

// rereadLocked brings the choices up to the file where it is no longer the one
// last read or written here: a person edited it, or another console on the same
// state directory wrote it. The change that follows is then made on what it
// holds, and what was to be kept of the one before is not: that one is gone, by
// an act that is not this console's. A choice made here and not saved goes with
// it.
//
// A new content this build cannot use is kept aside before it is replaced, and
// the choices in memory stand. A file that is gone is left to the write, and one
// that cannot be read now to prepareLocked, unless it is still the one last read
// or written here, whose content is known. Callers hold mu.
func (s *Store) rereadLocked() {
	if s.path == "" {
		return
	}
	as, _ := os.Stat(s.path)
	raw, err := readState(s.path)
	if err != nil {
		s.unread = unreadFor(err) && !s.seenIs(as)
		return
	}
	if s.seen != nil && bytes.Equal(raw, s.seen) {
		s.seenAs = as
		return
	}
	s.aside, s.perCluster, s.waiting = nil, nil, false
	var doc stored
	if err := json.Unmarshal(raw, &doc); err != nil || doc.Format > formatGlobal {
		s.seen, s.seenAs, s.aside = raw, as, raw
		s.say.Log("%s was changed since it was read, to a content this build cannot use; it is kept before it is "+
			"replaced", s.path)
		return
	}
	s.say.Log("%s was changed since it was read, and the change is made on what it holds", s.path)
	if err := s.load(); err != nil {
		s.say.Log("cannot read %s: %v", s.path, err)
	}
}

// prepareLocked is asked before every change, and so before anything in memory
// moves: a file that is no longer the one last seen is read again
// (rereadLocked); with a file that could not be read, the change waits for what it
// holds. It is read again first, and its choices taken if it can be; else it is
// set aside whole, unread; else the change is refused. Callers hold mu, and
// call persistLocked next, which ends what this began.
//
// On Windows a file another program holds open can often be neither read nor
// renamed: the change is refused, and the first one after the program lets go
// reads the file.
//
// A file that waits for the clusters (AwaitClusters) refuses the change too:
// the write would make its conversion without them.
func (s *Store) prepareLocked() error {
	if err := s.readyLocked(); err != nil {
		return err
	}
	if s.waiting {
		return fmt.Errorf("%w: it is converted once the kubeconfig lists a cluster", ErrFileUnread)
	}
	return nil
}

func (s *Store) readyLocked() error {
	if !s.unread {
		s.rereadLocked()
	}
	if !s.unread {
		return nil
	}
	cause := s.load()
	if !s.unread {
		s.refusals.Clear()
		// With aside set, load has said that the file is of no use.
		if cause == nil && s.aside == nil {
			s.say.Log("%s can be read again, and the change is made on what it holds", s.path)
		}
		return nil
	}
	name, err := s.setAside()
	if err != nil {
		s.refusals.Once("extras: %s cannot be read (%v) nor set aside (%v), so no change is taken", s.path, cause, err)
		// The reason alone, without the path the log has.
		var at *os.PathError
		if errors.As(cause, &at) {
			cause = at.Err
		}
		return fmt.Errorf("%w: %v", ErrFileUnread, cause)
	}
	s.unread, s.movedTo, s.movedFor = false, name, cause
	s.movedOver, _ = s.document()
	return nil
}

// settleMoved ends a change made over a file set aside, given the error of the
// write that was to replace it. A write that failed puts the file back, and the
// change is refused: the choices were none, and are again. Callers hold mu.
func (s *Store) settleMoved(failed error) error {
	name, cause, over := s.movedTo, s.movedFor, s.movedOver
	s.movedTo, s.movedFor, s.movedOver = "", nil, nil
	if failed != nil {
		back := moveToFree(filepath.Join(filepath.Dir(s.path), name), s.path)
		if back == nil {
			// The change is not made: the choices are those of before it.
			var doc stored
			_ = json.Unmarshal(over, &doc)
			s.forget()
			s.adopt(doc)
			s.unread = true
			s.refusals.Once("extras: %s cannot be read (%v) nor replaced (%v), so no change is taken", s.path, cause, failed)
			return fmt.Errorf("%w: the new file could not be written", ErrFileUnread)
		}
		s.say.Log("%s could not be put back: %v", s.path, back)
	}
	s.refusals.Clear()
	s.say.Log("%s cannot be read and is kept as it was, as %s: %v", s.path, name, cause)
	return failed
}

// setAside renames the file, without reading it, to a name that is free, and
// returns that name.
func (s *Store) setAside() (string, error) {
	var err error
	for _, name := range []string{UnreadableName, datedName(unreadablePrefix)} {
		err = moveToFree(s.path, filepath.Join(filepath.Dir(s.path), name))
		if err == nil {
			return name, nil
		}
		if !os.IsExist(err) {
			break
		}
	}
	return "", err
}

// moveToFree renames from to to, which must be free. A rename replaces what is
// at the new name, so the name is taken first with an empty file that only this
// call can have created. A rename reported as failed counts as done where from is
// gone and to is no longer that file.
func moveToFree(from, to string) error {
	held, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, statefile.FilePerm)
	if err != nil {
		return err
	}
	reserved, heldErr := held.Stat()
	held.Close()
	if err = renameFile(from, to); err == nil {
		return nil
	}
	// A network can report as failed a rename that happened. The name is given
	// back only where it is surely still the empty file, and from still there.
	now, toErr := os.Lstat(to)
	_, fromErr := os.Lstat(from)
	if heldErr != nil || toErr != nil {
		return err
	}
	switch same := os.SameFile(reserved, now); {
	case fromErr == nil && same && now.Size() == 0:
		os.Remove(to)
	case os.IsNotExist(fromErr) && !same:
		return nil
	}
	return err
}

// keepUnreadable keeps the content of a file this build read and could not
// use, and returns the name it is kept under: UnreadableName, or a dated one
// where that holds something else. Callers hold mu.
func (s *Store) keepUnreadable(content []byte) (string, error) {
	path := filepath.Join(filepath.Dir(s.path), UnreadableName)
	old, err := readRegular(path)
	switch {
	case os.IsNotExist(err):
		return UnreadableName, writeCopy(path, content)
	case err == nil && bytes.Equal(old, content):
		return UnreadableName, nil
	}
	name, _, err := s.keepDated(unreadablePrefix, content)
	return name, err
}

// BeforeGlobalName is where a file in a per-cluster format is kept, in the
// same directory, when it is converted: a build that predates the conversion
// reads the converted file as nothing turned on, and this copy is what to put
// back after going back to one.
//
// A dated copy, `extras.per-cluster.<time>.json` (UTC, datedLayout), is written
// beside it in two cases: a copy already there with other content is kept
// under that name before it is replaced, and when what is there cannot be read
// it is left alone and the file being converted takes the dated name instead.
// The log names each one written.
const BeforeGlobalName = "extras.per-cluster.json"

// datedLayout is the time in a dated copy's name.
const datedLayout = "20060102T150405.000000000Z"

// maxListed bounds how much of the state directory is listed when looking for
// a dated copy already written. A variable so that a test can lower it.
var maxListed = 10000

// writeCopy writes a copy of a per-cluster file. A variable so that a test can
// refuse one: a file that reads but cannot be replaced (a mounted one) cannot
// be made in a plain directory.
var writeCopy = statefile.Write

// adopt takes the choices from a file in the current format.
func (s *Store) adopt(doc stored) {
	for key, on := range doc.Extensions {
		// Before Known(), not after: a file written by an older build names
		// the page by the key that build used, and that is not an unknown
		// key — it is this one, spelled the way it used to be spelled.
		key = Canonical(key)
		if !Known(key) {
			s.say.Log("%s names %q, which this build does not carry; it is kept in the file for a build "+
				"that does, and not honored", s.path, key)
			s.keptOn[key] = on
			continue
		}
		s.on[key] = on
	}
	for key, values := range doc.Shared {
		key = Canonical(key)
		for name, value := range values {
			if !Known(key) {
				s.keptShared[key] = putBool(s.keptShared[key], name, value)
				continue
			}
			if declared, ok := setting(key, name); !ok || declared.Text || declared.PerCluster {
				s.say.Log("%s sets %q of %q for every cluster, which this build does not offer as such a "+
					"checkbox; ignoring it", s.path, name, key)
				continue
			}
			s.shared[key] = putBool(s.shared[key], name, value)
		}
	}
	for key, values := range doc.SharedTexts {
		key = Canonical(key)
		for name, value := range values {
			if !Known(key) {
				s.keptSharedTexts[key] = putString(s.keptSharedTexts[key], name, value)
				continue
			}
			if declared, ok := s.usableText(key, name, value, "every cluster"); ok && !declared.PerCluster {
				s.sharedTexts[key] = putString(s.sharedTexts[key], name, strings.TrimSpace(value))
			} else if ok {
				s.say.Log("%s sets %q of %q for every cluster, which this build keeps per cluster; ignoring it",
					s.path, name, key)
			}
		}
	}
	for _, cluster := range sortedKeys(doc.Settings) {
		for key, values := range doc.Settings[cluster] {
			key = Canonical(key)
			for name, value := range values {
				if !Known(key) {
					s.keepSetting(cluster, key, name, value)
					continue
				}
				if declared, ok := setting(key, name); !ok || declared.Text || !declared.PerCluster {
					s.say.Log("%s sets %q of %q on %q, which this build does not offer as a checkbox per "+
						"cluster; ignoring it", s.path, name, key, cluster)
					continue
				}
				s.set(cluster, key, name, value)
			}
		}
	}
	for _, cluster := range sortedKeys(doc.Texts) {
		for key, values := range doc.Texts[cluster] {
			key = Canonical(key)
			for name, value := range values {
				if !Known(key) {
					s.keepText(cluster, key, name, value)
					continue
				}
				if declared, ok := s.usableText(key, name, value, cluster); ok && declared.PerCluster {
					s.setText(cluster, key, name, strings.TrimSpace(value))
				} else if ok {
					s.say.Log("%s sets %q of %q on %q, which this build keeps for every cluster; ignoring it",
						s.path, name, key, cluster)
				}
			}
		}
	}
}

// usableText is whether a stored line of text can be taken: a text setting
// this build declares, with a value its Check accepts. Dropped out loud
// otherwise: the file is hand-editable, and a value that cannot be used must
// not be read as one.
func (s *Store) usableText(key, name, value, where string) (Setting, bool) {
	declared, ok := setting(key, name)
	if !ok || !declared.Text {
		s.say.Log("%s sets %q of %q on %q, which this build does not offer as a line of text; ignoring it",
			s.path, name, key, where)
		return Setting{}, false
	}
	if err := checkText(declared, value); err != nil {
		s.say.Log("%s sets %s.%s on %q to a value that cannot be used, so it is not set: %v",
			s.path, key, name, where, err)
		return Setting{}, false
	}
	return declared, true
}

// migrate converts a file in a per-cluster format, once, and rewrites it.
//
//   - An extension on for at least one cluster is On; one turned off wherever
//     it was chosen is Off; the oldest format's global `enabled` is On.
//   - A setting kept per cluster keeps every cluster's value as it was.
//   - A setting kept once takes the value of the first cluster, in the
//     kubeconfig's order, that set one; then the clusters it no longer
//     holds, by name.
//
// The file is then written in the current format and read back, and the
// conversion said once in the log. The next start finds the current format
// and leaves it alone. Callers hold mu.
func (s *Store) migrate(doc stored, original []byte) {
	for _, row := range doc.On {
		for key, on := range row {
			key = Canonical(key)
			target := s.on
			if !Known(key) {
				target = s.keptOn
			}
			// On anywhere is On; a false stands only where no cluster said true.
			if on || !target[key] {
				target[key] = target[key] || on
			}
		}
	}
	for key, on := range doc.Enabled {
		key = Canonical(key)
		if !on || offEverywhere(doc.Off, key, s.clusters) {
			continue
		}
		if !Known(key) {
			s.keptOn[key] = true
			continue
		}
		s.on[key] = true
	}

	for _, cluster := range s.order(doc) {
		for key, values := range doc.Settings[cluster] {
			key = Canonical(key)
			for name, value := range values {
				if !Known(key) {
					s.keepSetting(cluster, key, name, value)
					continue
				}
				declared, ok := setting(key, name)
				switch {
				case !ok || declared.Text:
					s.say.Log("%s sets %q of %q on %q, which this build does not offer as a checkbox; ignoring it",
						s.path, name, key, cluster)
				case declared.PerCluster:
					s.set(cluster, key, name, value)
				default:
					if _, taken := s.shared[key][name]; !taken {
						s.shared[key] = putBool(s.shared[key], name, value)
					}
				}
			}
		}
		for key, values := range doc.Texts[cluster] {
			key = Canonical(key)
			for name, value := range values {
				if !Known(key) {
					s.keepText(cluster, key, name, value)
					continue
				}
				declared, ok := s.usableText(key, name, value, cluster)
				switch {
				case !ok:
				case declared.PerCluster:
					s.setText(cluster, key, name, strings.TrimSpace(value))
				default:
					if _, taken := s.sharedTexts[key][name]; !taken && strings.TrimSpace(value) != "" {
						s.sharedTexts[key] = putString(s.sharedTexts[key], name, strings.TrimSpace(value))
					}
				}
			}
		}
	}

	on := 0
	for _, chosen := range s.on {
		if chosen {
			on++
		}
	}
	// The file as it was, first, on every conversion: one put back after a
	// downgrade carries the choices made since, and is what the next one has
	// to restore. Never a half-converted file: statefile.Write is atomic, so a
	// failed rewrite leaves the original in place, and a converted file is in
	// the current format, which is never converted again.
	var err error
	kept, keptAs := worthKeeping(original), ""
	if kept && s.awaits && len(s.clusters) == 0 {
		s.waiting = true
		s.say.Log("%s is in a per-cluster format: it is converted once the kubeconfig lists a cluster, and left "+
			"as it is until then", s.path)
		return
	}
	if kept {
		if keptAs, err = s.keepPerCluster(original); err != nil {
			s.perCluster = original
		}
	}
	var raw []byte
	if err == nil {
		raw, err = s.document()
	}
	if err == nil {
		err = statefile.Write(s.path, raw)
	}
	if err == nil {
		err = s.readBack(raw)
	}
	if err != nil {
		s.say.Log("%s was in a per-cluster format and was converted to one switch per extension (%d on), "+
			"but could not be rewritten, so the conversion is made again at the next start: %v", s.path, on, err)
		return
	}
	s.seen = raw
	if !kept {
		s.say.Log("%s held no choice and was rewritten in the current format (%d on); %s, if any, is left "+
			"as it was", s.path, on, BeforeGlobalName)
		return
	}
	s.say.Log("%s was in a per-cluster format: converted to one switch per extension, for every cluster "+
		"(%d on), and rewritten, the original kept as %s. A setting kept for every cluster took the first "+
		"cluster's value, in the kubeconfig's order", s.path, on, keptAs)
}

// worthKeeping says a file to convert holds something to keep a copy of: any
// field but `format`, one this build does not know included (a newer name, or
// a typo in a hand-written file), since the rewrite drops it. `{}`, `null` and
// a format number alone hold nothing, and never replace a copy that does.
func worthKeeping(original []byte) bool {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(original, &fields); err != nil {
		return true
	}
	for name := range fields {
		if name != "format" {
			return true
		}
	}
	return false
}

// keepPerCluster keeps original beside the file, and returns the name it is
// kept under: BeforeGlobalName, unless what is there cannot be read. A copy
// already there with other content is kept first under a dated name: one
// written by an earlier conversion, and put back by hand or not, may be the
// only record of the choices it held (a build that predates the conversion,
// gone back to, rewrites the file with whatever was switched since). One that
// cannot be read may be that record too, so it is never replaced. Callers
// hold mu.
func (s *Store) keepPerCluster(original []byte) (string, error) {
	copyPath := filepath.Join(filepath.Dir(s.path), BeforeGlobalName)
	old, err := readRegular(copyPath)
	switch {
	case os.IsNotExist(err):
	case err != nil:
		dated, written, keepErr := s.keepDated(datedPrefix, original)
		if keepErr != nil {
			return "", keepErr
		}
		if written {
			s.say.Log("%s cannot be read and is left as it is; the file being converted is kept as %s "+
				"instead: %v", copyPath, dated, err)
		}
		return dated, nil
	case bytes.Equal(old, original):
		return BeforeGlobalName, nil
	default:
		dated, written, err := s.keepDated(datedPrefix, old)
		if err != nil {
			return "", err
		}
		if written {
			s.say.Log("%s held an earlier per-cluster file, now kept as %s", copyPath, dated)
		}
	}
	return BeforeGlobalName, writeCopy(copyPath, original)
}

// keepDated writes content under a dated name that starts with prefix, and
// returns that name. A dated copy that already holds it is returned instead,
// and nothing is written: a conversion that fails after this is made again at
// every switch and start.
//
// One more is written, and nothing lost, when the one that holds it is not
// found: the directory cannot be listed, that copy cannot be read, or it is
// past the first maxListed entries.
func (s *Store) keepDated(prefix string, content []byte) (name string, written bool, err error) {
	dir := filepath.Dir(s.path)
	if name := datedCopy(dir, prefix, content); name != "" {
		return name, false, nil
	}
	name = datedName(prefix)
	return name, true, writeCopy(filepath.Join(dir, name), content)
}

const datedPrefix = "extras.per-cluster."

// datedName is a name for a copy made now.
func datedName(prefix string) string {
	return prefix + time.Now().UTC().Format(datedLayout+".json")
}

// datedCopy is the name of a dated copy in dir that starts with prefix and
// holds content, or empty.
// Only files of content's size are read.
func datedCopy(dir, prefix string, content []byte) string {
	folder, err := os.Open(dir)
	if err != nil {
		return ""
	}
	defer folder.Close()
	// An error leaves the entries read before it.
	entries, _ := folder.ReadDir(maxListed)
	for _, entry := range entries {
		name := entry.Name()
		if at, ok := strings.CutPrefix(name, prefix); !ok {
			continue
		} else if _, err := time.Parse(datedLayout+".json", at); err != nil {
			continue
		}
		if info, err := entry.Info(); err != nil || info.Size() != int64(len(content)) {
			continue
		}
		if held, err := readRegular(filepath.Join(dir, name)); err == nil && bytes.Equal(held, content) {
			return name
		}
	}
	return ""
}

// readRegular reads a regular file, and refuses anything else, a link
// included.
func readRegular(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	return os.ReadFile(path)
}

// offEverywhere is the oldest format's per-cluster `off` turning key off on
// every cluster of the kubeconfig. With no kubeconfig known, every cluster is
// not known either, and the switch stays on.
func offEverywhere(off map[string]map[string]bool, key string, clusters []string) bool {
	if len(off) == 0 || len(clusters) == 0 {
		return false
	}
	for _, cluster := range clusters {
		if !off[cluster][key] {
			return false
		}
	}
	return true
}

// order is the clusters a per-cluster file names, the kubeconfig's first in
// its order, then the others by name.
func (s *Store) order(doc stored) []string {
	named := map[string]bool{}
	for cluster := range doc.Settings {
		named[cluster] = true
	}
	for cluster := range doc.Texts {
		named[cluster] = true
	}
	out := make([]string, 0, len(named))
	for _, cluster := range s.clusters {
		if named[cluster] {
			out = append(out, cluster)
			delete(named, cluster)
		}
	}
	return append(out, sortedKeys(named)...)
}

// readBack reads the file just written and refuses one that is not what was
// written: a conversion said done must be on disk.
func (s *Store) readBack(raw []byte) error {
	back, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	if !bytes.Equal(back, raw) {
		return fmt.Errorf("%s does not read back as it was written", s.path)
	}
	return nil
}

// keepSetting holds a setting of an extension this build does not carry.
func (s *Store) keepSetting(cluster, key, name string, value bool) {
	if s.keptSettings[cluster] == nil {
		s.keptSettings[cluster] = map[string]map[string]bool{}
	}
	s.keptSettings[cluster][key] = putBool(s.keptSettings[cluster][key], name, value)
}

// keepText holds a text setting of an extension this build does not carry.
func (s *Store) keepText(cluster, key, name, value string) {
	if s.keptTexts[cluster] == nil {
		s.keptTexts[cluster] = map[string]map[string]string{}
	}
	s.keptTexts[cluster][key] = putString(s.keptTexts[cluster][key], name, value)
}

// set records one setting on one cluster. Callers hold mu, or own s alone.
func (s *Store) set(cluster, key, name string, value bool) {
	if s.settings[cluster] == nil {
		s.settings[cluster] = map[string]map[string]bool{}
	}
	s.settings[cluster][key] = putBool(s.settings[cluster][key], name, value)
}

// setText records one text setting on one cluster, or forgets it when value
// is empty. Callers hold mu, or own s alone.
func (s *Store) setText(cluster, key, name, value string) {
	if value == "" {
		delete(s.texts[cluster][key], name)
		return
	}
	if s.texts[cluster] == nil {
		s.texts[cluster] = map[string]map[string]string{}
	}
	s.texts[cluster][key] = putString(s.texts[cluster][key], name, value)
}

// Enabled reports whether an extra is on, for every cluster.
//
// The whole resolution in a few lines, and the order is the design: what the
// deployment pinned, then whether this build has the page, then under
// InCluster the chart's values, then the choice made - and where none was,
// off. An unknown key is off.
//
// Whether it can run on one cluster is not this store's question: that is the
// cluster's answer, asked by internal/web.
func (s *Store) Enabled(key string) bool {
	if on, ok := s.pinned[key]; ok {
		return on
	}
	if !Known(key) {
		return false
	}
	if s.inCluster {
		return s.allowed[key]
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.on[key]
}

// Set turns one extra on or off, for every cluster. The only setter there is.
//
// **Both answers are recorded**, off as well as on, so "turned off" survives
// a restart as a choice and a future default cannot answer for it. Refused for
// a key this build does not carry, under InCluster (the chart's values decide),
// and for an extra KT_EXTRAS pinned.
func (s *Store) Set(key string, on bool) error {
	if err := s.known(key); err != nil {
		return err
	}
	if err := s.allowedHere(key); err != nil {
		return err
	}
	if s.Pinned(key) {
		label := key
		if e, ok := lookup(key); ok {
			label = e.Label
		}
		return fmt.Errorf("%w, so %s cannot be changed here", ErrPinned, label)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.prepareLocked(); err != nil {
		return err
	}
	s.on[key] = on
	return s.persistLocked()
}

// Setting is one setting's value: what KT_EXTRA_SETTINGS pins, else what was
// chosen - on cluster for a setting kept per cluster, else for every cluster -
// else the default the extension declares. A setting this build does not
// declare is false.
func (s *Store) Setting(cluster, key, name string) bool {
	declared, ok := setting(key, name)
	if !ok || declared.Text {
		return false
	}
	if on, pinned := s.pinnedSettings[key][name]; pinned {
		return on
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	value, chosen := s.shared[key][name]
	if declared.PerCluster {
		value, chosen = s.settings[cluster][key][name]
	}
	if chosen {
		return value
	}
	return declared.Default
}

// SetSetting writes one checkbox of one extra: on cluster for a setting kept
// per cluster, else for every cluster (extension.Configurable).
//
// **Not refused for a pinned extra, nor for one that is off.** A pin decides
// whether the page is there, and a setting is how it is drawn; choosing it
// before turning the page on is a reasonable order to do things in. **Refused
// for a pinned setting** (KT_EXTRA_SETTINGS), for an extra this installation
// does not allow (InCluster, ErrNotInValues), and under InCluster for a
// setting kept for every cluster (ErrSharedInCluster): one person's `use` on
// one cluster does not reach the other people and clusters such a value
// changes.
func (s *Store) SetSetting(cluster, key, name string, value bool) error {
	if err := s.known(key); err != nil {
		return err
	}
	if err := s.allowedHere(key); err != nil {
		return err
	}
	declared, ok := setting(key, name)
	if ok && declared.Text {
		return fmt.Errorf("%w: %s.%s is a line of text, not on or off", ErrSettingKind, key, name)
	}
	if !ok {
		e, _ := lookup(key)
		return fmt.Errorf("%w: %q. %s %s", ErrUnknownSetting, name, e.Label, offered(key))
	}
	if s.SettingPinned(key, name) {
		return fmt.Errorf("%w, so %s.%s cannot be changed here", ErrSettingPinned, key, name)
	}
	if err := s.scoped(cluster, key, name, declared); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.prepareLocked(); err != nil {
		return err
	}
	if declared.PerCluster {
		s.set(cluster, key, name, value)
	} else {
		s.shared[key] = putBool(s.shared[key], name, value)
	}
	return s.persistLocked()
}

// scoped is the refusals a setting's scope adds: a setting kept per cluster
// needs a cluster, and one kept for every cluster is the chart's values under
// InCluster.
func (s *Store) scoped(cluster, key, name string, declared Setting) error {
	switch {
	case declared.PerCluster && cluster == "":
		return fmt.Errorf("%s.%s is kept per cluster and no cluster was named, so there is nothing to set", key, name)
	case !declared.PerCluster && s.inCluster:
		return fmt.Errorf("%w, so %s.%s cannot be changed here", ErrSharedInCluster, key, name)
	}
	return nil
}

// CheckScope is what SetSetting would refuse for where a setting is kept,
// asked before anything else is: under InCluster a setting kept for every
// cluster is refused, so a caller need not review or record a write that
// cannot happen. Nil for a setting this build does not declare: the write
// itself answers that.
func (s *Store) CheckScope(cluster, key, name string) error {
	declared, ok := setting(key, name)
	if !ok {
		return nil
	}
	return s.scoped(cluster, key, name, declared)
}

// ErrNotInValues is what Set and SetSetting answer under InCluster for an
// extra the chart's values (KT_EXTRAS) do not name. Its own error so
// a handler answers a refusal, not a malformed request.
var ErrNotInValues = errors.New("not enabled in this installation's chart values")

// NotInValues is the reason the Settings page draws beside the disabled button
// of such an extra, and the start of the refusal.
const NotInValues = "Not enabled in this installation's chart values."

// InValues is the reason drawn beside the read-only switch of an extra the
// chart's values turn on (InCluster).
const InValues = "Turned on by this installation's chart values (" + EnvExtras + ")."

// allowedHere refuses an extra this installation does not allow (InCluster).
func (s *Store) allowedHere(key string) error {
	if s.Allowed(key) {
		return nil
	}
	label := key
	if e, ok := lookup(key); ok {
		label = e.Label
	}
	return fmt.Errorf("%w: %s cannot be turned on or configured here. The chart's values "+
		"(%s) name the extras this installation runs", ErrNotInValues, label, EnvExtras)
}

// ErrUnknownSetting is what SetSetting answers for a setting the extension does
// not declare. Its own error so a handler answers it as a 404, like a key that
// names no extension.
var ErrUnknownSetting = fmt.Errorf("no such setting")

// ErrSettingKind is a checkbox written as text or a line of text written as on
// or off: a request the setting cannot take, answered as a 400.
var ErrSettingKind = fmt.Errorf("that setting is not of this kind")

// ErrTextInvalid is a text value the setting's Check refused, answered as a
// 400 with Check's sentence.
var ErrTextInvalid = fmt.Errorf("that value cannot be used")

// ErrTextPinned is a text setting its environment variable decides.
var ErrTextPinned = fmt.Errorf("this setting is set by an environment variable")

// ErrTextInCluster is a text setting written under the server profile, where
// the chart's values decide it: a line of text can name a Secret the console
// reads with its own credentials, which a person's `use` does not cover.
var ErrTextInCluster = fmt.Errorf("under the server profile this setting is the chart's values")

// ErrSharedInCluster is a setting kept for every cluster, written under the
// server profile: it would change every person's console on every cluster,
// which one person's `use` on one cluster does not cover. KT_EXTRA_SETTINGS
// decides it there.
var ErrSharedInCluster = fmt.Errorf("under the server profile a setting for every cluster is the chart's values (%s)",
	EnvExtraSettings)

// Text is one text setting's value: what was set - on cluster for a setting
// kept per cluster, else for every cluster - or empty. The setting's Env is not
// read here - the extension reads its own variable and decides what wins - and
// a key that names no text setting is empty.
func (s *Store) Text(cluster, key, name string) string {
	declared, ok := setting(key, name)
	if !ok || !declared.Text {
		return ""
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if declared.PerCluster {
		return s.texts[cluster][key][name]
	}
	return s.sharedTexts[key][name]
}

// SetText writes one text setting of one extra, as SetSetting does a
// checkbox, or forgets it when value is empty after trimming. Refused for a
// checkbox, for a value with a line break or that Check refuses, under the
// server profile, and while the setting's Env is set: the deployment decided
// it everywhere, and a write that changed nothing would read as broken.
func (s *Store) SetText(cluster, key, name, value string) error {
	if err := s.known(key); err != nil {
		return err
	}
	if s.inCluster {
		return fmt.Errorf("%w, so %s.%s cannot be changed here", ErrTextInCluster, key, name)
	}
	declared, ok := setting(key, name)
	if !ok {
		e, _ := lookup(key)
		return fmt.Errorf("%w: %q. %s %s", ErrUnknownSetting, name, e.Label, offered(key))
	}
	if !declared.Text {
		return fmt.Errorf("%w: %s.%s is on or off, not a line of text", ErrSettingKind, key, name)
	}
	if textPinned(declared) {
		return fmt.Errorf("%w (%s), so %s.%s cannot be changed here", ErrTextPinned, declared.Env, key, name)
	}
	if err := s.scoped(cluster, key, name, declared); err != nil {
		return err
	}
	value = strings.TrimSpace(value)
	if err := checkText(declared, value); err != nil {
		return fmt.Errorf("%w: %v", ErrTextInvalid, err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.prepareLocked(); err != nil {
		return err
	}
	switch {
	case declared.PerCluster:
		s.setText(cluster, key, name, value)
	case value == "":
		delete(s.sharedTexts[key], name)
	default:
		s.sharedTexts[key] = putString(s.sharedTexts[key], name, value)
	}
	return s.persistLocked()
}

// checkText is the setting's own Check, after the one rule every line of text
// shares. An empty value is "not set" and always accepted.
func checkText(declared Setting, value string) error {
	value = strings.TrimSpace(value)
	switch {
	case value == "":
		return nil
	case strings.ContainsAny(value, "\r\n"):
		return fmt.Errorf("it is more than one line")
	case len(value) > 253:
		return fmt.Errorf("it is longer than 253 characters")
	case len(declared.Choices) > 0:
		values := make([]string, 0, len(declared.Choices))
		for _, one := range declared.Choices {
			if one.Value == value {
				if declared.Check != nil {
					return declared.Check(value)
				}
				return nil
			}
			values = append(values, one.Value)
		}
		return fmt.Errorf("it is not one of %s", strings.Join(values, ", "))
	case declared.Check != nil:
		return declared.Check(value)
	}
	return nil
}

// textPinned is whether a text setting's environment variable is set. Read on
// every call rather than once in New: the catalog may be registered after
// the store is opened, and an environment does not change under a process.
func textPinned(declared Setting) bool {
	return declared.Env != "" && strings.TrimSpace(os.Getenv(declared.Env)) != ""
}

// known refuses a key this build does not carry, naming the ones it does.
func (s *Store) known(key string) error {
	if Known(key) {
		return nil
	}
	keys := Keys()
	if len(keys) == 0 {
		return fmt.Errorf("%w: %q. This build of KubeTower carries no extra pages", ErrUnknown, key)
	}
	return fmt.Errorf("%w: %q. The %d are %s", ErrUnknown, key, len(keys), strings.Join(keys, ", "))
}

// persistLocked writes the file, if there is one, and keeps the log honest.
// Callers hold mu, and asked prepareLocked before the change.
//
// **The log calls are inside the critical section.**
// `Complainer` has no lock of its own and says so: *"The caller holds whatever
// lock guards the store; every call site is inside a save() that already
// does"*. The Settings page posts **one extra per request**, so ticking two
// boxes quickly is two goroutines read-modify-writing `c.said`; outside the
// lock that is a data race, and the race detector is run against this tree
// deliberately.
func (s *Store) persistLocked() error {
	if s.path == "" {
		return nil
	}
	var err error
	if s.aside != nil {
		// Kept before it is replaced, and the write refused if it cannot be.
		var keptAs string
		keptAs, err = s.keepUnreadable(s.aside)
		if err == nil {
			s.aside = nil
			s.say.Log("the file %s could not use is kept as %s", s.path, keptAs)
		}
	}
	if err == nil && s.perCluster != nil {
		// The per-cluster file the start-up converted, before the converted
		// one replaces it.
		var keptAs string
		keptAs, err = s.keepPerCluster(s.perCluster)
		if err == nil {
			s.perCluster = nil
			s.say.Log("the per-cluster file %s was converted from is kept as %s", s.path, keptAs)
		}
	}
	var raw []byte
	if err == nil {
		raw, err = s.document()
	}
	if err == nil {
		if err = writeState(s.path, raw); err == nil {
			s.seen = raw
			s.seenAs, _ = os.Stat(s.path)
		}
	}
	if s.movedTo != "" {
		err = s.settleMoved(err)
	}
	switch {
	case err == nil:
		s.say.Clear()
	case !errors.Is(err, ErrFileUnread):
		s.say.Once("extras: %v", err)
	}
	return err
}

// Pinned reports whether the deployment decided this one, and so whether the
// settings page must draw its switch disabled: KT_EXTRAS on the desktop and in
// a container, and every extra under InCluster, where the chart's values do.
func (s *Store) Pinned(key string) bool {
	if s.inCluster {
		return true
	}
	_, ok := s.pinned[key]
	return ok
}

// Any reports whether anything is on, which is what decides whether the menu
// draws an Extra group at all.
func (s *Store) Any() bool {
	for _, e := range Catalogue() {
		if s.Enabled(e.Key) {
			return true
		}
	}
	return false
}

// State is the extras as the settings page draws them, in menu order: the
// switch for every cluster, and the settings as they stand on cluster for the
// ones kept per cluster.
func (s *Store) State(cluster string) []State {
	list := Catalogue()
	out := make([]State, 0, len(list))
	for _, e := range list {
		out = append(out, State{
			Extra:   e,
			On:      s.Enabled(e.Key),
			Pinned:  s.Pinned(e.Key),
			Allowed: s.Allowed(e.Key),
			Note:    s.note(e.Key),
			Values:  s.values(cluster, e),
			Texts:   s.textValues(cluster, e),

			SettingsPinned: s.settingsPinned(e),
		})
	}
	return out
}

// settingsPinned is whether each of an extra's settings is pinned, in declared
// order.
func (s *Store) settingsPinned(e Extra) []bool {
	out := make([]bool, 0, len(e.Settings))
	for _, one := range e.Settings {
		if one.Text {
			out = append(out, textPinned(one))
			continue
		}
		out = append(out, s.SettingPinned(e.Key, one.Key))
	}
	return out
}

// textValues is each of an extra's text settings, in declared order, empty
// for a checkbox.
func (s *Store) textValues(cluster string, e Extra) []string {
	out := make([]string, 0, len(e.Settings))
	for _, one := range e.Settings {
		out = append(out, s.Text(cluster, e.Key, one.Key))
	}
	return out
}

// values is each of an extra's settings, in declared order.
func (s *Store) values(cluster string, e Extra) []bool {
	out := make([]bool, 0, len(e.Settings))
	for _, one := range e.Settings {
		out = append(out, s.Setting(cluster, e.Key, one.Key))
	}
	return out
}

// note is State.Note: why the switch is not this console's to move, or empty.
func (s *Store) note(key string) string {
	switch {
	case !s.Allowed(key):
		return NotInValues
	case s.inCluster:
		return InValues
	}
	return s.PinnedNote(key)
}

// PinnedNote is the sentence for a switch KT_EXTRAS pinned, carried on
// State.Note, or empty when the operator owns the choice.
func (s *Store) PinnedNote(key string) string {
	on, ok := s.pinned[key]
	if !ok {
		return ""
	}
	if on {
		return "Turned on by " + EnvExtras + " " + WhereSet + "; it cannot be turned off here."
	}
	return "Turned off by " + EnvExtras + " " + WhereSet + "; it cannot be turned on here."
}

// ErrPinned is what Set answers for an extra the deployment decided. Its own
// error so a handler can tell it from a typo and say the useful thing.
var ErrPinned = fmt.Errorf("this extra is set by %s %s", EnvExtras, WhereSet)

// WhereSet is where every sentence says KT_EXTRAS is set: the deployment's
// environment, whatever spells it - a Helm value, a manifest, a shell.
//
// One constant for PinnedNote, ErrPinned, the start-up line and HowToTurnOn
// below, so the sentences cannot drift apart.
const WhereSet = "in the deployment's environment"

// Profile is which switches exist: the sentence HowToTurnOn writes, and with
// Switchable whether the settings writes are registered at all.
type Profile int

const (
	// Desktop is the desktop and the container: the switch in Settings, and
	// KT_EXTRAS pinning per extension.
	Desktop Profile = iota
	// Server is the server profile with one replica: the chart's values turn
	// extras on, and a person allowed the verb `use` sets the per-cluster
	// settings of one.
	Server
	// Replicated is several replicas behind one address, always under the
	// server profile: the chart's values turn extras on, and no setting write
	// is registered.
	Replicated
	// Unkept is the server profile with one replica and no state volume
	// (KT_STATE_PERSISTENT=false): no setting write is registered either,
	// since a choice would be gone at the next restart.
	Unkept
)

// ProfileOf is which switches exist for a console run in a cluster or not, as
// one of several replicas or not, and keeping its state directory or not. The
// start-up line and the console's own refusals both ask it, so the two cannot
// name different switches.
func ProfileOf(inCluster, several, ephemeral bool) Profile {
	switch {
	case several:
		return Replicated
	case inCluster && ephemeral:
		return Unkept
	case inCluster:
		return Server
	}
	return Desktop
}

// Switchable is whether the writes (`PUT /api/c/{cluster}/extensions/{key}`
// and the settings and suggestions beside it) are registered under this
// profile: on the desktop and under the server profile with one replica and
// its state volume, never on one of several replicas nor where the state does
// not survive a restart. internal/api's router and internal/web's listing both
// read it here, so neither spells the rule by hand.
func (p Profile) Switchable() bool {
	return p == Desktop || p == Server
}

// HowToTurnOn is the sentence naming what turns an extra on, spelled so it can
// be typed. On the desktop: the Settings page's Extra tab and the write behind
// it, `PUT /api/c/{cluster}/extensions/{key}` (`setExtensionEnabled` in
// `api/openapi.yaml`), which turns it on for every cluster; or the
// deployment's own say, KT_EXTRAS, which the switch cannot override. Under the
// server profile, whatever the replicas: the chart's values alone.
//
// clusterSegment is the cluster as the API's `{cluster}` takes it - the context
// name percent-encoded - or a placeholder such as `<cluster>` where there is no
// cluster to name. An empty key reads "an extra" and `<extra>`: a sentence about
// all of them, which is what the start-up line says when none is on.
func HowToTurnOn(clusterSegment, key string, profile Profile) string {
	subject, value := "it", key
	if key == "" {
		subject, value = "an extra", "<extra>"
	}
	if profile != Desktop {
		return fmt.Sprintf("Under the server profile the chart's values turn extras on: name %s in %s "+
			"(%s=%s) and redeploy.", subject, EnvExtras, EnvExtras, value)
	}
	put := fmt.Sprintf("PUT /api/c/%s/extensions/%s, the header X-KubeTower-Request: 1 and the "+
		"body {\"enabled\": true}", clusterSegment, value)
	return fmt.Sprintf("Turn %s on for every cluster in Settings > Extra, or with %s; or pin it with "+
		"%s=%s %s and a restart of KubeTower.", subject, put, EnvExtras, value, WhereSet)
}

// ErrUnknown is what Set answers for a key that is not an extra.
var ErrUnknown = fmt.Errorf("no such extra")

// document is the file this store writes. Callers hold mu.
//
// encoding/json writes a map's keys sorted, so the file does not reshuffle
// itself on every save - a state file whose diff is noise is one nobody reads.
// What this build does not carry is merged in first, so nothing it does carry
// can be shadowed by it: the two key sets are disjoint by construction.
func (s *Store) document() ([]byte, error) {
	doc := stored{Format: formatGlobal}
	for key, on := range s.keptOn {
		doc.Extensions = putBool(doc.Extensions, key, on)
	}
	for key, on := range s.on {
		doc.Extensions = putBool(doc.Extensions, key, on)
	}
	for _, from := range []map[string]map[string]bool{s.keptShared, s.shared} {
		for key, values := range from {
			for name, value := range values {
				if doc.Shared == nil {
					doc.Shared = map[string]map[string]bool{}
				}
				doc.Shared[key] = putBool(doc.Shared[key], name, value)
			}
		}
	}
	for _, from := range []map[string]map[string]string{s.keptSharedTexts, s.sharedTexts} {
		for key, values := range from {
			for name, value := range values {
				if doc.SharedTexts == nil {
					doc.SharedTexts = map[string]map[string]string{}
				}
				doc.SharedTexts[key] = putString(doc.SharedTexts[key], name, value)
			}
		}
	}
	for _, from := range []map[string]map[string]map[string]bool{s.keptSettings, s.settings} {
		for cluster, keys := range from {
			for key, values := range keys {
				for name, value := range values {
					if doc.Settings == nil {
						doc.Settings = map[string]map[string]map[string]bool{}
					}
					if doc.Settings[cluster] == nil {
						doc.Settings[cluster] = map[string]map[string]bool{}
					}
					doc.Settings[cluster][key] = putBool(doc.Settings[cluster][key], name, value)
				}
			}
		}
	}
	for _, from := range []map[string]map[string]map[string]string{s.keptTexts, s.texts} {
		for cluster, keys := range from {
			for key, values := range keys {
				for name, value := range values {
					doc.Texts = putText(doc.Texts, cluster, key, name, value)
				}
			}
		}
	}
	// On, Enabled and Off are deliberately left zero: the per-cluster formats
	// are read once and never written back.
	return json.MarshalIndent(doc, "", "  ")
}

// putText sets one value in a stored.Texts, making its rows as needed.
func putText(in map[string]map[string]map[string]string, cluster, key, name, value string) map[string]map[string]map[string]string {
	if in == nil {
		in = map[string]map[string]map[string]string{}
	}
	if in[cluster] == nil {
		in[cluster] = map[string]map[string]string{}
	}
	in[cluster][key] = putString(in[cluster][key], name, value)
	return in
}

// putBool sets one value in a map that may be nil, and returns it.
func putBool(in map[string]bool, name string, value bool) map[string]bool {
	if in == nil {
		in = map[string]bool{}
	}
	in[name] = value
	return in
}

// putString sets one value in a map that may be nil, and returns it.
func putString(in map[string]string, name, value string) map[string]string {
	if in == nil {
		in = map[string]string{}
	}
	in[name] = value
	return in
}

// sortedKeys is a map's keys in order, so a conversion reads the same way on
// every start.
func sortedKeys[V any](in map[string]V) []string {
	out := make([]string, 0, len(in))
	for k := range in {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
