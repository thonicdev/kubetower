package custom

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/identity"
)

// fakeProm answers every query with body and remembers what it was sent.
type fakeProm struct {
	body  string
	err   error
	sent  []string
	start time.Time
	end   time.Time
	step  time.Duration
}

func (f *fakeProm) Query(_ context.Context, cluster, promQL string) ([]byte, error) {
	f.sent = append(f.sent, cluster+" query "+promQL)
	return []byte(f.body), f.err
}

func (f *fakeProm) QueryRange(_ context.Context, cluster, promQL string, start, end time.Time, step time.Duration) ([]byte, error) {
	f.sent = append(f.sent, cluster+" query_range "+promQL)
	f.start, f.end, f.step = start, end, step
	return []byte(f.body), f.err
}

// fakeObjects answers every list with objects.
type fakeObjects struct {
	objects  []map[string]any
	more     bool
	sent     []string
	selector string
	limit    int
	decision string
	err      error
}

func (f *fakeObjects) Review(context.Context, string, Kind) string {
	if f.decision == "" {
		return "allowed"
	}
	return f.decision
}

func (f *fakeObjects) List(_ context.Context, cluster string, k Kind, selector string, limit int) ([]map[string]any, bool, error) {
	f.sent = append(f.sent, cluster+" list "+k.Group+"/"+k.Resource)
	f.selector, f.limit = selector, limit
	return f.objects, f.more, f.err
}

// records keeps every record, or refuses each with err.
type records struct {
	got []audit.Record
	err error
}

func (r *records) Once(_ context.Context, rec audit.Record) error {
	if r.err != nil {
		return r.err
	}
	r.got = append(r.got, rec)
	return nil
}

var drawNow = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

func engine(t *testing.T, raw string) (*Engine, *fakeProm, *fakeObjects, *records) {
	t.Helper()
	s := Open(t.TempDir(), t.Logf)
	install(t, s, []byte(raw))
	p, o, r := &fakeProm{}, &fakeObjects{}, &records{}
	return &Engine{Store: s, Prometheus: p, Objects: o, Records: r, Now: func() time.Time { return drawNow }}, p, o, r
}

func anna() context.Context {
	return identity.With(context.Background(), identity.Who{Name: "anna", Method: "password"})
}

const matrix = `{"status":"success","data":{"resultType":"matrix","result":[
 {"metric":{"le":"b"},"values":[[1000,"2"],[1060,"4"]]},
 {"metric":{"le":"a"},"values":[[1000,"1"],[1060,"NaN"]]}]}}`

func TestATimeSeriesIsDrawnFromItsRangeQuery(t *testing.T) {
	e, prom, _, rec := engine(t, validManifest)
	prom.body = matrix
	d, err := e.Draw(anna(), "prod", "ingress-latency", "latency")
	if err != nil {
		t.Fatalf("Draw: %v", err)
	}
	if len(prom.sent) != 1 || !strings.HasPrefix(prom.sent[0], "prod query_range histogram_quantile(0.99") {
		t.Fatalf("sent %q", prom.sent)
	}
	if prom.end != drawNow || prom.start != drawNow.Add(-6*time.Hour) || prom.step != time.Minute {
		t.Errorf("window %s to %s step %s, want the last 6h at 1m", prom.start, prom.end, prom.step)
	}
	if d.Widget != WidgetTimeSeries || d.Title != "p99 latency" || len(d.Series) != 2 {
		t.Fatalf("drawn %+v", d)
	}
	// In label order, NaN left out, placed from the lowest to the highest value.
	if d.Series[0].Labels["le"] != "a" || len(d.Series[0].Points) != 1 || d.Min != 1 || d.Max != 4 {
		t.Errorf("series %+v min %v max %v", d.Series, d.Min, d.Max)
	}
	if p := d.Series[1].Points[1]; p.V != 4 || p.Y != 1 {
		t.Errorf("the highest point %+v, want y 1", p)
	}
	if len(rec.got) != 1 {
		t.Fatalf("%d records, want 1", len(rec.got))
	}
	r := rec.got[0]
	if r.Act != audit.Custom || r.Verb != VerbQueryRange || r.Resource != PrometheusResource || r.Name != "p99" ||
		r.Extension != "ingress-latency" || r.ExtraVersion != "1.0.0" || r.Cluster != "prod" || r.Who != "anna" ||
		r.Via != "password" {
		t.Errorf("the record %+v", r)
	}
	// Its window is the query's own.
	if d.Start != unix(prom.start) || d.End != unix(prom.end) {
		t.Errorf("drawn from %v to %v, sent from %v to %v", d.Start, d.End, unix(prom.start), unix(prom.end))
	}
}

// A view's read names no MCP tool, whoever asks for it: only a draft's does
// (PreviewTool), which is what tells the two records apart.
func TestAViewsRecordNamesNoTool(t *testing.T) {
	e, prom, _, rec := engine(t, validManifest)
	prom.body = matrix
	for _, ctx := range []context.Context{anna(), assistant()} {
		if _, err := e.Draw(ctx, "prod", "ingress-latency", "latency"); err != nil {
			t.Fatal(err)
		}
	}
	if len(rec.got) != 2 || rec.got[0].Tool != "" || rec.got[1].Tool != "" {
		t.Errorf("recorded %+v", rec.got)
	}
}

// A widget drawn from the other kind of query is no view: nothing is sent. The
// validator refuses such a manifest; the engine does not rely on it.
func TestAWidgetOnTheOtherKindOfQueryIsNotDrawn(t *testing.T) {
	e, prom, _, rec := engine(t, validManifest)
	instant, ranged := PromQuery{ID: "q", Query: "up"}, PromQuery{ID: "q", Query: "up", Range: "1h", Step: "1m"}
	for name, c := range map[string]struct {
		q      PromQuery
		widget Widget
	}{
		"a timeseries on an instant query": {instant, WidgetTimeSeries},
		"a table on a range query":         {ranged, WidgetTable},
		"a value on a range query":         {ranged, WidgetValue},
	} {
		if _, err := e.drawQuery(anna(), "prod", Extra{ID: "x", Version: "1.0.0"}, c.q, Drawn{ID: "v", Widget: c.widget}); !errors.Is(err, ErrNoSuchView) {
			t.Errorf("%s: %v, want ErrNoSuchView", name, err)
		}
	}
	if len(prom.sent)+len(rec.got) != 0 {
		t.Errorf("sent %q, recorded %+v", prom.sent, rec.got)
	}
}

func TestAValueAndATableAreDrawnFromAnInstantQuery(t *testing.T) {
	for _, view := range []string{"now", "by-host"} {
		e, prom, _, rec := engine(t, validManifest)
		prom.body = `{"status":"success","data":{"resultType":"vector","result":[{"metric":{"host":"a.example"},"value":[1000,"12.5"]}]}}`
		d, err := e.Draw(anna(), "prod", "ingress-latency", view)
		if err != nil {
			t.Fatalf("%s: %v", view, err)
		}
		if len(prom.sent) != 1 || !strings.HasPrefix(prom.sent[0], "prod query sum by (host)") {
			t.Errorf("%s sent %q", view, prom.sent)
		}
		if len(d.Series) != 1 || d.Series[0].Points[0].V != 12.5 || d.Series[0].Labels["host"] != "a.example" {
			t.Errorf("%s drawn %+v", view, d)
		}
		if len(rec.got) != 1 || rec.got[0].Verb != VerbQuery || rec.got[0].Name != "rps" {
			t.Errorf("%s records %+v", view, rec.got)
		}
	}
}

func TestAnObjectsViewListsItsKindWithItsColumns(t *testing.T) {
	e, _, objs, rec := engine(t, validManifest)
	objs.objects = []map[string]any{{
		"metadata": map[string]any{"name": "web", "namespace": "shop"},
		"spec":     map[string]any{"ingressClassName": "nginx"},
	}}
	d, err := e.Draw(anna(), "prod", "ingress-latency", "list")
	if err != nil {
		t.Fatalf("Draw: %v", err)
	}
	if len(objs.sent) != 1 || objs.sent[0] != "prod list networking.k8s.io/ingresses" || objs.selector != "app=web" ||
		objs.limit != MaxObjects {
		t.Errorf("sent %q selector %q limit %d", objs.sent, objs.selector, objs.limit)
	}
	if fmt.Sprint(d.Rows) != "[[web shop nginx]]" || len(d.Columns) != 3 || d.Columns[0] != "Name" {
		t.Errorf("drawn %v %v", d.Columns, d.Rows)
	}
	if len(rec.got) != 1 || rec.got[0].Verb != VerbList || rec.got[0].Resource != "ingresses" ||
		rec.got[0].Group != "networking.k8s.io" || rec.got[0].ExtraVersion != "1.0.0" {
		t.Errorf("records %+v", rec.got)
	}
}

func TestNothingIsSentForAnExtraThatIsNotActive(t *testing.T) {
	e, prom, objs, rec := engine(t, validManifest)
	if _, err := e.Store.Enable("ingress-latency", false); err != nil {
		t.Fatal(err)
	}
	for _, view := range []string{"latency", "now", "list", "nope"} {
		if _, err := e.Draw(anna(), "prod", "ingress-latency", view); !errors.Is(err, ErrNoSuchView) {
			t.Errorf("%s on a disabled extra: %v, want ErrNoSuchView", view, err)
		}
	}
	if _, err := e.Draw(anna(), "prod", "other", "latency"); !errors.Is(err, ErrNoSuchView) {
		t.Errorf("an extra not installed: %v", err)
	}
	if len(prom.sent)+len(objs.sent)+len(rec.got) != 0 {
		t.Errorf("sent %q %q, recorded %d", prom.sent, objs.sent, len(rec.got))
	}
}

func TestAReadWhoseRecordCannotBeWrittenIsNotSent(t *testing.T) {
	e, prom, objs, rec := engine(t, validManifest)
	rec.err = errors.New("disk full")
	for _, view := range []string{"latency", "now", "list"} {
		if _, err := e.Draw(anna(), "prod", "ingress-latency", view); !errors.Is(err, ErrRecord) {
			t.Errorf("%s: %v, want ErrRecord", view, err)
		}
	}
	if len(prom.sent)+len(objs.sent) != 0 {
		t.Errorf("sent %q %q with no record", prom.sent, objs.sent)
	}
}

func TestAQueryPastACapIsRefusedBeforeItIsSent(t *testing.T) {
	for name, q := range map[string]PromQuery{
		"a range past a week":   {ID: "q", Range: "8d", Step: "1h"},
		"a step under 10s":      {ID: "q", Range: "1h", Step: "5s"},
		"too many points":       {ID: "q", Range: "2d", Step: "1m"},
		"a range with no step":  {ID: "q", Range: "1h"},
		"a step with no range":  {ID: "q", Step: "1m"},
		"a duration not read":   {ID: "q", Range: "1x", Step: "1m"},
		"a zero range":          {ID: "q", Range: "0s", Step: "1m"},
		"points one past a cap": {ID: "q", Range: "1440m", Step: "1m"},
	} {
		if _, _, err := window(q); !errors.Is(err, ErrCap) {
			t.Errorf("%s: %v, want ErrCap", name, err)
		}
	}
	if _, _, err := window(PromQuery{ID: "q", Range: "1439m", Step: "1m"}); err != nil {
		t.Errorf("1440 points: %v", err)
	}

	// Through Draw, with a manifest handed to the engine as it is, not parsed.
	prom, rec := &fakeProm{body: matrix}, &records{}
	e := &Engine{Prometheus: prom, Records: rec, Now: func() time.Time { return drawNow }}
	extra := Extra{ID: "x", Version: "1.0.0"}
	for name, q := range map[string]PromQuery{
		"a range past a week": {ID: "q", Query: "up", Range: "8d", Step: "1h"},
		"a query too long":    {ID: "q", Query: strings.Repeat("u", MaxQueryLength+1)},
	} {
		widget := WidgetValue
		if q.Range != "" {
			widget = WidgetTimeSeries
		}
		if _, err := e.drawQuery(anna(), "prod", extra, q, Drawn{Widget: widget}); !errors.Is(err, ErrCap) {
			t.Errorf("%s: %v, want ErrCap", name, err)
		}
	}
	if len(prom.sent)+len(rec.got) != 0 {
		t.Errorf("sent %q, recorded %d", prom.sent, len(rec.got))
	}
}

func TestAnObjectsViewOfSecretsIsRefused(t *testing.T) {
	objs, rec := &fakeObjects{}, &records{}
	e := &Engine{Objects: objs, Records: rec}
	_, err := e.drawObjects(anna(), "prod", Extra{ID: "x", Version: "1.0.0"}, Kind{ID: "s", Version: "v1", Resource: "secrets"},
		View{ID: "v", Widget: WidgetObjects}, Drawn{})
	if !errors.Is(err, ErrCap) || len(objs.sent)+len(rec.got) != 0 {
		t.Errorf("secrets: %v, sent %q", err, objs.sent)
	}
}

func TestPrometheusRefusingIsSaid(t *testing.T) {
	e, prom, _, _ := engine(t, validManifest)
	prom.body = `{"status":"error","errorType":"bad_data","error":"parse error at char 3"}`
	if _, err := e.Draw(anna(), "prod", "ingress-latency", "now"); !errors.Is(err, ErrPrometheus) ||
		!strings.Contains(err.Error(), "parse error") {
		t.Errorf("an error answer: %v", err)
	}
	prom.body = `<html>`
	if _, err := e.Draw(anna(), "prod", "ingress-latency", "now"); !errors.Is(err, ErrPrometheus) {
		t.Errorf("not JSON: %v", err)
	}
	prom.body, prom.err = "", errors.New("connection refused")
	if _, err := e.Draw(anna(), "prod", "ingress-latency", "now"); err == nil || errors.Is(err, ErrPrometheus) {
		t.Errorf("a transport failure: %v, want it as it came", err)
	}
}

func TestAViewDrawsAtMostMaxSeries(t *testing.T) {
	e, prom, _, _ := engine(t, validManifest)
	var parts []string
	for i := range MaxSeries + 3 {
		parts = append(parts, fmt.Sprintf(`{"metric":{"host":"h%03d"},"value":[1000,"%d"]}`, i, i))
	}
	prom.body = `{"status":"success","data":{"resultType":"vector","result":[` + strings.Join(parts, ",") + `]}}`
	d, err := e.Draw(anna(), "prod", "ingress-latency", "by-host")
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Series) != MaxSeries || !d.Cut {
		t.Errorf("%d series, cut %v; want %d, cut", len(d.Series), d.Cut, MaxSeries)
	}
}

func TestAScalarAnswerIsOneSeries(t *testing.T) {
	series, _, err := parseAnswer([]byte(`{"status":"success","data":{"resultType":"scalar","result":[1000,"3"]}}`))
	if err != nil || len(series) != 1 || series[0].Points[0].V != 3 {
		t.Errorf("scalar: %+v %v", series, err)
	}
}

func TestAnEngineMissingAPartSendsNothing(t *testing.T) {
	e, prom, objs, _ := engine(t, validManifest)
	e.Records = nil
	for _, view := range []string{"latency", "now", "list"} {
		if _, err := e.Draw(anna(), "prod", "ingress-latency", view); !errors.Is(err, ErrRecord) {
			t.Errorf("%s with no audit log: %v, want ErrRecord", view, err)
		}
	}
	if len(prom.sent)+len(objs.sent) != 0 {
		t.Errorf("sent %q %q with no audit log", prom.sent, objs.sent)
	}

	e, _, _, rec := engine(t, validManifest)
	e.Prometheus, e.Objects = nil, nil
	if _, err := e.Draw(anna(), "prod", "ingress-latency", "latency"); !errors.Is(err, ErrPrometheus) {
		t.Errorf("no Prometheus: %v, want ErrPrometheus", err)
	}
	if _, err := e.Draw(anna(), "prod", "ingress-latency", "list"); err == nil {
		t.Error("no lister: drawn")
	}
	if len(rec.got) != 0 {
		t.Errorf("recorded %d reads that were never sent", len(rec.got))
	}
}

func TestAnObjectsReadIsRecordedWithThePersonsReview(t *testing.T) {
	for _, decision := range []string{"allowed", "denied", "unreviewable"} {
		e, _, objs, rec := engine(t, validManifest)
		objs.decision = decision
		if decision != "allowed" {
			objs.err = errors.New("access denied")
		}
		_, err := e.Draw(anna(), "prod", "ingress-latency", "list")
		if (decision == "allowed") != (err == nil) {
			t.Errorf("%s: %v", decision, err)
		}
		if len(rec.got) != 1 || rec.got[0].Decision != decision {
			t.Errorf("%s: recorded %+v", decision, rec.got)
		}
	}
}

func TestEveryPointIsPlacedInsideItsView(t *testing.T) {
	encodes := func(name string, d Drawn) {
		t.Helper()
		if _, err := json.Marshal(d); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		for _, s := range d.Series {
			for _, p := range s.Points {
				if !(p.X >= 0 && p.X <= 1 && p.Y >= 0 && p.Y <= 1) {
					t.Errorf("%s: %+v outside the view", name, p)
				}
			}
		}
	}
	series := func(pts ...Point) []Series { return []Series{{Points: pts}} }

	d := Drawn{Series: series(Point{T: 0, V: -1.7e308}, Point{T: 1, V: 1.7e308}, Point{T: 2, V: 0})}
	place(&d)
	encodes("the widest finite span", d)
	if y := d.Series[0].Points; y[0].Y != 0 || y[1].Y != 1 || y[2].Y != 0.5 {
		t.Errorf("the widest span: %+v", y)
	}

	d = Drawn{Series: series(Point{T: 0, V: math.Inf(-1)}, Point{T: 1, V: math.Inf(1)}, Point{T: 2, V: math.NaN()}, Point{T: 3, V: 4}, Point{T: 4, V: 2})}
	place(&d)
	if d.Min != 2 || d.Max != 4 {
		t.Errorf("Inf and NaN took part: %v to %v", d.Min, d.Max)
	}
	if p := d.Series[0].Points; p[0].Y != 0.5 || p[1].Y != 0.5 || p[2].Y != 0.5 || p[3].Y != 1 || p[4].Y != 0 {
		t.Errorf("Inf and NaN placed: %+v", p)
	}
	for i := range d.Series[0].Points {
		d.Series[0].Points[i].V = 0 // json refuses Inf in V itself; points never lets one through.
	}
	encodes("Inf and NaN", d)

	// A first point at t=0 is the start of the span, not "nothing seen yet".
	d = Drawn{Series: series(Point{T: 0, V: 1}, Point{T: 5, V: 2})}
	place(&d)
	if p := d.Series[0].Points; p[0].X != 0 || p[1].X != 1 {
		t.Errorf("from t=0: %+v", p)
	}
	d = Drawn{Series: series(Point{T: 5, V: 1}, Point{T: 0, V: 2})}
	place(&d)
	if p := d.Series[0].Points; p[0].X != 1 || p[1].X != 0 {
		t.Errorf("t=0 last: %+v", p)
	}

	// Negative values and times.
	d = Drawn{Series: series(Point{T: -10, V: -3}, Point{T: -5, V: -1}, Point{T: 0, V: -2})}
	place(&d)
	encodes("negative", d)
	if p := d.Series[0].Points; d.Min != -3 || d.Max != -1 || p[0].Y != 0 || p[1].Y != 1 || p[2].Y != 0.5 ||
		p[0].X != 0 || p[1].X != 0.5 || p[2].X != 1 {
		t.Errorf("negative: %v to %v, %+v", d.Min, d.Max, p)
	}
}

func TestInfiniteValuesAreLeftOutOfAnAnswer(t *testing.T) {
	series, _, err := parseAnswer([]byte(`{"status":"success","data":{"resultType":"vector","result":[` +
		`{"metric":{"a":"1"},"value":[1,"+Inf"]},{"metric":{"a":"2"},"value":[1,"-1.7e308"]},` +
		`{"metric":{"a":"3"},"value":[2,"1.7e308"]},{"metric":{"a":"4"},"value":[3,"NaN"]}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	d := Drawn{Series: series}
	place(&d)
	if _, err := json.Marshal(d); err != nil {
		t.Errorf("the view does not encode: %v", err)
	}
}
