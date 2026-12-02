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

// A kind's layout is shared by every cluster, unless one cluster keeps its own.
//
// A cluster's own layout is an arrangement like any other, filed under
// ClusterKey: the kind, `@`, and the context name. A kind never holds `@` (a
// built-in alias, `helm`, or `<plural>.<group>`), so the first `@` splits the
// key even for a context name that holds one (`admin@prod`). In the file it is
// written apart, under `clusters`, so a shared layout and a cluster's own never
// read as one another.
//
// Every write a list on that cluster makes goes to its own layout once it has
// one (Key), and its reset of everything drops it: the cluster falls back to
// the shared layout, which nothing on that cluster had changed meanwhile.

// clusterSep joins a kind and a context name in a key.
const clusterSep = "@"

// ExportFormat names the file Export writes and Import reads.
const ExportFormat = "kubetower.columns/v1"

// ClusterKey is the key one cluster's own layout of a kind is filed under.
func ClusterKey(kind, cluster string) string { return kind + clusterSep + cluster }

// splitKey is ClusterKey reversed: the kind, the cluster and whether key names
// a cluster's own layout at all.
func splitKey(key string) (kind, cluster string, scoped bool) {
	kind, cluster, scoped = strings.Cut(key, clusterSep)
	return kind, cluster, scoped
}

// SplitKey is splitKey for a caller outside the package.
func SplitKey(key string) (kind, cluster string, scoped bool) { return splitKey(key) }

// validCluster says whether a context name can be filed: not empty, no control
// character, bounded. Whether the kubeconfig still has it is the caller's.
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

// Key is where a list of kind on cluster reads and writes its layout: the
// cluster's own when it has one, the shared one otherwise. An empty cluster is
// the shared layout.
func (s *Store) Key(kind, cluster string) string {
	if cluster == "" {
		return kind
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.kinds[ClusterKey(kind, cluster)]; ok {
		return ClusterKey(kind, cluster)
	}
	return kind
}

// OwnLayout says whether cluster keeps its own layout of kind.
func (s *Store) OwnLayout(kind, cluster string) bool {
	return cluster != "" && s.Key(kind, cluster) != kind
}

// Scoped is every cluster's own layout, as kind and cluster, sorted.
type Scoped struct{ Kind, Cluster string }

// ScopedKinds lists the layouts a cluster keeps for itself.
func (s *Store) ScopedKinds() []Scoped {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Scoped
	for key := range s.kinds {
		if kind, cluster, scoped := splitKey(key); scoped {
			out = append(out, Scoped{Kind: kind, Cluster: cluster})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Cluster < out[j].Cluster
	})
	return out
}

// SetOwnLayout gives cluster its own layout of kind, starting as a copy of the
// shared one, or with own false takes it away, so the cluster reads the shared
// layout again. Asking for what already holds changes nothing.
func (s *Store) SetOwnLayout(kind, cluster string, own bool) error {
	if strings.TrimSpace(kind) == "" || strings.Contains(kind, clusterSep) {
		return fmt.Errorf("which kind's columns?")
	}
	if !validCluster(cluster) {
		return fmt.Errorf("%q is not a cluster name", cluster)
	}
	key := ClusterKey(kind, cluster)
	s.mu.Lock()
	defer s.mu.Unlock()
	_, has := s.kinds[key]
	if has == own {
		return nil
	}
	if !own {
		delete(s.kinds, key)
		return s.save()
	}
	if err := s.room(key); err != nil {
		return err
	}
	copied := &arrangement{widths: map[string]int{}, hidden: map[string]bool{}, labels: map[string]string{}, own: true}
	if shared := s.kinds[kind]; shared != nil {
		copied.order = slices.Clone(shared.order)
		copied.fields = slices.Clone(shared.fields)
		maps.Copy(copied.widths, shared.widths)
		maps.Copy(copied.hidden, shared.hidden)
		maps.Copy(copied.labels, shared.labels)
	}
	s.kinds[key] = copied
	return s.save()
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

// Export is every layout, shared and per cluster, and the density, as a file
// Import reads back.
func (s *Store) Export() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	file := persisted{Format: ExportFormat, Kinds: map[string]persistedKind{}, Density: s.density,
		WidthsAreDeliberate: true, WidthsAreShares: true}
	for key, entry := range s.kinds {
		stored := toPersisted(entry)
		if kind, cluster, scoped := splitKey(key); scoped {
			if file.Clusters == nil {
				file.Clusters = map[string]map[string]persistedKind{}
			}
			if file.Clusters[cluster] == nil {
				file.Clusters[cluster] = map[string]persistedKind{}
			}
			file.Clusters[cluster][kind] = stored
			continue
		}
		file.Kinds[key] = stored
	}
	return json.MarshalIndent(file, "", "  ")
}

// Change is what an import would do to one layout.
type Change struct {
	Kind string `json:"kind"`
	// Cluster is set for a cluster's own layout, empty for the shared one.
	Cluster string `json:"cluster,omitempty"`
	// What is "add" (nothing is kept for it now), "replace" (it differs),
	// "same", or "density" for the row height, which has no kind.
	What string `json:"what"`
}

// Import reads a file Export wrote and, with apply, writes every layout it
// holds over the one kept for that kind (and cluster); layouts the file does
// not name are kept. It answers what changes, the same with or without apply,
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
	incoming := map[string]*arrangement{}
	for kind, stored := range file.Kinds {
		if err := judge(kind, stored); err != nil {
			return nil, err
		}
		incoming[kind] = fromPersisted(stored, true)
	}
	for cluster, kinds := range file.Clusters {
		if !validCluster(cluster) {
			return nil, fmt.Errorf("not a column export: %q is not a cluster name", cluster)
		}
		for kind, stored := range kinds {
			if err := judge(kind, stored); err != nil {
				return nil, err
			}
			entry := fromPersisted(stored, true)
			entry.own = true
			incoming[ClusterKey(kind, cluster)] = entry
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	total := len(s.kinds)
	changes := make([]Change, 0, len(incoming))
	for _, key := range slices.Sorted(maps.Keys(incoming)) {
		kind, cluster, _ := splitKey(key)
		change := Change{Kind: kind, Cluster: cluster, What: "add"}
		if held, ok := s.kinds[key]; ok {
			change.What = "replace"
			if toPersistedEqual(held, incoming[key]) {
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
