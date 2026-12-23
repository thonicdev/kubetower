package launch

// The switch of `kubetower mcp` exists where the handoff does, the loopback
// desktop, and nowhere else.

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/audit"
	"github.com/thonicdev/kubetower/internal/auth"
	"github.com/thonicdev/kubetower/internal/mcp/mcpswitch"
)

func TestTheMCPSwitchIsTheLoopbackDesktopsAndStartsOff(t *testing.T) {
	dir := aFirstRun(t, "127.0.0.1:5823", "false")
	front, _, err := frontDoor(false, nil)
	if err != nil {
		t.Fatal(err)
	}
	front.OfferLaunches()
	front.AcceptHandoffs(strings.Repeat("ab", 32), "127.0.0.1:5823")

	sw := wireMCP(front)
	if got := sw.MCPSettings(); !got.Available || got.Enabled {
		t.Fatalf("a fresh desktop's switch reads %+v; want available and off", got)
	}
	if _, err := front.IssueMCPCode(); !errors.Is(err, auth.ErrMCPOff) {
		t.Fatalf("an MCP code was minted with the switch off (%v)", err)
	}
	if got, err := sw.SetMCPEnabled(true); err != nil || !got.Enabled {
		t.Fatalf("turning it on: %+v %v", got, err)
	}
	if !mcpOn(sw)() {
		t.Fatal("the gate reads the switch as off once on")
	}
	if code, err := front.IssueMCPCode(); err != nil || code == "" {
		t.Fatalf("no MCP code with the switch on: %v", err)
	}
	if !mcpswitch.New(dir, nil).Enabled() {
		t.Fatalf("the switch was not kept in %s", filepath.Join(dir, mcpswitch.FileName))
	}
}

// The switch is wired to the front door both ways: turning it off revokes the
// MCP session handed out before, and on again does not bring it back.
func TestTurningTheMCPSwitchOffRevokesItsSessions(t *testing.T) {
	aFirstRun(t, "127.0.0.1:5823", "false")
	front, _, err := frontDoor(false, nil)
	if err != nil {
		t.Fatal(err)
	}
	front.OfferLaunches()
	front.AcceptHandoffs(strings.Repeat("ab", 32), "127.0.0.1:5823")
	sw := wireMCP(front)
	if _, err := sw.SetMCPEnabled(true); err != nil {
		t.Fatal(err)
	}
	code, err := front.IssueMCPCode()
	if err != nil {
		t.Fatal(err)
	}
	arrive := httptest.NewRequest(http.MethodGet, "/auth/launch?"+auth.LaunchCodeParam+"="+code, nil)
	arrive.RemoteAddr = "127.0.0.1:50000"
	rec := httptest.NewRecorder()
	front.LaunchSignIn(rec, arrive)
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatalf("the MCP code opened no session: %d %q", rec.Code, rec.Header().Get("Location"))
	}
	signedIn := func() bool {
		req := httptest.NewRequest(http.MethodGet, "/api/session", nil)
		for _, c := range cookies {
			req.AddCookie(c)
		}
		_, ok := front.Current(req)
		return ok
	}
	if !signedIn() {
		t.Fatal("the MCP session is not one before the switch was turned off")
	}
	if _, err := sw.SetMCPEnabled(false); err != nil {
		t.Fatal(err)
	}
	if _, err := sw.SetMCPEnabled(true); err != nil {
		t.Fatal(err)
	}
	if signedIn() {
		t.Fatal("an MCP session handed out before the switch went off is still one once it is on again")
	}
}

// A switch that was refused is not answered as one in effect and not saved.
func TestARefusedMCPSwitchIsNotOneInEffect(t *testing.T) {
	dir := aFirstRun(t, "127.0.0.1:5823", "false")
	front, _, err := frontDoor(false, nil)
	if err != nil {
		t.Fatal(err)
	}
	front.OfferLaunches()
	front.AcceptHandoffs(strings.Repeat("ab", 32), "127.0.0.1:5823")
	// A directory in the file's place can be neither read nor replaced.
	if err := os.MkdirAll(filepath.Join(dir, mcpswitch.FileName, "full"), 0o700); err != nil {
		t.Fatal(err)
	}
	sw := wireMCP(front)
	if got, err := sw.SetMCPEnabled(true); !errors.Is(err, api.ErrMCPStaysOff) || got.Enabled {
		t.Errorf("turned on: %+v, %v, want off and refused", got, err)
	}
	if got, err := sw.SetMCPEnabled(false); !errors.Is(err, api.ErrNotSaved) || got.Enabled {
		t.Errorf("turned off: %+v, %v, want off and %v", got, err, api.ErrNotSaved)
	}
}

// What the Settings page draws of that refusal is one sentence: the file's path
// is in the log only.
func TestTheRefusedMCPSwitchAnswersNoPath(t *testing.T) {
	dir := aFirstRun(t, "127.0.0.1:5823", "false")
	front, _, err := frontDoor(false, nil)
	if err != nil {
		t.Fatal(err)
	}
	front.OfferLaunches()
	front.AcceptHandoffs(strings.Repeat("ab", 32), "127.0.0.1:5823")
	if err := os.MkdirAll(filepath.Join(dir, mcpswitch.FileName, "full"), 0o700); err != nil {
		t.Fatal(err)
	}
	var logged bytes.Buffer
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	mux := http.NewServeMux()
	api.New(api.Deps{MCP: wireMCP(front)}).Mount(mux)
	req := httptest.NewRequest(http.MethodPut, "/api/settings/mcp", strings.NewReader(`{"enabled":true}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(api.RequestMarker, "1")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var got api.Problem
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("%d %s: %v", rec.Code, rec.Body, err)
	}
	if rec.Code != http.StatusInternalServerError || got.Code != api.ProblemInternal || got.Title != "Not changed" ||
		got.Detail != "The MCP server stays off: its file cannot be replaced" {
		t.Errorf("answered %d %s", rec.Code, rec.Body)
	}
	if path := filepath.Join(dir, mcpswitch.FileName); strings.Contains(rec.Body.String(), dir) || !strings.Contains(logged.String(), path) {
		t.Errorf("%s: answered %s, logged %q", path, rec.Body, logged.String())
	}
}

func TestTheServerProfileHasNoMCPSwitch(t *testing.T) {
	aFirstRun(t, "127.0.0.1:5823", "false")
	front, _, err := frontDoor(false, nil)
	if err != nil {
		t.Fatal(err)
	}
	// No handoff accepted: the server profile, a container, a KT_LISTEN
	// beyond loopback.
	sw := wireMCP(front)
	if got := sw.MCPSettings(); got.Available || got.Enabled {
		t.Fatalf("the switch reads %+v where there is no handoff; want unavailable", got)
	}
	if _, err := sw.SetMCPEnabled(true); !errors.Is(err, api.ErrNotInProfile) {
		t.Fatalf("turning it on there answered %v; want not_available_in_this_profile", err)
	}
	if mcpOn(sw)() || mcpOn(nil)() {
		t.Fatal("the gate reads an unavailable switch as on")
	}
	if _, err := front.IssueMCPCode(); !errors.Is(err, auth.ErrMCPOff) {
		t.Fatalf("an MCP code was minted where there is no switch (%v)", err)
	}
	if mcpAuditLog(true) != nil {
		t.Fatal("the server profile keeps an MCP audit log; no MCP session exists there")
	}
}

func TestTheDesktopRecordsMCPReadsInItsAuditFile(t *testing.T) {
	dir := startedIn(t)
	if err := mcpAuditLog(false).Once(audit.Record{Act: audit.MCP, Cluster: "prod", Decision: "allowed"}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, auditFileName))
	if err != nil {
		t.Fatal(err)
	}
	var r audit.Record
	if err := json.Unmarshal(bytes.TrimSpace(raw), &r); err != nil || r.Act != audit.MCP || r.Phase != audit.Once {
		t.Fatalf("the audit file holds %q (%v)", raw, err)
	}
}

func TestMCPIsACommandOfItsOwn(t *testing.T) {
	o, answered, err := readRunOptions([]string{"mcp", "--app"}, nil)
	if answered || err != nil || !o.mcp || o.window {
		t.Fatalf("`kubetower mcp --app` reads as %+v (answered %v, %v)", o, answered, err)
	}
	if !strings.Contains(usage(), "kubetower mcp") {
		t.Fatal("the usage does not name kubetower mcp")
	}
}
