package custom

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/identity"
)

const draft = `{"id":"latency","name":"Latency","version":"0.3.0","contract":1,
  "sources":{"prometheus":[
    {"id":"now","query":"sum by (verb) (up)"},
    {"id":"over-time","query":"sum by (verb) (rate(up[5m]))","range":"1h","step":"1m"}],
   "kinds":[{"id":"pods","version":"v1","resource":"pods"}]},
  "views":[{"id":"now","title":"Now","widget":"table","source":"now"},
    {"id":"over-time","title":"Over time","widget":"timeseries","source":"over-time"},
    {"id":"pods","title":"Pods","widget":"objects","source":"pods"}]}`

// assistant is anna's own assistant, through `kubetower mcp`.
func assistant() context.Context {
	return identity.With(context.Background(), identity.Who{Name: "anna", Method: "password", MCP: true})
}

func previewer(body string) (*Engine, *fakeProm, *records) {
	p, r := &fakeProm{body: body}, &records{}
	return &Engine{Prometheus: p, Records: r, Now: func() time.Time { return drawNow }}, p, r
}

// A draft's query goes to Prometheus as written, in the manifest's range and
// step, and answers its series; the store is neither read nor written.
func TestADraftsQueryReturnsItsSeries(t *testing.T) {
	e, prom, _ := previewer(`{"status":"success","data":{"resultType":"vector","result":[
		{"metric":{"verb":"LIST"},"value":[1,"2.5"]},{"metric":{"verb":"GET"},"value":[1,"NaN"]}]}}`)
	got, err := e.Preview(assistant(), "prod", []byte(draft), "now")
	if err != nil {
		t.Fatal(err)
	}
	want := Preview{Query: "now", Kind: SourceInstant, Total: 2, Series: []PreviewSeries{
		{Labels: map[string]string{"verb": "GET"}, Samples: 0, Points: []Point{}},
		{Labels: map[string]string{"verb": "LIST"}, Samples: 1, Points: []Point{{T: 1, V: 2.5}}}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the instant query answered %+v, want %+v", got, want)
	}

	var values []string
	for i := range 61 {
		values = append(values, fmt.Sprintf(`[%d,"%d"]`, 1000+60*i, i))
	}
	prom.body = `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"verb":"GET"},"values":[` +
		strings.Join(values, ",") + `]}]}}`
	got, err = e.Preview(assistant(), "prod", []byte(draft), "over-time")
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != SourceRange || got.Total != 1 || got.Series[0].Samples != 61 || got.End-got.Start != 3600 {
		t.Errorf("the range query answered %+v", got)
	}
	points := got.Series[0].Points
	if len(points) != MaxPreviewPoints || points[0].T != 1000 || points[len(points)-1].T != 1000+60*60 {
		t.Errorf("its points %+v", points)
	}
	if prom.start != drawNow.Add(-time.Hour) || prom.end != drawNow || prom.step != time.Minute {
		t.Errorf("sent over %s to %s by %s", prom.start, prom.end, prom.step)
	}
	if want := []string{"prod query sum by (verb) (up)", "prod query_range sum by (verb) (rate(up[5m]))"}; !reflect.DeepEqual(prom.sent, want) {
		t.Errorf("sent %q, want %q", prom.sent, want)
	}
}

// No series is an answer of none, not an error.
func TestADraftsQueryThatMatchesNothingAnswersNoSeries(t *testing.T) {
	e, _, _ := previewer(`{"status":"success","data":{"resultType":"vector","result":[]}}`)
	got, err := e.Preview(assistant(), "prod", []byte(draft), "now")
	if err != nil || got.Total != 0 || got.Series == nil || len(got.Series) != 0 {
		t.Fatalf("%+v, %v", got, err)
	}
}

func TestAPreviewHoldsAtMostMaxPreviewSeriesAndCountsThemAll(t *testing.T) {
	result := make([]string, MaxPreviewSeries+5)
	for i := range result {
		result[i] = fmt.Sprintf(`{"metric":{"pod":"p%02d"},"value":[1,"1"]}`, i)
	}
	e, _, _ := previewer(`{"status":"success","data":{"resultType":"vector","result":[` + strings.Join(result, ",") + `]}}`)
	got, err := e.Preview(assistant(), "prod", []byte(draft), "now")
	if err != nil || got.Total != MaxPreviewSeries+5 || len(got.Series) != MaxPreviewSeries {
		t.Fatalf("%d series of %d, %v", len(got.Series), got.Total, err)
	}
}

// A label's value is shortened and the labels past a series' share left out,
// and the series says so; one within both is whole and says nothing.
func TestAPreviewsLabelsAreBoundedAndSaySo(t *testing.T) {
	ask := func(metric map[string]string) PreviewSeries {
		t.Helper()
		raw, _ := json.Marshal(metric)
		e, _, _ := previewer(`{"status":"success","data":{"resultType":"vector","result":[{"metric":` + string(raw) + `,"value":[1,"1"]}]}}`)
		got, err := e.Preview(assistant(), "prod", []byte(draft), "now")
		if err != nil || len(got.Series) != 1 {
			t.Fatalf("%+v, %v", got, err)
		}
		return got.Series[0]
	}

	whole := map[string]string{"pod": strings.Repeat("é", MaxPreviewLabel), "ns": "shop"}
	if got := ask(whole); got.LabelsCut || !reflect.DeepEqual(got.Labels, whole) {
		t.Errorf("labels within the bounds came back cut: %v %v", got.LabelsCut, got.Labels)
	}
	got := ask(map[string]string{"ns": "shop", "pod": strings.Repeat("é", 8<<20)})
	if !got.LabelsCut || got.Labels["ns"] != "shop" || len([]rune(got.Labels["pod"])) != MaxPreviewLabel {
		t.Errorf("a value of 8 Mi characters: cut %v, %d characters", got.LabelsCut, len([]rune(got.Labels["pod"])))
	}
	many := map[string]string{strings.Repeat("z", 2*MaxPreviewLabels): "a name past it alone"}
	for i := range 100 {
		many[fmt.Sprintf("label_%03d", i)] = strings.Repeat("v", 100)
	}
	got = ask(many)
	size := 0
	for name, value := range got.Labels {
		size += len(name) + len(value)
	}
	if !got.LabelsCut || size > MaxPreviewLabels || size < MaxPreviewLabels-200 || got.Labels["label_000"] == "" {
		t.Errorf("100 labels: cut %v, %d bytes of %d", got.LabelsCut, size, MaxPreviewLabels)
	}
}

// What Prometheus warned of comes with its answer, bounded, with no series or
// with some.
func TestAPreviewCarriesPrometheussWarnings(t *testing.T) {
	const partial = "No StoreAPIs matched for this query"
	for name, result := range map[string]string{"no series": `[]`, "a series": `[{"metric":{},"value":[1,"1"]}]`} {
		e, _, _ := previewer(`{"status":"success","warnings":["` + partial + `"],"data":{"resultType":"vector","result":` + result + `}}`)
		got, err := e.Preview(assistant(), "prod", []byte(draft), "now")
		if err != nil || !reflect.DeepEqual(got.Warnings, []string{partial}) {
			t.Errorf("%s: warnings %q, %v", name, got.Warnings, err)
		}
	}
	many, _ := json.Marshal(slices.Repeat([]string{strings.Repeat("w", 2*MaxPreviewWarning)}, MaxPreviewWarnings+3))
	e, _, _ := previewer(`{"status":"success","warnings":` + string(many) + `,"data":{"resultType":"vector","result":[]}}`)
	got, err := e.Preview(assistant(), "prod", []byte(draft), "now")
	if err != nil || len(got.Warnings) != MaxPreviewWarnings || len([]rune(got.Warnings[0])) != MaxPreviewWarning {
		t.Errorf("%d warnings, %v", len(got.Warnings), err)
	}
}

// One record a call, under the person, with the draft's id and version, the
// tool and the source, written before the query is sent.
func TestADraftsQueryIsOneRecordWithTheDraftsIDAndVersion(t *testing.T) {
	e, _, rec := previewer(`{"status":"success","data":{"resultType":"vector","result":[]}}`)
	if _, err := e.Preview(assistant(), "prod", []byte(draft), "now"); err != nil {
		t.Fatal(err)
	}
	want := audit.Record{Act: audit.Custom, Cluster: "prod", Verb: VerbQuery, Resource: PrometheusResource, Name: "now",
		Extension: "latency", ExtraVersion: "0.3.0", Tool: PreviewTool, Decision: "allowed", Who: "anna", Via: "password", MCP: true}
	if len(rec.got) != 1 || rec.got[0] != want {
		t.Fatalf("recorded %+v, want one %+v", rec.got, want)
	}
	if raw, _ := json.Marshal(rec.got[0]); strings.Contains(string(raw), "sum by") {
		t.Errorf("the record holds the query's text: %s", raw)
	}
	// At the person's own hand there is no tool to name.
	if _, err := e.Preview(anna(), "prod", []byte(draft), "now"); err != nil || len(rec.got) != 2 || rec.got[1].Tool != "" {
		t.Errorf("recorded %+v, %v", rec.got, err)
	}
}

func TestADraftsQueryWhoseRecordCannotBeWrittenIsNotSent(t *testing.T) {
	e, prom, rec := previewer(matrix)
	rec.err = errors.New("the sink is gone")
	if _, err := e.Preview(assistant(), "prod", []byte(draft), "now"); !errors.Is(err, ErrRecord) {
		t.Errorf("%v, want ErrRecord", err)
	}
	if len(prom.sent) != 0 {
		t.Errorf("sent %q with no record", prom.sent)
	}
}

// Past a cap, not a manifest, or not a query the draft declares: refused with
// why, nothing sent, nothing recorded.
func TestADraftsQueryRefusedReachesNothing(t *testing.T) {
	e, prom, rec := previewer(matrix)
	change := func(old, new string) []byte {
		if !strings.Contains(draft, old) {
			t.Fatalf("the draft holds no %q", old)
		}
		return []byte(strings.Replace(draft, old, new, 1))
	}
	for name, c := range map[string]struct {
		raw   []byte
		query string
		want  error
		says  string
	}{
		"a range past a week":    {change(`"range":"1h","step":"1m"`, `"range":"8d","step":"1h"`), "over-time", ErrInvalid, "8d"},
		"a step under 10s":       {change(`"step":"1m"`, `"step":"5s"`), "over-time", ErrInvalid, "5s"},
		"too many points":        {change(`"range":"1h"`, `"range":"2d"`), "over-time", ErrInvalid, "2881 points"},
		"a query too long":       {change(`sum by (verb) (up)`, strings.Repeat("u", MaxQueryLength+1)), "now", ErrInvalid, "2048"},
		"another query past one": {change(`"range":"1h"`, `"range":"2d"`), "now", ErrInvalid, "2881 points"},
		"not a manifest":         {[]byte(`{}`), "now", ErrInvalid, "id"},
		"a query not declared":   {[]byte(draft), "later", ErrNoSuchQuery, "now, over-time"},
		"a kind":                 {[]byte(draft), "pods", ErrNoSuchQuery, `"pods"`},
	} {
		_, err := e.Preview(assistant(), "prod", c.raw, c.query)
		if !errors.Is(err, c.want) || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want %v saying %q", name, err, c.want, c.says)
		}
	}
	if len(prom.sent)+len(rec.got) != 0 {
		t.Errorf("sent %q, recorded %+v", prom.sent, rec.got)
	}
}

// The caps hold where the query is sent too, whatever let it through.
func TestAQueryPastACapIsNotSentWhoeverAsks(t *testing.T) {
	e, prom, rec := previewer(matrix)
	for _, q := range []PromQuery{{ID: "q", Query: "up", Range: "8d", Step: "1h"}, {ID: "q", Query: "up", Range: "1h", Step: "5s"},
		{ID: "q", Query: "up", Range: "2d", Step: "1m"}, {ID: "q", Query: strings.Repeat("u", MaxQueryLength+1)}, {ID: "q", Query: " "}} {
		if _, err := e.send(assistant(), "prod", Extra{ID: "x", Version: "1.0.0"}, q, PreviewTool); !errors.Is(err, ErrCap) {
			t.Errorf("%+v: %v, want ErrCap", q, err)
		}
	}
	if len(prom.sent)+len(rec.got) != 0 {
		t.Errorf("sent %q, recorded %+v", prom.sent, rec.got)
	}
}

func TestPrometheusRefusingADraftsQueryIsSaid(t *testing.T) {
	e, _, _ := previewer(`{"status":"error","errorType":"bad_data","error":"parse error: unclosed left parenthesis"}`)
	if _, err := e.Preview(assistant(), "prod", []byte(draft), "now"); !errors.Is(err, ErrPrometheus) ||
		!strings.Contains(err.Error(), "unclosed left parenthesis") {
		t.Errorf("%v", err)
	}
}
