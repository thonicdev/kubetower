package kubeadjust

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/extras/kubeadjust/rightsizing"
)

// applyHost is the shop with the write door open, recording what reaches it.
type applyHost struct {
	*fakeHost
	asked []extension.ResourceChange
	out   extension.ResourceOutcome
	err   error
}

func (h *applyHost) ConfirmToken(*http.Request) string { return "confirm" }

func (h *applyHost) SetResources(_ *http.Request, _ string, c extension.ResourceChange) (extension.ResourceOutcome, error) {
	h.asked = append(h.asked, c)
	return h.out, h.err
}

func applyShop(t *testing.T) *applyHost {
	return &applyHost{fakeHost: shop(t), out: extension.ResourceOutcome{
		Request: "512Mi", Limit: "1Gi", Restart: extension.RestartRolling, Pods: 3,
		ManagedBy: "Argo CD application", ManagerName: "shop-app",
		Pin: extension.ResourcePin{UID: "u", Value: "4"}}}
}

func post(t *testing.T, h extension.Host, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	for _, r := range testExtra().Routes(h) {
		mux.Handle(r.Method+" /x/{cluster}/kubeadjust"+r.Pattern, r.Handler)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/x/docker-desktop/kubeadjust/workload/"+path, strings.NewReader(body)))
	return rec
}

func codeOf(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var p problem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("not a problem: %v: %s", err, rec.Body.String())
	}
	return p.Code
}

// commandOf is the first command the page draws for the shop's Deployment.
func commandOf(t *testing.T, h extension.Host) string {
	t.Helper()
	for _, f := range page(t, h, map[string][]string{"ns": {"shop"}}).Cards[0].Findings {
		if f.Kubectl != "" {
			return f.Kubectl
		}
	}
	t.Fatal("the shop has no command to apply")
	return ""
}

func named(command string) string {
	return fmt.Sprintf(`{"command":%q,"pin":{"uid":"u","value":"4"}}`, command)
}

const shopAPI = "deployments/shop/api/resources"

func TestAPreviewHandsTheDoorTheSuggestionsOwnValues(t *testing.T) {
	h := applyShop(t)
	command := commandOf(t, h)
	rec := post(t, h, shopAPI+"/preview", named(command))
	if rec.Code != http.StatusOK || len(h.asked) != 1 {
		t.Fatalf("%d %s, asked %+v", rec.Code, rec.Body.String(), h.asked)
	}
	c := h.asked[0]
	if !c.Preview || c.Kind != "Deployment" || c.Namespace != "shop" || c.Name != "api" || c.Container != "app" {
		t.Errorf("the door was asked %+v", c)
	}
	// The command a person copies and the change made are the same edit.
	for flag, value := range map[string]string{"--requests=": c.Request, "--limits=": c.Limit} {
		if has := strings.Contains(command, flag); has != (value != "") {
			t.Errorf("%q and %+v differ on %s", command, c, flag)
		}
		if value != "" && !strings.Contains(command, flag+c.Resource+"="+value) {
			t.Errorf("%q does not say %s%s=%s", command, flag, c.Resource, value)
		}
	}
	var out applyAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Applied || out.Restart != "rolling" || out.Pods != 3 || out.ManagerName != "shop-app" ||
		out.Pin.UID != "u" || len(out.Changes) == 0 {
		t.Errorf("the preview answers %+v", out)
	}
}

func TestAChangeIsAppliedOnlyWithTheConfirmationWord(t *testing.T) {
	h := applyShop(t)
	body := named(commandOf(t, h))
	for _, query := range []string{"", "?confirm=", "?confirm=yes"} {
		rec := post(t, h, shopAPI+query, body)
		if rec.Code != http.StatusBadRequest || codeOf(t, rec) != CodeNotConfirmed || len(h.asked) != 0 {
			t.Fatalf("%q: %d %s, asked %+v", query, rec.Code, rec.Body.String(), h.asked)
		}
	}
	rec := post(t, h, shopAPI+"?confirm=confirm", body)
	if rec.Code != http.StatusOK || len(h.asked) != 1 {
		t.Fatalf("%d %s", rec.Code, rec.Body.String())
	}
	if c := h.asked[0]; c.Preview || c.Pin != (extension.ResourcePin{UID: "u", Value: "4"}) {
		t.Errorf("the door was asked %+v", c)
	}
}

// A browser names a suggestion and never a value: a command this page does not
// draw for this workload reaches no door.
func TestACommandThePageDoesNotDrawIsNotApplied(t *testing.T) {
	h := applyShop(t)
	real := commandOf(t, h)
	for name, c := range map[string]struct{ path, command string }{
		"another value":    {shopAPI, strings.Replace(real, "=", "=9", 1)},
		"another workload": {"deployments/shop/web/resources", real},
		"another kind":     {"statefulsets/shop/api/resources", real},
		"its own command":  {shopAPI, "kubectl delete deployment/api -n shop"},
	} {
		rec := post(t, h, c.path+"?confirm=confirm", named(c.command))
		if rec.Code != http.StatusConflict || codeOf(t, rec) != CodeSuggestionGone {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	for name, c := range map[string]struct {
		path, body, code string
	}{
		"no body":        {shopAPI, "", CodeBadChange},
		"no command":     {shopAPI, "{}", CodeBadChange},
		"too much":       {shopAPI, `{"command":"` + strings.Repeat("a", maxApplyBody) + `"}`, CodeBadChange},
		"a kind refused": {"jobs/shop/api/resources", named(real), CodeUnknownWorkload},
		"a bad name":     {"deployments/shop/A_B/resources", named(real), CodeUnknownWorkload},
		"a bad scope":    {"deployments/Shop/api/resources", named(real), CodeBadNamespace},
	} {
		if rec := post(t, h, c.path+"?confirm=confirm", c.body); codeOf(t, rec) != c.code {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body.String())
		}
	}
	if len(h.asked) != 0 {
		t.Errorf("the door was asked %+v", h.asked)
	}
}

// Two namespaces may hold a workload of one name: the address says which.
func TestASuggestionIsLookedForInItsOwnNamespace(t *testing.T) {
	h := applyShop(t)
	read, err := testExtra().read(httptest.NewRequest(http.MethodGet, "/", nil), h, "docker-desktop", "shop", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, found := suggested(read.report, "Deployment", "billing", "api", commandOf(t, h)); found {
		t.Error("another namespace's suggestion was taken")
	}
}

func TestAnAnswerSaysTheValueBeforeThenTheValueAfter(t *testing.T) {
	got := changes(rightsizing.Change{Resource: "cpu", Request: "250m", Limit: "1"}, extension.ResourceOutcome{Request: "500m"})
	want := []moved{{"request", rightsizing.FormatCPU(500), rightsizing.FormatCPU(250)}, {"limit", "none", rightsizing.FormatCPU(1000)}}
	if !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// While the week is still being read the page withholds the command, so there
// is nothing to apply.
func TestASuggestionWithheldOnThePageIsNotApplied(t *testing.T) {
	h := applyShop(t)
	read, err := testExtra().read(httptest.NewRequest(http.MethodGet, "/", nil), h, "docker-desktop", "shop", "")
	if err != nil {
		t.Fatal(err)
	}
	command := commandOf(t, h)
	if _, found := suggested(read.report, "Deployment", "shop", "api", command); !found {
		t.Fatal("the suggestion is not found on a page that draws it")
	}
	read.report.Window = WindowPending
	for _, r := range read.report.Readings {
		for _, s := range r.Suggestions {
			cmd, ok := rightsizing.ToKubectlCmd(s)
			if !ok || s.Confidence == "" {
				continue
			}
			if _, found := suggested(read.report, "Deployment", "shop", "api", cmd); found {
				t.Errorf("%q would be applied while its week is read", cmd)
			}
		}
	}
}

func TestEachRefusalOfAChangeHasItsOwnAnswer(t *testing.T) {
	for _, c := range []struct {
		err    error
		status int
		code   string
		says   string
	}{
		{extension.ErrReadOnly, http.StatusForbidden, CodeApplyReadOnly, "This cluster is marked read-only."},
		{extension.ErrDenied, http.StatusForbidden, CodeApplyDenied, "The cluster does not allow you to change this workload: %s: why"},
		{extension.ErrUnreviewable, http.StatusServiceUnavailable, CodeApplyUnreviewed, "The console could not check whether you may change this workload: %s: why"},
		{extension.ErrChanged, http.StatusConflict, CodeApplyChanged, "The workload changed in the meantime."},
		{extension.ErrRefused, http.StatusUnprocessableEntity, CodeApplyRefused, "%s: why"},
		{extension.ErrUnmade, http.StatusUnprocessableEntity, CodeApplyUnmade, "%s: why"},
		{extension.ErrNoChange, http.StatusConflict, CodeApplyNoChange, "Nothing to change"},
		{extension.ErrUnanswered, http.StatusBadGateway, CodeApplyUnanswered, "No answer came back: the change may have been made."},
		{errors.New("no route to host"), http.StatusBadGateway, CodeApplyFailed, "The change could not be made: %s: why"},
	} {
		h := applyShop(t)
		body := named(commandOf(t, h))
		h.err = fmt.Errorf("%w: why", c.err)
		rec := post(t, h, shopAPI+"?confirm=confirm", body)
		if rec.Code != c.status || codeOf(t, rec) != c.code {
			t.Errorf("%v: %d %s", c.err, rec.Code, rec.Body.String())
		}
		// One sentence, and nothing for the dialog to put after it.
		var said problem
		if err := json.Unmarshal(rec.Body.Bytes(), &said); err != nil {
			t.Fatal(err)
		}
		if want := strings.ReplaceAll(c.says, "%s", c.err.Error()); said.Message != want || said.Detail != "" {
			t.Errorf("%v: says %q and %q, want %q alone", c.err, said.Message, said.Detail, want)
		}
	}
}

// inPlaceShop is the shop once the suggestion is gone, with the Deployment as
// the cluster holds it: one container "app", asking for these.
func inPlaceShop(t *testing.T, kind, at, uid string, c corev1.Container, init string) *applyHost {
	h := applyShop(t)
	spec := corev1.PodSpec{Containers: []corev1.Container{{Name: "other"}, c}}
	if init != "" {
		if init == "sidecar" {
			always := corev1.ContainerRestartPolicyAlways
			c.RestartPolicy = &always
		}
		spec = corev1.PodSpec{Containers: []corev1.Container{{Name: "other"}}, InitContainers: []corev1.Container{c}}
	}
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&spec)
	if err != nil {
		t.Fatal(err)
	}
	template := map[string]any{"template": map[string]any{"spec": raw}}
	if kind == "CronJob" {
		template = map[string]any{"jobTemplate": map[string]any{"spec": template}}
	}
	if h.objects == nil {
		h.objects = map[string][]unstructured.Unstructured{}
	}
	h.objects[at] = append(h.objects[at], unstructured.Unstructured{Object: map[string]any{
		"kind": kind, "metadata": map[string]any{"name": "gone", "namespace": "shop", "uid": uid}, "spec": template}})
	return h
}

func asking(name, request, limit string) corev1.Container {
	c := corev1.Container{Name: name}
	set := func(q string) corev1.ResourceList {
		if q == "" {
			return nil
		}
		return corev1.ResourceList{corev1.ResourceMemory: resource.MustParse(q)}
	}
	c.Resources = corev1.ResourceRequirements{Requests: set(request), Limits: set(limit)}
	return c
}

// "Already in place" is what the object says now, never what a suggestion that
// is gone lets one guess: the same object, the same container, those values.
func TestAChangeIsInPlaceOnlyWhereTheObjectAsksForIt(t *testing.T) {
	const both = " -c app --requests=memory=64Mi --limits=memory=64Mi -n shop"
	for name, c := range map[string]struct {
		kind, at string
		uid      string
		have     corev1.Container
		command  string
		init     string
		listErr  error
		pinless  bool
		write    bool
		code     string
	}{
		"in place":                    {have: asking("app", "64Mi", "64Mi"), code: CodeApplyNoChange},
		"in place, written anew":      {have: asking("app", "67108864", "65536Ki"), code: CodeApplyNoChange},
		"the limit alone":             {have: asking("app", "16Mi", "64Mi"), command: " -c app --limits=memory=64Mi -n shop", code: CodeApplyNoChange},
		"a CronJob":                   {kind: "CronJob", at: "cronjobs", have: asking("app", "64Mi", "64Mi"), code: CodeApplyNoChange},
		"a ReplicaSet":                {kind: "ReplicaSet", at: "replicasets", have: asking("app", "64Mi", "64Mi"), code: CodeApplyNoChange},
		"a sidecar":                   {have: asking("app", "64Mi", "64Mi"), init: "sidecar", code: CodeApplyNoChange},
		"an init container that ends": {have: asking("app", "64Mi", "64Mi"), init: "ends", code: CodeSuggestionGone},
		"another limit":               {have: asking("app", "64Mi", "128Mi"), code: CodeSuggestionGone},
		"another request":             {have: asking("app", "512Mi", "64Mi"), code: CodeSuggestionGone},
		"no limit":                    {have: asking("app", "64Mi", ""), code: CodeSuggestionGone},
		"a hair more":                 {have: asking("app", "64Mi", "67108864001m"), code: CodeSuggestionGone},
		"a hair less, rounded to it":  {have: asking("app", "64Mi", "67108863001m"), code: CodeSuggestionGone},
		"created again":               {uid: "another", have: asking("app", "64Mi", "64Mi"), code: CodeSuggestionGone},
		"no such container":           {have: asking("web", "64Mi", "64Mi"), code: CodeSuggestionGone},
		"another resource":            {have: asking("app", "64Mi", "64Mi"), command: " -c app --limits=ephemeral-storage=64Mi -n shop", code: CodeSuggestionGone},
		"not readable":                {have: asking("app", "64Mi", "64Mi"), listErr: errors.New("you may not list deployments"), code: CodeSuggestionGone},
		"no write sent before it":     {have: asking("app", "64Mi", "64Mi"), pinless: true, code: CodeSuggestionGone},
		"a write, not a dry run":      {have: asking("app", "64Mi", "64Mi"), write: true, code: CodeSuggestionGone},
	} {
		t.Run(name, func(t *testing.T) {
			if c.kind == "" {
				c.kind, c.at = "Deployment", "deployments"
			}
			if c.uid == "" {
				c.uid = "u"
			}
			if c.command == "" {
				c.command = both
			}
			h := inPlaceShop(t, c.kind, c.at, c.uid, c.have, c.init)
			if c.listErr != nil {
				h.listErr = map[string]error{c.at: c.listErr}
			}
			body := named("kubectl set resources " + strings.ToLower(c.kind) + "/gone" + c.command)
			if c.pinless {
				body = strings.Replace(body, `"uid":"u"`, `"uid":""`, 1)
			}
			step := "/preview"
			if c.write {
				step = "?confirm=confirm"
			}
			rec := post(t, h, c.at+"/shop/gone/resources"+step, body)
			if rec.Code != http.StatusConflict || codeOf(t, rec) != c.code || len(h.asked) != 0 {
				t.Errorf("%d %s, asked %+v", rec.Code, rec.Body.String(), h.asked)
			}
			if c.code == CodeApplyNoChange {
				if q := h.queries[len(h.queries)-1]; q.Limit != 1 || q.FieldSelector != "metadata.name=gone" {
					t.Errorf("read from the watch cache, or more than one object: %+v", q)
				}
			}
		})
	}
}

// A suggestion the page still makes, already asked for by another object of
// that name, is not the change that was sent.
func TestAValueInPlaceOnAnotherObjectIsNotTheChangeSent(t *testing.T) {
	h := applyShop(t)
	body := named(commandOf(t, h))
	h.err = extension.ErrNoChange
	if rec := post(t, h, shopAPI+"/preview", body); codeOf(t, rec) != CodeSuggestionGone {
		t.Errorf("another object: %s", rec.Body.String())
	}
	if rec := post(t, h, shopAPI+"/preview", strings.Replace(body, `"uid":"u"`, `"uid":""`, 1)); codeOf(t, rec) != CodeApplyNoChange {
		t.Errorf("a first look: %s", rec.Body.String())
	}
}
