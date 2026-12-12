package custom

import (
	"strings"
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

// queryCovered says one of by sends the same expression, spaces aside, over a
// window at least as long. Ids do not count: renaming a source reads nothing
// new, and reusing an id for another expression does.
func queryCovered(q PromQuery, by []PromQuery) bool {
	text, window := normalQuery(q.Query), queryWindow(q)
	for _, b := range by {
		if normalQuery(b.Query) == text && queryWindow(b) >= window {
			return true
		}
	}
	return false
}

// normalQuery collapses the spaces of an expression outside its string
// literals: `{job="a  b"}` and `{job="a b"}` select different series, so a
// literal is kept byte for byte, quotes and escapes included.
func normalQuery(query string) string {
	var out strings.Builder
	space := false
	for i := 0; i < len(query); i++ {
		c := query[i]
		switch c {
		case '"', '\'', '`':
			if space && out.Len() > 0 {
				out.WriteByte(' ')
			}
			space = false
			end := literalEnd(query, i)
			out.WriteString(query[i:end])
			i = end - 1
		case ' ', '\t', '\n', '\r', '\v', '\f':
			space = true
		default:
			if space && out.Len() > 0 {
				out.WriteByte(' ')
			}
			space = false
			out.WriteByte(c)
		}
	}
	return out.String()
}

// literalEnd is the index just past the string literal opening at start: a
// backtick string has no escapes, a quoted one has backslash escapes. An
// unterminated literal runs to the end.
func literalEnd(query string, start int) int {
	quote := query[start]
	for i := start + 1; i < len(query); i++ {
		switch {
		case quote != '`' && query[i] == '\\':
			i++
		case query[i] == quote:
			return i + 1
		}
	}
	return len(query)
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
