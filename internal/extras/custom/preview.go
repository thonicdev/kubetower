package custom

import (
	"context"
	"errors"
	"fmt"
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
}

// PreviewSeries is one series: its labels, how many finite samples it holds,
// and at most MaxPreviewPoints of them. A series whose every sample is NaN or
// infinite holds none, and a view draws nothing of it.
type PreviewSeries struct {
	Labels  map[string]string
	Samples int
	Points  []Point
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
	got, err := e.send(ctx, cluster, Extra{ID: m.ID, Version: m.Version}, q, tool)
	if err != nil {
		return Preview{}, err
	}
	out := Preview{Query: q.ID, Kind: SourceInstant, Total: len(got.series), Start: got.start, End: got.end,
		Series: make([]PreviewSeries, 0, min(len(got.series), MaxPreviewSeries))}
	if q.ranged() {
		out.Kind = SourceRange
	}
	for _, s := range got.series[:min(len(got.series), MaxPreviewSeries)] {
		out.Series = append(out.Series, PreviewSeries{Labels: s.Labels, Samples: len(s.Points), Points: spread(s.Points, MaxPreviewPoints)})
	}
	return out, nil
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
