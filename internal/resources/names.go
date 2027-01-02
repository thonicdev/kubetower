package resources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/scheme"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/apiraw"
)

// NamesRead is the most objects of one kind Names reads: twenty pages, what a
// list read to be narrowed stops at too (access.NarrowedRows).
const NamesRead = 10000

// ErrTooManyNames is a kind Names stopped reading at NamesRead.
var ErrTooManyNames = errors.New("this cluster holds more than 10000 of them, more than one search reads")

// Named is one object's namespace and name.
type Named struct{ Namespace, Name string }

// Names is where a kind's objects are and what they are called, for the
// person behind ctx: reviewed and narrowed as any list is (access.List), and
// read as metadata only, so no body leaves the API server.
//
// An answer that is not metadata is refused, not decoded.
func Names(ctx context.Context, r Reader, q Question) ([]Named, access.Visible, error) {
	return namesFrom(ctx, r, q, func(ctx context.Context) ([]Named, error) { return readNames(ctx, r, q, nil, nil) })
}

// namesFrom reviews and narrows what read answers.
func namesFrom(ctx context.Context, r Reader, q Question, read func(context.Context) ([]Named, error)) ([]Named, access.Visible, error) {
	var where func(*Named) string
	if q.Namespaced {
		where = func(n *Named) string { return n.Namespace }
	}
	return access.List(ctx, r.Gate, r.Cluster, q.Attrs, where, read)
}

// readNames is the read itself, page by page: each after turn, and counted by
// came, where there is one.
func readNames(ctx context.Context, r Reader, q Question, turn func(context.Context) error, came func(int) error) ([]Named, error) {
	read := 0
	return Paged(ctx, r.options(), func(ctx context.Context, opts metav1.ListOptions) (*metav1.PartialObjectMetadataList, error) {
		if read >= NamesRead {
			return nil, ErrTooManyNames
		}
		if turn != nil {
			if err := turn(ctx); err != nil {
				return nil, err
			}
		}
		raw, err := apiraw.Do(ctx, r.Clients.CoreV1().RESTClient().Get().
			AbsPath(objectsPath(q, q.Attrs.Namespace)...).
			VersionedParams(&opts, scheme.ParameterCodec).
			SetHeader("Accept", MetadataOnly))
		if err != nil {
			return nil, err
		}
		var page metav1.PartialObjectMetadataList
		if err := json.Unmarshal(raw, &page); err != nil {
			return nil, fmt.Errorf("the metadata-only list of %s did not parse: %w", q.Attrs.Resource, err)
		}
		if page.Kind != "PartialObjectMetadataList" {
			return nil, fmt.Errorf("the API server answered a metadata-only list of %s with %q, not their metadata",
				q.Attrs.Resource, page.Kind)
		}
		read += len(page.Items)
		if came != nil {
			if err := came(len(page.Items)); err != nil {
				return nil, err
			}
		}
		return &page, nil
	}, func(l *metav1.PartialObjectMetadataList) []Named {
		out := make([]Named, len(l.Items))
		for i := range l.Items {
			out[i] = Named{Namespace: l.Items[i].Namespace, Name: l.Items[i].Name}
		}
		return out
	})
}
