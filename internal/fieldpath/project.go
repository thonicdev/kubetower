package fieldpath

import (
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	"k8s.io/client-go/util/jsonpath"

	"github.com/thonicdev/kubetower/internal/resources"
)

// Render is how a custom column draws the field it reads.
type Render string

const (
	// RenderValue prints the field as written; several values are joined.
	RenderValue Render = "value"
	// RenderCount prints how many entries a list or a map holds, summed over
	// every match: `containers[*].env` is the pod template's whole environment.
	RenderCount Render = "count"
	// RenderPresent says whether the field is set: ✓, or under a list of
	// containers `1/2` where only some have it, or the em dash.
	RenderPresent Render = "present"
	// RenderPerContainer prints one value per element of the list the path
	// goes through, named: `app: Always, envoy: IfNotPresent`.
	RenderPerContainer Render = "per-container"
)

// Renders is every rendering, in the order the picker offers them.
var Renders = []Render{RenderValue, RenderCount, RenderPresent, RenderPerContainer}

// MaxFields bounds the custom columns one list read projects; the API declares
// the same number.
const MaxFields = 16

// MaxWildcards bounds the `*` of one path, `[*]` and `.*` alike, and the
// equality filters `[?(@.f=="v")]`: each fans the read out over every element
// or key below it, and a chain of them costs a second a read on a large list,
// every refresh. The field tree offers no path with more.
const MaxWildcards = 2

// MaxPathLength bounds one path, in bytes.
const MaxPathLength = 256

// KeyPrefix starts a custom column's key, in a list's columns and in the
// column store: `f:<render>:<path>`.
const KeyPrefix = "f:"

// Field is one custom column: a path and how it is drawn.
type Field struct {
	Render Render
	Path   string
	path   *Path
	// list and each are the path cut at its first `[*]`, compiled once: the
	// list it goes through and the path read in each element. Nil for a path
	// through no list.
	list, each *Path
	// whole says the path ends at the element itself (`containers[*]`).
	whole bool
}

// Spec is the field as the list read's `field` parameter carries it:
// `<render>:<path>`.
func (f Field) Spec() string { return string(f.Render) + ":" + f.Path }

// Key is the column's key: `f:<render>:<path>`.
func (f Field) Key() string { return KeyPrefix + f.Spec() }

// ErrField is a field the list read refuses: it does not parse, or it is not
// one this console will read.
var ErrField = errors.New("invalid field")

// Parse reads a `<render>:<path>` spec. The path must compile and start at the
// object's root.
func Parse(spec string) (Field, error) {
	render, path, ok := strings.Cut(spec, ":")
	if !ok {
		return Field{}, fmt.Errorf("%w: %q is not <render>:<path>", ErrField, spec)
	}
	r := Render(strings.TrimSpace(render))
	switch r {
	case RenderValue, RenderCount, RenderPresent, RenderPerContainer:
	default:
		return Field{}, fmt.Errorf("%w: %q is not a rendering; it is value, count, present or per-container", ErrField, render)
	}
	path = Normalise(path)
	if len(path) > MaxPathLength {
		return Field{}, fmt.Errorf("%w: a path is at most %d characters", ErrField, MaxPathLength)
	}
	if !strings.HasPrefix(path, ".") {
		return Field{}, fmt.Errorf("%w: %q does not start at the object, with a dot", ErrField, path)
	}
	// One path, never a template: a brace would close the block this path is
	// compiled into and open another, which no check on the text before it
	// reads.
	if strings.ContainsAny(path, "{}") {
		return Field{}, fmt.Errorf("%w: %q holds a brace; a field is one path", ErrField, path)
	}
	if err := plainPath(path); err != nil {
		return Field{}, fmt.Errorf("%w: %q %s", ErrField, path, err.Error())
	}
	compiled := Compile(path)
	if compiled == nil {
		return Field{}, fmt.Errorf("%w: %q is not a JSONPath", ErrField, path)
	}
	field := Field{Render: r, Path: path, path: compiled}
	if list, each, ok := split(path); ok {
		field.list = Compile(list)
		field.each = Compile(each)
		field.whole = each == ""
	}
	return field, nil
}

// ParseKey reads a column key, `f:<render>:<path>`.
func ParseKey(key string) (Field, error) {
	spec, ok := strings.CutPrefix(key, KeyPrefix)
	if !ok {
		return Field{}, fmt.Errorf("%w: %q is not a custom column", ErrField, key)
	}
	return Parse(spec)
}

// secretRoots is what a field of a Secret may start with. Everything else -
// `.data`, `.stringData`, a wildcard or a recursive descent that could reach
// them - is refused before anything is read.
var secretRoots = map[string]bool{"metadata": true, "type": true, "immutable": true, "kind": true, "apiVersion": true}

// ReadsSecretData says a path could reach a Secret's values. Decided on the
// path alone, so a refusal never depends on what the object holds: on its text
// and on every node of the template it compiles into.
func ReadsSecretData(path string) bool {
	path = Normalise(path)
	if strings.Contains(path, "..") || strings.ContainsAny(path, "{}") {
		return true
	}
	if !onePath(path) || nodesReachData(path) {
		return true
	}
	rest, ok := strings.CutPrefix(path, ".")
	if !ok {
		return true
	}
	end := strings.IndexAny(rest, ".[")
	if end < 0 {
		end = len(rest)
	}
	return !secretRoots[rest[:end]]
}

// plainPath accepts a path in the one grammar a custom column reads, judged on
// the nodes it compiles into rather than on its text: fields (`.name`, a quoted
// key `['name']`, an escaped dot `app\.kubernetes\.io`), one index `[N]`, and at
// most MaxWildcards wildcards (`[*]`, `[:]`, `.*`, and the equality filter
// `[?(@.type=="Ready")]` a CRD's Ready column reads). Everything else - a
// union, a slice or range, any other filter, a recursive descent, an
// identifier, a second block, an action - is refused: each fans a read out by an amount the path's
// length does not bound, and a column is read for every object on every
// refresh. A CRD's printer column is compiled, not parsed, and draws whatever
// its author wrote.
func plainPath(path string) error {
	parsed := template(path)
	if parsed == nil {
		return errors.New("is not a JSONPath")
	}
	if len(parsed.Root.Nodes) != 1 {
		return errors.New("is not one path")
	}
	block, ok := parsed.Root.Nodes[0].(*jsonpath.ListNode)
	if !ok || len(block.Nodes) == 0 {
		return errors.New("is not one path")
	}
	wildcards := 0
	for _, node := range block.Nodes {
		switch typed := node.(type) {
		case *jsonpath.FieldNode:
		case *jsonpath.WildcardNode:
			wildcards++
		case *jsonpath.ArrayNode:
			switch {
			case wholeList(typed.Params):
				wildcards++
			case oneIndex(typed.Params):
			default:
				return errors.New("takes a slice; a field reads one index or every element")
			}
		case *jsonpath.RecursiveNode:
			return errors.New("descends recursively; name each step of the path")
		case *jsonpath.UnionNode:
			return errors.New("is a union; a field is one path")
		case *jsonpath.FilterNode:
			if !equality(typed) {
				return errors.New(`holds a filter other than [?(@.field=="value")]`)
			}
			wildcards++
		default:
			return fmt.Errorf("holds %s, which a field does not read", node.Type())
		}
	}
	if wildcards > MaxWildcards {
		return fmt.Errorf("has more than %d wildcards", MaxWildcards)
	}
	return nil
}

// equality is the one filter a field reads, `[?(@.field.path=="value")]`:
// `==`, fields on the left, one string or number on the right. A filter's
// left side is read in every element, so a wildcard, an index or a second
// filter there would fan out inside the fan-out.
func equality(filter *jsonpath.FilterNode) bool {
	if filter.Operator != "==" || filter.Left == nil || filter.Right == nil {
		return false
	}
	if len(filter.Left.Nodes) == 0 {
		return false
	}
	for _, node := range filter.Left.Nodes {
		if _, ok := node.(*jsonpath.FieldNode); !ok {
			return false
		}
	}
	if len(filter.Right.Nodes) != 1 {
		return false
	}
	switch filter.Right.Nodes[0].(type) {
	case *jsonpath.TextNode, *jsonpath.IntNode, *jsonpath.FloatNode:
		return true
	}
	return false
}

// wholeList is `[*]` or `[:]`: no bound known.
func wholeList(params [3]jsonpath.ParamsEntry) bool {
	return !params[0].Known && !params[1].Known && !params[2].Known
}

// oneIndex is `[N]`: a start, the end derived from it, no step.
func oneIndex(params [3]jsonpath.ParamsEntry) bool {
	return params[0].Known && params[1].Derived && !params[2].Known
}

// template is the parsed form of a path, as Compile parses it.
func template(path string) *jsonpath.Parser {
	parsed, err := jsonpath.Parse("field", "{"+path+"}")
	if err != nil {
		return nil
	}
	return parsed
}

// onePath says a path compiles into exactly one block holding no action
// (`range`, `end`): one path, read once.
func onePath(path string) bool {
	parsed := template(path)
	if parsed == nil || len(parsed.Root.Nodes) != 1 {
		return false
	}
	block, ok := parsed.Root.Nodes[0].(*jsonpath.ListNode)
	if !ok {
		return false
	}
	for _, node := range block.Nodes {
		if node.Type() == jsonpath.NodeIdentifier || node.Type() == jsonpath.NodeText {
			return false
		}
	}
	return true
}

// nodesReachData says some node of the template names `data` or `stringData`,
// descends recursively or takes every field: what could read a Secret's values,
// wherever in the path it sits. Conservative: a label named `data` is refused
// on a Secret too.
func nodesReachData(path string) bool {
	parsed := template(path)
	if parsed == nil {
		return true
	}
	var reaches func(node jsonpath.Node) bool
	reaches = func(node jsonpath.Node) bool {
		switch typed := node.(type) {
		case *jsonpath.ListNode:
			for _, child := range typed.Nodes {
				if reaches(child) {
					return true
				}
			}
		case *jsonpath.FieldNode:
			return typed.Value == "data" || typed.Value == "stringData"
		case *jsonpath.RecursiveNode, *jsonpath.WildcardNode, *jsonpath.IdentifierNode:
			return true
		case *jsonpath.FilterNode:
			return reaches(typed.Left) || reaches(typed.Right)
		case *jsonpath.UnionNode:
			for _, child := range typed.Nodes {
				if reaches(child) {
					return true
				}
			}
		}
		return false
	}
	return reaches(parsed.Root)
}

// Heading is the field's own name: the last named segment of its path.
func Heading(path string) string {
	path = Normalise(path)
	// A filter's own dots are not segments.
	depth, cut := 0, -1
	for i, r := range path {
		switch r {
		case '[', '(':
			depth++
		case ']', ')':
			depth--
		case '.':
			if depth == 0 {
				cut = i
			}
		}
	}
	last := path[cut+1:]
	// A key named in brackets is the heading itself: a label's name.
	if open := strings.LastIndex(last, "['"); open >= 0 && strings.HasSuffix(last, "']") {
		return strings.NewReplacer(`\.`, ".", `\'`, "'").Replace(last[open+2 : len(last)-2])
	}
	if at := strings.IndexByte(last, '['); at >= 0 {
		last = last[:at]
	}
	if last == "" {
		return path
	}
	return last
}

// Cell draws this field for one object.
func (f Field) Cell(object map[string]any, now time.Time) resources.Cell {
	if f.path == nil {
		if parsed, err := Parse(f.Spec()); err == nil {
			f = parsed
		}
	}
	switch f.Render {
	case RenderCount:
		return f.count(object)
	case RenderPresent:
		return f.present(object)
	case RenderPerContainer:
		return f.perContainer(object, now)
	default:
		return f.value(object, now)
	}
}

func (f Field) value(object map[string]any, now time.Time) resources.Cell {
	var values []string
	seen := map[string]bool{}
	for _, value := range f.path.Find(object) {
		text, ok := Format(value, "", now)
		// The same value from two containers is said once.
		if !ok || seen[text] {
			continue
		}
		seen[text] = true
		values = append(values, text)
	}
	if len(values) == 0 {
		return resources.Cell{Text: Missing}
	}
	cell := resources.Cell{Text: resources.Clip(resources.JoinCapped(values, ValueLimit), CellLimit)}
	if len(values) == 1 {
		if n, err := strconv.ParseFloat(values[0], 64); err == nil {
			cell.Value = n
		}
	}
	return cell
}

func (f Field) count(object map[string]any) resources.Cell {
	found := f.path.Find(object)
	if len(found) == 0 {
		return resources.Cell{Text: Missing}
	}
	n := 0
	for _, value := range found {
		switch value.Kind() {
		case reflect.Slice, reflect.Array, reflect.Map:
			n += value.Len()
		default:
			n++
		}
	}
	return resources.Cell{Text: strconv.Itoa(n), Value: float64(n)}
}

// split cuts a path at its first `[*]`: the list it goes through, and the
// path read in each element. ok is false for a path through no list.
func split(path string) (list, each string, ok bool) {
	at := strings.Index(path, "[*]")
	if at < 0 {
		return "", "", false
	}
	list, each = path[:at], path[at+len("[*]"):]
	if each == "" {
		// The element itself: `@` in jsonpath's terms is not supported, so
		// the element is read as the whole.
		return list, "", true
	}
	return list, each, true
}

// elements is the list a path goes through, each element named by its `name`
// field or its index.
func elements(object map[string]any, path *Path) ([]map[string]any, []string, bool) {
	if path == nil {
		return nil, nil, false
	}
	found := path.Find(object)
	if len(found) == 0 {
		return nil, nil, true
	}
	var out []map[string]any
	var names []string
	for _, value := range found {
		if value.Kind() != reflect.Slice && value.Kind() != reflect.Array {
			continue
		}
		for i := range value.Len() {
			element, _ := deref(value.Index(i)).Interface().(map[string]any)
			name, _ := element["name"].(string)
			if name == "" {
				name = strconv.Itoa(i)
			}
			out = append(out, element)
			names = append(names, name)
		}
	}
	return out, names, true
}

func (f Field) present(object map[string]any) resources.Cell {
	if f.list == nil || f.whole {
		if len(f.path.Find(object)) == 0 {
			return resources.Cell{Text: Missing}
		}
		return resources.Cell{Text: "✓", Class: resources.ClassOK, Value: 1}
	}
	items, names, ok := elements(object, f.list)
	if !ok || len(items) == 0 {
		return resources.Cell{Text: Missing}
	}
	inner := f.each
	have := 0
	marks := make([]string, 0, len(items))
	for i, item := range items {
		set := item != nil && len(inner.Find(item)) > 0
		mark := "—"
		if set {
			have++
			mark = "✓"
		}
		marks = append(marks, names[i]+": "+mark)
	}
	switch {
	case have == 0:
		return resources.Cell{Text: Missing}
	case have == len(items):
		return resources.Cell{Text: "✓", Class: resources.ClassOK, Value: 1}
	}
	return resources.Cell{
		Text:  strconv.Itoa(have) + "/" + strconv.Itoa(len(items)),
		Class: resources.ClassWarn,
		Value: float64(have) / float64(len(items)),
		Hint:  strings.Join(marks, "\n"),
	}
}

func (f Field) perContainer(object map[string]any, now time.Time) resources.Cell {
	if f.list == nil {
		return f.value(object, now)
	}
	items, names, ok := elements(object, f.list)
	if !ok || len(items) == 0 {
		return resources.Cell{Text: Missing}
	}
	inner := f.each
	var parts []string
	shown := false
	for i, item := range items {
		text := Missing
		if f.whole {
			if s, ok := Format(reflect.ValueOf(item), "", now); ok {
				text = s
			}
		} else if found, _ := inner.Text(item, "", now); found != Missing {
			text = found
		}
		if text != Missing {
			shown = true
		}
		parts = append(parts, names[i]+": "+text)
	}
	if !shown {
		return resources.Cell{Text: Missing}
	}
	return resources.Cell{Text: resources.Clip(resources.JoinCapped(parts, ValueLimit), CellLimit)}
}
