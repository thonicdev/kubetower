package auth

// `kubetower mcp` is handed its session through the same handoff as a second
// launch, with a kind of its own, and only while its Settings switch is on.

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

// mcpInstance is a live instance whose MCP switch is on.
func mcpInstance(t *testing.T) (string, *Auth, *atomic.Bool) {
	t.Helper()
	srv, a := liveInstance(t, testLauncher)
	on := &atomic.Bool{}
	on.Store(true)
	a.AllowMCP(on.Load)
	return addrOf(srv), a, on
}

func TestKubetowerMCPIsHandedASessionMarkedAsItsOwn(t *testing.T) {
	addr, a, _ := mcpInstance(t)
	code, err := RequestMCPHandoff(context.Background(), testLauncher, addr, 5*time.Second)
	if err != nil {
		t.Fatalf("the MCP handoff failed: %v", err)
	}
	rec := arrive(t, a, code, loopback)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/" {
		t.Fatalf("the MCP code answered %d to %q; want 302 to /", rec.Code, rec.Header().Get("Location"))
	}
	cookie := sessionCookieOf(a, rec)
	if cookie == nil {
		t.Fatal("the MCP code opened no session")
	}
	if cookie.MaxAge != 0 {
		t.Errorf("the MCP session cookie carries a lifetime (%d); it is a session cookie", cookie.MaxAge)
	}
	who, ok := whoBehind(t, a, cookie)
	if !ok || !who.MCP || who.Window {
		t.Fatalf("the guard reads %+v (%v); want an MCP session that is not a window's", who, ok)
	}
}

func TestAWindowsSessionIsNotAnMCPSession(t *testing.T) {
	addr, a, _ := mcpInstance(t)
	code, err := RequestHandoff(context.Background(), testLauncher, addr, true, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	who, ok := whoBehind(t, a, sessionCookieOf(a, arrive(t, a, code, loopback)))
	if !ok || who.MCP || !who.Window {
		t.Fatalf("a native window's session reads %+v", who)
	}
}

func TestNoMCPSessionIsHandedWhileTheSwitchIsOff(t *testing.T) {
	addr, a, on := mcpInstance(t)
	on.Store(false)
	if _, err := RequestMCPHandoff(context.Background(), testLauncher, addr, 5*time.Second); !errors.Is(err, ErrMCPOff) {
		t.Fatalf("the handoff answered %v; want ErrMCPOff", err)
	}
	if _, err := a.IssueMCPCode(); !errors.Is(err, ErrMCPOff) {
		t.Fatalf("IssueMCPCode answered %v; want ErrMCPOff", err)
	}
	// A window is still handed one: the switch is the MCP server's alone.
	if _, err := RequestHandoff(context.Background(), testLauncher, addr, false, 5*time.Second); err != nil {
		t.Fatalf("a browser window's handoff failed with the MCP switch off: %v", err)
	}
}

func TestAnMCPCodeSpentAfterTheSwitchWentOffOpensNothing(t *testing.T) {
	addr, a, on := mcpInstance(t)
	code, err := RequestMCPHandoff(context.Background(), testLauncher, addr, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	on.Store(false)
	rec := arrive(t, a, code, loopback)
	if rec.Header().Get("Location") != LoginPath || sessionCookieOf(a, rec) != nil {
		t.Fatalf("a code spent with the switch off answered %d to %q with a cookie %v",
			rec.Code, rec.Header().Get("Location"), sessionCookieOf(a, rec) != nil)
	}
}

func TestAnInstanceWithNoSwitchNeverMintsAnMCPCode(t *testing.T) {
	_, a := liveInstance(t, testLauncher)
	if _, err := a.IssueMCPCode(); !errors.Is(err, ErrMCPOff) {
		t.Fatalf("an instance never told of a switch minted an MCP code (%v)", err)
	}
}

func TestAProveAskingForTwoKindsIsRefused(t *testing.T) {
	a := handingOff(t)
	a.AllowMCP(func() bool { return true })
	server := challenge(t, a, clientNonce)
	header := "v2.prove." + clientNonce + "." + server + "." +
		handoffMAC(testLauncher, "client", testAddr, clientNonce, server, kindMCP)
	if rec := step(t, a, http.MethodPost, header, loopback, "?native=1&kind=mcp"); rec.Code != http.StatusForbidden {
		t.Fatalf("a prove naming a native window and the MCP server answered %d; want 403", rec.Code)
	}
}

func TestAnMCPProveIsBoundToItsKind(t *testing.T) {
	a := handingOff(t)
	a.AllowMCP(func() bool { return true })
	// A browser window's MAC, sent as an MCP prove: refused.
	server := challenge(t, a, clientNonce)
	if rec := step(t, a, http.MethodPost, prove(testLauncher, testAddr, clientNonce, server, false), loopback,
		"?kind=mcp"); rec.Code != http.StatusForbidden {
		t.Fatalf("a window's MAC under kind=mcp answered %d; want 403", rec.Code)
	}
}

// Turning the switch off revokes every MCP session handed out before: on again,
// the old cookie is no session, a window's session is untouched, and a fresh
// handoff opens a new one.
func TestTurningTheSwitchOffRevokesEveryMCPSessionForGood(t *testing.T) {
	addr, a, on := mcpInstance(t)
	var off atomic.Value
	off.Store(time.Time{})
	a.RevokeMCPSessions(func() time.Time { return off.Load().(time.Time) })
	handed := func() *http.Cookie {
		t.Helper()
		code, err := RequestMCPHandoff(context.Background(), testLauncher, addr, 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		return sessionCookieOf(a, arrive(t, a, code, loopback))
	}
	old := handed()
	code, err := RequestHandoff(context.Background(), testLauncher, addr, true, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	window := sessionCookieOf(a, arrive(t, a, code, loopback))
	if _, ok := whoBehind(t, a, old); !ok {
		t.Fatal("an MCP session was refused before the switch was ever turned off")
	}

	// Off, then on again.
	on.Store(false)
	at := time.Now()
	off.Store(at)
	on.Store(true)

	if who, ok := whoBehind(t, a, old); ok {
		t.Fatalf("an MCP cookie from before the switch went off still reads %+v once it is on again", who)
	}
	if who, ok := whoBehind(t, a, window); !ok || !who.Window {
		t.Fatalf("a window's session reads %+v (%v) after the MCP switch went off and on", who, ok)
	}
	// A token's stamps are whole seconds: the next second's handoff is a new session.
	time.Sleep(time.Until(at.Truncate(time.Second).Add(time.Second)))
	if who, ok := whoBehind(t, a, handed()); !ok || !who.MCP {
		t.Fatalf("a fresh MCP session after the switch went on again reads %+v (%v)", who, ok)
	}
}

// Off and on again, and a handoff, all in one second: the new MCP session
// opens, and the one handed out before the switch went off stays refused. The
// clock is injected and stands still inside that second.
func TestAHandoffInTheSwitchOffsOwnSecondOpens(t *testing.T) {
	addr, a, on := mcpInstance(t)
	at := time.Unix(1_800_000_000, 300_000_000)
	a.now = func() time.Time { return at }
	var off atomic.Value
	off.Store(time.Time{})
	a.RevokeMCPSessions(func() time.Time { return off.Load().(time.Time) })
	handed := func() *http.Cookie {
		t.Helper()
		code, err := RequestMCPHandoff(context.Background(), testLauncher, addr, 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		return sessionCookieOf(a, arrive(t, a, code, loopback))
	}
	old := handed()

	on.Store(false)
	off.Store(at.Add(200 * time.Millisecond))
	on.Store(true)
	at = at.Add(400 * time.Millisecond)

	if who, ok := whoBehind(t, a, old); ok {
		t.Fatalf("the MCP session from before the switch went off reads %+v", who)
	}
	fresh := handed()
	if who, ok := whoBehind(t, a, fresh); !ok || !who.MCP {
		t.Fatalf("a handoff in the switch-off's own second reads %+v (%v), want an open MCP session", who, ok)
	}
	// Off again, later: the session stamped past the first switch-off is
	// revoked like any other.
	off.Store(at.Add(2 * time.Second))
	at = at.Add(3 * time.Second)
	if _, ok := whoBehind(t, a, fresh); ok {
		t.Fatal("a session stamped past the first switch-off outlives the next one")
	}
}

// The switch goes off while an MCP code is being spent, right after it was
// found on: the session that opens is revoked by that very switch-off, which
// the switch places no earlier than its own second (mcpswitch).
func TestASwitchOffDuringTheSpendRevokesTheSessionItOpens(t *testing.T) {
	addr, a, _ := mcpInstance(t)
	at := time.Unix(1_800_000_000, 300_000_000)
	a.now = func() time.Time { return at }
	var off atomic.Value
	off.Store(at.Add(-time.Hour))
	a.RevokeMCPSessions(func() time.Time { return off.Load().(time.Time) })
	code, err := RequestMCPHandoff(context.Background(), testLauncher, addr, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	// Found on, then off at once, and the spend goes on into the next second.
	a.AllowMCP(func() bool {
		at = at.Add(100 * time.Millisecond)
		off.Store(at)
		at = at.Add(time.Second)
		return true
	})
	cookie := sessionCookieOf(a, arrive(t, a, code, loopback))
	if cookie == nil {
		t.Fatal("the spend opened no session at all")
	}
	if who, ok := whoBehind(t, a, cookie); ok {
		t.Fatalf("a session opened as the switch went off reads %+v", who)
	}
}

// A handoff made well after the last switch-off is stamped when it is made,
// not a second past that switch-off.
func TestAHandoffLongAfterASwitchOffIsStampedNow(t *testing.T) {
	addr, a, _ := mcpInstance(t)
	at := time.Unix(1_800_000_000, 0)
	a.now = func() time.Time { return at }
	a.RevokeMCPSessions(func() time.Time { return at.Add(-time.Hour) })
	code, err := RequestMCPHandoff(context.Background(), testLauncher, addr, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	cookie := sessionCookieOf(a, arrive(t, a, code, loopback))
	c, ok := a.parseToken(cookie.Value)
	if !ok || !c.issued.Equal(at) {
		t.Fatalf("issued %v (%v), want %v", c.issued, ok, at)
	}
}

// A session stamped a second past one switch-off is revoked by the next,
// which the switch places at that very second when it comes at once.
func TestTheNextSwitchOffInTheSameSecondRevokesTheStampedSession(t *testing.T) {
	addr, a, _ := mcpInstance(t)
	at := time.Unix(1_800_000_000, 300_000_000)
	a.now = func() time.Time { return at }
	var off atomic.Value
	off.Store(at)
	a.RevokeMCPSessions(func() time.Time { return off.Load().(time.Time) })
	code, err := RequestMCPHandoff(context.Background(), testLauncher, addr, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	fresh := sessionCookieOf(a, arrive(t, a, code, loopback))
	if _, ok := whoBehind(t, a, fresh); !ok {
		t.Fatal("the session handed out after the switch came back on is refused")
	}
	off.Store(at.Truncate(time.Second).Add(time.Second))
	if who, ok := whoBehind(t, a, fresh); ok {
		t.Fatalf("the next switch-off leaves the stamped session open: %+v", who)
	}
}
