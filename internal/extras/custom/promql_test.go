package custom

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/statefile"
)

// withQuery is the valid manifest with its instant query's text replaced.
func withQuery(t *testing.T, query string) []byte {
	t.Helper()
	return edit(t, func(m map[string]any) { at(m, "sources", "prometheus", 1)["query"] = query })
}

func queryReasons(err error) []string {
	var out []string
	for _, r := range Reasons(err) {
		if r.Path == "sources.prometheus[1].query" {
			out = append(out, r.Problem)
		}
	}
	return out
}

func TestASelectorOrSubqueryPastTheRangeCapIsRefusedWithItsPath(t *testing.T) {
	for name, query := range map[string]string{
		"a range selector":         "rate(up[8d])",
		"a subquery":               "max_over_time(up[52w:1m])",
		"a subquery with no step":  "max_over_time(up[1y:])",
		"compound units":           "rate(up[1w1ms])",
		"seconds":                  "rate(up[604801])",
		"milliseconds":             "rate(up[604800001ms])",
		"one past, after a string": `rate(up{path=~"[a-z]+"}[8d])`,
		"a duration not read":      "rate(up[5m*2])",
		"a bracket never closed":   "rate(up[5m)",
		"seconds at 2^63 ns":       "rate(up[9223372036.854775807])",
		"a count past int64":       "rate(up[99999999999999999999d])",
		"one of two":               "rate(up[5m]) / rate(up[8d])",
	} {
		_, err := Parse(withQuery(t, query))
		if !errors.Is(err, ErrInvalid) || len(queryReasons(err)) == 0 {
			t.Errorf("%s (%s): %v, want a reason at sources.prometheus[1].query", name, query, err)
		}
	}
}

func TestASelectorOrSubqueryAtTheRangeCapIsAccepted(t *testing.T) {
	for name, query := range map[string]string{
		"a week":                   "rate(up[7d])",
		"a week in weeks":          "rate(up[1w])",
		"a week compounded":        "rate(up[6d23h60m])",
		"a week in seconds":        "rate(up[604800])",
		"a subquery of a week":     "max_over_time(rate(up[5m])[1w:1m])",
		"a subquery with no step":  "max_over_time(up[7d:])",
		"brackets in a string":     `up{path=~"[a-z]{9999d}[8d]"}`,
		"brackets in a raw string": "up{path=~`[8d]`}",
		"an escaped quote":         `up{path=~"\"[8d]"}`,
		"brackets in a comment":    "up # [8d]\n",
		"milliseconds":             "rate(up[1500ms])",
		"no bracket":               "up",
	} {
		if _, err := Parse(withQuery(t, query)); err != nil {
			t.Errorf("%s (%s): %v", name, query, err)
		}
	}
}

// Thomas's call on #609: an installed extra over a cap is invalid, with the
// field that is over it.
func TestAnInstalledExtraWithASelectorPastTheCapIsInvalid(t *testing.T) {
	dir := t.TempDir()
	raw := withQuery(t, "max_over_time(up[52w:1m])")
	s := Open(dir, t.Logf)
	if err := statefile.Write(s.ManifestPath("ingress-latency", "1.0.0"), raw); err != nil {
		t.Fatal(err)
	}
	writeState(t, dir, `{"format":1,"extras":{"ingress-latency":{"version":"1.0.0","sha256":"`+Hash(raw)+`"}}}`)
	e := only(t, Open(dir, t.Logf))
	if e.State != StateInvalid || e.Manifest != nil || len(e.Reasons) == 0 ||
		e.Reasons[0].Path != "sources.prometheus[1].query" || !strings.Contains(e.Reasons[0].Problem, "52w:1m") {
		t.Errorf("Load: %+v", e)
	}
}

// The engine checks again before sending, as it does the window: a manifest
// handed to it is not trusted to have been parsed.
func TestASelectorPastTheCapIsNeverSent(t *testing.T) {
	prom, rec := &fakeProm{body: matrix}, &records{}
	e := &Engine{Prometheus: prom, Records: rec, Now: func() time.Time { return drawNow }}
	extra := Extra{ID: "x", Version: "1.0.0"}
	for _, q := range []PromQuery{
		{ID: "q", Query: "max_over_time(up[52w:1m])"},
		{ID: "q", Query: "rate(up[8d])", Range: "1h", Step: "1m"},
	} {
		widget := WidgetValue
		if q.Range != "" {
			widget = WidgetTimeSeries
		}
		if _, err := e.drawQuery(anna(), "prod", extra, q, Drawn{Widget: widget}); !errors.Is(err, ErrCap) {
			t.Errorf("%s: %v, want ErrCap", q.Query, err)
		}
	}
	if len(prom.sent)+len(rec.got) != 0 {
		t.Errorf("sent %q, recorded %d", prom.sent, len(rec.got))
	}
}
