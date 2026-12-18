package custom

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"k8s.io/apimachinery/pkg/labels"

	"github.com/thonicdev/kubetower/internal/extras"
	"github.com/thonicdev/kubetower/internal/fieldpath"
)

// schema is the manifest's JSON schema, for whoever writes one. Its shape -
// the types, the required fields, and that no other field is allowed - is
// what Parse checks first, from this file, so the schema handed out and the
// one enforced cannot differ. Its patterns and bounds are checked again by
// Validate, in Go, and schema_test.go holds the two equal.
//
//go:embed schema.json
var schema []byte

// Schema is the manifest's JSON schema (draft 2020-12).
func Schema() []byte { return bytes.Clone(schema) }

// Reason is one thing wrong with a manifest: where, and what.
type Reason struct {
	// Path is the field, `views[2].source`; empty for the file as a whole.
	Path    string `json:"path"`
	Problem string `json:"problem"`
}

func (r Reason) String() string {
	if r.Path == "" {
		return r.Problem
	}
	return r.Path + ": " + r.Problem
}

// ErrInvalid is what every refused manifest's error matches.
var ErrInvalid = errors.New("manifest refused")

// InvalidError carries every reason a manifest was refused for, not the first.
type InvalidError struct {
	Reasons []Reason
}

func (e *InvalidError) Error() string {
	parts := make([]string, len(e.Reasons))
	for i, r := range e.Reasons {
		parts[i] = r.String()
	}
	return ErrInvalid.Error() + ": " + strings.Join(parts, "; ")
}

func (e *InvalidError) Is(target error) bool { return target == ErrInvalid }

// Reasons is every reason err gives, when it is a refused manifest.
func Reasons(err error) []Reason {
	var invalid *InvalidError
	if errors.As(err, &invalid) {
		return invalid.Reasons
	}
	return nil
}

// Parse reads and validates manifest.json. A refusal is an *InvalidError
// carrying every reason.
func Parse(raw []byte) (*Manifest, error) {
	if len(raw) > MaxManifestBytes {
		return nil, &InvalidError{Reasons: []Reason{{Problem: fmt.Sprintf(
			"the manifest is %d bytes; at most %d", len(raw), MaxManifestBytes)}}}
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var doc any
	if err := decoder.Decode(&doc); err != nil {
		return nil, &InvalidError{Reasons: []Reason{{Problem: "not JSON: " + err.Error()}}}
	}
	if decoder.More() {
		return nil, &InvalidError{Reasons: []Reason{{Problem: "not one JSON document: something follows it"}}}
	}

	var reasons []Reason
	checkShape(doc, rootShape(), "", &reasons)
	// Shape first: a field of the wrong type decodes as its zero value below,
	// and the value checks would then say a second, misleading thing about
	// it. Every value check whose field already failed its shape is dropped.
	misshapen := make([]string, len(reasons))
	for i, r := range reasons {
		misshapen[i] = r.Path
	}

	var m Manifest
	// Best effort: the shape check has said what does not fit.
	_ = json.Unmarshal(raw, &m)
	for _, r := range Validate(&m) {
		if !under(r.Path, misshapen) {
			reasons = append(reasons, r)
		}
	}
	if len(reasons) > 0 {
		return nil, &InvalidError{Reasons: reasons}
	}
	return &m, nil
}

// under says path is one of roots, or inside one.
func under(path string, roots []string) bool {
	for _, root := range roots {
		if root == "" || path == root || strings.HasPrefix(path, root+".") || strings.HasPrefix(path, root+"[") {
			return true
		}
	}
	return false
}

// The patterns, as the schema writes them (schema_test.go).
var (
	idPattern       = extras.KeyPattern
	versionPattern  = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)
	durationPattern = regexp.MustCompile(`^[1-9][0-9]*(s|m|h|d|w)$`)
	apiVersion      = regexp.MustCompile(`^v[0-9]+((alpha|beta)[0-9]+)?$`)
	dnsLabel        = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)
	dnsSubdomain    = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*$`)
)

// Validate checks a decoded manifest's values: patterns, the contract range,
// the caps, and that every view draws a declared source of the kind its
// widget draws. It returns every reason, in the manifest's order; none is a
// valid manifest.
func Validate(m *Manifest) []Reason {
	var out []Reason
	bad := func(path, format string, args ...any) {
		out = append(out, Reason{Path: path, Problem: fmt.Sprintf(format, args...)})
	}

	if !idPattern.MatchString(m.ID) {
		bad("id", "%q is not an id: 2 to 40 lower-case letters, digits and inner hyphens", m.ID)
	}
	checkText(bad, "name", m.Name)
	if _, ok := parseSemver(m.Version); !ok {
		bad("version", "%q is not a semantic version (1.2.3, 1.2.3-rc.1)", m.Version)
	}
	if m.Contract < MinContract || m.Contract > MaxContract {
		bad("contract", "contract %d is outside what this build loads (%d to %d)", m.Contract, MinContract, MaxContract)
	}

	// Every source, by id, with what it is.
	declared := map[string]SourceKind{}
	declare := func(path, id string, kind SourceKind) {
		if !idPattern.MatchString(id) {
			bad(path+".id", "%q is not an id: 2 to 40 lower-case letters, digits and inner hyphens", id)
			return
		}
		if _, dup := declared[id]; dup {
			bad(path+".id", "%q is declared twice", id)
			return
		}
		declared[id] = kind
	}
	if n := len(m.Sources.Prometheus) + len(m.Sources.Kinds); n > MaxSources {
		bad("sources", "%d sources; at most %d", n, MaxSources)
	}
	for i, q := range m.Sources.Prometheus {
		path := fmt.Sprintf("sources.prometheus[%d]", i)
		kind := SourceInstant
		if q.Range != "" || q.Step != "" {
			kind = SourceRange
		}
		declare(path, q.ID, kind)
		checkQuery(bad, path, q)
	}
	for i, k := range m.Sources.Kinds {
		path := fmt.Sprintf("sources.kinds[%d]", i)
		declare(path, k.ID, SourceObjects)
		checkKind(bad, path, k)
	}

	switch {
	case len(m.Views) == 0:
		bad("views", "a manifest draws at least one view")
	case len(m.Views) > MaxViews:
		bad("views", "%d views; at most %d", len(m.Views), MaxViews)
	}
	views := map[string]bool{}
	for i, v := range m.Views {
		path := fmt.Sprintf("views[%d]", i)
		switch {
		case !idPattern.MatchString(v.ID):
			bad(path+".id", "%q is not an id: 2 to 40 lower-case letters, digits and inner hyphens", v.ID)
		case views[v.ID]:
			bad(path+".id", "%q is used by two views", v.ID)
		}
		views[v.ID] = true
		checkText(bad, path+".title", v.Title)
		checkView(bad, path, v, declared)
	}
	return out
}

func checkText(bad func(string, string, ...any), path, text string) {
	switch {
	case strings.TrimSpace(text) == "":
		bad(path, "is empty")
	case utf8.RuneCountInString(text) > MaxNameLength:
		bad(path, "%d characters; at most %d", utf8.RuneCountInString(text), MaxNameLength)
	case strings.IndexFunc(text, unicode.IsControl) >= 0:
		bad(path, "holds a control character")
	}
}

func checkQuery(bad func(string, string, ...any), path string, q PromQuery) {
	switch {
	case strings.TrimSpace(q.Query) == "":
		bad(path+".query", "is empty")
	case len(q.Query) > MaxQueryLength:
		bad(path+".query", "%d bytes; at most %d", len(q.Query), MaxQueryLength)
	default:
		for _, problem := range checkSelectors(q.Query) {
			bad(path+".query", "%s", problem)
		}
	}
	if q.Range == "" && q.Step == "" {
		return
	}
	if q.Range == "" || q.Step == "" {
		bad(path, "a range query sets both range and step")
		return
	}
	window, okRange := parseDuration(q.Range)
	if !okRange {
		bad(path+".range", "%q is not a duration (30s, 5m, 1h, 7d, 1w)", q.Range)
	}
	step, okStep := parseDuration(q.Step)
	if !okStep {
		bad(path+".step", "%q is not a duration (30s, 5m, 1h, 7d, 1w)", q.Step)
	}
	if !okRange || !okStep {
		return
	}
	if window > MaxRange {
		bad(path+".range", "%s is longer than the %s a query may read", q.Range, promDuration(MaxRange))
	}
	if step < MinStep {
		bad(path+".step", "%s is finer than the %s a query may ask for", q.Step, promDuration(MinStep))
	}
	if step > window {
		bad(path+".step", "%s is longer than the range, %s", q.Step, q.Range)
	} else if points := int64(window/step) + 1; points > MaxPoints {
		bad(path, "%s at %s steps is %d points a series; at most %d", q.Range, q.Step, points, MaxPoints)
	}
}

func checkKind(bad func(string, string, ...any), path string, k Kind) {
	if k.Group != "" && (!dnsSubdomain.MatchString(k.Group) || len(k.Group) > 253) {
		bad(path+".group", "%q is not an API group", k.Group)
	}
	if !apiVersion.MatchString(k.Version) {
		bad(path+".version", "%q is not an API version (v1, v1beta1)", k.Version)
	}
	if !dnsLabel.MatchString(k.Resource) || len(k.Resource) > 63 {
		bad(path+".resource", "%q is not a resource name: the lower-case plural, as in pods", k.Resource)
	}
	if k.Namespace != "" && (!dnsLabel.MatchString(k.Namespace) || len(k.Namespace) > 63) {
		bad(path+".namespace", "%q is not a namespace", k.Namespace)
	}
	// A Secret's values are never drawn: the console reads them through a
	// reveal the person asks for one at a time, never into a list.
	if k.Group == "" && k.Resource == "secrets" {
		bad(path+".resource", "secrets are not read by a custom extra")
	}
}

func checkView(bad func(string, string, ...any), path string, v View, declared map[string]SourceKind) {
	wants, known := v.Widget.Draws()
	if !known {
		bad(path+".widget", "%q is not a widget: %s", v.Widget, widgetList())
	}
	has, ok := declared[v.Source]
	switch {
	case !ok:
		bad(path+".source", "%q is not a source the manifest declares", v.Source)
	case known && has != wants:
		bad(path+".source", "%q is %s; the %s widget draws %s", v.Source, has.article(), v.Widget, wants.article())
	}
	if v.Widget != WidgetObjects {
		if len(v.Columns) > 0 {
			bad(path+".columns", "only an objects view has columns")
		}
		if v.LabelSelector != "" {
			bad(path+".labelSelector", "only an objects view has a label selector")
		}
		return
	}
	if len(v.Columns) > fieldpath.MaxFields {
		bad(path+".columns", "%d columns; at most %d", len(v.Columns), fieldpath.MaxFields)
	}
	for i, spec := range v.Columns {
		if _, err := fieldpath.Parse(spec); err != nil {
			bad(fmt.Sprintf("%s.columns[%d]", path, i), "%v", err)
		}
	}
	if v.LabelSelector != "" {
		if len(v.LabelSelector) > MaxSelectorLength {
			bad(path+".labelSelector", "%d bytes; at most %d", len(v.LabelSelector), MaxSelectorLength)
		} else if _, err := labels.Parse(v.LabelSelector); err != nil {
			bad(path+".labelSelector", "not a label selector: %v", err)
		}
	}
}

func widgetList() string {
	names := make([]string, len(Widgets))
	for i, w := range Widgets {
		names[i] = string(w)
	}
	return strings.Join(names, ", ")
}

// parseDuration reads a Prometheus duration of one unit, `90s` to `1w`.
//
// A count too large for its unit saturates at the longest Duration rather
// than wrapping: 30501w would otherwise multiply round to about three days
// and pass MaxRange, and an update lengthening its window that way would not
// widen (Compare). Saturated, it is refused as longer than the cap, and it
// widens whatever it is compared with.
func parseDuration(text string) (time.Duration, bool) {
	if !durationPattern.MatchString(text) {
		return 0, false
	}
	unit := map[byte]time.Duration{
		's': time.Second, 'm': time.Minute, 'h': time.Hour, 'd': 24 * time.Hour, 'w': 7 * 24 * time.Hour,
	}[text[len(text)-1]]
	// The pattern leaves only digits, so the one error is a count beyond int64.
	n, err := strconv.ParseInt(text[:len(text)-1], 10, 64)
	if err != nil || n > int64(math.MaxInt64/unit) {
		return math.MaxInt64, true
	}
	return time.Duration(n) * unit, true
}

// promDuration writes a cap the way a manifest writes it.
func promDuration(d time.Duration) string {
	for _, u := range []struct {
		d    time.Duration
		name string
	}{{7 * 24 * time.Hour, "w"}, {24 * time.Hour, "d"}, {time.Hour, "h"}, {time.Minute, "m"}} {
		if d%u.d == 0 {
			return fmt.Sprintf("%d%s", d/u.d, u.name)
		}
	}
	return fmt.Sprintf("%ds", d/time.Second)
}

// shape is the part of the JSON schema Parse enforces itself: types,
// required fields, items, and additionalProperties false.
type shape struct {
	Type                 string            `json:"type"`
	Properties           map[string]*shape `json:"properties"`
	Required             []string          `json:"required"`
	AdditionalProperties *bool             `json:"additionalProperties"`
	Items                *shape            `json:"items"`
}

// rootShape is the schema's shape, read once.
var rootShape = sync.OnceValue(func() *shape {
	var root shape
	if err := json.Unmarshal(schema, &root); err != nil {
		// The file is embedded: a broken one is a build that cannot ship,
		// and schema_test.go fails on it first.
		panic(fmt.Sprintf("custom: schema.json does not parse: %v", err))
	}
	return &root
})

func join(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

func checkShape(value any, s *shape, path string, out *[]Reason) {
	bad := func(problem string) { *out = append(*out, Reason{Path: path, Problem: problem}) }
	switch s.Type {
	case "object":
		object, ok := value.(map[string]any)
		if !ok {
			bad("is not an object")
			return
		}
		for _, key := range s.Required {
			if _, ok := object[key]; !ok {
				*out = append(*out, Reason{Path: join(path, key), Problem: "is required"})
			}
		}
		keys := make([]string, 0, len(object))
		for key := range object {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			field, ok := s.Properties[key]
			if !ok {
				if s.AdditionalProperties != nil && !*s.AdditionalProperties {
					*out = append(*out, Reason{Path: join(path, key), Problem: fmt.Sprintf(
						"is not a field of contract %d", MaxContract)})
				}
				continue
			}
			checkShape(object[key], field, join(path, key), out)
		}
	case "array":
		list, ok := value.([]any)
		if !ok {
			bad("is not a list")
			return
		}
		if s.Items == nil {
			return
		}
		for i, item := range list {
			checkShape(item, s.Items, fmt.Sprintf("%s[%d]", path, i), out)
		}
	case "string":
		if _, ok := value.(string); !ok {
			bad("is not a string")
		}
	case "integer":
		n, ok := value.(json.Number)
		if !ok {
			bad("is not a number")
			return
		}
		if _, err := n.Int64(); err != nil {
			bad(fmt.Sprintf("%s is not a whole number", n))
		}
	}
}

// FormatDuration writes d as a manifest writes a duration, in its largest
// whole unit: `1w`, `10s`.
func FormatDuration(d time.Duration) string { return promDuration(d) }
