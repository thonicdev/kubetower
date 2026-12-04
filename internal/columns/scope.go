package columns

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
)

// A kind's layout is one for every cluster. An earlier build let one cluster
// keep its own layout of a kind, written apart under `clusters` in the file
// and in an export; such layouts are folded into the shared ones on import and
// on every load until the next column write (foldClusters): load does not
// write, and a write saves the shared layouts alone.

// clusterSep joined a kind and a context name in an earlier build's key: a
// kind never holds `@`.
const clusterSep = "@"

// ExportFormat names the file Export writes and Import reads.
const ExportFormat = "kubetower.columns/v1"

// validCluster says whether an imported file's cluster name is one an
// earlier build could have filed: not empty, no control character, bounded.
func validCluster(cluster string) bool {
	if cluster == "" || len(cluster) > 253 {
		return false
	}
	for _, r := range cluster {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// foldClusters folds per-cluster layouts into the shared ones: a kind with a
// shared layout keeps it; a kind without one takes the layout of the first
// cluster by name that kept its own. folded names, for each kind a cluster's
// layout gave, that cluster. Every per-cluster layout that is not folded is
// said here as dropped; a folded one is said by the caller, kept or dropped,
// once it knows what MaxKinds leaves (load), so an operator who misses one
// knows where it went. keepWidths is the file's, as load reads it: a layout
// that holds only widths the load drops holds nothing, and never wins.
func foldClusters(kinds map[string]persistedKind, clusters map[string]map[string]persistedKind, keepWidths bool, logf func(string, ...any)) (map[string]persistedKind, map[string]string) {
	if len(clusters) == 0 {
		return kinds, nil
	}
	say := func(format string, args ...any) {
		if logf != nil {
			logf(format, args...)
		}
	}
	// An empty layout - This cluster only with nothing changed, which 0.4.0
	// wrote - holds nothing to keep, so it never wins over one that does.
	blank := func(p persistedKind) bool { return fromPersisted(p, keepWidths).empty() }
	out := make(map[string]persistedKind, len(kinds))
	winner := map[string]string{}
	for kind, layout := range kinds {
		if !blank(layout) {
			out[kind] = layout
			winner[kind] = "the shared layout"
		}
	}
	folded := map[string]string{}
	for _, cluster := range slices.Sorted(maps.Keys(clusters)) {
		for _, kind := range slices.Sorted(maps.Keys(clusters[cluster])) {
			layout := clusters[cluster][kind]
			switch {
			case strings.TrimSpace(kind) == "" || strings.Contains(kind, clusterSep):
				say("columns: %s@%s dropped, not a kind", kind, cluster)
				continue
			case blank(layout):
				say("columns: %s@%s dropped, it holds no layout", kind, cluster)
				continue
			}
			if _, taken := out[kind]; taken {
				say("columns: %s@%s dropped, one layout for every cluster: %s of %s stays", kind, cluster, winner[kind], kind)
				continue
			}
			out[kind] = layout
			winner[kind] = "the layout of " + cluster
			folded[kind] = cluster
		}
	}
	return out, folded
}

// keepOrder is the kinds a file holds, the order MaxKinds keeps them in: the
// shared ones first, then those a cluster's layout gave, each in name order.
func keepOrder(kinds map[string]persistedKind, folded map[string]string) []string {
	names := slices.Sorted(maps.Keys(kinds))
	slices.SortStableFunc(names, func(a, b string) int {
		fa, fb := folded[a] != "", folded[b] != ""
		switch {
		case fa == fb:
			return 0
		case fa:
			return 1
		}
		return -1
	})
	return names
}

// toPersisted is one arrangement as the file writes it.
func toPersisted(entry *arrangement) persistedKind {
	stored := persistedKind{Order: entry.order, Fields: entry.fields}
	if len(entry.widths) > 0 {
		stored.Widths = entry.widths
	}
	if len(entry.labels) > 0 {
		stored.Labels = entry.labels
	}
	for title, hidden := range entry.hidden {
		if hidden {
			stored.Hidden = append(stored.Hidden, title)
		} else {
			stored.Shown = append(stored.Shown, title)
		}
	}
	// Sorted, so the file does not churn with map order.
	sort.Strings(stored.Hidden)
	sort.Strings(stored.Shown)
	return stored
}

// Export is every layout and the density, as a file Import reads back.
func (s *Store) Export() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	file := persisted{Format: ExportFormat, Kinds: map[string]persistedKind{}, Density: s.density,
		WidthsAreDeliberate: true, WidthsAreShares: true}
	for kind, entry := range s.kinds {
		file.Kinds[kind] = toPersisted(entry)
	}
	return json.MarshalIndent(file, "", "  ")
}

// Change is what an import would do to one layout.
type Change struct {
	Kind string `json:"kind"`
	// What is "add" (nothing is kept for it now), "replace" (it differs),
	// "same", or "density" for the row height, which has no kind.
	What string `json:"what"`
}

// Import reads a file Export wrote and, with apply, writes every layout it
// holds over the one kept for that kind; layouts the file does not name are
// kept. A file from an earlier build that holds per-cluster layouts is folded
// as the state file is (foldClusters). It answers what changes, the same with or without apply,
// so a page can show it first.
//
// A file that is not an export - not JSON, unknown fields, no or another
// format, a kind or cluster name that could not be filed, more layouts than
// MaxKinds - is refused whole and nothing changes. check judges each kind and
// its custom columns as the console would a column it is asked to add (a kind
// it keeps columns for, fields that parse and read no Secret's values); nil
// accepts any well-formed name.
func (s *Store) Import(raw []byte, apply bool, check func(kind string, fields []string) error) ([]Change, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var file persisted
	if err := dec.Decode(&file); err != nil {
		return nil, fmt.Errorf("not a column export: %v", err)
	}
	if dec.More() {
		return nil, fmt.Errorf("not a column export: more than one document")
	}
	if file.Format != ExportFormat {
		return nil, fmt.Errorf("not a column export: format %q, want %q", file.Format, ExportFormat)
	}
	if file.Density != "" && file.Density != Compact {
		return nil, fmt.Errorf("not a column export: density %q", file.Density)
	}
	judge := func(kind string, stored persistedKind) error {
		if strings.TrimSpace(kind) == "" || strings.Contains(kind, clusterSep) {
			return fmt.Errorf("not a column export: %q is not a kind", kind)
		}
		if check == nil {
			return nil
		}
		if err := check(kind, stored.Fields); err != nil {
			return fmt.Errorf("not imported: %s: %v", kind, err)
		}
		return nil
	}
	for cluster := range file.Clusters {
		if !validCluster(cluster) {
			return nil, fmt.Errorf("not a column export: %q is not a cluster name", cluster)
		}
	}
	incoming := map[string]*arrangement{}
	kinds, _ := foldClusters(file.Kinds, file.Clusters, true, nil)
	for kind, stored := range kinds {
		if err := judge(kind, stored); err != nil {
			return nil, err
		}
		incoming[kind] = fromPersisted(stored, true)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	total := len(s.kinds)
	changes := make([]Change, 0, len(incoming))
	for _, kind := range slices.Sorted(maps.Keys(incoming)) {
		change := Change{Kind: kind, What: "add"}
		if held, ok := s.kinds[kind]; ok {
			change.What = "replace"
			if toPersistedEqual(held, incoming[kind]) {
				change.What = "same"
			}
		} else {
			total++
		}
		changes = append(changes, change)
	}
	// The row height is one setting for every table; a file that changes it
	// says so, as a change with no kind.
	if file.Density != "" && file.Density != s.density {
		changes = append(changes, Change{What: "density"})
	}
	if total > MaxKinds {
		return nil, fmt.Errorf("not imported: it would keep columns for %d kinds, more than %d", total, MaxKinds)
	}
	if !apply {
		return changes, nil
	}
	maps.Copy(s.kinds, incoming)
	if file.Density != "" {
		s.density = file.Density
	}
	return changes, s.save()
}

// toPersistedEqual says whether two arrangements write the same file entry.
func toPersistedEqual(a, b *arrangement) bool {
	x, errA := json.Marshal(toPersisted(a))
	y, errB := json.Marshal(toPersisted(b))
	return errA == nil && errB == nil && bytes.Equal(x, y)
}
