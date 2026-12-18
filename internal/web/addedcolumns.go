package web

// Custom columns and the extensions' columns on a list (#232).
//
// A custom column is a field of the kind's objects, asked for on each read as
// `?field=<render>:<JSONPath>` and projected here into one cell per row, under
// the key `f:<render>:<JSONPath>`. An extension's column (`?extra=x.<ext>.<col>`)
// has no cells from the server - the browser draws them - and is here so the
// column store arranges it with the others: shown or hidden, placed, sized and
// renamed. The server keeps nothing per request: the client sends the columns
// it wants, and `internal/columns` keeps what the operator decided about them.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/columns"
	"github.com/thonicdev/kubetower/internal/detail"
	"github.com/thonicdev/kubetower/internal/fieldpath"
	"github.com/thonicdev/kubetower/internal/resources"
)

// parseFields reads the `field` parameter. Duplicates are dropped; one that
// does not parse, or one that could read a Secret's values, refuses the whole
// read before anything is fetched.
func parseFields(kind string, specs []string) ([]fieldpath.Field, error) {
	if len(specs) > fieldpath.MaxFields {
		return nil, fmt.Errorf("at most %d custom columns", fieldpath.MaxFields)
	}
	secret := isSecretKind(kind)
	seen := map[string]bool{}
	var out []fieldpath.Field
	for _, spec := range specs {
		field, err := fieldpath.Parse(spec)
		if err != nil {
			return nil, err
		}
		if secret && fieldpath.ReadsSecretData(field.Path) {
			return nil, fmt.Errorf("%s reads a Secret's values; a custom column on Secrets reads .metadata, .type or .immutable only", field.Path)
		}
		if seen[field.Key()] {
			continue
		}
		seen[field.Key()] = true
		out = append(out, field)
	}
	return out, nil
}

// isSecretKind says a URL segment names the built-in Secrets, by any alias.
func isSecretKind(kind string) bool {
	descriptor, ok := resources.Lookup(kind)
	return ok && descriptor.Kind == "secrets"
}

// parseExtras reads the `extra` parameter: well-formed keys, once each. One
// that is not an extension's key is dropped; it asks for no cells, so there is
// nothing to refuse.
func parseExtras(keys []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, key := range keys {
		if columns.ExtraKey(key) && !seen[key] && len(out) < fieldpath.MaxFields {
			seen[key] = true
			out = append(out, key)
		}
	}
	return out
}

// columnKind refuses a name no list can have, before the column store keeps
// anything against it: a built-in kind by any alias, the Helm releases, a kind
// discovery serves without a group (`podtemplates`), or a custom resource by
// its full name, `<plural>.<group>`. Which of those a cluster serves is the
// cluster's to say, and preferences are kept for every cluster: the store's
// MaxKinds bounds what a well-formed name still costs.
func columnKind(kind string) error {
	if kind == helmKind {
		return nil
	}
	if _, ok := resources.Lookup(kind); ok {
		return nil
	}
	if len(validation.IsDNS1123Subdomain(kind)) == 0 {
		return nil
	}
	return fmt.Errorf("%w: %q is not a kind", api.ErrInvalid, kind)
}

// projectionBudget is how long one list read may spend drawing its custom
// columns, across every object. The grammar bounds what one path costs on one
// object (fieldpath.Parse); this bounds the read, whatever the objects hold.
var projectionBudget = 2 * time.Second

// notReadInTime is why a custom column's cell past projectionBudget is empty.
const notReadInTime = "not read in time"

// projector draws the custom columns of one object, in the order asked, on the
// object as a view may show it (shown). Once ctx is done (the client left, or
// the read failed) it reads nothing more: every cell is the em dash, and the
// rows are thrown away with the read. Once the read has spent its
// projectionBudget, every later object's cells are unread: the em dash, marked
// Unread so the page draws them apart from a field the object lacks, with why.
func projector(ctx context.Context, fields []fieldpath.Field, secret bool) resources.Projector {
	if len(fields) == 0 {
		return nil
	}
	var spent atomic.Int64
	unread := func(why string) []resources.Cell {
		cells := make([]resources.Cell, len(fields))
		for i := range cells {
			cells[i] = resources.Cell{Text: fieldpath.Missing, Unread: why}
		}
		return cells
	}
	return func(read func() map[string]any, now time.Time) []resources.Cell {
		if ctx.Err() != nil {
			return unread("")
		}
		if time.Duration(spent.Load()) >= projectionBudget {
			return unread(notReadInTime)
		}
		start := time.Now()
		defer func() { spent.Add(int64(time.Since(start))) }()
		object := shown(read(), secret)
		cells := make([]resources.Cell, 0, len(fields))
		for _, field := range fields {
			cells = append(cells, field.Cell(object, now))
		}
		return cells
	}
}

// shown is an object as a custom column or the field tree may read it, for
// every kind: no `metadata.managedFields`, and its annotations as the Details
// tab shows them (detail.SafeAnnotations) - last-applied withheld, since it is
// the whole object again, `data` included, and on a Secret every value
// masked. The object is copied where it changes, never edited: it may be a
// cache's.
func shown(object map[string]any, secret bool) map[string]any {
	meta, ok := object["metadata"].(map[string]any)
	if !ok {
		return object
	}
	out := make(map[string]any, len(object))
	for key, value := range object {
		out[key] = value
	}
	cleaned := make(map[string]any, len(meta))
	for key, value := range meta {
		if key != "managedFields" {
			cleaned[key] = value
		}
	}
	if annotations, ok := meta["annotations"].(map[string]any); ok {
		stored := make(map[string]string, len(annotations))
		for key, value := range annotations {
			if text, ok := value.(string); ok {
				stored[key] = text
			}
		}
		safe := detail.SafeAnnotations(stored, secret)
		if safe == nil {
			delete(cleaned, "annotations")
		} else {
			kept := make(map[string]any, len(safe))
			for key, value := range safe {
				kept[key] = value
			}
			cleaned["annotations"] = kept
		}
	}
	out["metadata"] = cleaned
	return out
}

// withAddedColumns declares the custom columns and the extensions' after the
// table's own, in the order of the cells the projection appended: the declared
// columns keep their indices, and so their keys. Copied, never appended in
// place: the declared slice is the descriptor's own.
func withAddedColumns(table resources.Table, fields []fieldpath.Field, extras []string) resources.Table {
	if len(fields) == 0 && len(extras) == 0 {
		return table
	}
	out := make([]resources.Column, 0, len(table.Columns)+len(fields)+len(extras))
	out = append(out, table.Columns...)
	for _, field := range fields {
		out = append(out, resources.Column{Title: field.Key(), Numeric: field.Render == fieldpath.RenderCount})
	}
	for _, key := range extras {
		out = append(out, resources.Column{Title: key})
	}
	table.Columns = out
	return table
}

// added says a table column is a custom or an extension's one.
func added(title string) bool {
	return strings.HasPrefix(title, columns.FieldPrefix) || columns.ExtraKey(title)
}

// arrangementOf is the stored arrangement of a table, its added columns drawn
// before Age where the operator has not placed them. The store reconciles
// against that order, and each column's At is mapped back to its index in the
// table, where its cells are.
//
// On a cluster that keeps its own layout of the kind, that layout (#283).
func (r apiReads) arrangementOf(table resources.Table, cluster string) columns.Layout {
	titles := titlesOfTable(table)
	var native, more []string
	var nativeAt, moreAt []int
	for i, title := range titles {
		if added(title) {
			more, moreAt = append(more, title), append(moreAt, i)
		} else {
			native, nativeAt = append(native, title), append(nativeAt, i)
		}
	}
	view := columns.BeforeAge(native, more)
	// Where each title of the view is in the table: the same splice, on the
	// indices.
	at := make([]int, 0, len(view))
	age := slices.Index(native, "Age")
	if age < 0 {
		age = len(native)
	}
	at = append(append(append(at, nativeAt[:age]...), moreAt...), nativeAt[age:]...)
	layout := r.s.columns.Arrangement(table.Kind, view)
	for i := range layout.Columns {
		layout.Columns[i].At = at[layout.Columns[i].At]
	}
	return layout
}

// addedColumn is a custom or an extension's column as the contract carries it,
// under the key columnKeys gave it: its title, stable whatever else the table
// holds.
func addedColumn(column resources.Column, key string, i int, stored map[int]columns.Column, order map[int]int) api.Column {
	one := api.Column{
		Key: key, Visible: true, Order: i,
		// Sorted by the server only on its declared columns.
		Sortable: boolOf(false),
		Role:     api.RoleOther,
	}
	if field, err := fieldpath.ParseKey(column.Title); err == nil {
		one.Label = fieldpath.Heading(field.Path)
		one.Field = &api.ColumnField{Render: string(field.Render), Path: field.Path}
		if column.Numeric {
			one.Align = "end"
		}
	}
	if held, ok := stored[i]; ok {
		one.Order = order[i]
		if held.Decided {
			one.Visible = !held.Hidden
		}
		if held.Width > 0 {
			width := held.Width
			one.Width = &width
		}
		if held.Label != "" {
			// An extension's own heading is the browser's to know, so it has no
			// `original` here.
			if one.Field != nil {
				one.Original = one.Label
			}
			one.Label = held.Label
		}
	}
	return one
}
