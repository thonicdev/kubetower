package kubeadjust

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/thonicdev/kubetower/extension"
)

func memory(q string) corev1.ResourceList {
	return corev1.ResourceList{corev1.ResourceMemory: resource.MustParse(q)}
}

func limitRange(name string, items ...corev1.LimitRangeItem) *corev1.LimitRange {
	return &corev1.LimitRange{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "shop"}, Spec: corev1.LimitRangeSpec{Limits: items}}
}

// limitedShop is the shop with its Deployment as the cluster holds it, and
// these LimitRanges in its namespace.
func limitedShop(t *testing.T, uid string, ranges ...*corev1.LimitRange) *applyHost {
	t.Helper()
	h := applyShop(t)
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&corev1.PodSpec{Containers: []corev1.Container{app("250m", "512Mi", "500m", "1Gi")}})
	if err != nil {
		t.Fatal(err)
	}
	h.objects["deployments"] = append(h.objects["deployments"], unstructured.Unstructured{Object: map[string]any{
		"kind": "Deployment", "metadata": map[string]any{"name": "api", "namespace": "shop", "uid": uid},
		"spec": map[string]any{"template": map[string]any{"spec": raw}}}})
	for _, one := range ranges {
		h.add("limitranges", one)
	}
	return h
}

// both runs the preview and the write, and returns what each says of the limits.
func both(t *testing.T, h *applyHost) map[string]limitCheck {
	t.Helper()
	body := named(commandOf(t, h))
	out := map[string]limitCheck{}
	for _, step := range []string{"/preview", "?confirm=confirm"} {
		rec := post(t, h, shopAPI+step, body)
		var got applyAnswer
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", step, rec.Code, rec.Body.String())
		}
		if got.Limits.Broken == nil {
			t.Errorf("%s: broken is null, not empty", step)
		}
		out[step] = got.Limits
	}
	return out
}

func TestALimitRangeTheNewPodsBreakIsSaidByTheDryRunAndByTheWrite(t *testing.T) {
	h := limitedShop(t, "u", limitRange("bounds", corev1.LimitRangeItem{Type: corev1.LimitTypeContainer, Max: memory("1Mi")}))
	for step, got := range both(t, h) {
		if got.Unread != "" || len(got.Broken) != 1 {
			t.Fatalf("%s: %+v", step, got)
		}
		b := got.Broken[0]
		// The value is the change's, not the one the object still holds.
		change := h.asked[0]
		if b.LimitRange != "bounds" || b.Container != "app" || change.Limit == "" ||
			b.Says != "maximum memory usage per Container is 1Mi, but limit is "+change.Limit {
			t.Errorf("%s: %+v for %+v", step, b, change)
		}
	}
}

func TestAChangeWithinTheLimitsSaysNothing(t *testing.T) {
	inside := limitRange("bounds", corev1.LimitRangeItem{Type: corev1.LimitTypeContainer, Min: memory("1Mi"), Max: memory("1Ti")})
	for name, h := range map[string]*applyHost{"no LimitRange": limitedShop(t, "u"), "within it": limitedShop(t, "u", inside)} {
		for step, got := range both(t, h) {
			if len(got.Broken) != 0 || got.Unread != "" {
				t.Errorf("%s, %s: %+v", name, step, got)
			}
		}
	}
}

func TestLimitRangesThatCannotBeCheckedAreNotTakenForNone(t *testing.T) {
	bounds := limitRange("bounds", corev1.LimitRangeItem{Type: corev1.LimitTypeContainer, Max: memory("1Mi")})
	refused := limitedShop(t, "u", bounds)
	refused.listErr = map[string]error{"limitranges": errors.New("you may not list limitranges")}
	unread := limitedShop(t, "u", bounds)
	unread.listErr = map[string]error{"deployments": errors.New("timed out")}
	for name, c := range map[string]struct {
		h    *applyHost
		says string
	}{
		"refused":                   {refused, "you may not list limitranges"},
		"the workload is not read":  {unread, "timed out"},
		"another object since then": {limitedShop(t, "another", bounds), "Deployment api could not be read again"},
	} {
		// The change itself is made all the same.
		for step, got := range both(t, c.h) {
			if got.Unread != c.says || len(got.Broken) != 0 {
				t.Errorf("%s, %s: %+v", name, step, got)
			}
		}
	}
}

// cutShort lists LimitRanges as a page that was not read to its end.
type cutShort struct {
	*applyHost
	note string
}

func (h cutShort) List(r *http.Request, cluster string, q extension.ListQuery) (extension.Page, error) {
	page, err := h.applyHost.List(r, cluster, q)
	if q.GVR.Resource == "limitranges" {
		page.Complete, page.Note = false, h.note
	}
	return page, err
}

func TestALimitRangeListCutShortSaysSo(t *testing.T) {
	for note, says := range map[string]string{"only 500": "only 500", "": "the list of LimitRanges was cut short"} {
		h := cutShort{limitedShop(t, "u"), note}
		rec := post(t, h, shopAPI+"/preview", named(commandOf(t, h)))
		var got applyAnswer
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Limits.Unread != says {
			t.Errorf("%q: %s", note, rec.Body.String())
		}
	}
}

// stalled is a host whose reads of one resource end only with their request.
type stalled struct {
	*applyHost
	resource string
}

func (h stalled) List(r *http.Request, cluster string, q extension.ListQuery) (extension.Page, error) {
	if q.GVR.Resource == h.resource {
		<-r.Context().Done()
		return extension.Page{}, r.Context().Err()
	}
	return h.applyHost.List(r, cluster, q)
}

// The change is made before the check: what stalls in it never hides that.
func TestACheckThatStallsDoesNotHideTheChange(t *testing.T) {
	was := limitsWait
	limitsWait = 50 * time.Millisecond
	t.Cleanup(func() { limitsWait = was })
	for _, resource := range []string{"limitranges", "deployments"} {
		h := stalled{limitedShop(t, "u", limitRange("bounds", corev1.LimitRangeItem{Type: corev1.LimitTypeContainer, Max: memory("1Mi")})), resource}
		rec := post(t, h, shopAPI+"?confirm=confirm", named(commandOf(t, h.applyHost)))
		var got applyAnswer
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK || !got.Applied {
			t.Fatalf("%s: %d %s", resource, rec.Code, rec.Body.String())
		}
		if got.Limits.Unread != "no answer in 50ms" || len(got.Limits.Broken) != 0 {
			t.Errorf("%s: %+v", resource, got.Limits)
		}
	}
}

// The rules are the API server's LimitRanger's, defaults included.
func TestAPodIsHeldToALimitRangeAsTheAPIServerHoldsIt(t *testing.T) {
	always := corev1.ContainerRestartPolicyAlways
	sidecar := asking("proxy", "100Mi", "100Mi")
	sidecar.RestartPolicy = &always
	container := func(i corev1.LimitRangeItem) *corev1.LimitRange {
		i.Type = corev1.LimitTypeContainer
		return limitRange("c", i)
	}
	pod := func(i corev1.LimitRangeItem) *corev1.LimitRange {
		i.Type = corev1.LimitTypePod
		return limitRange("p", i)
	}
	spec := func(c ...corev1.Container) corev1.PodSpec { return corev1.PodSpec{Containers: c} }
	for name, c := range map[string]struct {
		ranges []*corev1.LimitRange
		spec   corev1.PodSpec
		want   []string
	}{
		"request under the minimum": {[]*corev1.LimitRange{container(corev1.LimitRangeItem{Min: memory("256Mi")})}, spec(asking("app", "64Mi", "1Gi")),
			[]string{"app: minimum memory usage per Container is 256Mi, but request is 64Mi"}},
		"at the minimum":              {[]*corev1.LimitRange{container(corev1.LimitRangeItem{Min: memory("256Mi")})}, spec(asking("app", "256Mi", "256Mi")), nil},
		"no request, the limit is it": {[]*corev1.LimitRange{container(corev1.LimitRangeItem{Min: memory("256Mi")})}, spec(asking("app", "", "256Mi")), nil},
		"no request at all": {[]*corev1.LimitRange{container(corev1.LimitRangeItem{Min: memory("256Mi")})}, spec(asking("app", "", "")),
			[]string{"app: minimum memory usage per Container is 256Mi.  No request is specified"}},
		"a request by default": {[]*corev1.LimitRange{container(corev1.LimitRangeItem{Min: memory("256Mi"), DefaultRequest: memory("256Mi")})}, spec(asking("app", "", "")), nil},
		"a default that breaks it": {[]*corev1.LimitRange{container(corev1.LimitRangeItem{Max: memory("1Gi"), Default: memory("2Gi")})}, spec(asking("app", "64Mi", "")),
			[]string{"app: maximum memory usage per Container is 1Gi, but limit is 2Gi"}},
		"another range's default": {[]*corev1.LimitRange{container(corev1.LimitRangeItem{Max: memory("1Gi")}), container(corev1.LimitRangeItem{Default: memory("1Gi")})}, spec(asking("app", "64Mi", "")), nil},
		"no limit under a maximum": {[]*corev1.LimitRange{container(corev1.LimitRangeItem{Max: memory("1Gi")})}, spec(asking("app", "64Mi", "")),
			[]string{"app: maximum memory usage per Container is 1Gi.  No limit is specified"}},
		"ratio": {[]*corev1.LimitRange{container(corev1.LimitRangeItem{MaxLimitRequestRatio: memory("2")})}, spec(asking("app", "100Mi", "250Mi"), asking("web", "100Mi", "200Mi")),
			[]string{"app: memory max limit to request ratio per Container is 2, but provided ratio is 2.500000"}},
		"ratio just over": {[]*corev1.LimitRange{container(corev1.LimitRangeItem{MaxLimitRequestRatio: memory("2")})}, spec(asking("app", "511Mi", "1Gi")),
			[]string{"app: memory max limit to request ratio per Container is 2, but provided ratio is 2.003914"}},
		"request over the maximum": {[]*corev1.LimitRange{container(corev1.LimitRangeItem{Max: memory("1Gi")})}, spec(asking("app", "2Gi", "1Gi")),
			[]string{"app: maximum memory usage per Container is 1Gi, but request is 2Gi"}},
		"limit under the minimum": {[]*corev1.LimitRange{container(corev1.LimitRangeItem{Min: memory("256Mi")})}, spec(asking("app", "256Mi", "128Mi")),
			[]string{"app: minimum memory usage per Container is 256Mi, but limit is 128Mi"}},
		"swap has no request": {[]*corev1.LimitRange{container(corev1.LimitRangeItem{Min: corev1.ResourceList{corev1.ResourceSwap: resource.MustParse("1Mi")}})},
			spec(corev1.Container{Name: "app", Resources: corev1.ResourceRequirements{Limits: corev1.ResourceList{corev1.ResourceSwap: resource.MustParse("1Gi")}}}),
			[]string{"app: minimum swap usage per Container is 1Mi.  No request is specified"}},
		"ratio with no limit": {[]*corev1.LimitRange{container(corev1.LimitRangeItem{MaxLimitRequestRatio: memory("2")})}, spec(asking("app", "100Mi", "")),
			[]string{"app: memory max limit to request ratio per Container is 2, but no limit is specified or limit is 0"}},
		"an init container too": {[]*corev1.LimitRange{container(corev1.LimitRangeItem{Min: memory("256Mi")})},
			corev1.PodSpec{Containers: []corev1.Container{asking("app", "256Mi", "")}, InitContainers: []corev1.Container{asking("setup", "10Mi", "")}},
			[]string{"setup: minimum memory usage per Container is 256Mi, but request is 10Mi"}},
		"the pod's containers together": {[]*corev1.LimitRange{pod(corev1.LimitRangeItem{Max: memory("1Gi")})}, spec(asking("app", "64Mi", "768Mi"), asking("web", "64Mi", "512Mi")),
			[]string{": maximum memory usage per Pod is 1Gi, but limit is 1280Mi"}},
		"a sidecar counts beside them": {[]*corev1.LimitRange{pod(corev1.LimitRangeItem{Max: memory("150Mi")})},
			corev1.PodSpec{Containers: []corev1.Container{asking("app", "100Mi", "100Mi")}, InitContainers: []corev1.Container{sidecar}},
			[]string{": maximum memory usage per Pod is 150Mi, but limit is 200Mi"}},
		"an init container alone, over a sidecar": {[]*corev1.LimitRange{pod(corev1.LimitRangeItem{Max: memory("350Mi")})},
			corev1.PodSpec{Containers: []corev1.Container{asking("app", "10Mi", "10Mi")}, InitContainers: []corev1.Container{sidecar, asking("setup", "300Mi", "300Mi")}},
			[]string{": maximum memory usage per Pod is 350Mi, but limit is 400Mi"}},
		"what the pod states for itself": {[]*corev1.LimitRange{pod(corev1.LimitRangeItem{Max: memory("1Gi")})},
			corev1.PodSpec{Containers: []corev1.Container{asking("app", "64Mi", "")}, Resources: &corev1.ResourceRequirements{Limits: memory("2Gi")}},
			[]string{": maximum memory usage per Pod is 1Gi, but limit is 2Gi"}},
		"the pod's own request raises its limit": {[]*corev1.LimitRange{pod(corev1.LimitRangeItem{Min: memory("1Gi")})},
			corev1.PodSpec{Containers: []corev1.Container{asking("app", "256Mi", "512Mi")}, Resources: &corev1.ResourceRequirements{Requests: memory("1Gi")}}, nil},
		"not where a container has no limit": {[]*corev1.LimitRange{pod(corev1.LimitRangeItem{Min: memory("1Gi")})},
			corev1.PodSpec{Containers: []corev1.Container{asking("app", "256Mi", "512Mi"), asking("web", "64Mi", "")}, Resources: &corev1.ResourceRequirements{Requests: memory("1Gi")}},
			[]string{": minimum memory usage per Pod is 1Gi, but limit is 512Mi"}},
		"a claim's limit is not a pod's": {[]*corev1.LimitRange{limitRange("pvc", corev1.LimitRangeItem{Type: corev1.LimitTypePersistentVolumeClaim, Min: memory("1Ti")})}, spec(asking("app", "1Mi", "")), nil},
	} {
		var ranges []corev1.LimitRange
		for _, one := range c.ranges {
			ranges = append(ranges, *one)
		}
		var got []string
		for _, b := range brokenLimits(ranges, c.spec) {
			got = append(got, b.Container+": "+b.Says)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s:\n got %s\nwant %s", name, strings.Join(got, "; "), strings.Join(c.want, "; "))
		}
	}
}
