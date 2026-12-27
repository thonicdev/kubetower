package custom

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/extras"
	"github.com/thonicdev/kubetower/internal/fieldpath"
	"github.com/thonicdev/kubetower/textutil"
)

// The engine: what draws an installed extra's views. Nothing of the extra
// runs; it names a source and a widget, and this file sends the source's
// query or list, as declared, and shapes the answer for the widget.
//
// A read it sends is one audit record (audit.Custom, phase Once), under the
// person, naming the extra's id and version and the source, written before
// the read is sent. A view's read is recorded once per RecordEvery for the
// same source (Recent): a view left open does not fill the trail. Where the
// log refuses a record (Recorder), the read is refused; the desktop's log
// never refuses, and a record it cannot write is counted and said there
// (internal/launch, desktopSink). The caps are checked again here, before
// anything is sent, whatever the manifest's validation said: the engine does
// not trust a Manifest it was handed to have come through Parse.

// Prometheus sends PromQL to the Prometheus the console found for a cluster,
// through the console's own tunnel, on its read endpoints: `query` and
// `query_range`. The answer is Prometheus's JSON, envelope included.
type Prometheus interface {
	Query(ctx context.Context, cluster, promQL string) ([]byte, error)
	QueryRange(ctx context.Context, cluster, promQL string, start, end time.Time, step time.Duration) ([]byte, error)
}

// Objects lists one kind of Kubernetes object on a cluster with the person's
// own rights, in k.Namespace or, empty, every namespace they may list, by
// label selector, at most limit objects. more says the list was cut there or
// narrowed to the namespaces they may list.
//
// Review answers the person's review of that list - allowed, denied,
// unreviewable, or DecisionNarrowed - before it is read, so the read's
// record carries it.
type Objects interface {
	Review(ctx context.Context, cluster string, k Kind) (decision string)
	List(ctx context.Context, cluster string, k Kind, selector string, limit int) (objects []map[string]any, more bool, err error)
}

// Recorder writes the single record of a read (audit.Log.Once, through the
// console's gate). An error refuses the read.
type Recorder interface {
	Once(ctx context.Context, r audit.Record) error
}

// The engine's own bounds, on what one view draws.
const (
	// MaxSeries is how many series one Prometheus view draws; the rest are
	// left out and the view says it is cut.
	MaxSeries = 64
	// MaxObjects is how many objects one objects view lists.
	MaxObjects = 500
)

// The verbs of a custom extra's audit records.
const (
	VerbQuery      = "query"
	VerbQueryRange = "query_range"
	VerbList       = "list"
)

// DecisionNarrowed is the record's decision for a list denied across every
// namespace and read all the same, narrowed to the namespaces the person may
// list (access.List): it was sent, so it is not a denial, and cut to what they
// may see, so it is not allowed. That may be nothing: no row of a kind without
// a namespace is kept, and a list past the narrowing's limits is an error. A
// denied list that is never sent stays denied.
const DecisionNarrowed = "narrowed"

// PrometheusResource is the resource of a query's audit record: the reads go
// to Prometheus, not to an API server.
const PrometheusResource = "prometheus"

var (
	// ErrNoSuchView is a view the active extra does not declare, or an extra
	// that is not installed and active.
	ErrNoSuchView = errors.New("no such view of an active custom extra")
	// ErrCap refuses a source past a cap before it is sent.
	ErrCap = errors.New("past a cap of custom extras")
	// ErrRecord refuses a read whose audit record the log refused.
	ErrRecord = errors.New("the audit record of the read could not be written")
	// ErrPrometheus is Prometheus answering with an error of its own.
	ErrPrometheus = errors.New("Prometheus refused the query")
)

// Engine draws the views of the extras a Store holds.
type Engine struct {
	Store      *Store
	Prometheus Prometheus
	Objects    Objects
	Records    Recorder
	// Recent is which view reads were recorded lately; nil records every
	// read. Held by the console, not the engine: one engine draws one
	// request.
	Recent *Recent
	// Now is the clock a range query's window ends at; nil is time.Now.
	Now func() time.Time
}

// Point is one sample: Unix seconds and the value. X and Y place it in its
// view, from 0 to 1, so the browser draws without rescaling: X across the
// window, Y up from the view's lowest value to its highest.
type Point struct {
	T float64 `json:"t"`
	V float64 `json:"v"`
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

// Series is one series of a Prometheus answer: its labels and its points (one
// point for an instant query).
type Series struct {
	Labels map[string]string `json:"labels"`
	Points []Point           `json:"points"`
}

// Drawn is what one view shows.
type Drawn struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Widget Widget `json:"widget"`
	// Series is the timeseries', value's and table's: every series, cut at
	// MaxSeries. Min and Max bound their values, Start and End the window.
	Series []Series `json:"series,omitempty"`
	Min    float64  `json:"min"`
	Max    float64  `json:"max"`
	Start  float64  `json:"start,omitempty"`
	End    float64  `json:"end,omitempty"`
	// Columns and Rows are the objects': one heading a column, then one row
	// of cells an object, in the columns' order, name and namespace first.
	Columns []string   `json:"columns,omitempty"`
	Rows    [][]string `json:"rows,omitempty"`
	// Cut says more was answered than is drawn: series past MaxSeries,
	// objects past MaxObjects, or namespaces the person may not list.
	Cut bool `json:"cut"`
	// Warnings are Prometheus's own on an answer it gave all the same, bounded
	// as a preview's: the series may be partial, and none is not no data.
	Warnings []string `json:"warnings,omitempty"`
}

// Draw sends the source of one view of an active extra to cluster and shapes
// the answer for its widget.
func (e *Engine) Draw(ctx context.Context, cluster, id, viewID string) (Drawn, error) {
	extra, view, src, err := e.find(id, viewID)
	if err != nil {
		return Drawn{}, err
	}
	out := Drawn{ID: view.ID, Title: view.Title, Widget: view.Widget}
	switch s := src.(type) {
	case PromQuery:
		return e.drawQuery(ctx, cluster, extra, s, out)
	case Kind:
		return e.drawObjects(ctx, cluster, extra, s, view, out)
	}
	return Drawn{}, fmt.Errorf("%w: %s %s", ErrNoSuchView, id, viewID)
}

// find is the active extra id, its view and the source the view draws.
func (e *Engine) find(id, viewID string) (Extra, View, any, error) {
	// A state file that cannot be read is said, never taken for an extra
	// that is not installed.
	if err := e.Store.Unreadable(); err != nil {
		return Extra{}, View{}, nil, err
	}
	for _, x := range e.Store.Load() {
		if x.ID != id || x.State != StateActive || x.Manifest == nil {
			continue
		}
		for _, v := range x.Manifest.Views {
			if v.ID != viewID {
				continue
			}
			kind, _ := v.Widget.Draws()
			for _, q := range x.Manifest.Sources.Prometheus {
				if q.ID == v.Source && kind != SourceObjects {
					return x, v, q, nil
				}
			}
			for _, k := range x.Manifest.Sources.Kinds {
				if k.ID == v.Source && kind == SourceObjects {
					return x, v, k, nil
				}
			}
		}
	}
	return Extra{}, View{}, nil, fmt.Errorf("%w: %s %s", ErrNoSuchView, id, viewID)
}

// window is a range query's span and step, checked against the caps.
func window(q PromQuery) (time.Duration, time.Duration, error) {
	span, okRange := parseDuration(q.Range)
	step, okStep := parseDuration(q.Step)
	switch {
	case !okRange || !okStep || span <= 0 || step <= 0:
		return 0, 0, fmt.Errorf("%w: %s has no range and step", ErrCap, q.ID)
	case span > MaxRange:
		return 0, 0, fmt.Errorf("%w: %s reads %s, longer than %s", ErrCap, q.ID, q.Range, MaxRange)
	case step < MinStep:
		return 0, 0, fmt.Errorf("%w: %s steps %s, finer than %s", ErrCap, q.ID, q.Step, MinStep)
	case int64(span/step)+1 > MaxPoints:
		return 0, 0, fmt.Errorf("%w: %s holds %d points a series, more than %d", ErrCap, q.ID, int64(span/step)+1, MaxPoints)
	}
	return span, step, nil
}

func (e *Engine) drawQuery(ctx context.Context, cluster string, extra Extra, q PromQuery, out Drawn) (Drawn, error) {
	if q.ranged() != (out.Widget == WidgetTimeSeries) {
		return Drawn{}, fmt.Errorf("%w: %s %s", ErrNoSuchView, extra.ID, out.ID)
	}
	got, err := e.send(ctx, cluster, extra, q, "")
	if err != nil {
		return Drawn{}, err
	}
	out.Series, out.Start, out.End, out.Warnings = got.series, got.start, got.end, boundWarnings(got.warnings)
	if len(out.Series) > MaxSeries {
		out.Series, out.Cut = out.Series[:MaxSeries], true
	}
	place(&out)
	return out, nil
}

// ranged says whether q is a range query: one with a range or a step.
func (q PromQuery) ranged() bool { return q.Range != "" || q.Step != "" }

// answer is what Prometheus answered one query: its series, and a range
// query's window.
type answer struct {
	series     []Series
	start, end float64
	// warnings are Prometheus's own on an answer it gave all the same: a
	// partial one, a store it could not read.
	warnings []string
}

// send sends one query of extra to the cluster's Prometheus: the caps
// checked, then its record written, then the query. A view drawn and a
// draft's query (Preview) are both sent here and nowhere else. tool is the
// MCP tool it is sent for, empty for a view.
func (e *Engine) send(ctx context.Context, cluster string, extra Extra, q PromQuery, tool string) (answer, error) {
	if len(q.Query) > MaxQueryLength || strings.TrimSpace(q.Query) == "" {
		return answer{}, fmt.Errorf("%w: %s is empty or longer than %d bytes", ErrCap, q.ID, MaxQueryLength)
	}
	if problems := checkSelectors(q.Query); len(problems) > 0 {
		return answer{}, fmt.Errorf("%w: %s: %s", ErrCap, q.ID, problems[0])
	}
	var span, step time.Duration
	verb := VerbQuery
	if q.ranged() {
		var err error
		if span, step, err = window(q); err != nil {
			return answer{}, err
		}
		verb = VerbQueryRange
	}
	if e.Prometheus == nil {
		return answer{}, fmt.Errorf("%w: this console reads no Prometheus", ErrPrometheus)
	}
	if err := e.record(ctx, cluster, extra, audit.Record{Verb: verb, Resource: PrometheusResource, Name: q.ID, Tool: tool}); err != nil {
		return answer{}, err
	}
	var out answer
	var body []byte
	var err error
	if q.ranged() {
		end := e.now()
		start := end.Add(-span)
		out.start, out.end = unix(start), unix(end)
		body, err = e.Prometheus.QueryRange(ctx, cluster, q.Query, start, end, step)
	} else {
		body, err = e.Prometheus.Query(ctx, cluster, q.Query)
	}
	if err != nil {
		return answer{}, err
	}
	out.series, out.warnings, err = parseAnswer(body)
	return out, err
}

func (e *Engine) drawObjects(ctx context.Context, cluster string, extra Extra, k Kind, view View, out Drawn) (Drawn, error) {
	if k.Group == "" && k.Resource == "secrets" {
		return Drawn{}, fmt.Errorf("%w: %s lists secrets", ErrCap, k.ID)
	}
	fields := make([]fieldpath.Field, 0, len(view.Columns))
	for _, spec := range view.Columns {
		f, err := fieldpath.Parse(spec)
		if err != nil {
			return Drawn{}, fmt.Errorf("%w: %v", ErrCap, err)
		}
		fields = append(fields, f)
	}
	if len(fields) > fieldpath.MaxFields || len(view.LabelSelector) > MaxSelectorLength {
		return Drawn{}, fmt.Errorf("%w: %s has too many columns or too long a selector", ErrCap, view.ID)
	}
	if e.Objects == nil {
		return Drawn{}, errors.New("this console lists no objects")
	}
	// The record carries the review's own answer, asked before the read; the
	// list then enforces it (a denial across every namespace is read and
	// narrowed to the person's namespaces, recorded DecisionNarrowed; any
	// other refusal is answered as an error, nothing sent).
	if err := e.record(ctx, cluster, extra, audit.Record{
		Verb: VerbList, Group: k.Group, Version: k.Version, Resource: k.Resource, Namespace: k.Namespace, Name: k.ID,
		Decision: e.Objects.Review(ctx, cluster, k),
	}); err != nil {
		return Drawn{}, err
	}
	objects, more, err := e.Objects.List(ctx, cluster, k, view.LabelSelector, MaxObjects)
	if err != nil {
		return Drawn{}, err
	}
	if len(objects) > MaxObjects {
		objects, more = objects[:MaxObjects], true
	}
	out.Cut = more
	out.Columns = append([]string{"Name", "Namespace"}, headings(fields)...)
	now := e.now()
	out.Rows = make([][]string, 0, len(objects))
	for _, o := range objects {
		meta, _ := o["metadata"].(map[string]any)
		name, _ := meta["name"].(string)
		ns, _ := meta["namespace"].(string)
		row := []string{name, ns}
		for _, f := range fields {
			row = append(row, f.Cell(o, now).Text)
		}
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

func headings(fields []fieldpath.Field) []string {
	out := make([]string, len(fields))
	for i, f := range fields {
		out[i] = fieldpath.Heading(f.Path)
	}
	return out
}

// record writes the read's record, under the person, before it is sent.
func (e *Engine) record(ctx context.Context, cluster string, extra Extra, r audit.Record) error {
	r.Act = audit.Custom
	r.Cluster = cluster
	r.Extension = extra.ID
	r.ExtraVersion = extra.Version
	if r.Decision == "" {
		// A query to Prometheus: no review of the person's rights stands
		// before it; the extra's installation is what lets it go.
		r.Decision = "allowed"
	}
	r.Attribute(ctx)
	// No log is no read: a read nothing records is not sent.
	if e.Records == nil {
		return fmt.Errorf("%w: no audit log", ErrRecord)
	}
	// A view's read recorded lately is not recorded again; a draft's query
	// (Preview) and any read through the assistant's gate always are.
	failed := func() {}
	if draft, _ := ctx.Value(draftKey{}).(bool); !draft && !r.MCP {
		var due bool
		if due, failed = e.Recent.due(r, extras.OpeningOf(ctx), e.now()); !due {
			return nil
		}
	}
	if err := e.Records.Once(ctx, r); err != nil {
		failed()
		return fmt.Errorf("%w: %v", ErrRecord, err)
	}
	return nil
}

func (e *Engine) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func unix(t time.Time) float64 { return float64(t.UnixMilli()) / 1000 }

// The warnings an answer is given when its own say less than they should.
const (
	// WarningPartial is VictoriaMetrics's `"isPartial": true`, a top-level
	// boolean its cluster version writes beside "status" (and no warnings)
	// when a storage node did not answer: series may be missing.
	WarningPartial = "the answer is partial: some of the data may be missing"
	// WarningUnreadable is warnings in another shape than a list of strings:
	// there were some, and what they said is not known.
	WarningUnreadable = "the answer carries warnings that could not be read"
)

// parseAnswer reads Prometheus's answer, a matrix, a vector or a scalar, and
// the warnings it came with.
func parseAnswer(body []byte) ([]Series, []string, error) {
	var envelope struct {
		Status string `json:"status"`
		Error  string `json:"error"`
		// Read apart, so a shape of their own never fails the series.
		Warnings  json.RawMessage `json:"warnings"`
		IsPartial json.RawMessage `json:"isPartial"`
		Data      struct {
			ResultType string          `json:"resultType"`
			Result     json.RawMessage `json:"result"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, nil, fmt.Errorf("%w: the answer is not Prometheus's JSON", ErrPrometheus)
	}
	if envelope.Status != "success" {
		return nil, nil, fmt.Errorf("%w: %s", ErrPrometheus, textutil.FirstLineN(envelope.Error, 300))
	}
	series, err := parseResult(envelope.Data.ResultType, envelope.Data.Result)
	if err != nil {
		return nil, nil, err
	}
	return series, answerWarnings(envelope.Warnings, envelope.IsPartial), nil
}

// answerWarnings is an answer's warnings, a list of strings, or the one for
// warnings in any other shape. A partial answer's comes first: a preview keeps
// the first few, and that one is why an empty answer is not "no series".
func answerWarnings(raw, partial json.RawMessage) []string {
	var out []string
	// Absent is no warnings; null decodes to none.
	if strings.TrimSpace(string(raw)) != "" {
		if err := json.Unmarshal(raw, &out); err != nil {
			out = []string{WarningUnreadable}
		}
	}
	if strings.TrimSpace(string(partial)) == "true" {
		out = append([]string{WarningPartial}, out...)
	}
	return out
}

// parseResult reads data.result by its resultType.
func parseResult(resultType string, raw json.RawMessage) ([]Series, error) {
	switch resultType {
	case "matrix":
		var result []struct {
			Metric map[string]string `json:"metric"`
			Values [][2]any          `json:"values"`
		}
		if err := json.Unmarshal(raw, &result); err != nil {
			return nil, fmt.Errorf("%w: a matrix that does not read", ErrPrometheus)
		}
		out := make([]Series, 0, len(result))
		for _, r := range result {
			out = append(out, Series{Labels: labelsOf(r.Metric), Points: points(r.Values...)})
		}
		return sorted(out), nil
	case "vector":
		var result []struct {
			Metric map[string]string `json:"metric"`
			Value  [2]any            `json:"value"`
		}
		if err := json.Unmarshal(raw, &result); err != nil {
			return nil, fmt.Errorf("%w: a vector that does not read", ErrPrometheus)
		}
		out := make([]Series, 0, len(result))
		for _, r := range result {
			out = append(out, Series{Labels: labelsOf(r.Metric), Points: points(r.Value)})
		}
		return sorted(out), nil
	case "scalar":
		var result [2]any
		if err := json.Unmarshal(raw, &result); err != nil {
			return nil, fmt.Errorf("%w: a scalar that does not read", ErrPrometheus)
		}
		return []Series{{Labels: map[string]string{}, Points: points(result)}}, nil
	}
	return nil, fmt.Errorf("%w: an answer of type %q", ErrPrometheus, textutil.FirstLineN(resultType, 300))
}

func labelsOf(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

// points reads [time, "value"] pairs, leaving out what is not a finite number.
func points(pairs ...[2]any) []Point {
	out := make([]Point, 0, len(pairs))
	for _, p := range pairs {
		t, okT := p[0].(float64)
		text, okV := p[1].(string)
		if !okT || !okV {
			continue
		}
		v, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		out = append(out, Point{T: t, V: v})
	}
	return out
}

// sorted orders series by their labels, so a view draws them in one order
// from one read to the next.
func sorted(series []Series) []Series {
	sort.SliceStable(series, func(i, j int) bool { return labelKey(series[i].Labels) < labelKey(series[j].Labels) })
	return series
}

func labelKey(labels map[string]string) string {
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k + "=" + labels[k] + ",")
	}
	return b.String()
}

// place sets Min and Max over every point, and each point's X and Y: X across
// the window (or the points' own span), Y from Min to Max. A flat view sits
// at the middle. points leaves out a value that is not finite; one that
// reached here anyway would take no part in Min and Max and sit at the middle.
// A span too wide for a float64 is scaled by halves, so no X or Y is ever NaN
// or Inf, and the view always encodes.
func place(d *Drawn) {
	seen, tseen := false, false
	lo, hi := 0.0, 0.0
	tlo, thi := d.Start, d.End
	window := d.Start != 0 || d.End != 0
	for _, s := range d.Series {
		for _, p := range s.Points {
			if finite(p.V) {
				if !seen {
					lo, hi, seen = p.V, p.V, true
				}
				lo, hi = math.Min(lo, p.V), math.Max(hi, p.V)
			}
			if !window && finite(p.T) {
				if !tseen {
					tlo, thi, tseen = p.T, p.T, true
				}
				tlo, thi = math.Min(tlo, p.T), math.Max(thi, p.T)
			}
		}
	}
	d.Min, d.Max = lo, hi
	for si := range d.Series {
		for pi := range d.Series[si].Points {
			p := &d.Series[si].Points[pi]
			p.X, p.Y = across(p.T, tlo, thi), across(p.V, lo, hi)
		}
	}
}

// across is where v sits from lo to hi, from 0 to 1: the middle when the span
// is empty or v is not finite.
func across(v, lo, hi float64) float64 {
	if !finite(v) || !(hi > lo) {
		return 0.5
	}
	at := (v - lo) / (hi - lo)
	if !finite(hi - lo) {
		// A span past the largest float64: the same ratio, every term halved.
		at = (v/2 - lo/2) / (hi/2 - lo/2)
	}
	return math.Min(1, math.Max(0, at))
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }
