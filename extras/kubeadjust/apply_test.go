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
	}{
		{extension.ErrReadOnly, http.StatusForbidden, CodeApplyReadOnly},
		{extension.ErrDenied, http.StatusForbidden, CodeApplyDenied},
		{extension.ErrUnreviewable, http.StatusServiceUnavailable, CodeApplyUnreviewed},
		{extension.ErrChanged, http.StatusConflict, CodeApplyChanged},
		{extension.ErrRefused, http.StatusUnprocessableEntity, CodeApplyRefused},
		{extension.ErrUnmade, http.StatusUnprocessableEntity, CodeApplyUnmade},
		{extension.ErrNoChange, http.StatusConflict, CodeApplyNoChange},
		{extension.ErrUnanswered, http.StatusBadGateway, CodeApplyUnanswered},
		{errors.New("no route to host"), http.StatusBadGateway, CodeApplyFailed},
	} {
		h := applyShop(t)
		body := named(commandOf(t, h))
		h.err = fmt.Errorf("%w: why", c.err)
		rec := post(t, h, shopAPI+"?confirm=confirm", body)
		if rec.Code != c.status || codeOf(t, rec) != c.code {
			t.Errorf("%v: %d %s", c.err, rec.Code, rec.Body.String())
		}
	}
}
