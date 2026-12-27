package custom

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/thonicdev/kubetower/internal/identity"
	"github.com/thonicdev/kubetower/textutil"
)

// A draft's query, run before the draft is proposed: the person's assistant
// sees a query that answers nothing while it writes it, not after the person
// installed it. The query goes the way a drawn view's goes (Engine.send): the
// same caps, the same record, the same Prometheus. Nothing is kept.

// PreviewTool is the MCP tool a draft's query is run for, on its audit
// record: the record of a draft's read, told from an installed extra's.
const PreviewTool = "extra_query"

// The bounds of a preview: enough to see whether a query answers and what
// its series are called, not the data itself.
const (
	// MaxPreviewSeries is how many series a preview holds.
	MaxPreviewSeries = 20
	// MaxPreviewPoints is how many points of each it holds, spread over the
	// series, its first and last among them.
	MaxPreviewPoints = 10
	// MaxPreviewLabel is how many characters of one label's value it holds.
	MaxPreviewLabel = 200
	// MaxPreviewLabels is how many bytes of labels, names and values, it holds
	// of each series: a label past it is left out whole.
	MaxPreviewLabels = 4 << 10
	// MaxPreviewWarnings is how many of Prometheus's warnings it holds, each
	// on one line of MaxPreviewWarning characters. A view drawn holds as many.
	MaxPreviewWarnings = 5
	MaxPreviewWarning  = 300
)

// ErrNoSuchQuery is a query the draft does not declare.
var ErrNoSuchQuery = errors.New("the manifest declares no such Prometheus query")

// Preview is what one query of a draft answered.
type Preview struct {
	// Query is the source's id, and Kind how it was sent.
	Query string
	Kind  SourceKind
	// Total is how many series Prometheus answered; Series holds the first
	// MaxPreviewSeries of them.
	Total  int
	Series []PreviewSeries
	// Start and End are a range query's window, in Unix seconds.
	Start, End float64
	// Warnings are Prometheus's own on an answer it gave all the same: what it
	// holds may then be partial, and none is not a query that matches nothing.
	Warnings []string
}

// PreviewSeries is one series: its labels, how many finite samples it holds,
// and at most MaxPreviewPoints of them. A series whose every sample is NaN or
// infinite holds none, and a view draws nothing of it.
type PreviewSeries struct {
	Labels map[string]string
	// LabelsCut says a label was shortened or left out (MaxPreviewLabel,
	// MaxPreviewLabels).
	LabelsCut bool
	Samples   int
	Points    []Point
}

// Preview sends the query id of the draft raw, which must be a manifest the
// validator accepts, to cluster.
func (e *Engine) Preview(ctx context.Context, cluster string, raw []byte, id string) (Preview, error) {
	m, err := Parse(raw)
	if err != nil {
		return Preview{}, err
	}
	q, err := m.query(id)
	if err != nil {
		return Preview{}, err
	}
	tool := ""
	if who, ok := identity.From(ctx); ok && who.MCP {
		tool = PreviewTool
	}
	got, err := e.send(context.WithValue(ctx, draftKey{}, true), cluster, Extra{ID: m.ID, Version: m.Version}, q, tool)
	if err != nil {
		return Preview{}, err
	}
	out := Preview{Query: q.ID, Kind: SourceInstant, Total: len(got.series), Start: got.start, End: got.end,
		Series: make([]PreviewSeries, 0, min(len(got.series), MaxPreviewSeries))}
	if q.ranged() {
		out.Kind = SourceRange
	}
	for _, s := range got.series[:min(len(got.series), MaxPreviewSeries)] {
		labels, cut := boundLabels(s.Labels)
		out.Series = append(out.Series, PreviewSeries{Labels: labels, LabelsCut: cut, Samples: len(s.Points), Points: spread(s.Points, MaxPreviewPoints)})
	}
	out.Warnings = boundWarnings(got.warnings)
	return out, nil
}

// boundWarnings is Prometheus's warnings within MaxPreviewWarnings and
// MaxPreviewWarning, nil for none.
func boundWarnings(warnings []string) []string {
	var out []string
	for _, w := range warnings[:min(len(warnings), MaxPreviewWarnings)] {
		out = append(out, textutil.FirstLineN(w, MaxPreviewWarning))
	}
	return out
}

// query is the Prometheus source id of m.
func (m *Manifest) query(id string) (PromQuery, error) {
	ids := make([]string, 0, len(m.Sources.Prometheus))
	for _, q := range m.Sources.Prometheus {
		if q.ID == id {
			return q, nil
		}
		ids = append(ids, q.ID)
	}
	if len(ids) == 0 {
		return PromQuery{}, fmt.Errorf("%w: %q; it declares none", ErrNoSuchQuery, textutil.FirstLineN(id, 80))
	}
	return PromQuery{}, fmt.Errorf("%w: %q; it declares %s", ErrNoSuchQuery, textutil.FirstLineN(id, 80), strings.Join(ids, ", "))
}

// boundLabels is a series' labels within MaxPreviewLabel and
// MaxPreviewLabels, taken in the order of their names, and whether any was
// shortened or left out.
func boundLabels(labels map[string]string) (map[string]string, bool) {
	out, cut, left := make(map[string]string, len(labels)), false, MaxPreviewLabels
	for _, name := range slices.Sorted(maps.Keys(labels)) {
		value := textutil.Clip(labels[name], MaxPreviewLabel)
		cut = cut || value != labels[name]
		if left -= len(name) + len(value); left < 0 {
			return out, true
		}
		out[name] = value
	}
	return out, cut
}

// spread is at most n points of ps, evenly apart, the first and last kept.
func spread(ps []Point, n int) []Point {
	if len(ps) <= n {
		return ps
	}
	out := make([]Point, n)
	for i := range out {
		out[i] = ps[i*(len(ps)-1)/(n-1)]
	}
	return out
}
