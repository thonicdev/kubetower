package custom

import (
	"time"
)

// Diff is what an update reads that the installed version did not, and what
// it no longer reads. Added is what the person confirms; Removed is shown
// beside it.
type Diff struct {
	AddedQueries   []PromQuery `json:"addedQueries,omitempty"`
	RemovedQueries []PromQuery `json:"removedQueries,omitempty"`
	AddedKinds     []Kind      `json:"addedKinds,omitempty"`
	RemovedKinds   []Kind      `json:"removedKinds,omitempty"`
}

// Widens says the update reads something the installed version did not: a
// query it did not send, the same over a longer window, a kind it did not
// list, or a kind in more namespaces.
func (d Diff) Widens() bool { return len(d.AddedQueries) > 0 || len(d.AddedKinds) > 0 }

// Compare is the difference between the installed manifest and an update.
// With nothing installed, or an installed version that cannot be read,
// installed is nil and every source of the update is added.
func Compare(installed, update *Manifest) Diff {
	var before, after Sources
	if installed != nil {
		before = installed.Sources
	}
	if update != nil {
		after = update.Sources
	}
	var d Diff
	for _, q := range after.Prometheus {
		if !queryCovered(q, before.Prometheus) {
			d.AddedQueries = append(d.AddedQueries, q)
		}
	}
	for _, q := range before.Prometheus {
		if !queryCovered(q, after.Prometheus) {
			d.RemovedQueries = append(d.RemovedQueries, q)
		}
	}
	for _, k := range after.Kinds {
		if !kindCovered(k, before.Kinds) {
			d.AddedKinds = append(d.AddedKinds, k)
		}
	}
	for _, k := range before.Kinds {
		if !kindCovered(k, after.Kinds) {
			d.RemovedKinds = append(d.RemovedKinds, k)
		}
	}
	return d
}

// queryCovered says one of by sends the same expression, byte for byte, over
// a window at least as long. Ids do not count: renaming a source reads nothing
// new, and reusing an id for another expression does.
//
// Byte for byte, with no normalising: PromQL has comments, running from `#`
// to the end of the line, and string literals, so a change of spacing can
// change what is read. `sum(up) # x or y` reads up alone, and the same text
// with the space before `or` turned into a newline also reads y. Any change
// to the text is shown to the person, never judged equivalent here.
func queryCovered(q PromQuery, by []PromQuery) bool {
	window := queryWindow(q)
	for _, b := range by {
		if b.Query == q.Query && queryWindow(b) >= window {
			return true
		}
	}
	return false
}

// queryWindow is how far back a query reads: nothing before now for an
// instant query.
func queryWindow(q PromQuery) time.Duration {
	window, _ := parseDuration(q.Range)
	return window
}

// kindCovered says one of by lists the same resource of the same group, in
// the same namespace or in every one. The API version does not count: it is
// another spelling of the same objects.
func kindCovered(k Kind, by []Kind) bool {
	for _, b := range by {
		if b.Group == k.Group && b.Resource == k.Resource && (b.Namespace == "" || b.Namespace == k.Namespace) {
			return true
		}
	}
	return false
}
