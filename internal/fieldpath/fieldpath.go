// Package fieldpath reads a field out of a Kubernetes object by JSONPath and
// prints it as a table cell.
//
// It is the engine a custom resource's printer columns have always used
// (`internal/customresources`), moved here so that any list can project a
// field of its objects into a column of its own (custom columns, #232): one
// compiled expression, `AllowMissingKeys`, and every failure printed as the
// console's em dash rather than as an error.
//
// It reads objects as the JSON tree a dynamic client returns
// (`map[string]any`); a typed object is converted by the caller. It never
// writes, and it knows nothing of clusters.
package fieldpath

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	"k8s.io/client-go/util/jsonpath"

	"github.com/thonicdev/kubetower/internal/resources"
)

// Missing is what an unresolved value prints as: an em dash reads as "this
// object has no such field", where a blank cell reads as a fault.
const Missing = resources.Missing

// CellLimit caps one cell in characters: a field may hold a certificate chain
// or a full error.
const CellLimit = 120

// ValueLimit caps how many results one path contributes before the cell says
// how many it left out.
const ValueLimit = 4

// Path is one compiled JSONPath expression.
type Path struct {
	text string
	path *jsonpath.JSONPath
}

// Compile parses a path in `kubectl -o jsonpath` form, with or without the
// braces. It returns nil for one that does not parse: the API server does not
// validate a CRD's JSONPath at admission, and a person can type anything.
func Compile(text string) *Path {
	normalised := Normalise(text)
	if normalised == "" {
		return nil
	}
	p := jsonpath.New(normalised)
	// Missing keys are normal: unreconciled objects have no status yet, and a
	// probe is set on some containers only.
	p.AllowMissingKeys(true)
	if err := p.Parse("{" + normalised + "}"); err != nil {
		return nil
	}
	return &Path{text: normalised, path: p}
}

// Normalise accepts `.spec.replicas` and `{.spec.replicas}`.
func Normalise(path string) string {
	path = strings.TrimSpace(path)
	if strings.HasPrefix(path, "{") && strings.HasSuffix(path, "}") {
		path = strings.TrimSuffix(strings.TrimPrefix(path, "{"), "}")
	}
	return strings.TrimSpace(path)
}

// String is the normalised expression.
func (p *Path) String() string {
	if p == nil {
		return ""
	}
	return p.text
}

// Find resolves the path against one object, flattened. Nothing found and a
// failed evaluation are both an empty answer: the cell is an em dash either
// way.
func (p *Path) Find(object map[string]any) []reflect.Value {
	if p == nil || object == nil {
		return nil
	}
	results, err := p.path.FindResults(object)
	if err != nil {
		return nil
	}
	var out []reflect.Value
	for _, group := range results {
		for _, value := range group {
			if value = deref(value); value.IsValid() {
				out = append(out, value)
			}
		}
	}
	return out
}

// deref steps through interfaces and pointers; an invalid value is a nil one.
func deref(value reflect.Value) reflect.Value {
	for value.Kind() == reflect.Interface || value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return reflect.Value{}
		}
		value = value.Elem()
	}
	return value
}

// Format renders one resolved value. A scalar is printed; anything else is
// described by its shape, since an object may hold a token or a whole
// kubeconfig and this code cannot judge what is safe to show. columnType is a
// CRD printer column's type: `date` prints as an age, as kubectl does.
func Format(value reflect.Value, columnType string, now time.Time) (string, bool) {
	value = deref(value)
	switch value.Kind() {
	case reflect.Invalid:
		return "", false
	case reflect.String:
		s := value.String()
		if strings.TrimSpace(s) == "" {
			return "", false
		}
		if strings.EqualFold(columnType, "date") {
			return AsAge(s, now), true
		}
		return s, true
	case reflect.Bool:
		return strconv.FormatBool(value.Bool()), true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.FormatInt(value.Int(), 10), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.FormatUint(value.Uint(), 10), true
	case reflect.Float32, reflect.Float64:
		// -1 precision: a JSON 3 arrives as float64 and must print as "3".
		return strconv.FormatFloat(value.Float(), 'f', -1, 64), true
	case reflect.Map, reflect.Struct:
		return "{object}", true
	case reflect.Slice, reflect.Array:
		return fmt.Sprintf("[%d items]", value.Len()), true
	default:
		return "", false
	}
}

// AsAge renders a date as kubectl does: an age, not a date.
func AsAge(value string, now time.Time) string {
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		// Not RFC3339 (a controller wrote what it liked): printed as is.
		return value
	}
	return resources.ShortDuration(now.Sub(t))
}

// Text is every value the path finds in one object, formatted and joined, or
// the em dash. The printer columns' rendering.
func (p *Path) Text(object map[string]any, columnType string, now time.Time) (string, []string) {
	var values []string
	for _, value := range p.Find(object) {
		if text, ok := Format(value, columnType, now); ok {
			values = append(values, text)
		}
	}
	if len(values) == 0 {
		return Missing, nil
	}
	return resources.Clip(resources.JoinCapped(values, ValueLimit), CellLimit), values
}
