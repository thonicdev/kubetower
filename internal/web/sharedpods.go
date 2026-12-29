package web

import (
	"context"
	"errors"
	"net/http"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/json"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/internal/access"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/resources"
	"github.com/thonicdev/kubetower/safego"
)

// RoundHeader marks a request the Extra page makes for the state of an extra.
// Such requests, made one after another for the extras of one cluster, share
// one read of its pods. A request without it reads for itself, as a page and
// its Refresh do.
const RoundHeader = "X-KubeTower-Round"

const (
	// sharedPodsTTL is how long one read of the pods serves, from its start.
	sharedPodsTTL = 45 * time.Second
	// sharedPodsEntries is how many are held: people times clusters.
	sharedPodsEntries = 4
)

// Variables so a test need not reach them with real pods, nor wait.
var (
	// sharedPodsBytes is the most one read holds, about 20,000 ordinary pods:
	// what all of them hold stays under 128 MiB.
	sharedPodsBytes = 32 << 20
	// sharedPodsRows is the most pods one read holds, the console's own bound.
	sharedPodsRows = resources.MaxRows
	// sharedPodsLater runs a function after a while.
	sharedPodsLater = safego.AfterFunc
)

var sharedPodsGVR = schema.GroupVersionResource{Version: "v1", Resource: "pods"}

// sharedPods is a cluster's pods, each cut down to podFields and kept as JSON,
// one after another: unpacked, they weigh many times more.
type sharedPods struct {
	// client is what they were read through. A context whose kubeconfig
	// changed has another one, and is another cluster.
	client *cluster.Client
	json   []byte
	ends   []int
	// tooMany is true past sharedPodsRows or sharedPodsBytes: nothing is held,
	// and each reader reads for itself.
	tooMany bool
}

// fields names what is kept of an object: a nil value keeps the whole field.
type fields map[string]fields

// podFields is what the extras read of a pod for their state. Adding a field to
// what one of them reads means adding it here
// (TestAnExtraAnswersTheSameFromTheSharedPods).
var podFields = func() fields {
	ended := fields{"reason": nil, "startedAt": nil, "finishedAt": nil}
	state := fields{"waiting": {"reason": nil}, "running": nil, "terminated": ended}
	status := fields{"name": nil, "restartCount": nil, "state": state, "lastState": state}
	container := fields{"name": nil, "resources": nil, "ports": nil, "restartPolicy": nil}
	return fields{
		"apiVersion": nil, "kind": nil,
		"metadata": {"name": nil, "namespace": nil, "uid": nil, "labels": nil, "ownerReferences": nil, "deletionTimestamp": nil},
		"spec": {"nodeName": nil, "hostNetwork": nil, "serviceAccountName": nil, "overhead": nil, "resources": nil,
			"containers": container, "initContainers": container,
			"volumes": {"name": nil, "persistentVolumeClaim": nil, "emptyDir": nil, "ephemeral": {"none": nil}}},
		"status": {"phase": nil, "podIP": nil, "qosClass": nil, "startTime": nil,
			"containerStatuses": status, "initContainerStatuses": status},
	}
}()

// keep is v with only the fields f names; a list is cut item by item.
func (f fields) keep(v any) any {
	if f == nil {
		return v
	}
	switch v := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(f))
		for name, under := range f {
			if value, ok := v[name]; ok {
				out[name] = under.keep(value)
			}
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i := range v {
			out[i] = f.keep(v[i])
		}
		return out
	}
	return v
}

// inRound is whether r and q are a read the Extra page shares: every pod of
// the cluster, as objects.
func inRound(r *http.Request, q extension.ListQuery) bool {
	return r.Header.Get(RoundHeader) != "" && q.GVR == sharedPodsGVR && q.Namespace == "" &&
		q.LabelSelector == "" && q.FieldSelector == "" && !q.Columns
}

// listShared answers q from the pods read once for this person and this
// cluster. ok is false where they are not shared: the caller reads as usual.
//
// **The person is reviewed on every call**, held pods or not: access.List asks
// the gate before it calls the read. Only a person who may list every pod is
// served from here, so nothing held was ever narrowed.
func (h host) listShared(r *http.Request, client *cluster.Client, q extension.ListQuery, question access.Attributes) (page extension.Page, ok bool, err error) {
	if h.s.pods == nil {
		return extension.Page{}, false, nil
	}
	var held *sharedPods
	_, _, err = access.List(r.Context(), h.s.gate, client.Context, question, nil, func(ctx context.Context) ([]struct{}, error) {
		read := func() (*sharedPods, error) {
			// Dropped once it has expired, asked for again or not.
			sharedPodsLater("the shared pods, once expired", sharedPodsTTL+time.Second, h.s.pods.Sweep)
			return readSharedPods(ctx, client)
		}
		var err error
		held, err = h.s.pods.Read(r, client.Context, "", read)
		if err == nil && held.client != client {
			h.s.pods.Forget(client.Context)
			held, err = h.s.pods.Read(r, client.Context, "", read)
		}
		return nil, err
	})
	if errors.Is(err, extension.ErrDenied) || errors.Is(err, extension.ErrUnreviewable) {
		return extension.Page{}, false, nil
	}
	if err != nil {
		return extension.Page{}, true, err
	}
	if held.tooMany || held.client != client {
		return extension.Page{}, false, nil
	}
	w := walk{q: q}
	if q.Each == nil {
		page.Items = make([]unstructured.Unstructured, 0, len(held.ends))
		w.q.Each = func(u unstructured.Unstructured) error {
			page.Items = append(page.Items, u)
			return nil
		}
	}
	start := 0
	for _, end := range held.ends {
		if err := r.Context().Err(); err != nil {
			return extension.Page{}, true, err
		}
		one := make([]unstructured.Unstructured, 1)
		if err := json.Unmarshal(held.json[start:end], &one[0].Object); err != nil {
			return extension.Page{}, true, err
		}
		start = end
		if err := w.hand(one); errors.Is(err, errLimitReached) {
			break
		} else if err != nil {
			return extension.Page{}, true, w.eachErr
		}
	}
	page.Complete = !w.more
	if w.more {
		page.Note = limitNote(q.Limit, question)
	}
	return page, true, nil
}

// readSharedPods reads every pod page by page, keeping podFields of each. It
// stops as soon as they are too many to hold: at the first page, where the API
// server says how many are left, by the weight of those already read.
func readSharedPods(ctx context.Context, client *cluster.Client) (*sharedPods, error) {
	out := &sharedPods{client: client}
	opts := metav1.ListOptions{Limit: resources.PageSize}
	for {
		page, err := client.Dynamic.Resource(sharedPodsGVR).List(ctx, opts)
		if err != nil {
			return nil, err
		}
		for i := range page.Items {
			b, err := json.Marshal(podFields.keep(page.Items[i].Object))
			if err != nil {
				return nil, err
			}
			out.json = append(out.json, b...)
			out.ends = append(out.ends, len(out.json))
			page.Items[i] = unstructured.Unstructured{}
		}
		pods := len(out.ends)
		if left := page.GetRemainingItemCount(); left != nil {
			pods += int(*left)
		}
		if pods > sharedPodsRows || len(out.json)/max(len(out.ends), 1)*pods > sharedPodsBytes {
			return &sharedPods{client: client, tooMany: true}, nil
		}
		if opts.Continue = page.GetContinue(); opts.Continue == "" {
			out.json = append(make([]byte, 0, len(out.json)), out.json...)
			return out, nil
		}
	}
}
