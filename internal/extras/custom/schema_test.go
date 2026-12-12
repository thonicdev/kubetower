package custom

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/fieldpath"
)

// The schema handed to whoever writes a manifest says what Validate enforces:
// the same fields as the Go types, the same patterns, the same catalogue, the
// same contract range and caps. Parse enforces its shape from the file itself;
// this holds the rest of it to the code.
func TestTheSchemaIsTheContract(t *testing.T) {
	var doc map[string]any
	if err := json.Unmarshal(Schema(), &doc); err != nil {
		t.Fatalf("schema.json does not parse: %v", err)
	}
	get := func(path ...string) map[string]any {
		t.Helper()
		cur := doc
		for _, p := range path {
			next, ok := cur[p].(map[string]any)
			if !ok {
				t.Fatalf("schema.json has no %s", strings.Join(path, "."))
			}
			cur = next
		}
		return cur
	}
	props := func(path ...string) map[string]any { return get(append(path, "properties")...) }

	// Every object: the fields of its Go type, and nothing else allowed.
	objects := []struct {
		path []string
		typ  reflect.Type
	}{
		{nil, reflect.TypeOf(Manifest{})},
		{[]string{"properties", "sources"}, reflect.TypeOf(Sources{})},
		{[]string{"properties", "sources", "properties", "prometheus", "items"}, reflect.TypeOf(PromQuery{})},
		{[]string{"properties", "sources", "properties", "kinds", "items"}, reflect.TypeOf(Kind{})},
		{[]string{"properties", "views", "items"}, reflect.TypeOf(View{})},
	}
	for _, o := range objects {
		object := doc
		if o.path != nil {
			object = get(o.path...)
		}
		if object["additionalProperties"] != false {
			t.Errorf("%s: additionalProperties is %v, want false", o.typ.Name(), object["additionalProperties"])
		}
		var inSchema, inGo []string
		for key := range object["properties"].(map[string]any) {
			inSchema = append(inSchema, key)
		}
		for i := range o.typ.NumField() {
			inGo = append(inGo, strings.Split(o.typ.Field(i).Tag.Get("json"), ",")[0])
		}
		sort.Strings(inSchema)
		sort.Strings(inGo)
		if !reflect.DeepEqual(inSchema, inGo) {
			t.Errorf("%s: the schema has %v, the Go type %v", o.typ.Name(), inSchema, inGo)
		}
	}

	view := props("properties", "views", "items")
	query := props("properties", "sources", "properties", "prometheus", "items")
	kind := props("properties", "sources", "properties", "kinds", "items")
	field := func(object map[string]any, name, key string) any {
		return object[name].(map[string]any)[key]
	}

	patterns := []struct {
		where string
		got   any
		want  string
	}{
		{"id", field(doc["properties"].(map[string]any), "id", "pattern"), idPattern.String()},
		{"version", field(doc["properties"].(map[string]any), "version", "pattern"), versionPattern.String()},
		{"query id", field(query, "id", "pattern"), idPattern.String()},
		{"range", field(query, "range", "pattern"), durationPattern.String()},
		{"step", field(query, "step", "pattern"), durationPattern.String()},
		{"kind id", field(kind, "id", "pattern"), idPattern.String()},
		{"kind version", field(kind, "version", "pattern"), apiVersion.String()},
		{"resource", field(kind, "resource", "pattern"), dnsLabel.String()},
		{"namespace", field(kind, "namespace", "pattern"), dnsLabel.String()},
		{"view id", field(view, "id", "pattern"), idPattern.String()},
	}
	for _, p := range patterns {
		if p.got != p.want {
			t.Errorf("%s: the schema's pattern is %v, the code's %s", p.where, p.got, p.want)
		}
	}

	var widgets []string
	for _, w := range field(view, "widget", "enum").([]any) {
		widgets = append(widgets, w.(string))
	}
	if want := strings.Split(widgetList(), ", "); !reflect.DeepEqual(widgets, want) {
		t.Errorf("the schema's widgets are %v, the catalogue %v", widgets, want)
	}

	numbers := []struct {
		where string
		got   any
		want  int
	}{
		{"contract minimum", field(doc["properties"].(map[string]any), "contract", "minimum"), MinContract},
		{"contract maximum", field(doc["properties"].(map[string]any), "contract", "maximum"), MaxContract},
		{"name maxLength", field(doc["properties"].(map[string]any), "name", "maxLength"), MaxNameLength},
		{"query maxLength", field(query, "query", "maxLength"), MaxQueryLength},
		{"views maxItems", get("properties", "views")["maxItems"], MaxViews},
		{"views minItems", get("properties", "views")["minItems"], 1},
		{"title maxLength", field(view, "title", "maxLength"), MaxNameLength},
		{"columns maxItems", field(view, "columns", "maxItems"), fieldpath.MaxFields},
		{"labelSelector maxLength", field(view, "labelSelector", "maxLength"), MaxSelectorLength},
	}
	for _, n := range numbers {
		if f, ok := n.got.(float64); !ok || int(f) != n.want {
			t.Errorf("%s: the schema says %v, the code %d", n.where, n.got, n.want)
		}
	}
	if Contract < MinContract || Contract > MaxContract {
		t.Errorf("Contract %d is outside the range this build loads", Contract)
	}
}

// Schema hands out a copy: a caller writing into it does not change what
// Parse enforces.
func TestSchemaIsACopy(t *testing.T) {
	s := Schema()
	s[0] = 'x'
	if Schema()[0] != '{' {
		t.Error("writing into Schema()'s result changed the schema")
	}
}
