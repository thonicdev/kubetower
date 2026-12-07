package auth

// The native window's one-time sign-in.
//
// On the desktop the native window arrives signed in, through a code in the
// address it opens. Trusting loopback alone is not enough: without a session,
// DNS rebinding and CSRF are open again. On the loopback desktop there is no
// password, and a second launch obtains a fresh code from the running
// instance (handoff.go), so a process mints as many codes as it is asked for.
//
//   - A code per window opening (IssueLaunchCode), put in that window's
//     address and nowhere else; only its digest is kept.
//   - Bound to the launch: codes live in this process's memory.
//   - Single use and short-lived: the check and the spending are one step
//     under one lock, so two racing requests open one session; an unpresented
//     code lapses after launchCodeLife. With 256 bits, guessing gains nothing.
//   - From loopback only, by the connecting address, never X-Forwarded-For:
//     the desktop has no proxy, and a header is the client's to choose.
//   - Only where the shared account exists, since the session is that
//     account's. The route is not registered under `--incluster`.
//
// The session cookie of a native window carries a fourth field, `window`, in
// its signed payload (windowMark), which becomes identity.Who.Window for a
// check that wants a factor the password does not give. It survives the
// sliding refresh and cannot be added without the session key.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/thonicdev/kubetower/internal/api"
)

const (
	// LaunchPath is where a launched window arrives, with its code in the
	// query under LaunchCodeParam.
	//
	// In the query, not the path: internal/launch logs the window's address
	// with the query dropped, so a code in the path would be in
	// `kubetower.log`.
	LaunchPath = api.LaunchPath

	// LaunchCodeParam is the query parameter carrying the code.
	LaunchCodeParam = "code"

	// launchCodeLife is how long an unpresented code stays good: the window
	// opens right after minting, and a minute covers a slow WebView2 or
	// WKWebView first start.
	launchCodeLife = time.Minute

	// maxLaunchCodes bounds the unspent codes a process holds, so a caller
	// minting in a loop cannot grow the map without limit.
	maxLaunchCodes = 64

	// windowMark is the fourth field of a window session's token payload,
	// where an SSO session carries its store id; a store id is exactly 32 hex
	// characters (isSessionID), so the two cannot be confused.
	windowMark = "window"

	// launchMark is the same field for a session a browser window's launch
	// code opened: the shared account, reached through the application.
	launchMark = "launch"

	// pageMark is the same field for a session a console page window's code
	// opened (IssuePageCode): a launch session whose cookie is a session
	// cookie (sessionCookie), so it ends with the window's process.
	pageMark = "page"

	// mcpMark is the same field for a session `kubetower mcp` opened with a
	// code handed to it (IssueMCPCode): identity.Who.MCP.
	mcpMark = "mcp"

	// launchCodeBytes is the code's entropy: 256 bits, the size of every other
	// secret this package draws.
	launchCodeBytes = 32
)

// launchCodes are the unspent codes this process has minted, by digest.
type launchCodes struct {
	mu    sync.Mutex
	codes map[[sha256.Size]byte]launchCode
}

// launchCode is what is known about one unspent code: when it lapses, and
// whether it was minted for a native window rather than a browser.
type launchCode struct {
	lapses time.Time
	native bool
	// next is the console page the sign-in lands on, "" for the root
	// (IssuePageCode). Kept here, never read from the request.
	next string
	// mcp marks a code minted for `kubetower mcp` (IssueMCPCode).
	mcp bool
}

// IssueLaunchCode mints a single-use code for one window opening, which
// lapses after launchCodeLife. native marks the session it opens as the
// window's (identity.Who.Window). Refused where the shared account does not
// exist, since the session would be that account's.
func (a *Auth) IssueLaunchCode(native bool) (string, error) {
	return a.issueLaunchCode(launchCode{native: native})
}

// IssuePageCode mints a single-use code, as IssueLaunchCode does, for a
// desktop window that shows one console page alone: the sign-in it opens
// lands on next, an absolute path under /w/, and nowhere else. Its session is
// not the native window's.
func (a *Auth) IssuePageCode(next string) (string, error) {
	if !strings.HasPrefix(next, "/w/") || strings.ContainsAny(next, "\\#") || strings.IndexFunc(next, unicode.IsControl) >= 0 || uncleanSegment(next) {
		return "", errors.New("auth: a page code lands only on a window page of this console")
	}
	return a.issueLaunchCode(launchCode{next: next})
}

// uncleanSegment reports whether next's path holds a segment that path
// cleaning would rewrite: `.` or `..`, escaped or not, or an empty one (`//`,
// a trailing `/`). The redirect would clean it into another page than the one
// checked. A segment holding an escaped slash holds only names between them:
// no empty piece, no `.` or `..`.
func uncleanSegment(next string) bool {
	path, _, _ := strings.Cut(next, "?")
	for i, part := range strings.Split(path, "/") {
		if i == 0 {
			continue // before the leading slash
		}
		n, err := url.PathUnescape(part)
		if err != nil {
			return true
		}
		// An escaped slash stays inside its segment (a cluster's context
		// name), and each piece between them is a name too.
		for _, piece := range strings.Split(n, "/") {
			if piece == "" || piece == "." || piece == ".." {
				return true
			}
		}
	}
	return false
}

// ErrMCPOff is an MCP code asked for, or presented, while the Settings switch
// of `kubetower mcp` is off.
var ErrMCPOff = errors.New("the MCP server is off in Settings")

// AllowMCP installs the Settings switch of `kubetower mcp`, read whenever an
// MCP code is minted or spent. Called once, before serving, on the desktop.
func (a *Auth) AllowMCP(on func() bool) { a.mcpOn = on }

// RevokeMCPSessions installs when the Settings switch of `kubetower mcp` was
// last turned off, the zero time for never. Every MCP session issued at or
// before that second is refused as no session at all, so turning the switch
// off revokes every credential handed out before, and turning it on again
// brings none back. Called once, before serving, on the desktop.
func (a *Auth) RevokeMCPSessions(off func() time.Time) { a.mcpOff = off }

// mcpRevoked is whether c is an MCP session the switch revoked: issued no
// later than the second it was last turned off. A token's stamps are whole
// seconds, so a session issued in that same second is refused too.
func (a *Auth) mcpRevoked(c claims) bool {
	if c.opened != byMCP || a.mcpOff == nil {
		return false
	}
	off := a.mcpOff()
	return !off.IsZero() && !c.issued.After(off.Truncate(time.Second))
}

// mcpAllowed is whether the switch is installed and on.
func (a *Auth) mcpAllowed() bool { return a.mcpOn != nil && a.mcpOn() }

// IssueMCPCode mints a single-use code, as IssueLaunchCode does, for
// `kubetower mcp`: the session it opens is the shared account's, marked
// identity.Who.MCP. Refused with ErrMCPOff while the switch is off.
func (a *Auth) IssueMCPCode() (string, error) {
	if !a.mcpAllowed() {
		return "", ErrMCPOff
	}
	return a.issueLaunchCode(launchCode{mcp: true})
}

func (a *Auth) issueLaunchCode(c launchCode) (string, error) {
	if !a.OffersLaunch() {
		return "", errors.New("auth: no launch code here: not the desktop, or the shared account does not exist")
	}
	raw := make([]byte, launchCodeBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	code := base64.RawURLEncoding.EncodeToString(raw)

	now := a.now()
	a.launch.mu.Lock()
	defer a.launch.mu.Unlock()
	a.launch.prune(now)
	if len(a.launch.codes) >= maxLaunchCodes {
		return "", errors.New("auth: too many launch codes waiting to be used")
	}
	if a.launch.codes == nil {
		a.launch.codes = map[[sha256.Size]byte]launchCode{}
	}
	c.lapses = now.Add(launchCodeLife)
	a.launch.codes[sha256.Sum256([]byte(code))] = c
	return code, nil
}

// prune forgets every code that has lapsed. Called with the lock held.
func (l *launchCodes) prune(now time.Time) {
	for digest, c := range l.codes {
		if !now.Before(c.lapses) {
			delete(l.codes, digest)
		}
	}
}

// spendLaunchCode reports whether code is one this process minted, unspent and
// not lapsed, and spends it if so, answering what was minted with it: whether
// for a native window or `kubetower mcp`, and the page it lands on.
//
// The lookup is by SHA-256 digest, so what an attacker could time is the
// comparison of a hash they cannot steer towards a match.
func (a *Auth) spendLaunchCode(code string) (launchCode, bool) {
	if code == "" {
		return launchCode{}, false
	}
	digest := sha256.Sum256([]byte(code))
	now := a.now()
	a.launch.mu.Lock()
	defer a.launch.mu.Unlock()
	a.launch.prune(now)
	c, ok := a.launch.codes[digest]
	if !ok {
		return launchCode{}, false
	}
	delete(a.launch.codes, digest)
	return c, true
}

// LaunchSignIn is `GET /auth/launch?code=…`: the native window's arrival.
//
// A valid code from loopback opens a session and redirects to the root, so
// the window's history carries no code. Anything else lands on the sign-in
// page with the same response whichever check failed (spent, lapsed, from
// another launch, guessed, not from this machine).
//
// The log never carries the code, nor the query it arrived in.
func (a *Auth) LaunchSignIn(w http.ResponseWriter, r *http.Request) {
	// No cache may keep either answer, and no page reached from here may be
	// told the code's address. Set here too, so it holds without
	// internal/web in front.
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")

	// Defense in depth: where launches are not offered the route is not
	// registered; this stops a later mount bringing the account back.
	if !a.OffersLaunch() {
		http.NotFound(w, r)
		return
	}

	// Spent before the address is checked, so a code presented from the
	// wrong place is gone too: the window lands on the sign-in page and says
	// so, rather than racing whoever held its secret.
	spent, ok := a.spendLaunchCode(r.URL.Query().Get(LaunchCodeParam))
	native, next := spent.native, spent.next
	if ok && !fromLoopback(r) {
		a.refusals.say(a.now(), "launch-remote", "[auth] a window's one-time code was presented from %s, "+
			"which is not this machine; it is spent and no session was opened", r.RemoteAddr)
		ok = false
	}
	// An MCP code spent after the switch was turned off opens nothing: the
	// switch ends every MCP session at once, and one still on its way in.
	if ok && spent.mcp && !a.mcpAllowed() {
		a.refusals.say(a.now(), "launch-mcp", "[auth] an MCP sign-in was refused: the MCP server is off in Settings")
		ok = false
	}
	if !ok {
		a.refusals.say(a.now(), "launch", "[auth] a window sign-in was refused (a spent or lapsed code, "+
			"one from another launch, or none) from %s; sent to the sign-in page", a.clientLine(r))
		http.Redirect(w, r, LoginPath, http.StatusFound)
		return
	}

	now := a.now()
	opened := byLaunch
	switch {
	case spent.mcp:
		opened = byMCP
	case native:
		opened = byWindow
	case next != "":
		opened = byPage
	}
	token, c := a.mint(now, now, "", opened)
	http.SetCookie(w, a.sessionCookie(token, c, now))
	if spent.mcp {
		log.Printf("[auth] kubetower mcp signed in with a one-time code (%s)", a.cfg.User)
	} else if native {
		log.Printf("[auth] a native window signed in with a one-time code (%s)", a.cfg.User)
	} else if next != "" {
		log.Printf("[auth] a desktop window for one console page signed in with a one-time code (%s)", a.cfg.User)
	} else {
		log.Printf("[auth] a browser window this process opened signed in with a one-time code (%s)", a.cfg.User)
	}
	// Not afterLogin: its hook deletes the drawn first-run password once
	// somebody used it, and nobody has; a person who never saw it still needs
	// the file to open the console in a browser.
	//
	// A page code lands on the page it was minted for, kept with the code.
	if next == "" {
		next = "/"
	}
	http.Redirect(w, r, next, http.StatusFound)
}

// OfferLaunches says this console opens its own windows: the desktop profile.
// Called once, before the front door serves, never under --incluster. Off
// until called, so a profile that forgets has no launch route.
func (a *Auth) OfferLaunches() { a.launchOffered = true }

// OffersLaunch is whether a one-time launch code can be minted and spent here:
// launches offered, and the shared account they sign in as exists.
func (a *Auth) OffersLaunch() bool { return a.launchOffered && a.localAccount() }

// fromLoopback reports whether the request's connecting address is this
// machine's. RemoteAddr only: a forwarded header is chosen by the client.
func fromLoopback(r *http.Request) bool {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	return ap.Addr().Unmap().IsLoopback()
}
