package auth

// `kubetower mcp` is handed its session through the same handoff as a second
// launch, with a kind of its own, and only while its Settings switch is on.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/mcp/mcpswitch"
)

// mcpInstance is a live instance whose MCP switch is on, kept in memory only.
func mcpInstance(t *testing.T) (string, *Auth, *mcpswitch.Store) {
	t.Helper()
	srv, a := liveInstance(t, testLauncher)
	sw := mcpswitch.New("", nil)
	turn(t, sw, true)
	a.UseMCPSwitch(sw)
	return addrOf(srv), a, sw
}

// turn sets the switch.
func turn(t *testing.T, sw *mcpswitch.Store, on bool) {
	t.Helper()
	if err := sw.Set(on); err != nil {
		t.Fatal(err)
	}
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
	addr, a, sw := mcpInstance(t)
	turn(t, sw, false)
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
	addr, a, sw := mcpInstance(t)
	code, err := RequestMCPHandoff(context.Background(), testLauncher, addr, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	turn(t, sw, false)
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
	sw := mcpswitch.New("", nil)
	turn(t, sw, true)
	a.UseMCPSwitch(sw)
	server := challenge(t, a, clientNonce)
	header := "v2.prove." + clientNonce + "." + server + "." +
		handoffMAC(testLauncher, "client", testAddr, clientNonce, server, kindMCP)
	if rec := step(t, a, http.MethodPost, header, loopback, "?native=1&kind=mcp"); rec.Code != http.StatusForbidden {
		t.Fatalf("a prove naming a native window and the MCP server answered %d; want 403", rec.Code)
	}
}

func TestAnMCPProveIsBoundToItsKind(t *testing.T) {
	a := handingOff(t)
	sw := mcpswitch.New("", nil)
	turn(t, sw, true)
	a.UseMCPSwitch(sw)
	// A browser window's MAC, sent as an MCP prove: refused.
	server := challenge(t, a, clientNonce)
	if rec := step(t, a, http.MethodPost, prove(testLauncher, testAddr, clientNonce, server, false), loopback,
		"?kind=mcp"); rec.Code != http.StatusForbidden {
		t.Fatalf("a window's MAC under kind=mcp answered %d; want 403", rec.Code)
	}
}

// mcpClock is an instance, its switch and the one clock both read.
type mcpClock struct {
	t    *testing.T
	a    *Auth
	sw   *mcpswitch.Store
	addr string
	at   time.Time
}

// onAClock is an MCP instance on a clock the test sets, its switch kept in
// dir ("" for memory only).
func onAClock(t *testing.T, dir string) *mcpClock {
	t.Helper()
	srv, a := liveInstance(t, testLauncher)
	c := &mcpClock{t: t, a: a, addr: addrOf(srv), at: time.Unix(1_800_000_000, 300_000_000)}
	a.now = func() time.Time { return c.at }
	c.restart(dir)
	turn(t, c.sw, true)
	return c
}

// restart is the switch read again from dir, as a new process does.
func (c *mcpClock) restart(dir string) {
	c.sw = mcpswitch.New(dir, nil)
	c.sw.Now = func() time.Time { return c.at }
	c.a.UseMCPSwitch(c.sw)
}

// offAndOn turns the switch off, then on again.
func (c *mcpClock) offAndOn() {
	c.t.Helper()
	turn(c.t, c.sw, false)
	turn(c.t, c.sw, true)
}

// code is an MCP code handed over, not spent yet.
func (c *mcpClock) code() string {
	c.t.Helper()
	code, err := RequestMCPHandoff(context.Background(), testLauncher, c.addr, 5*time.Second)
	if err != nil {
		c.t.Fatal(err)
	}
	return code
}

// handed is a new MCP session's cookie.
func (c *mcpClock) handed() *http.Cookie {
	c.t.Helper()
	cookie := sessionCookieOf(c.a, arrive(c.t, c.a, c.code(), loopback))
	if cookie == nil {
		c.t.Fatal("the MCP code opened no session")
	}
	return cookie
}

// open is whether cookie is an MCP session now.
func (c *mcpClock) open(cookie *http.Cookie) bool {
	c.t.Helper()
	who, ok := whoBehind(c.t, c.a, cookie)
	return ok && who.MCP
}

// lasts is how long the session of cookie is open when it is used every step
// and every refreshed cookie is taken, from now on; it stops at limit.
func (c *mcpClock) lasts(cookie *http.Cookie, step, limit time.Duration) time.Duration {
	c.t.Helper()
	start := c.at
	for c.at.Sub(start) < limit && c.open(cookie) {
		if fresh := refreshOf(c.a, cookie); fresh != nil {
			cookie = fresh
		}
		c.at = c.at.Add(step)
	}
	return c.at.Sub(start)
}

// refreshOf is the cookie one request with cookie is answered with, or nil.
func refreshOf(a *Auth, cookie *http.Cookie) *http.Cookie {
	req := httptest.NewRequest(http.MethodGet, "/c/SHOP-EKS-1/pods", nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	a.Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(rec, req)
	return sessionCookieOf(a, rec)
}

const year = 365 * 24 * time.Hour

// Turning the switch off revokes every MCP session handed out before: on again,
// the old cookie is no session, a window's session is untouched, and a handoff
// in the switch-off's own second opens a new one, which the next switch-off
// revokes in turn.
func TestTurningTheSwitchOffRevokesEveryMCPSessionForGood(t *testing.T) {
	c := onAClock(t, "")
	old := c.handed()
	code, err := RequestHandoff(context.Background(), testLauncher, c.addr, true, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	window := sessionCookieOf(c.a, arrive(t, c.a, code, loopback))
	if !c.open(old) {
		t.Fatal("an MCP session was refused before the switch was ever turned off")
	}

	c.offAndOn()
	if c.open(old) {
		t.Fatal("an MCP cookie from before the switch went off is a session once it is on again")
	}
	if who, ok := whoBehind(t, c.a, window); !ok || !who.Window {
		t.Fatalf("a window's session reads %+v (%v) after the MCP switch went off and on", who, ok)
	}
	fresh := c.handed()
	if !c.open(fresh) {
		t.Fatal("a handoff in the switch-off's own second opened no session")
	}
	c.offAndOn()
	if c.open(fresh) {
		t.Fatal("a session stamped past the first switch-off outlives the next one")
	}
}

// interleaved is a switch with something happening right before or right after
// a session is stamped.
type interleaved struct {
	*mcpswitch.Store
	before, after func()
}

func (s interleaved) Issue(now time.Time) (time.Time, bool) {
	if s.before != nil {
		s.before()
	}
	stamp, ok := s.Store.Issue(now)
	if s.after != nil {
		s.after()
	}
	return stamp, ok
}

// The switch goes off while an MCP code is being spent, the clock stepping
// either way or not at all: before the stamp, nothing opens; after it, what
// opens is revoked by that very switch-off, on again or not.
func TestASwitchOffDuringTheSpendLeavesNoSession(t *testing.T) {
	for _, step := range []time.Duration{0, time.Second, year, -time.Millisecond, -time.Second, -time.Hour, -year} {
		t.Run(step.String(), func(t *testing.T) {
			c := onAClock(t, "")
			code := c.code()
			c.a.UseMCPSwitch(interleaved{Store: c.sw, before: func() {
				c.at = c.at.Add(step)
				turn(t, c.sw, false)
			}})
			if sessionCookieOf(c.a, arrive(t, c.a, code, loopback)) != nil {
				t.Error("a code spent as the switch went off, before the stamp, opened a session")
			}

			c = onAClock(t, "")
			opened := c.at
			code = c.code()
			c.a.UseMCPSwitch(interleaved{Store: c.sw, after: func() {
				c.at = c.at.Add(step)
				c.offAndOn()
			}})
			cookie := sessionCookieOf(c.a, arrive(t, c.a, code, loopback))
			if cookie == nil {
				t.Fatal("the spend opened no session at all")
			}
			// On the clock it was stamped by too, or its deadline alone
			// would refuse it.
			for _, at := range []time.Time{c.at, opened} {
				c.at = at
				if c.open(cookie) {
					t.Errorf("a session opened as the switch went off is open at %v", at)
				}
			}
		})
	}
}

// A clock set back between a sign-in and the switch-off, with or without a
// restart in between: the session is revoked, now and once the clock is back
// at the time it was opened.
func TestASwitchOffRevokesASessionStampedByAClockThatWasAhead(t *testing.T) {
	for _, restarted := range []bool{false, true} {
		dir := t.TempDir()
		c := onAClock(t, dir)
		now := c.at
		c.at = now.Add(year)
		cookie := c.handed()
		c.at = now
		if restarted {
			c.restart(dir)
		}
		c.offAndOn()
		for _, at := range []time.Time{now, now.Add(year), now.Add(year + time.Minute)} {
			c.at = at
			if c.open(cookie) {
				t.Errorf("restarted %v: the session is open at %v after the switch-off", restarted, at)
			}
		}
	}
}

// The switch goes off while the clock is a year ahead, the clock is set
// right, and the switch goes off again: a session opened then opens, never
// outlives SessionMax from the real time however much it is used, and is
// revoked by the next switch-off.
func TestASwitchOffAYearAheadDoesNotLengthenASession(t *testing.T) {
	for _, tc := range []struct {
		name       string
		ahead      time.Duration
		idle, most time.Duration
		want       time.Duration
	}{
		// Used all along with the idle window out of the way, it ends at the
		// cap; with a shorter one, at the deadline it was opened with.
		{"a year, to the cap", year, 24 * time.Hour, 12 * time.Hour, 12 * time.Hour},
		{"a year, to the idle window", year, time.Hour, 12 * time.Hour, time.Hour},
		// The stamp's time comes while the session is still open.
		{"half the idle window", 30 * time.Minute, time.Hour, 12 * time.Hour, time.Hour},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			c := onAClock(t, dir)
			c.a.cfg.SessionIdle, c.a.cfg.SessionMax = tc.idle, tc.most
			now := c.at
			c.at = now.Add(tc.ahead)
			c.offAndOn()
			c.at = now
			c.offAndOn()
			c.restart(dir)

			cookie := c.handed()
			if !c.open(cookie) {
				t.Fatal("a session opened after the clock was set back is refused")
			}
			if s, ok := c.a.Current(requestWith(cookie)); !ok || s.AbsoluteExpiresAt.After(now.Add(tc.most)) {
				t.Errorf("the session says it may last until %v, past %v from its opening", s.AbsoluteExpiresAt, tc.most)
			}
			// Its deadline is a whole second, the clock is not.
			if got := c.lasts(cookie, time.Minute, 3*year); got > tc.want || got < tc.want-time.Minute {
				t.Errorf("the session lasted %v, want %v", got, tc.want)
			}

			c.at = now
			c.offAndOn()
			if c.open(cookie) {
				t.Error("the next switch-off leaves the session open")
			}
		})
	}
}

// A session opened in a switch-off's own second is stamped the next one: used
// all along, it still slides up to the cap, as one opened at any other time.
func TestAnMCPSessionInUseLastsUntilTheCap(t *testing.T) {
	for _, after := range []bool{false, true} {
		c := onAClock(t, "")
		if after {
			c.offAndOn()
		}
		most := c.a.cfg.SessionMax
		got := c.lasts(c.handed(), 10*time.Second, 10*most)
		if got > most+10*time.Second || got < most-10*time.Second {
			t.Errorf("after a switch-off %v: the session lasted %v, want %v", after, got, most)
		}
	}
}

// A session opened while the clock was ahead is refused once it is set right:
// its deadline is further than any session opened now could have.
func TestASessionOpenedByAClockAheadIsRefusedOnceItIsSetBack(t *testing.T) {
	c := onAClock(t, "")
	now := c.at
	c.at = now.Add(year)
	cookie := c.handed()
	if !c.open(cookie) {
		t.Fatal("the session is refused by the clock that opened it")
	}
	c.at = now
	if c.open(cookie) {
		t.Fatal("a session with a deadline a year away is open")
	}
	if !c.open(c.handed()) {
		t.Fatal("the next handoff opened no session")
	}
	// A clock corrected by less than a second refuses nothing.
	c.at = time.Unix(1_800_000_100, 0)
	cookie = c.handed()
	c.at = c.at.Add(-900 * time.Millisecond)
	if !c.open(cookie) {
		t.Fatal("a session is refused after the clock stepped back 900 ms")
	}
}

// The rules on a clock that was ahead are the MCP sessions' alone: a password's
// and a window's outlive the clock set back, and still slide once the idle
// window was lengthened.
func TestTheClockRulesLeaveEveryOtherSessionAlone(t *testing.T) {
	for name, opened := range map[string]openedBy{"password": byPassword, "browser": byLaunch, "window": byWindow} {
		t.Run(name, func(t *testing.T) {
			c := onAClock(t, "")
			now := c.at
			session := func() *http.Cookie {
				token, claims := c.a.mint(c.at, c.at, "", opened)
				return c.a.sessionCookie(token, claims, c.at)
			}

			c.at = now.Add(time.Hour)
			cookie := session()
			c.at = now
			if _, ok := whoBehind(t, c.a, cookie); !ok {
				t.Error("refused once the clock was set back an hour")
			}

			cookie = session()
			c.a.cfg.SessionIdle *= 3
			c.at = now.Add(30 * time.Minute)
			if refreshOf(c.a, cookie) == nil {
				t.Error("no longer refreshed once the idle window was lengthened")
			}
		})
	}
}

// A cookie 0.9.0 wrote, stamped a year ahead after a switch-off made then: it
// keeps the deadline it has, never moved again, and a switch-off revokes it.
func TestAnMCPSessionStampedAheadByAnEarlierVersion(t *testing.T) {
	c := onAClock(t, "")
	now := c.at
	c.at = now.Add(year)
	c.offAndOn()
	c.at = now
	payload := tokenVersion + ":" + strconv.FormatInt(c.sw.OffAt().Unix()+1, 10) + ":" +
		strconv.FormatInt(now.Add(c.a.cfg.SessionIdle).Unix(), 10) + ":" + mcpMark
	cookie := &http.Cookie{Name: c.a.cfg.CookieName, Value: payload + "|" + c.a.signToken(payload, "")}
	if !c.open(cookie) {
		t.Fatal("the earlier version's session is refused")
	}
	if got := c.lasts(cookie, time.Minute, 3*year); got > c.a.cfg.SessionIdle {
		t.Errorf("the session lasted %v, past its deadline of %v", got, c.a.cfg.SessionIdle)
	}
	c.at = now
	c.offAndOn()
	if c.open(cookie) {
		t.Error("a switch-off leaves the earlier version's session open")
	}
}

// A handoff made well after the last switch-off is stamped when it is made,
// not a second past that switch-off.
func TestAHandoffLongAfterASwitchOffIsStampedNow(t *testing.T) {
	c := onAClock(t, "")
	c.offAndOn()
	c.at = c.at.Add(time.Hour)
	claims, ok := c.a.parseToken(c.handed().Value)
	if want := c.at.Truncate(time.Second); !ok || !claims.issued.Equal(want) {
		t.Fatalf("issued %v (%v), want %v", claims.issued, ok, want)
	}
}

// requestWith is a request carrying cookie.
func requestWith(cookie *http.Cookie) *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/api/session", nil)
	req.AddCookie(cookie)
	return req
}
