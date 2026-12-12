package custom

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// validManifest is an ingress dashboard using every widget of the catalogue.
const validManifest = `{
  "id": "ingress-latency",
  "name": "Ingress latency",
  "version": "1.0.0",
  "contract": 1,
  "sources": {
    "prometheus": [
      {"id": "p99", "query": "histogram_quantile(0.99, sum by (le) (rate(nginx_ingress_controller_request_duration_seconds_bucket[5m])))", "range": "6h", "step": "1m"},
      {"id": "rps", "query": "sum by (host) (rate(nginx_ingress_controller_requests[5m]))"}
    ],
    "kinds": [
      {"id": "ingresses", "group": "networking.k8s.io", "version": "v1", "resource": "ingresses"}
    ]
  },
  "views": [
    {"id": "latency", "title": "p99 latency", "widget": "timeseries", "source": "p99"},
    {"id": "now", "title": "Requests per second", "widget": "value", "source": "rps"},
    {"id": "by-host", "title": "By host", "widget": "table", "source": "rps"},
    {"id": "list", "title": "Ingresses", "widget": "objects", "source": "ingresses",
     "columns": ["value:.spec.ingressClassName"], "labelSelector": "app=web"}
  ]
}`

// edit returns the valid manifest with change applied to its decoded form.
func edit(t *testing.T, change func(m map[string]any)) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(validManifest), &m); err != nil {
		t.Fatal(err)
	}
	change(m)
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func at(m map[string]any, path ...any) map[string]any {
	var cur any = m
	for _, p := range path {
		switch k := p.(type) {
		case string:
			cur = cur.(map[string]any)[k]
		case int:
			cur = cur.([]any)[k]
		}
	}
	return cur.(map[string]any)
}

func TestAValidManifestParses(t *testing.T) {
	m, err := Parse([]byte(validManifest))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if m.ID != "ingress-latency" || m.Version != "1.0.0" || m.Contract != 1 || len(m.Views) != 4 ||
		len(m.Sources.Prometheus) != 2 || len(m.Sources.Kinds) != 1 {
		t.Errorf("Parse read %+v", m)
	}
	if m.Views[3].Columns[0] != "value:.spec.ingressClassName" || m.Views[3].LabelSelector != "app=web" {
		t.Errorf("the objects view read %+v", m.Views[3])
	}
}

// Each invalid shape is refused, and the reason names the field and the
// problem. One case per refusal; mutations.sh removes each refusal in turn and
// expects its case to fail.
func TestEachInvalidShapeIsRefusedWithItsReason(t *testing.T) {
	long := strings.Repeat("x", MaxQueryLength+1)
	cases := []struct {
		name, path, problem string
		raw                 []byte
	}{
		// The schema.
		{"not JSON", "", "not JSON", []byte(`{"id":`)},
		{"two documents", "", "not one JSON document", []byte(validManifest + validManifest)},
		{"too large", "", "bytes; at most", []byte(validManifest + strings.Repeat(" ", MaxManifestBytes))},
		{"a write action at the top", "actions", "is not a field of contract 1", edit(t, func(m map[string]any) {
			m["actions"] = []any{map[string]any{"verb": "delete", "resource": "pods"}}
		})},
		{"a write action on a view", "views[0].action", "is not a field of contract 1", edit(t, func(m map[string]any) {
			at(m, "views", 0)["action"] = "scale"
		})},
		{"an unknown source type", "sources.http", "is not a field of contract 1", edit(t, func(m map[string]any) {
			at(m, "sources")["http"] = []any{}
		})},
		{"an unknown field on a query", "sources.prometheus[0].endpoint", "is not a field", edit(t, func(m map[string]any) {
			at(m, "sources", "prometheus", 0)["endpoint"] = "/api/v1/admin/tsdb/delete_series"
		})},
		{"id missing", "id", "is required", edit(t, func(m map[string]any) { delete(m, "id") })},
		{"views missing", "views", "is required", edit(t, func(m map[string]any) { delete(m, "views") })},
		{"a query without its expression", "sources.prometheus[1].query", "is required", edit(t, func(m map[string]any) {
			delete(at(m, "sources", "prometheus", 1), "query")
		})},
		{"contract as text", "contract", "is not a number", edit(t, func(m map[string]any) { m["contract"] = "1" })},
		{"contract not whole", "contract", "is not a whole number", edit(t, func(m map[string]any) { m["contract"] = 1.5 })},
		{"name not text", "name", "is not a string", edit(t, func(m map[string]any) { m["name"] = 7 })},
		{"views not a list", "views", "is not a list", edit(t, func(m map[string]any) { m["views"] = map[string]any{} })},
		{"sources not an object", "sources", "is not an object", edit(t, func(m map[string]any) { m["sources"] = "all" })},

		// The values.
		{"id", "id", "is not an id", edit(t, func(m map[string]any) { m["id"] = "Ingress_Latency" })},
		{"name empty", "name", "is empty", edit(t, func(m map[string]any) { m["name"] = " " })},
		{"name too long", "name", "at most 80", edit(t, func(m map[string]any) { m["name"] = strings.Repeat("n", 81) })},
		{"name with a control character", "name", "control character", edit(t, func(m map[string]any) { m["name"] = "a\x07b" })},
		{"version", "version", "is not a semantic version", edit(t, func(m map[string]any) { m["version"] = "1.0" })},
		{"version with build metadata", "version", "is not a semantic version", edit(t, func(m map[string]any) { m["version"] = "1.0.0+abc" })},
		{"version leading zero", "version", "is not a semantic version", edit(t, func(m map[string]any) { m["version"] = "1.0.0-rc.01" })},

		// The contract range.
		{"contract above the range", "contract", "contract 2 is outside what this build loads (1 to 1)", edit(t, func(m map[string]any) { m["contract"] = 2 })},
		{"contract below the range", "contract", "contract 0 is outside", edit(t, func(m map[string]any) { m["contract"] = 0 })},

		// The sources.
		{"source id", "sources.prometheus[0].id", "is not an id", edit(t, func(m map[string]any) {
			at(m, "sources", "prometheus", 0)["id"] = "P 99"
		})},
		{"source declared twice", "sources.kinds[0].id", `"rps" is declared twice`, edit(t, func(m map[string]any) {
			at(m, "sources", "kinds", 0)["id"] = "rps"
		})},
		{"query empty", "sources.prometheus[1].query", "is empty", edit(t, func(m map[string]any) {
			at(m, "sources", "prometheus", 1)["query"] = "  "
		})},
		{"query too long", "sources.prometheus[1].query", "at most 2048", edit(t, func(m map[string]any) {
			at(m, "sources", "prometheus", 1)["query"] = long
		})},
		{"range without step", "sources.prometheus[0]", "sets both range and step", edit(t, func(m map[string]any) {
			delete(at(m, "sources", "prometheus", 0), "step")
		})},
		{"range not a duration", "sources.prometheus[0].range", "is not a duration", edit(t, func(m map[string]any) {
			at(m, "sources", "prometheus", 0)["range"] = "6 hours"
		})},
		{"step not a duration", "sources.prometheus[0].step", "is not a duration", edit(t, func(m map[string]any) {
			at(m, "sources", "prometheus", 0)["step"] = "1m30s"
		})},
		{"kind group", "sources.kinds[0].group", "is not an API group", edit(t, func(m map[string]any) {
			at(m, "sources", "kinds", 0)["group"] = "Networking"
		})},
		{"kind version", "sources.kinds[0].version", "is not an API version", edit(t, func(m map[string]any) {
			at(m, "sources", "kinds", 0)["version"] = "1"
		})},
		{"kind resource", "sources.kinds[0].resource", "is not a resource name", edit(t, func(m map[string]any) {
			at(m, "sources", "kinds", 0)["resource"] = "Ingress"
		})},
		{"kind namespace", "sources.kinds[0].namespace", "is not a namespace", edit(t, func(m map[string]any) {
			at(m, "sources", "kinds", 0)["namespace"] = "kube_system"
		})},
		{"secrets", "sources.kinds[0].resource", "secrets are not read", edit(t, func(m map[string]any) {
			k := at(m, "sources", "kinds", 0)
			delete(k, "group")
			k["resource"] = "secrets"
		})},

		// The caps.
		{"range beyond the cap", "sources.prometheus[0].range", "longer than the 1w a query may read", edit(t, func(m map[string]any) {
			q := at(m, "sources", "prometheus", 0)
			q["range"], q["step"] = "8d", "1h"
		})},
		{"step under the cap", "sources.prometheus[0].step", "finer than the 10s", edit(t, func(m map[string]any) {
			q := at(m, "sources", "prometheus", 0)
			q["range"], q["step"] = "1m", "5s"
		})},
		{"too many points", "sources.prometheus[0]", "2881 points a series; at most 1440", edit(t, func(m map[string]any) {
			q := at(m, "sources", "prometheus", 0)
			q["range"], q["step"] = "2d", "1m"
		})},
		{"step longer than the range", "sources.prometheus[0].step", "longer than the range", edit(t, func(m map[string]any) {
			q := at(m, "sources", "prometheus", 0)
			q["range"], q["step"] = "1h", "2h"
		})},
		{"too many sources", "sources", "33 sources; at most 32", edit(t, func(m map[string]any) {
			var qs []any
			for i := range MaxSources + 1 {
				qs = append(qs, map[string]any{"id": fmt.Sprintf("q%d", i), "query": "up"})
			}
			qs[0].(map[string]any)["id"] = "rps"
			at(m, "sources")["prometheus"] = qs
			delete(at(m, "sources"), "kinds")
			m["views"] = []any{map[string]any{"id": "now", "title": "Up", "widget": "value", "source": "rps"}}
		})},
		{"too many views", "views", "25 views; at most 24", edit(t, func(m map[string]any) {
			var vs []any
			for i := range MaxViews + 1 {
				vs = append(vs, map[string]any{"id": fmt.Sprintf("v%d", i), "title": "Up", "widget": "value", "source": "rps"})
			}
			m["views"] = vs
		})},
		{"too many columns", "views[3].columns", "17 columns; at most 16", edit(t, func(m map[string]any) {
			var cs []any
			for range 17 {
				cs = append(cs, "value:.metadata.name")
			}
			at(m, "views", 3)["columns"] = cs
		})},

		// The views.
		{"no view", "views", "at least one view", edit(t, func(m map[string]any) { m["views"] = []any{} })},
		{"view id", "views[0].id", "is not an id", edit(t, func(m map[string]any) { at(m, "views", 0)["id"] = "x" })},
		{"view id twice", "views[1].id", `"latency" is used by two views`, edit(t, func(m map[string]any) {
			at(m, "views", 1)["id"] = "latency"
		})},
		{"view title empty", "views[0].title", "is empty", edit(t, func(m map[string]any) { at(m, "views", 0)["title"] = "" })},
		{"view on an undeclared source", "views[1].source", `"errors" is not a source the manifest declares`, edit(t, func(m map[string]any) {
			at(m, "views", 1)["source"] = "errors"
		})},
		{"widget not in the catalogue", "views[0].widget", `"pie" is not a widget`, edit(t, func(m map[string]any) {
			at(m, "views", 0)["widget"] = "pie"
		})},
		{"time series on an instant query", "views[0].source", "is an instant query; the timeseries widget draws a range query", edit(t, func(m map[string]any) {
			at(m, "views", 0)["source"] = "rps"
		})},
		{"value on a range query", "views[1].source", "is a range query; the value widget draws an instant query", edit(t, func(m map[string]any) {
			at(m, "views", 1)["source"] = "p99"
		})},
		{"objects on a query", "views[3].source", "the objects widget draws a kind", edit(t, func(m map[string]any) {
			at(m, "views", 3)["source"] = "rps"
		})},
		{"table on a kind", "views[2].source", "is a kind; the table widget draws an instant query", edit(t, func(m map[string]any) {
			at(m, "views", 2)["source"] = "ingresses"
		})},
		{"columns on a chart", "views[0].columns", "only an objects view has columns", edit(t, func(m map[string]any) {
			at(m, "views", 0)["columns"] = []any{"value:.metadata.name"}
		})},
		{"selector on a chart", "views[0].labelSelector", "only an objects view has a label selector", edit(t, func(m map[string]any) {
			at(m, "views", 0)["labelSelector"] = "app=web"
		})},
		{"column", "views[3].columns[0]", "invalid field", edit(t, func(m map[string]any) {
			at(m, "views", 3)["columns"] = []any{"bold:.metadata.name"}
		})},
		{"label selector", "views[3].labelSelector", "not a label selector", edit(t, func(m map[string]any) {
			at(m, "views", 3)["labelSelector"] = "app in (web"
		})},
		{"label selector too long", "views[3].labelSelector", "at most 512", edit(t, func(m map[string]any) {
			at(m, "views", 3)["labelSelector"] = "app=" + strings.Repeat("a", MaxSelectorLength)
		})},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m, err := Parse(c.raw)
			if err == nil {
				t.Fatalf("Parse accepted it: %+v", m)
			}
			if !errors.Is(err, ErrInvalid) {
				t.Fatalf("the error %v is not ErrInvalid", err)
			}
			for _, r := range Reasons(err) {
				if r.Path == c.path && strings.Contains(r.Problem, c.problem) {
					return
				}
			}
			t.Errorf("no reason at %q saying %q; the reasons: %v", c.path, c.problem, Reasons(err))
		})
	}
}

// Every reason, not the first: a manifest wrong in four places says four
// things, of the shape and of the values together.
func TestEveryReasonIsReturned(t *testing.T) {
	raw := edit(t, func(m map[string]any) {
		m["contract"] = 3
		m["shell"] = "rm -rf /"
		at(m, "views", 1)["source"] = "nowhere"
		q := at(m, "sources", "prometheus", 0)
		q["range"], q["step"] = "4w", "1m"
	})
	_, err := Parse(raw)
	got := map[string]bool{}
	for _, r := range Reasons(err) {
		got[r.Path] = true
	}
	for _, want := range []string{"contract", "shell", "views[1].source", "sources.prometheus[0].range", "sources.prometheus[0]"} {
		if !got[want] {
			t.Errorf("no reason at %s; the reasons: %v", want, Reasons(err))
		}
	}
}

// A field of the wrong type is said once, as a type: not again as the empty
// value it decodes to.
func TestAMisshapenFieldIsSaidOnce(t *testing.T) {
	_, err := Parse(edit(t, func(m map[string]any) { m["id"] = 42 }))
	var at []Reason
	for _, r := range Reasons(err) {
		if r.Path == "id" {
			at = append(at, r)
		}
	}
	if len(at) != 1 || at[0].Problem != "is not a string" {
		t.Errorf("the reasons at id are %v, want one: is not a string", at)
	}
}

func TestTheErrorNamesEveryReason(t *testing.T) {
	_, err := Parse(edit(t, func(m map[string]any) { m["contract"] = 9; m["id"] = "X" }))
	text := err.Error()
	for _, want := range []string{"manifest refused", "contract: contract 9 is outside", "id: \"X\" is not an id"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q does not say %q", text, want)
		}
	}
}

func TestVersionsOrder(t *testing.T) {
	ordered := []string{"0.9.9", "1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta",
		"1.0.0-beta.2", "1.0.0-beta.11", "1.0.0-rc.1", "1.0.0", "1.0.1", "1.2.0", "1.10.0", "2.0.0"}
	for i := range ordered {
		for j := range ordered {
			if got, want := Newer(ordered[i], ordered[j]), i > j; got != want {
				t.Errorf("Newer(%s, %s) = %v, want %v", ordered[i], ordered[j], got, want)
			}
		}
	}
	if Newer("2.0.0", "1.x") || Newer("1.x", "1.0.0") {
		t.Error("a version that does not parse is ordered")
	}
}

// A count too large for its unit is refused as longer than the cap, never
// wrapped round into a short window: at the cap, just over it, and far over
// it, where n×unit overflows int64 (beyond 106751d, 15250w).
func TestARangeBeyondTheCapIsRefusedInEveryUnit(t *testing.T) {
	cases := []struct {
		rng, step string
		ok        bool
	}{
		{"7d", "10m", true},
		{"1w", "10m", true},
		{"8d", "10m", false},
		{"2w", "10m", false},
		{"106751d", "1h", false},
		{"106752d", "1h", false},
		{"213504d", "1h", false},
		{"15250w", "1h", false},
		{"15251w", "1h", false},
		{"30501w", "10m", false},
		{"99999999999999999999d", "1h", false},
		{"168h", "10m", true},
		{"2562047h", "1h", false},
		{"2562048h", "1h", false},
	}
	for _, c := range cases {
		raw := edit(t, func(m map[string]any) {
			q := at(m, "sources", "prometheus", 0)
			q["range"], q["step"] = c.rng, c.step
		})
		_, err := Parse(raw)
		if c.ok {
			if err != nil {
				t.Errorf("range %s: %v", c.rng, err)
			}
			continue
		}
		found := false
		for _, r := range Reasons(err) {
			if r.Path == "sources.prometheus[0].range" && strings.Contains(r.Problem, "longer than the 1w") {
				found = true
			}
		}
		if !found {
			t.Errorf("range %s: no reason saying it is longer than the cap; the reasons: %v", c.rng, Reasons(err))
		}
	}
}

// A step too large for its unit is longer than any range, not a short step.
func TestAStepThatWouldOverflowIsLongerThanTheRange(t *testing.T) {
	_, err := Parse(edit(t, func(m map[string]any) {
		q := at(m, "sources", "prometheus", 0)
		q["range"], q["step"] = "1h", "213504d"
	}))
	for _, r := range Reasons(err) {
		if r.Path == "sources.prometheus[0].step" && strings.Contains(r.Problem, "longer than the range") {
			return
		}
	}
	t.Errorf("no reason at the step; the reasons: %v", Reasons(err))
}
