package kubeadjust

import (
	"context"
	"fmt"
	"maps"
	"math/big"
	"net/http"
	"slices"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/extras/kubeadjust/rightsizing"
)

// Kubernetes checks a LimitRange on a pod, never on the workload that makes it:
// the dry run of a change is accepted, the change is written, and the new pods
// are then refused where nobody looks. So the workload's own pod template, with
// the change in it, is held here to the namespace's LimitRanges the way the
// API server's LimitRanger holds the pod: the defaults first, then the minimum,
// the maximum and the limit to request ratio, per container and per pod.

// limitsWait is how long the answer to a change waits for this check. The change
// is made by then: a read that stalls must not make its result unknown to the
// person who asked for it. A variable so a test need not wait as long.
var limitsWait = 5 * time.Second

var limitRangesGVR = schema.GroupVersionResource{Version: "v1", Resource: "limitranges"}

// brokenLimit is one limit of a LimitRange the new pods do not keep.
type brokenLimit struct {
	LimitRange string `json:"limitRange"`
	// Container is empty for a limit on the pod as a whole.
	Container string `json:"container"`
	// Says is the limit and the value, in the API server's words.
	Says string `json:"says"`
}

// limitCheck is what the LimitRanges of a namespace say of a change.
type limitCheck struct {
	Broken []brokenLimit `json:"broken"`
	// Unread is why they could not all be checked, "" when they were. It is
	// never left out for an empty Broken: a LimitRange nobody could read is not
	// the absence of one.
	Unread string `json:"unread"`
}

// checkLimits holds the pods of a workload, with this change made, to the
// LimitRanges of its namespace. uid is the object the change was made on.
func (k KubeAdjust) checkLimits(r *http.Request, h extension.Host, cluster, uid string, change rightsizing.Change) limitCheck {
	ctx, cancel := context.WithTimeout(r.Context(), limitsWait)
	defer cancel()
	r = r.WithContext(ctx)
	why := func(err error) string {
		if ctx.Err() != nil {
			return fmt.Sprintf("no answer in %s", limitsWait)
		}
		return rightsizing.ShortError(err)
	}
	out := limitCheck{Broken: []brokenLimit{}}
	page, err := h.List(r, cluster, extension.ListQuery{GVR: limitRangesGVR, Namespace: change.Namespace})
	if err != nil {
		out.Unread = why(err)
		return out
	}
	if !page.Complete {
		out.Unread = page.Note
		if out.Unread == "" {
			out.Unread = "the list of LimitRanges was cut short"
		}
	}
	ranges := make([]corev1.LimitRange, 0, len(page.Items))
	for i := range page.Items {
		var one corev1.LimitRange
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(page.Items[i].Object, &one); err != nil {
			out.Unread = rightsizing.ShortError(err)
			continue
		}
		ranges = append(ranges, one)
	}
	if len(ranges) == 0 {
		return out
	}
	spec, err := k.template(r, h, cluster, uid, change)
	if err != nil {
		out.Unread = why(err)
		return out
	}
	out.Broken = brokenLimits(ranges, spec)
	return out
}

// template is the pod spec of the workload a change is for, with that change.
func (k KubeAdjust) template(r *http.Request, h extension.Host, cluster, uid string, change rightsizing.Change) (corev1.PodSpec, error) {
	at := applyTemplates[change.Kind]
	// With a limit, so it is not read from the API server's watch cache.
	page, err := h.List(r, cluster, extension.ListQuery{GVR: at.gvr, Namespace: change.Namespace,
		FieldSelector: "metadata.name=" + change.Name, Limit: 1})
	if err != nil {
		return corev1.PodSpec{}, err
	}
	for i := range page.Items {
		item := &page.Items[i]
		if item.GetName() != change.Name || item.GetNamespace() != change.Namespace || string(item.GetUID()) != uid {
			continue
		}
		var spec corev1.PodSpec
		raw, _, _ := unstructured.NestedMap(item.Object, at.path...)
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(raw, &spec); err != nil {
			return corev1.PodSpec{}, err
		}
		return spec, withChange(&spec, change)
	}
	return corev1.PodSpec{}, fmt.Errorf("%s %s could not be read again", change.Kind, change.Name)
}

// withChange puts a change's values in the container it names.
func withChange(spec *corev1.PodSpec, change rightsizing.Change) error {
	for _, list := range [][]corev1.Container{spec.Containers, spec.InitContainers} {
		for i := range list {
			if list[i].Name != change.Container {
				continue
			}
			res := &list[i].Resources
			for _, set := range []struct {
				to    *corev1.ResourceList
				value string
			}{{&res.Requests, change.Request}, {&res.Limits, change.Limit}} {
				if set.value == "" {
					continue
				}
				q, err := resource.ParseQuantity(set.value)
				if err != nil {
					return err
				}
				if *set.to == nil {
					*set.to = corev1.ResourceList{}
				}
				(*set.to)[corev1.ResourceName(change.Resource)] = q
			}
			return nil
		}
	}
	return fmt.Errorf("no container %s in %s", change.Container, change.Name)
}

// brokenLimits are the limits a pod of this spec would be refused for.
func brokenLimits(ranges []corev1.LimitRange, spec corev1.PodSpec) []brokenLimit {
	out := []brokenLimit{}
	all := make([]*corev1.Container, 0, len(spec.Containers)+len(spec.InitContainers))
	for i := range spec.Containers {
		all = append(all, &spec.Containers[i])
	}
	for i := range spec.InitContainers {
		all = append(all, &spec.InitContainers[i])
	}
	for _, c := range all {
		// A limit with no request is a request of as much, before any LimitRange.
		// Swap and process counts have a limit only.
		asLimited := maps.Clone(c.Resources.Limits)
		delete(asLimited, corev1.ResourceSwap)
		delete(asLimited, corev1.ResourcePID)
		c.Resources.Requests = filled(c.Resources.Requests, asLimited)
		c.Resources.Limits = filled(c.Resources.Limits, nil)
		for i := range ranges {
			for _, item := range ranges[i].Spec.Limits {
				if item.Type == corev1.LimitTypeContainer {
					c.Resources.Limits = filled(c.Resources.Limits, item.Default)
					c.Resources.Requests = filled(c.Resources.Requests, item.DefaultRequest)
				}
			}
		}
	}
	podRequests, podLimits := podTotals(spec)
	for i := range ranges {
		for _, item := range ranges[i].Spec.Limits {
			switch item.Type {
			case corev1.LimitTypeContainer:
				for _, c := range all {
					for _, says := range against(item, c.Resources.Requests, c.Resources.Limits) {
						out = append(out, brokenLimit{LimitRange: ranges[i].Name, Container: c.Name, Says: says})
					}
				}
			case corev1.LimitTypePod:
				for _, says := range against(item, podRequests, podLimits) {
					out = append(out, brokenLimit{LimitRange: ranges[i].Name, Says: says})
				}
			}
		}
	}
	return out
}

// filled is list with what it does not state taken from defaults.
func filled(list, defaults corev1.ResourceList) corev1.ResourceList {
	out := corev1.ResourceList{}
	maps.Copy(out, defaults)
	maps.Copy(out, list)
	return out
}

// against is each constraint of item these requests and limits break. The
// sentences are the LimitRanger's own.
func against(item corev1.LimitRangeItem, requests, limits corev1.ResourceList) []string {
	var out []string
	for _, name := range slices.Sorted(maps.Keys(item.Min)) {
		least, what := item.Min[name], fmt.Sprintf("minimum %s usage per %s is %s", name, item.Type, text(item.Min[name]))
		request, asked := requests[name]
		limit, limited := limits[name]
		switch {
		case !asked:
			out = append(out, what+".  No request is specified")
		case least.Cmp(request) > 0:
			out = append(out, what+", but request is "+text(request))
		case limited && least.Cmp(limit) > 0:
			out = append(out, what+", but limit is "+text(limit))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(item.Max)) {
		most, what := item.Max[name], fmt.Sprintf("maximum %s usage per %s is %s", name, item.Type, text(item.Max[name]))
		request, asked := requests[name]
		limit, limited := limits[name]
		switch {
		case !limited:
			out = append(out, what+".  No limit is specified")
		case limit.Cmp(most) > 0:
			out = append(out, what+", but limit is "+text(limit))
		case asked && request.Cmp(most) > 0:
			out = append(out, what+", but request is "+text(request))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(item.MaxLimitRequestRatio)) {
		what := fmt.Sprintf("%s max limit to request ratio per %s is %s", name, item.Type, text(item.MaxLimitRequestRatio[name]))
		request, limit := requests[name], limits[name]
		if request.Sign() == 0 {
			out = append(out, what+", but no request is specified or request is 0")
			continue
		}
		if limit.Sign() == 0 {
			out = append(out, what+", but no limit is specified or limit is 0")
			continue
		}
		if ratio := new(big.Rat).Quo(exact(limit), exact(request)); ratio.Cmp(exact(item.MaxLimitRequestRatio[name])) > 0 {
			out = append(out, what+", but provided ratio is "+ratio.FloatString(6))
		}
	}
	return out
}

func text(q resource.Quantity) string { return q.String() }

// exact is a quantity as a fraction, with nothing rounded.
func exact(q resource.Quantity) *big.Rat {
	out, ok := new(big.Rat).SetString(q.AsDec().String())
	if !ok {
		return new(big.Rat)
	}
	return out
}

// podTotals are the request and the limit of a pod as a whole: its containers
// and sidecars together, or an init container with the sidecars started before
// it where that is more, and what the pod states for itself over both.
func podTotals(spec corev1.PodSpec) (requests, limits corev1.ResourceList) {
	total := func(of func(corev1.ResourceRequirements) corev1.ResourceList) corev1.ResourceList {
		sum, sidecars, most := corev1.ResourceList{}, corev1.ResourceList{}, corev1.ResourceList{}
		for i := range spec.Containers {
			add(sum, of(spec.Containers[i].Resources))
		}
		for i := range spec.InitContainers {
			c := &spec.InitContainers[i]
			own := of(c.Resources)
			at := maps.Clone(sidecars)
			add(at, own)
			if c.RestartPolicy != nil && *c.RestartPolicy == corev1.ContainerRestartPolicyAlways {
				add(sum, own)
				add(sidecars, own)
			}
			raise(most, at)
		}
		raise(sum, most)
		return sum
	}
	requests = total(func(r corev1.ResourceRequirements) corev1.ResourceList { return r.Requests })
	limits = total(func(r corev1.ResourceRequirements) corev1.ResourceList { return r.Limits })
	if spec.Resources != nil {
		maps.Copy(limits, spec.Resources.Limits)
		requests = filled(requests, spec.Resources.Limits)
		maps.Copy(requests, spec.Resources.Requests)
		// A request of the pod with no limit of the pod gets one where every
		// container has a limit: theirs together, or the request where it is more.
		for name, request := range spec.Resources.Requests {
			if _, stated := spec.Resources.Limits[name]; !stated && everyContainerLimits(spec, name) {
				raise(limits, corev1.ResourceList{name: request})
			}
		}
	}
	return requests, limits
}

func everyContainerLimits(spec corev1.PodSpec, name corev1.ResourceName) bool {
	for _, list := range [][]corev1.Container{spec.Containers, spec.InitContainers} {
		for i := range list {
			if _, limited := list[i].Resources.Limits[name]; !limited {
				return false
			}
		}
	}
	return true
}

func add(to, more corev1.ResourceList) {
	for name, q := range more {
		sum := to[name].DeepCopy()
		sum.Add(q)
		to[name] = sum
	}
}

func raise(to, other corev1.ResourceList) {
	for name, q := range other {
		if have, stated := to[name]; !stated || q.Cmp(have) > 0 {
			to[name] = q.DeepCopy()
		}
	}
}
