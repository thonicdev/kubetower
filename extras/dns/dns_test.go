package dns

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/thonicdev/kubetower/extension"
)

// fakeHost is extension.Host with DNSWindow made real; any other door panics
// on the nil embedded interface, which fails the test that reached it.
type fakeHost struct {
	extension.Host
	answer extension.DNS
	err    error
	calls  atomic.Int64
	spans  []extension.DNSSpan
	// corefile is the text of the coredns ConfigMap; listErr is what reading it
	// answers instead.
	corefile string
	listErr  error
	listed   []extension.ListQuery
}

func (h *fakeHost) List(_ *http.Request, _ string, q extension.ListQuery) (extension.Page, error) {
	h.listed = append(h.listed, q)
	if h.listErr != nil {
		return extension.Page{}, h.listErr
	}
	if h.corefile == "" {
		return extension.Page{Complete: true}, nil
	}
	cm := unstructured.Unstructured{Object: map[string]any{"apiVersion": "v1", "kind": "ConfigMap",
		"metadata": map[string]any{"name": "coredns", "namespace": q.Namespace},
		"data":     map[string]any{"Corefile": h.corefile}}}
	return extension.Page{Items: []unstructured.Unstructured{cm}, Complete: true}, nil
}

func (h *fakeHost) DNSWindow(_ *http.Request, _ string, span extension.DNSSpan) (extension.DNS, error) {
	h.calls.Add(1)
	h.spans = append(h.spans, span)
	return h.answer, h.err
}

func (h *fakeHost) VolumeFill(*http.Request, string, []extension.ClaimRef) (extension.VolumeFill, error) {
	return extension.VolumeFill{State: extension.WindowNoPrometheus}, nil
}

func get(t *testing.T, h extension.Host, query string) (*httptest.ResponseRecorder, View) {
	t.Helper()
	mux := http.NewServeMux()
	for _, route := range New().Routes(h) {
		mux.Handle(route.Method+" /x/{cluster}/dns"+route.Pattern, route.Handler)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x/c1/dns/stats"+query, nil))
	var v View
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Fatalf("answer is not JSON: %v", err)
		}
	}
	return rec, v
}

func read() extension.DNS {
	return extension.DNS{State: extension.WindowRead, Namespace: "kube-system", Version: "1.11.1", ReadAt: time.Unix(100, 0),
		Now: extension.DNSFigures{QPS: 120, NXDomain: 0.1, ServFail: 0.44, P50: 0.002, P99: 0.25, CacheHit: 0.8,
			HasShares: true, HasLatency: true, HasCache: true},
		Series: extension.DNSSeries{Step: 15, QPS: []extension.Sample{{T: 1, V: 2}, {T: 2, V: math.NaN()}},
			ByRcode: map[string][]extension.Sample{"SERVFAIL": {{T: 1, V: 1}}}},
		Pods: []extension.DNSPod{
			{Pod: "coredns-b", Scraped: false},
			{Pod: "coredns-a", Node: "n1", Scraped: true, Figures: extension.DNSFigures{QPS: 60}},
		},
		Upstreams: []extension.DNSUpstream{
			{To: "8.8.8.8:53", QPS: 5, P99: 0.1, HasLatency: true, Answers: true},
			{To: "10.0.0.1:53", HealthFailPS: 3},
		}}
}

func TestStatsAnswersFiguresAbsentAsNull(t *testing.T) {
	h := &fakeHost{answer: read()}
	rec, v := get(t, h, "?span=6h")
	if rec.Code != 200 || v.State != "read" || v.Span != "6h" {
		t.Fatalf("got %d %+v", rec.Code, v)
	}
	if h.spans[0] != extension.DNSSpan6h {
		t.Fatalf("span = %v", h.spans)
	}
	if v.Now == nil || v.Now.ServFail == nil || *v.Now.ServFail != 0.44 {
		t.Fatalf("now = %+v", v.Now)
	}
	if len(v.Series.QPS) != 1 {
		t.Fatalf("a NaN point must be left out: %v", v.Series.QPS)
	}
	if v.Pods[0].Pod != "coredns-a" || v.Pods[0].Figures == nil || v.Pods[1].Figures != nil {
		t.Fatalf("pods = %+v (sorted; an unscraped pod has no figures)", v.Pods)
	}
	if v.Pods[0].Figures.P99 != nil || v.Pods[0].Figures.NXDomain != nil {
		t.Fatalf("a figure the window did not hold must be null, not 0: %+v", v.Pods[0].Figures)
	}
	if u := v.Upstreams[0]; u.To != "10.0.0.1:53" || u.Answers || u.P99 != nil || u.HealthPS != 3 {
		t.Fatalf("a dead upstream = %+v", u)
	}
}

func TestStatsAnswersZonesWithAbsentFiguresAsNull(t *testing.T) {
	answer := read()
	answer.Zones = []extension.DNSZone{
		{Zone: "cluster.local.", QPS: 80, ServFail: 0.05, P99: 0.003, HasShares: true, HasLatency: true},
		{Zone: ".", QPS: math.NaN(), P99: math.NaN(), HasLatency: true},
	}
	answer.ZonesLeftOut = 3
	rec, v := get(t, &fakeHost{answer: answer}, "")
	if len(v.Zones) != 2 || v.ZonesLeftOut != 3 {
		t.Fatalf("zones = %+v, left out %d", v.Zones, v.ZonesLeftOut)
	}
	if z := v.Zones[0]; z.Zone != "cluster.local." || z.QPS != 80 || z.ServFail == nil || *z.ServFail != 0.05 || z.P99 == nil || *z.P99 != 0.003 {
		t.Errorf("cluster.local. = %+v", z)
	}
	// No shares and a NaN p99 are null, a NaN rate is 0: never a NaN in the JSON.
	if z := v.Zones[1]; z.QPS != 0 || z.ServFail != nil || z.P99 != nil {
		t.Errorf(". = %+v", z)
	}
	for _, field := range []string{`"zones":[{"zone":"cluster.local.","qps":80,"servfail":0.05,"p99":0.003}`, `"zonesLeftOut":3`} {
		if !strings.Contains(rec.Body.String(), field) {
			t.Errorf("the answer lacks %s: %s", field, rec.Body)
		}
	}
}

func TestStatsSaysTheZonesFailed(t *testing.T) {
	answer := read()
	answer.ZonesFailed = "query timed out"
	rec, v := get(t, &fakeHost{answer: answer}, "")
	if v.ZonesFailed != "query timed out" || len(v.Zones) != 0 || !strings.Contains(rec.Body.String(), `"zonesFailed":"query timed out"`) {
		t.Fatalf("failed %q, zones %+v: %s", v.ZonesFailed, v.Zones, rec.Body)
	}
	if _, ok := get(t, &fakeHost{answer: read()}, ""); ok.ZonesFailed != "" {
		t.Errorf("no failure: %q", ok.ZonesFailed)
	}
}

// A door that sent more than the cap is cut to it here, and what was cut is
// counted with what the door left out.
func TestStatsDrawsAtMostFiftyZones(t *testing.T) {
	answer := read()
	for i := range 60 {
		answer.Zones = append(answer.Zones, extension.DNSZone{Zone: fmt.Sprintf("z%02d.", i), QPS: float64(60 - i)})
	}
	answer.ZonesLeftOut = 5
	_, v := get(t, &fakeHost{answer: answer}, "")
	if len(v.Zones) != extension.DNSMaxZones || v.ZonesLeftOut != 15 || v.Zones[49].Zone != "z49." {
		t.Fatalf("%d zones, %d left out, last %+v", len(v.Zones), v.ZonesLeftOut, v.Zones[len(v.Zones)-1])
	}
	_, none := get(t, &fakeHost{answer: read()}, "")
	if none.Zones == nil || len(none.Zones) != 0 || none.ZonesLeftOut != 0 {
		t.Errorf("no zones: %+v, %d", none.Zones, none.ZonesLeftOut)
	}
}

func TestStatsStatesCarryNoFigures(t *testing.T) {
	for _, state := range []extension.WindowState{extension.WindowNoPrometheus, extension.WindowUnreadable, extension.WindowEmpty} {
		h := &fakeHost{answer: extension.DNS{State: state, Detail: "why", Namespace: "kube-system",
			Pods: []extension.DNSPod{{Pod: "coredns-b", Node: "n2"}, {Pod: "coredns-a", Node: "n1"}}}}
		_, v := get(t, h, "")
		if v.State != string(state) || v.Detail != "why" || v.Now != nil || v.Series != nil {
			t.Errorf("%s: %+v", state, v)
		}
		// The pods found are named, sorted, without figures: a list says why.
		if len(v.Pods) != 2 || v.Pods[0].Pod != "coredns-a" || v.Pods[1].Pod != "coredns-b" ||
			v.Pods[0].Figures != nil || v.Pods[1].Figures != nil {
			t.Errorf("%s: pods = %+v", state, v.Pods)
		}
		if h.spans[0] != DefaultSpan {
			t.Errorf("default span = %v", h.spans)
		}
	}
}

func TestStatsRefusals(t *testing.T) {
	h := &fakeHost{}
	if rec, _ := get(t, h, "?span=2h"); rec.Code != 400 || h.calls.Load() != 0 {
		t.Fatalf("a span that is not one: %d, reads %d", rec.Code, h.calls.Load())
	}
	cases := map[string]struct {
		err  error
		code int
	}{
		"denied":       {fmt.Errorf("x: %w", extension.ErrDenied), 403},
		"unreviewable": {fmt.Errorf("x: %w", extension.ErrUnreviewable), 503},
		"unknown":      {fmt.Errorf("x: %w", extension.ErrUnknownCluster), 404},
		"failed":       {errors.New("boom"), 502},
	}
	for name, c := range cases {
		if rec, _ := get(t, &fakeHost{err: c.err}, ""); rec.Code != c.code {
			t.Errorf("%s: %d, want %d: %s", name, rec.Code, c.code, rec.Body)
		}
	}
}

func TestSuggest(t *testing.T) {
	d := New()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if s, err := d.Suggest(r, &fakeHost{answer: read()}, "c1"); err != nil || !strings.Contains(s, "CoreDNS") {
		t.Fatalf("suggest = %q, %v", s, err)
	}
	for _, state := range []extension.WindowState{extension.WindowNoPrometheus, extension.WindowEmpty, extension.WindowUnreadable} {
		if s, err := d.Suggest(r, &fakeHost{answer: extension.DNS{State: state}}, "c1"); s != "" || err != nil {
			t.Errorf("%s: %q, %v", state, s, err)
		}
	}
	if _, err := d.Suggest(r, &fakeHost{err: extension.ErrDenied}, "c1"); err == nil {
		t.Error("a refusal is an error, not a suggestion")
	}
}

func (h *fakeHost) Tools(*http.Request, string, extension.ToolQuery) (extension.ToolContainer, error) {
	return extension.ToolContainer{}, errors.New("no tool containers here")
}
