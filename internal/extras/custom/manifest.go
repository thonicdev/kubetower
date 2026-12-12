// Package custom is the contract of a custom extra and its loader.
//
// A custom extra is written by the person, or by an assistant working for
// them, and installed on their own machine. It is **declarative**: a
// manifest.json naming the data it reads and the views that draw it, from a
// fixed catalogue of widgets. No code of the extra runs; whatever draws it is
// compiled into the console. So the only thing an extra can ask for is what
// this file lets it say, and the format has no word for a write: a manifest
// carrying anything this package does not name is refused, not ignored.
//
// Two kinds of data are read:
//
//   - Prometheus queries, sent as written to the Prometheus the console already
//     found, on its read endpoints only, with a cap on the range and on the
//     number of points a range query returns;
//   - lists of Kubernetes objects of the kinds the manifest declares, read with
//     the person's own rights.
//
// A view names the source it draws by its id, and a view on a source the
// manifest does not declare is refused: what a manifest declares is the whole
// of what it reads, which is what an update is compared on (Widening).
//
// It is the desktop's alone. The server profile serves several people from one
// pod, and a raw query to a Prometheus, which has no RBAC, would read for each
// of them what only the pod may; internal/launch does not build a Store there.
package custom

import (
	"strings"
	"time"
)

// Contract is the version of the manifest format this build writes about.
// MinContract and MaxContract are the range it loads: a manifest outside it
// is refused with that reason, never read by guesswork.
const (
	Contract    = 1
	MinContract = 1
	MaxContract = 1
)

// The caps. Each bounds what one manifest can make the console fetch or draw.
const (
	// MaxManifestBytes bounds the file.
	MaxManifestBytes = 64 << 10
	// MaxRange is the longest window a range query may read: a week, the
	// longest window any page of the console reads.
	MaxRange = 7 * 24 * time.Hour
	// MinStep is the finest resolution of a range query.
	MinStep = 10 * time.Second
	// MaxPoints is how many points one series of a range query may hold
	// (range / step + 1): a day at one-minute steps.
	MaxPoints = 1440
	// MaxQueryLength bounds one PromQL expression, in bytes.
	MaxQueryLength = 2048
	// MaxSources bounds the Prometheus queries and the kinds together.
	MaxSources = 32
	// MaxViews bounds the views.
	MaxViews = 24
	// MaxNameLength bounds the extra's name and a view's title, in characters.
	MaxNameLength = 80
	// MaxSelectorLength bounds a view's label selector, in bytes.
	MaxSelectorLength = 512
)

// Widget is one entry of the catalogue a view is drawn with.
type Widget string

// The catalogue. Each one says which kind of source it draws (Widget.Draws).
const (
	// WidgetTimeSeries draws a Prometheus range query.
	WidgetTimeSeries Widget = "timeseries"
	// WidgetValue draws the single value of a Prometheus instant query.
	WidgetValue Widget = "value"
	// WidgetTable draws a Prometheus instant query as rows, one a series.
	WidgetTable Widget = "table"
	// WidgetObjects draws a filtered list of Kubernetes objects.
	WidgetObjects Widget = "objects"
)

// Widgets is the catalogue, in the order the schema lists it.
var Widgets = []Widget{WidgetTimeSeries, WidgetValue, WidgetTable, WidgetObjects}

// SourceKind is what a source is: a Prometheus query, instant or over a
// range, or a kind of Kubernetes object.
type SourceKind string

const (
	SourceInstant SourceKind = "instant query"
	SourceRange   SourceKind = "range query"
	SourceObjects SourceKind = "kind"
)

// article is the kind with its indefinite article, for a sentence.
func (k SourceKind) article() string {
	if strings.IndexByte("aeiou", k[0]) >= 0 {
		return "an " + string(k)
	}
	return "a " + string(k)
}

// Draws is the kind of source the widget draws.
func (w Widget) Draws() (SourceKind, bool) {
	switch w {
	case WidgetTimeSeries:
		return SourceRange, true
	case WidgetValue, WidgetTable:
		return SourceInstant, true
	case WidgetObjects:
		return SourceObjects, true
	}
	return "", false
}

// Manifest is manifest.json. Every field the format has is here; a key it
// does not name is refused (Validate).
type Manifest struct {
	// ID is the extra's key: lower case, digits and inner hyphens. It names
	// its directory, <config>/extras/<id>/.
	ID string `json:"id"`
	// Name is what the console calls it.
	Name string `json:"name"`
	// Version is a semantic version (2.0.0). It names the version's
	// directory, and an update is a greater one.
	Version string `json:"version"`
	// Contract is the version of this format the manifest is written to.
	Contract int     `json:"contract"`
	Sources  Sources `json:"sources"`
	Views    []View  `json:"views"`
}

// Sources is everything the extra reads.
type Sources struct {
	Prometheus []PromQuery `json:"prometheus,omitempty"`
	Kinds      []Kind      `json:"kinds,omitempty"`
}

// PromQuery is one PromQL expression. With Range and Step it is a range
// query over the last Range; without, an instant query.
type PromQuery struct {
	ID    string `json:"id"`
	Query string `json:"query"`
	// Range and Step are Prometheus durations (`30s`, `5m`, `1h`, `7d`), set
	// together or not at all.
	Range string `json:"range,omitempty"`
	Step  string `json:"step,omitempty"`
}

// Kind is one kind of Kubernetes object the extra lists, by its resource
// name, in Namespace or, empty, in every namespace the person may list.
type Kind struct {
	ID string `json:"id"`
	// Group is the API group, empty for the core group.
	Group     string `json:"group,omitempty"`
	Version   string `json:"version"`
	Resource  string `json:"resource"`
	Namespace string `json:"namespace,omitempty"`
}

// View is one widget drawing one source.
type View struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Widget Widget `json:"widget"`
	// Source is the id of a declared source.
	Source string `json:"source"`
	// Columns and LabelSelector are the objects widget's: the columns, as
	// `<render>:<path>` (internal/fieldpath), and which objects it lists.
	Columns       []string `json:"columns,omitempty"`
	LabelSelector string   `json:"labelSelector,omitempty"`
}
