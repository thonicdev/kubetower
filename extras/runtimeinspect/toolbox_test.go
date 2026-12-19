package runtimeinspect

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"

	"github.com/thonicdev/kubetower/extension"
)

// The toolbox route: a plan without the confirmation word, the container with
// it, both under the cluster's two settings, and one code per refusal.

var pinnedTools = "ghcr.io/thonicdev/kubetower-tools@sha256:" + strings.Repeat("cd", 32)

type toolboxHost struct {
	*fakeHost
	settings map[string]string
}

func (h *toolboxHost) Setting(_ *http.Request, _ string, key string) string { return h.settings[key] }

func (h *toolboxHost) ConfirmToken(*http.Request) string { return "confirm" }

func newToolboxHost(t *testing.T) *toolboxHost {
	h := &toolboxHost{fakeHost: newHost(t, pod("shop", "billing-0", corev1.Container{Name: "app"})),
		settings: map[string]string{SettingToolsImage: pinnedTools}}
	h.tools = extension.ToolContainer{Name: "kt-tools-jvm-abcde", Image: pinnedTools, Target: "app",
		User: 1000, Group: 1000, UserKnown: true, Until: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC),
		Budget: extension.ToolBudgets[extension.ToolsJVM], Headroom: 400 << 20, HeadroomKnown: true, Stays: true}
	return h
}

const toolboxPath = "/x/kind/runtime/pod/shop/billing-0/app/toolbox"

func TestWithoutTheConfirmationWordTheRouteAsksOnlyForAPlan(t *testing.T) {
	h := newToolboxHost(t)
	h.tools.Planned, h.tools.Name = true, ""
	rec := post(t, h, toolboxPath+"?purpose=jvm", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
	}
	if len(h.toolsAsked) != 1 || !h.toolsAsked[0].Plan || h.toolsAsked[0].Purpose != extension.ToolsJVM ||
		h.toolsAsked[0].Image != pinnedTools || h.toolsAsked[0].Target != "app" || h.toolsAsked[0].Pod != "billing-0" {
		t.Errorf("asked %+v", h.toolsAsked)
	}
	var got toolbox
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Planned || !got.Stays || got.BudgetMiB != 32 || got.HeadroomMiB == nil || *got.HeadroomMiB != 400 ||
		got.Until != "2026-12-05T12:00:00Z" || got.Purpose != "jvm" {
		t.Errorf("the plan reads %+v", got)
	}
}

// A plan that could not know the user without running id says null, never
// a uid of 0 that reads as root.
func TestAPlanWithAnUnknownUserSaysNull(t *testing.T) {
	h := newToolboxHost(t)
	rec := post(t, h, toolboxPath+"?purpose=jvm", "")
	if body := rec.Body.String(); rec.Code != http.StatusOK || !strings.Contains(body, `"user":1000`) ||
		!strings.Contains(body, `"group":1000`) {
		t.Errorf("a known user answered %d %s", rec.Code, body)
	}
	h.tools.Planned, h.tools.Name, h.tools.UserKnown, h.tools.User, h.tools.Group = true, "", false, 0, 0
	rec = post(t, h, toolboxPath+"?purpose=jvm", "")
	if body := rec.Body.String(); rec.Code != http.StatusOK || !strings.Contains(body, `"user":null`) ||
		!strings.Contains(body, `"group":null`) {
		t.Errorf("an unknown user answered %d %s", rec.Code, body)
	}
}

func TestWithTheConfirmationWordTheContainerIsAdded(t *testing.T) {
	h := newToolboxHost(t)
	rec := post(t, h, toolboxPath+"?purpose=jvm&confirm=confirm", "")
	if rec.Code != http.StatusOK || len(h.toolsAsked) != 1 || h.toolsAsked[0].Plan {
		t.Fatalf("answered %d %s, asked %+v", rec.Code, rec.Body.String(), h.toolsAsked)
	}
	if !strings.Contains(rec.Body.String(), `"name":"kt-tools-jvm-abcde"`) {
		t.Errorf("answered %s", rec.Body.String())
	}
}

func TestAWrongConfirmationWordAddsNothing(t *testing.T) {
	h := newToolboxHost(t)
	for _, q := range []string{"&confirm=", "&confirm=nope", "&confirm=confirm&confirm=confirm"} {
		rec := post(t, h, toolboxPath+"?purpose=jvm"+q, "")
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), CodeNotConfirmed) {
			t.Errorf("%s answered %d %s", q, rec.Code, rec.Body.String())
		}
	}
	if len(h.toolsAsked) != 0 {
		t.Errorf("asked %+v", h.toolsAsked)
	}
}

func TestAnUnknownPurposeIsRefused(t *testing.T) {
	h := newToolboxHost(t)
	for _, q := range []string{"", "?purpose=root", "?purpose=JVM"} {
		rec := post(t, h, toolboxPath+q, "")
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), CodeBadPurpose) {
			t.Errorf("%q answered %d %s", q, rec.Code, rec.Body.String())
		}
	}
	if len(h.toolsAsked) != 0 {
		t.Errorf("asked %+v", h.toolsAsked)
	}
}

func TestToolContainersOffOnAClusterAskNothing(t *testing.T) {
	h := newToolboxHost(t)
	h.settings[SettingTools] = "off"
	rec := post(t, h, toolboxPath+"?purpose=proc&confirm=confirm", "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), CodeToolsOff) || len(h.toolsAsked) != 0 {
		t.Errorf("answered %d %s, asked %+v", rec.Code, rec.Body.String(), h.toolsAsked)
	}
}

func TestTheEnvironmentsImageWinsOverTheClusters(t *testing.T) {
	other := "registry.local/tools@sha256:" + strings.Repeat("ef", 32)
	t.Setenv(ToolsImageEnv, other)
	h := newToolboxHost(t)
	post(t, h, toolboxPath+"?purpose=proc", "")
	if len(h.toolsAsked) != 1 || h.toolsAsked[0].Image != other {
		t.Errorf("asked %+v", h.toolsAsked)
	}
}

func TestTheToolsImageSettingTakesOnlyAPinnedImage(t *testing.T) {
	var check func(string) error
	for _, s := range New().Settings() {
		if s.Key == SettingToolsImage {
			check = s.Check
		}
	}
	if check == nil {
		t.Fatal("no check on the tools image")
	}
	for _, bad := range []string{"busybox", "ghcr.io/x/tools:1.0", "ghcr.io/x/tools@sha256:abc", "x@sha256:" + strings.Repeat("A", 64)} {
		if check(bad) == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	if err := check(pinnedTools); err != nil {
		t.Errorf("a pinned image was refused: %v", err)
	}
}

func TestEachRefusalHasItsOwnCode(t *testing.T) {
	for _, c := range []struct {
		err    error
		status int
		code   string
	}{
		{extension.ErrToolsImage, http.StatusConflict, CodeToolsImage},
		{extension.ErrPodSecurity, http.StatusForbidden, CodePodSecurity},
		{extension.ErrAdmissionDenied, http.StatusForbidden, CodeAdmissionDenied},
		{extension.ErrDenied, http.StatusForbidden, CodeToolsForbidden},
		{extension.ErrUnreviewable, http.StatusServiceUnavailable, CodeToolsUnreviewed},
		{extension.ErrToolsNotSupported, http.StatusConflict, CodeToolsNotSupported},
		{extension.ErrUserUnknown, http.StatusConflict, CodeUserUnknown},
		{extension.ErrLowHeadroom, http.StatusConflict, CodeLowHeadroom},
		{extension.ErrRunsAsNonRoot, http.StatusConflict, CodeRunsAsNonRoot},
		{extension.ErrToolsNotStarted, http.StatusBadGateway, CodeToolsNotStarted},
		{extension.ErrNoSuchTarget, http.StatusNotFound, CodeUnknownContainer},
		{errors.New("the cluster did not answer"), http.StatusBadGateway, CodeExecFailed},
	} {
		h := newToolboxHost(t)
		h.toolsErr = fmt.Errorf("wrapped: %w", c.err)
		rec := post(t, h, toolboxPath+"?purpose=python&confirm=confirm", "")
		var p problem
		_ = json.Unmarshal(rec.Body.Bytes(), &p)
		if rec.Code != c.status || p.Code != c.code {
			t.Errorf("%v answered %d %q, want %d %q", c.err, rec.Code, p.Code, c.status, c.code)
		}
	}
}
