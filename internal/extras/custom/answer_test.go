package custom

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

const oneSeries = `"data":{"resultType":"vector","result":[{"metric":{"pod":"a"},"value":[1,"1"]}]}`
const noSeries = `"data":{"resultType":"vector","result":[]}`

// VictoriaMetrics's cluster version writes "isPartial" at the top level,
// beside "status", true or false, and no warnings (vmselect's
// query_response.qtpl and query_range_response.qtpl, cluster branch).
func TestAPartialAnswerIsMarkedPartial(t *testing.T) {
	for name, body := range map[string]string{
		"with series": `{"status":"success","isPartial":true,` + oneSeries + `}`,
		"no series":   `{"status":"success","isPartial":true,` + noSeries + `}`,
	} {
		series, warnings, err := parseAnswer([]byte(body))
		if err != nil || !slices.Contains(warnings, WarningPartial) {
			t.Errorf("%s: warnings %q, %v; want it marked partial", name, warnings, err)
		}
		if want := strings.Contains(body, `"pod"`); (len(series) == 1) != want {
			t.Errorf("%s: %d series", name, len(series))
		}
	}
	if _, warnings, err := parseAnswer([]byte(`{"status":"success","isPartial":false,` + oneSeries + `}`)); err != nil || len(warnings) != 0 {
		t.Errorf("isPartial false: warnings %q, %v; want none", warnings, err)
	}
}

// Through a preview, a partial answer of no series is not "matches nothing":
// it carries the warning, which is what extra_query leaves its total out for.
func TestAPartialPreviewOfNoSeriesCarriesTheWarning(t *testing.T) {
	e, _, _ := previewer(`{"status":"success","isPartial":true,` + noSeries + `}`)
	got, err := e.Preview(assistant(), "prod", []byte(draft), "now")
	if err != nil || got.Total != 0 || !slices.Contains(got.Warnings, WarningPartial) {
		t.Errorf("total %d, warnings %q, %v", got.Total, got.Warnings, err)
	}
}

// More warnings than a preview carries never push the partial one out.
func TestAPreviewFullOfWarningsStillSaysTheAnswerIsPartial(t *testing.T) {
	e, _, _ := previewer(`{"status":"success","isPartial":true,"warnings":["a","b","c","d","e","f"],` + noSeries + `}`)
	got, err := e.Preview(assistant(), "prod", []byte(draft), "now")
	if err != nil || len(got.Warnings) != MaxPreviewWarnings || got.Warnings[0] != WarningPartial || got.Warnings[1] != "a" {
		t.Errorf("warnings %q, %v; want %d, the partial one first", got.Warnings, err, MaxPreviewWarnings)
	}
}

func TestAnUnknownResultTypeIsQuotedShort(t *testing.T) {
	huge := strings.Repeat("x", 8<<20)
	_, _, err := parseAnswer([]byte(`{"status":"success","data":{"resultType":"` + huge + `","result":[]}}`))
	if !errors.Is(err, ErrPrometheus) || len(err.Error()) > 400 {
		t.Errorf("an error of %d bytes, want ErrPrometheus within 400", len(err.Error()))
	}
}

// Warnings of another shape keep the series, and the answer is not free of
// warnings; null is no warnings.
func TestWarningsOfAnotherShapeKeepTheSeries(t *testing.T) {
	for name, warnings := range map[string]string{
		"a string":     `"the store was slow"`,
		"objects":      `[{"text":"the store was slow"}]`,
		"a mixed list": `["one", 2]`,
		"a number":     `7`,
	} {
		series, got, err := parseAnswer([]byte(`{"status":"success","warnings":` + warnings + `,` + oneSeries + `}`))
		if err != nil || len(series) != 1 || !slices.Contains(got, WarningUnreadable) {
			t.Errorf("%s: %d series, warnings %q, %v", name, len(series), got, err)
		}
	}
	for name, warnings := range map[string]string{"null": `null`, "empty": `[]`} {
		if _, got, err := parseAnswer([]byte(`{"status":"success","warnings":` + warnings + `,` + oneSeries + `}`)); err != nil || len(got) != 0 {
			t.Errorf("%s: warnings %q, %v; want none", name, got, err)
		}
	}
	if _, got, _ := parseAnswer([]byte(`{"status":"success","warnings":["slow"],` + oneSeries + `}`)); !slices.Equal(got, []string{"slow"}) {
		t.Errorf("a list of strings: %q", got)
	}
}

// An installed view draws such an answer, and carries the warning.
func TestAViewDrawsAnAnswerWithUnreadableWarnings(t *testing.T) {
	e, prom, _, _ := engine(t, validManifest)
	prom.body = `{"status":"success","warnings":"slow",` + oneSeries + `}`
	d, err := e.Draw(anna(), "prod", "ingress-latency", "by-host")
	if err != nil || len(d.Series) != 1 || !slices.Contains(d.Warnings, WarningUnreadable) {
		t.Errorf("%d series, warnings %q, %v", len(d.Series), d.Warnings, err)
	}
}

// A view carries the answer's warnings as a preview does: the partial one
// first, at most MaxPreviewWarnings, each on one line of MaxPreviewWarning.
func TestAViewCarriesTheWarningsOfItsAnswer(t *testing.T) {
	long := strings.Repeat("x", 2*MaxPreviewWarning)
	for name, data := range map[string]string{"with series": oneSeries, "no series": noSeries} {
		e, prom, _, _ := engine(t, validManifest)
		prom.body = `{"status":"success","isPartial":true,"warnings":["` + long + `","b\nc","d","e","f"],` + data + `}`
		d, err := e.Draw(anna(), "prod", "ingress-latency", "by-host")
		if err != nil || len(d.Warnings) != MaxPreviewWarnings {
			t.Errorf("%s: warnings %q, %v; want %d", name, d.Warnings, err, MaxPreviewWarnings)
			continue
		}
		if d.Warnings[0] != WarningPartial || len([]rune(d.Warnings[1])) > MaxPreviewWarning || strings.Contains(d.Warnings[2], "c") {
			t.Errorf("%s: warnings %q, not bounded", name, d.Warnings)
		}
	}
	e, prom, _, _ := engine(t, validManifest)
	prom.body = `{"status":"success",` + oneSeries + `}`
	if d, err := e.Draw(anna(), "prod", "ingress-latency", "by-host"); err != nil || d.Warnings != nil {
		t.Errorf("a whole answer: warnings %q, %v", d.Warnings, err)
	}
}
