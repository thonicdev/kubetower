package fieldpath

import (
	"regexp"
	"sort"
	"strings"
)

// The field tree is the union of the paths a sample of objects carries, with
// the type of each and how many of the sampled objects carry it. It holds no
// value: a name and a shape, never what is written there.

// Field types, as the picker labels them.
const (
	TypeString  = "string"
	TypeInteger = "integer"
	TypeNumber  = "number"
	TypeBoolean = "boolean"
	TypeObject  = "object"
	TypeArray   = "array"
	TypeMap     = "map"
)

// The tree's bounds: what a person can read, and what a hostile object (a CRD
// with ten thousand annotation keys) cannot turn into a megabyte answer.
const (
	// SampleSize is how many objects the tree is built from.
	SampleSize = 50
	// maxDepth is how deep the tree goes.
	maxDepth = 12
	// maxNodes caps the whole tree.
	maxNodes = 3000
	// maxKeys caps the keys listed under one map.
	maxKeys = 64
)

// Node is one field of the tree.
type Node struct {
	Name string
	// Path is the JSONPath that reads it, `[*]` through each list.
	Path string
	Type string
	// Seen is how many of the sampled objects carry it.
	Seen     int
	Children []Node
}

// TreeOptions narrows what the tree may show.
type TreeOptions struct {
	// Secret leaves out `data` and `stringData`, whose key names belong to the
	// Secret's contents.
	Secret bool
}

// mapFields are objects whose keys are data rather than a schema: their
// children are listed as keys, and the picker offers Count on them.
var mapFields = map[string]bool{
	"labels": true, "annotations": true, "nodeSelector": true, "matchLabels": true,
	"data": true, "stringData": true, "binaryData": true, "selector": true,
	"limits": true, "requests": true, "capacity": true, "allocatable": true, "hard": true, "used": true,
	"parameters": true, "volumeAttributes": true, "attributes": true,
}

// plainKey is a key a JSONPath can name with a dot.
var plainKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

// childPath names a key under a parent path.
func childPath(parent, key string) string {
	if plainKey.MatchString(key) {
		return parent + "." + key
	}
	// jsonpath's bracket form, its dots escaped (client-go reads a bare dot
	// there as a step): a label key such as `app.kubernetes.io/name` holds dots
	// and a slash.
	return parent + "['" + keyEscaper.Replace(key) + "']"
}

var keyEscaper = strings.NewReplacer(".", `\.`, "'", `\'`)

// skipped are subtrees nobody chooses a column from, and that outweigh the rest
// of the object.
var skipped = map[string]bool{
	".metadata.managedFields": true,
	".metadata.annotations['kubectl\\.kubernetes\\.io/last-applied-configuration']": true,
}

// building is a node while the union is gathered.
type building struct {
	name, path, kind string
	seen             int
	// lastSeen is the index of the last object that counted towards seen, so
	// a field found in three containers of one object counts once.
	lastSeen int
	keys     []string
	children map[string]*building
}

// Tree builds the union of the fields over objects.
func Tree(objects []map[string]any, options TreeOptions) []Node {
	root := &building{children: map[string]*building{}, lastSeen: -1}
	nodes := 0
	for i, object := range objects {
		walk(root, "", object, i, 0, options, &nodes)
	}
	return finish(root)
}

func walk(parent *building, path string, value map[string]any, object, depth int, options TreeOptions, nodes *int) {
	if depth >= maxDepth {
		return
	}
	keys := make([]string, 0, len(value))
	for key := range value {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parentIsMap := parent.kind == TypeMap
	for i, key := range keys {
		if parentIsMap && i >= maxKeys {
			break
		}
		if depth == 0 && options.Secret && (key == "data" || key == "stringData") {
			continue
		}
		child := childPath(path, key)
		if skipped[child] {
			continue
		}
		node, ok := parent.children[key]
		if !ok {
			if *nodes >= maxNodes {
				continue
			}
			*nodes++
			node = &building{name: key, path: child, lastSeen: -1, children: map[string]*building{}}
			parent.children[key] = node
			parent.keys = append(parent.keys, key)
		}
		visit(node, key, value[key], object, depth, options, nodes)
	}
}

func visit(node *building, key string, value any, object, depth int, options TreeOptions, nodes *int) {
	if value == nil {
		return
	}
	if node.lastSeen != object {
		node.lastSeen = object
		node.seen++
	}
	switch typed := value.(type) {
	case map[string]any:
		if node.kind == "" || node.kind == TypeObject || node.kind == TypeMap {
			node.kind = objectKind(key, typed)
		}
		walk(node, node.path, typed, object, depth+1, options, nodes)
	case []any:
		node.kind = TypeArray
		if strings.Count(node.path, "[*]") >= MaxWildcards {
			// Its elements would be read through one wildcard too many
			// (MaxWildcards): the list itself is offered, counted or present.
			return
		}
		for _, element := range typed {
			if fields, ok := element.(map[string]any); ok {
				// The elements' fields gather under the list itself, each read
				// through `[*]`.
				walk(node, node.path+"[*]", fields, object, depth+1, options, nodes)
			}
		}
	case string:
		node.kind = TypeString
	case bool:
		node.kind = TypeBoolean
	case int, int32, int64:
		if node.kind != TypeNumber {
			node.kind = TypeInteger
		}
	case float32, float64:
		node.kind = TypeNumber
	}
}

func objectKind(key string, value map[string]any) string {
	if mapFields[key] {
		return TypeMap
	}
	for k := range value {
		if !plainKey.MatchString(k) {
			return TypeMap
		}
	}
	return TypeObject
}

func finish(b *building) []Node {
	if len(b.keys) == 0 {
		return nil
	}
	out := make([]Node, 0, len(b.keys))
	for _, key := range b.keys {
		child := b.children[key]
		if child.kind == "" {
			// Only ever null: nothing to draw.
			continue
		}
		out = append(out, Node{Name: child.name, Path: child.path, Type: child.kind, Seen: child.seen, Children: finish(child)})
	}
	sort.SliceStable(out, func(i, j int) bool { return order(out[i].Name) < order(out[j].Name) })
	return out
}

// order puts an object's usual top level in the order kubectl prints it, the
// rest alphabetically after.
func order(name string) string {
	switch name {
	case "apiVersion":
		return "0"
	case "kind":
		return "1"
	case "metadata":
		return "2"
	case "spec":
		return "3"
	case "status":
		return "4"
	}
	return "5" + name
}
