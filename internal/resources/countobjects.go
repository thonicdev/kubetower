package resources

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/apiraw"
)

// countBound is the most objects one count reads: one page.
const countBound = 500

// CountObjects counts the objects of q's kind the person behind ctx may list, in
// namespaces or everywhere where there are none. One page of metadata, so neither a
// Secret's values nor any object's content is read; more is set when the
// cluster holds others past that page, and total is then what was counted.
func CountObjects(ctx context.Context, r Reader, q Question, namespaces []string) (total int, more bool, seen access.Visible, err error) {
	attrs, namespace := q.Attrs, ""
	if q.Namespaced && len(namespaces) == 1 {
		namespace = namespaces[0]
	}
	var where func(*metav1.PartialObjectMetadata) string
	if q.Namespaced {
		attrs.Namespace = namespace
		where = func(item *metav1.PartialObjectMetadata) string { return item.Namespace }
	}
	items, seen, err := access.List(ctx, r.Gate, r.Cluster, attrs, where, func(ctx context.Context) ([]metav1.PartialObjectMetadata, error) {
		raw, err := apiraw.Do(ctx, r.Clients.CoreV1().RESTClient().Get().
			AbsPath(objectsPath(q, namespace)...).
			Param("limit", strconv.Itoa(countBound)).
			SetHeader("Accept", MetadataOnly))
		if err != nil {
			return nil, err
		}
		var page metav1.PartialObjectMetadataList
		if err := json.Unmarshal(raw, &page); err != nil {
			return nil, fmt.Errorf("the metadata-only list of %s did not parse: %w", attrs.Resource, err)
		}
		if page.Kind != "PartialObjectMetadataList" {
			return nil, fmt.Errorf("the API server answered a metadata-only list of %s with %q, not their metadata",
				attrs.Resource, page.Kind)
		}
		more = page.Continue != ""
		return page.Items, nil
	})
	if err != nil {
		return 0, false, seen, err
	}
	for i := range items {
		if !q.Namespaced || len(namespaces) < 2 || slices.Contains(namespaces, items[i].Namespace) {
			total++
		}
	}
	return total, more, seen, nil
}
