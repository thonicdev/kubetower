package resources

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/apiraw"
)

// countBound is the most objects one count reads of one list: one page.
const countBound = 500

// Scope is the namespaces a page is about.
type Scope struct {
	// Chosen is what the person asked for; empty is every namespace.
	Chosen []string
	// All is the cluster's namespaces, for a person who may not list a kind
	// across them. Nil, or nothing answered, is not known.
	All func() []string
}

// names is every namespace the page is about, by name.
func (s Scope) names() []string {
	if len(s.Chosen) > 0 || s.All == nil {
		return s.Chosen
	}
	return s.All()
}

// Listable is the namespaces of scope the person may list q's kind in, once a
// list of every namespace was denied. None at all is the refusal itself, and
// one that cannot be told from none is an error too: neither is an empty list.
func Listable(ctx context.Context, r Reader, q Question, scope Scope) (allowed []string, complete bool, err error) {
	allowed, complete, err = r.Gate.ListableIn(ctx, r.Cluster, q.Attrs, scope.names())
	var refused *access.Refused
	if errors.As(err, &refused) && len(scope.Chosen) > 0 {
		here := *refused
		here.Chosen = true
		err = &here
	}
	if err == nil && len(allowed) == 0 {
		err = errors.New("the namespaces you may list it in are not known; choose one")
	}
	return allowed, complete, err
}

// CountObjects counts the objects of q's kind the person behind ctx may list in
// scope. Metadata only, so neither a Secret's values nor any object's content is
// read; more is set where there are others past what was counted.
//
// Each list is bounded at countBound, so it is asked in the namespaces the
// answer is about: a page of the whole cluster, narrowed afterwards, may hold
// none of theirs.
func CountObjects(ctx context.Context, r Reader, q Question, scope Scope) (total int, more bool, seen access.Visible, err error) {
	if !q.Namespaced {
		return countIn(ctx, r, q, "")
	}
	if len(scope.Chosen) == 1 {
		return countIn(ctx, r, q, scope.Chosen[0])
	}
	names, complete := scope.Chosen, true
	wide := q.Attrs
	wide.Namespace = ""
	switch err := r.Gate.Check(ctx, r.Cluster, wide); {
	case err == nil && len(names) == 0:
		return countIn(ctx, r, q, "")
	case err != nil:
		seen = access.Visible{Asked: wide}
		var refused *access.Refused
		if !errors.As(err, &refused) || refused.Answer.Decision != access.Denied {
			return 0, false, seen, err
		}
		if names, complete, err = Listable(ctx, r, q, scope); err != nil {
			return 0, false, seen, err
		}
		seen.Narrowed, seen.Unreviewed = true, !complete
	}
	if len(names) > access.NarrowedReads {
		names, more = names[:access.NarrowedReads], true
	}
	for _, namespace := range names {
		n, past, _, err := countIn(ctx, r, q, namespace)
		if err != nil {
			return 0, false, seen, err
		}
		total, more = total+n, more || past
	}
	if total == 0 && more {
		return 0, false, seen, fmt.Errorf("the first %d namespaces hold none and the others were not read; choose fewer", len(names))
	}
	return total, more, seen, nil
}

// countIn is one bounded list, in one namespace or across all of them, for a
// person who may make it whole.
func countIn(ctx context.Context, r Reader, q Question, namespace string) (total int, more bool, seen access.Visible, err error) {
	attrs := q.Attrs
	attrs.Namespace = namespace
	items, seen, err := access.List(ctx, r.Gate, r.Cluster, attrs, nil, func(ctx context.Context) ([]metav1.PartialObjectMetadata, error) {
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
	return len(items), more, seen, nil
}
