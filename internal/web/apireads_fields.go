package web

import (
	"context"
	"time"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/customresources"
	"github.com/thonicdev/kubetower/internal/fieldpath"
	"github.com/thonicdev/kubetower/internal/resources"
)

// previewRows is how many objects the picker's preview shows a field of.
const previewRows = 3

// Fields is the field tree a custom column is chosen from (#232): read with the
// same reviewed `list` the page makes, the union of the paths of up to
// fieldpath.SampleSize objects with their types and presence, and never a value.
// A CRD's printer columns come with it. Nothing is written.
func (r apiReads) Fields(ctx context.Context, q api.FieldsQuery) (api.FieldTree, *api.Failure) {
	scope := api.Scope{Cluster: q.Cluster, Resource: q.Kind, Namespace: q.Namespace, Verb: "list"}
	secret := isSecretKind(q.Kind)
	var preview *fieldpath.Field
	if q.Preview != "" && !secret {
		field, err := fieldpath.Parse(q.Preview)
		if err != nil {
			return api.FieldTree{}, api.InvalidRequest(err.Error()).Within(scope)
		}
		preview = &field
	}
	client, fail := r.client(q.Cluster)
	if fail != nil {
		return api.FieldTree{}, fail
	}
	kind, err := r.s.resolveKind(ctx, q.Cluster, q.Kind)
	if err != nil {
		return api.FieldTree{}, stateOf(err, scope)
	}
	if kind.fetch == nil {
		return api.FieldTree{}, api.Fail(api.StateAbsent, api.CodeNoSuchKind, kind.reason).Within(scope)
	}
	namespace := ""
	if selection := parseNamespaces(q.Namespace); len(selection) == 1 {
		namespace = selection[0]
	}

	tree := api.FieldTree{Kind: kind.slug, Fields: []api.FieldNode{}}
	var sample []map[string]any
	if _, builtIn := resources.Lookup(q.Kind); builtIn {
		sample, tree.Of, err = resources.Objects(ctx, r.s.gate, client, q.Kind, namespace, fieldpath.SampleSize)
		if err != nil {
			return api.FieldTree{}, stateOf(err, scope)
		}
	} else {
		definition, items, err := r.s.custom.Objects(ctx, r.s.gate, client, q.Kind, namespace)
		if err != nil {
			return api.FieldTree{}, stateOf(err, scope)
		}
		tree.Of = len(items)
		for i := range items {
			if len(sample) >= fieldpath.SampleSize {
				break
			}
			sample = append(sample, items[i].Object)
		}
		tree.PrinterColumns = offeredPrinterColumns(definition.Columns)
	}
	// As a view may show them, before the tree and the preview read them.
	for i := range sample {
		sample[i] = shown(sample[i], secret)
	}
	tree.Sampled = len(sample)
	tree.Fields = treeOf(fieldpath.Tree(sample, fieldpath.TreeOptions{Secret: secret}))

	if preview != nil {
		now := time.Now()
		for _, object := range sample[:min(previewRows, len(sample))] {
			name, namespace := objectName(object)
			tree.Preview = append(tree.Preview, api.FieldPreview{
				Name: name, Namespace: namespace, Text: preview.Cell(object, now).Text,
			})
		}
	}
	return tree, nil
}

// offeredPrinterColumns is a CRD's printer columns as the picker offers them:
// only those a custom column could read. One with a recursive descent is still
// drawn by the list, by its own path, and never added.
func offeredPrinterColumns(columns []customresources.PrinterColumn) []api.PrinterColumn {
	var out []api.PrinterColumn
	for _, column := range columns {
		if _, err := fieldpath.Parse(string(fieldpath.RenderValue) + ":" + column.JSONPath); err != nil {
			continue
		}
		out = append(out, api.PrinterColumn{
			Name: column.Name, JSONPath: column.JSONPath, Type: column.Type,
			Description: column.Description, Priority: int(column.Priority),
			// A wide column is the one the list leaves out, as kubectl does
			// without `-o wide`; every other one is drawn, Age included.
			Shown: !column.Wide(),
		})
	}
	return out
}

func treeOf(nodes []fieldpath.Node) []api.FieldNode {
	out := make([]api.FieldNode, 0, len(nodes))
	for _, node := range nodes {
		out = append(out, api.FieldNode{
			Name: node.Name, Path: node.Path, Type: node.Type, Seen: node.Seen, Children: treeOf(node.Children),
		})
	}
	return out
}

// objectName is an object's name and namespace, read off its JSON tree.
func objectName(object map[string]any) (string, string) {
	meta, _ := object["metadata"].(map[string]any)
	name, _ := meta["name"].(string)
	namespace, _ := meta["namespace"].(string)
	return name, namespace
}
