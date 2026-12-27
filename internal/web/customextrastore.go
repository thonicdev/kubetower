package web

import (
	"context"
	"errors"
	"fmt"
	"sort"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/extras"
	"github.com/thonicdev/kubetower/internal/extras/custom"
	"github.com/thonicdev/kubetower/internal/extras/custom/customapi"
	"github.com/thonicdev/kubetower/internal/statefile"
)

// The custom extras, on the desktop (internal/extras/custom): the store the
// Settings page reviews, installs and removes them in, the engine that draws
// their views, and their entries in the menu. Under the server profile there
// is no store (internal/launch), so none of it exists: no route, no entry.

// customStoreAPI is the API's custom extras, or nil where there is no store.
// Nil as an interface, never a non-nil interface holding nothing: the router
// registers the routes on a non-nil value.
func (s *Server) customStoreAPI() api.CustomExtraStore {
	if s.customStore == nil || s.inCluster {
		return nil
	}
	return apiCustomStore{s}
}

// customExtraPageURL is where a custom extra's page lives:
// `/c/{cluster}/x/custom/{id}`. Under `x`, the extras' segment, in a
// namespace of its own: a custom extra's id may be a shipped extra's key.
func customExtraPageURL(cluster, id string) string {
	return extraPageURL(cluster, extras.CustomSegment) + "/" + id
}

// customExtraLinks are the menu's entries for the active custom extras, by
// name, under the Extra heading beside the shipped ones. A disabled extra, a
// proposal and a file that is not the one pinned have none.
func (s *Server) customExtraLinks(cluster, current string) []navLink {
	if s.customStore == nil || s.inCluster {
		return nil
	}
	var out []navLink
	for _, e := range s.customStore.Load() {
		if e.State != custom.StateActive || e.Manifest == nil {
			continue
		}
		out = append(out, navLink{
			Label:   e.Manifest.Name,
			Href:    customExtraPageURL(cluster, e.ID),
			Current: current == extras.CustomSegment+"/"+e.ID,
		})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}

// customEngine draws through the console's own paths: Prometheus through
// the tunnel it digs as itself (metrics), lists with the person's
// rights through the gate, each read recorded by the gate's audit log.
func (s *Server) customEngine() *custom.Engine {
	e := &custom.Engine{Store: s.customStore, Objects: customObjects{s}, Recent: s.customRecent}
	// Never a nil held in an interface: the engine refuses a missing one.
	if s.series != nil {
		e.Prometheus = s.series
	}
	if s.gate != nil {
		e.Records = s.gate
	}
	return e
}

// customObjects lists a custom extra's kind with the person's rights.
type customObjects struct{ s *Server }

// Review is the person's review of the list listCustomObjects reads: the
// gate's answer, held for the list that follows. A desktop console that lets
// an unreviewable self review through answers allowed, as the list does.
func (o customObjects) Review(ctx context.Context, cluster string, k custom.Kind) string {
	client, err := o.s.clusters.Client(cluster)
	if err != nil {
		return string(access.Unreviewable)
	}
	return reviewCustomList(ctx, o.s.gate, client.Context, k)
}

func reviewCustomList(ctx context.Context, gate *access.Gate, kubeContext string, k custom.Kind) string {
	answer := gate.Review(ctx, kubeContext, customQuestion(k))
	switch {
	case gate.LetsThrough(answer):
		return string(access.Allowed)
	case answer.Decision == access.Denied && k.Namespace == "":
		// access.List reads it all the same and keeps the namespaces the
		// person may list, none for a kind without one: listCustomObjects
		// always names the namespace.
		return custom.DecisionNarrowed
	}
	return string(answer.Decision)
}

func (o customObjects) List(ctx context.Context, cluster string, k custom.Kind, selector string, limit int) ([]map[string]any, bool, error) {
	client, err := o.s.clusters.Client(cluster)
	if err != nil {
		return nil, false, err
	}
	return listCustomObjects(ctx, o.s.gate, client, k, selector, limit)
}

// listCustomObjects is one list of a declared kind, reviewed for the person
// (access.List: narrowed to the namespaces they may list where every
// namespace is asked), at most limit objects.
func listCustomObjects(ctx context.Context, gate *access.Gate, client *cluster.Client, k custom.Kind, selector string,
	limit int) ([]map[string]any, bool, error) {
	gvr := schema.GroupVersionResource{Group: k.Group, Version: k.Version, Resource: k.Resource}
	question := customQuestion(k)
	// One more than drawn, so a cut list says so.
	opts := metav1.ListOptions{LabelSelector: selector, Limit: int64(limit) + 1}
	more := false
	items, seen, err := access.List(ctx, gate, client.Context, question,
		func(u *unstructured.Unstructured) string { return u.GetNamespace() },
		// The read is written inside the closure handed to the review, where
		// internal/access's read walk sees it.
		func(ctx context.Context) ([]unstructured.Unstructured, error) {
			res := client.Dynamic.Resource(gvr)
			var list *unstructured.UnstructuredList
			var err error
			if k.Namespace != "" {
				list, err = res.Namespace(k.Namespace).List(ctx, opts)
			} else {
				list, err = res.List(ctx, opts)
			}
			if err != nil {
				return nil, err
			}
			more = list.GetContinue() != ""
			return list.Items, nil
		})
	if err != nil {
		return nil, false, err
	}
	out := make([]map[string]any, 0, len(items))
	for i := range items {
		out = append(out, items[i].Object)
	}
	if len(out) > limit {
		out, more = out[:limit], true
	}
	return out, more || seen.Filtered(), nil
}

// customQuestion is the review a list of k is asked under.
func customQuestion(k custom.Kind) access.Attributes {
	return access.Attributes{Verb: "list", Group: k.Group, Version: k.Version, Resource: k.Resource, Namespace: k.Namespace}
}

// apiCustomStore is api.CustomExtraStore over the store.
type apiCustomStore struct{ s *Server }

func (c apiCustomStore) List() (api.CustomExtraList, error) {
	// An unreadable state file is the API's 500, never an empty list.
	return customapi.List(c.s.customStore)
}

// Install is the person's act on what they reviewed: the proposal of id at
// version and sha256 (Accept, which also ends it), or else the update held
// for them (Confirm).
func (c apiCustomStore) Install(id, version, sum string) (api.CustomExtra, error) {
	var e custom.Extra
	var err error
	if c.proposed(id, version) {
		e, err = c.s.customStore.Accept(id, version, sum)
	} else {
		e, err = c.s.customStore.Confirm(id, version, sum)
	}
	if err != nil {
		return api.CustomExtra{}, customErr(err)
	}
	return customapi.Extra(e, nil), nil
}

func (c apiCustomStore) SetEnabled(id string, on bool) (api.CustomExtra, error) {
	e, err := c.s.customStore.Enable(id, on)
	if err != nil {
		return api.CustomExtra{}, customErr(err)
	}
	return customapi.Extra(e, nil), nil
}

// proposed says whether a proposal of id at version waits for review.
func (c apiCustomStore) proposed(id, version string) bool {
	for _, e := range c.s.customStore.Load() {
		if e.ID == id && e.Version == version && e.State == custom.StateReview {
			return true
		}
	}
	return false
}

// Remove discards the proposal of id at version, or uninstalls id when
// version is the installed one.
func (c apiCustomStore) Remove(id, version string) error {
	if c.proposed(id, version) {
		return customErr(c.s.customStore.Discard(id, version))
	}
	for _, e := range c.s.customStore.Load() {
		if e.ID == id && e.Version == version && e.State != custom.StateReview {
			return customErr(c.s.customStore.Remove(id))
		}
	}
	return fmt.Errorf("%w: no custom extra %s %s", api.ErrNotFound, id, version)
}

func (c apiCustomStore) Draw(ctx context.Context, cluster, id, view string) (api.CustomView, *api.Failure) {
	d, err := c.s.customEngine().Draw(ctx, cluster, id, view)
	if err != nil {
		return api.CustomView{}, customReadFailure(err, cluster)
	}
	return customViewOf(d), nil
}

func (c apiCustomStore) Preview(ctx context.Context, cluster string, raw []byte, query string) (api.CustomPreview, *api.Failure) {
	p, err := c.s.customEngine().Preview(ctx, cluster, raw, query)
	if err != nil {
		return api.CustomPreview{}, customReadFailure(err, cluster)
	}
	return customapi.Preview(p), nil
}

// customReadFailure is why the engine's read of cluster was not made or not
// answered, in the API's words.
func customReadFailure(err error, cluster string) *api.Failure {
	switch {
	case errors.Is(err, custom.ErrNoSuchView):
		return api.Absent(err.Error())
	case errors.Is(err, custom.ErrCap), errors.Is(err, custom.ErrInvalid), errors.Is(err, custom.ErrNoSuchQuery):
		return api.InvalidRequest(err.Error())
	case errors.Is(err, custom.ErrPrometheus), errors.Is(err, custom.ErrStateUnreadable):
		return api.Unreadable(err.Error())
	}
	return stateOf(err, api.Scope{Cluster: cluster, Verb: "list"})
}

// customErr is the store's refusal in the API's words.
func customErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, custom.ErrInvalid):
		return fmt.Errorf("%w: %v", api.ErrInvalid, err)
	case errors.Is(err, custom.ErrNotInstalled), errors.Is(err, custom.ErrNothingHeld), errors.Is(err, custom.ErrNoProposal):
		return fmt.Errorf("%w: %v", api.ErrNotFound, err)
	case errors.Is(err, custom.ErrSameVersion), errors.Is(err, custom.ErrNotNewer), errors.Is(err, custom.ErrVersionCase), errors.Is(err, custom.ErrModified),
		errors.Is(err, custom.ErrInstalled), errors.Is(err, custom.ErrTooManyProposals), errors.Is(err, custom.ErrFileProposal),
		errors.Is(err, custom.ErrStateUnreadable):
		return fmt.Errorf("%w: %v", api.ErrConflict, err)
	case errors.Is(err, custom.ErrUnavailable):
		return fmt.Errorf("%w: %v", api.ErrNotInProfile, err)
	case errors.Is(err, statefile.ErrNotSaved):
		return fmt.Errorf("%w: %v", api.ErrNotSaved, err)
	}
	var invalid *custom.InvalidError
	if errors.As(err, &invalid) {
		return fmt.Errorf("%w: %v", api.ErrConflict, err)
	}
	return err
}

func customViewOf(d custom.Drawn) api.CustomView {
	out := api.CustomView{
		ID: d.ID, Title: d.Title, Widget: string(d.Widget), Min: d.Min, Max: d.Max, Start: d.Start, End: d.End,
		Columns: d.Columns, Rows: d.Rows, Cut: d.Cut, Warnings: d.Warnings, Series: make([]api.CustomSeries, 0, len(d.Series)),
	}
	for _, s := range d.Series {
		points := make([]api.CustomPoint, len(s.Points))
		for i, p := range s.Points {
			points[i] = api.CustomPoint{T: p.T, V: p.V, X: p.X, Y: p.Y}
		}
		out.Series = append(out.Series, api.CustomSeries{Labels: s.Labels, Points: points})
	}
	return out
}

// The gate writes a custom extra's read records.
var _ custom.Recorder = (*access.Gate)(nil)
