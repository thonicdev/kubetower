package launch

import (
	"fmt"
	"log"
	"maps"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/auth"
)

// A console page in a tool window (#321): the same window as Hubble UI's or
// Whisker's - same opening, size, title, limit and closing - showing one page
// of this console, signed in. What it loosens, and what holds it:
//
//   - **An allow-list of pages**, one today: a CNPG table alone
//     (`/w/c/<cluster>/x/cnpg/clusters/<namespace>/<name>/table?db=&schema=&table=`).
//     Its cluster is in the kubeconfig, each name fits; a cluster's name may
//     hold an escaped slash (EKS ARNs, OpenShift contexts). Anything else is
//     refused before a code or a window exists.
//   - **Signed in by a one-time code bound to that page** (auth.IssuePageCode):
//     the sign-in lands on the page kept with the code, never on one the
//     request names.
//   - **It keeps to the page**: a main-frame load is allowed for the sign-in
//     hop and the page itself, on the console's origin, and for nothing else
//     (consolePageNavigation); another origin's address is handed to the
//     browser under the tool windows' budget.
//   - **A profile of its own**, never the console's nor the tools': the
//     session cookie lives in that window, and a tunnel's origin - on the same
//     loopback host, where a cookie ignores the port - never sees it.
//   - It closes with the console's window, and when its cluster leaves the
//     kubeconfig (toolWindows.sweep).

// consolePages is what a console page window needs of this process: the
// console's origin and the code that signs a window in on one page.
type consolePages struct {
	origin string
	mint   func(next string) (string, error)
}

// consolePageAt is one allow-listed page, checked: its cluster, its title and
// the canonical path and query the window keeps to, and the path's segments
// decoded, which a navigation is compared with whatever its escaping.
type consolePageAt struct {
	cluster, title, path string
	segments             []string
	query                url.Values
}

// maxPageName bounds a Postgres name in a page's query, in bytes.
const maxPageName = 63

// consolePage checks raw, a path and query the page asks for, against the
// allow-list, and returns it canonical.
func consolePage(raw string, known func(string) bool) (consolePageAt, error) {
	refused := func(why string) (consolePageAt, error) {
		return consolePageAt{}, fmt.Errorf("%w: %s", api.ErrInvalid, why)
	}
	if len(raw) > maxToolWindowPath || !strings.HasPrefix(raw, "/w/") || strings.ContainsAny(raw, "\\#") {
		return refused("not a page that opens in a window")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || u.Opaque != "" {
		return refused("not a page that opens in a window")
	}
	parts := strings.Split(u.EscapedPath(), "/")
	// "", "w", "c", cluster, "x", "cnpg", "clusters", namespace, name, "table"
	if len(parts) != 10 || parts[1] != "w" || parts[2] != "c" || parts[4] != "x" || parts[5] != "cnpg" ||
		parts[6] != "clusters" || parts[9] != "table" {
		return refused("not a page that opens in a window")
	}
	var names [3]string
	for i, at := range []int{3, 7, 8} {
		n, err := url.PathUnescape(parts[at])
		if err != nil || !pageName(n, 253) || n == "." || n == ".." {
			return refused("not a page that opens in a window")
		}
		// A cluster is a kubeconfig context, and a context may hold a slash:
		// an EKS ARN ("arn:aws:eks:…:cluster/prod"), an OpenShift context
		// ("ns/api-host:6443/user"). It arrives escaped (%2F), stays inside
		// its segment and is escaped again in the canonical path. Each piece
		// between slashes is still a name, so nothing in it reads as a dot
		// segment or an empty one once decoded. A namespace and a CNPG
		// cluster's name never hold one.
		if i > 0 && strings.Contains(n, "/") {
			return refused("not a page that opens in a window")
		}
		for _, piece := range strings.Split(n, "/") {
			if piece == "" || piece == "." || piece == ".." {
				return refused("not a page that opens in a window")
			}
		}
		names[i] = n
	}
	cluster, namespace, name := names[0], names[1], names[2]
	if known != nil && !known(cluster) {
		return refused("no cluster " + cluster + " in the kubeconfig")
	}
	q := u.Query()
	keys := slices.Sorted(maps.Keys(q))
	if !slices.Equal(keys, []string{"db", "schema", "table"}) {
		return refused("a table page names its database, schema and table, and nothing else")
	}
	for _, k := range keys {
		if len(q[k]) != 1 || !pageName(q[k][0], maxPageName) {
			return refused("a table page names its database, schema and table, and nothing else")
		}
	}
	path := "/w/c/" + url.PathEscape(cluster) + "/x/cnpg/clusters/" + url.PathEscape(namespace) + "/" +
		url.PathEscape(name) + "/table"
	return consolePageAt{
		cluster:  cluster,
		title:    "KubeTower · " + cluster + " · " + name + " · " + q.Get("schema") + "." + q.Get("table"),
		path:     path,
		segments: []string{"", "w", "c", cluster, "x", "cnpg", "clusters", namespace, name, "table"},
		query:    q,
	}, nil
}

// pageName is a name that fits: not empty, at most max bytes, UTF-8, no
// control character.
func pageName(n string, max int) bool {
	return n != "" && len(n) <= max && utf8.ValidString(n) && strings.IndexFunc(n, unicode.IsControl) < 0
}

// address is the page's path and query, as the sign-in lands on it.
func (p consolePageAt) address() string { return p.path + "?" + p.query.Encode() }

// consolePageNavigation decides a main-frame navigation in a console page
// window: the blank page a window starts on, the sign-in hop and the page
// itself, on the console's origin, load; anything else is canceled, and
// another origin's http or https address is handed to the browser.
func consolePageNavigation(origin string, page *consolePageAt, target string) (allow, handOut bool) {
	if target == "about:blank" {
		return true, false
	}
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false, false
	}
	if u.User != nil || u.Scheme+"://"+u.Host != origin {
		return false, true
	}
	switch {
	case u.Path == auth.LaunchPath:
		return true, false
	case samePath(u, page.segments) && maps.EqualFunc(u.Query(), page.query, slices.Equal):
		return true, false
	}
	return false, false
}

// samePath reports whether u's path is segments, each segment decoded on its
// own: an engine may escape a name otherwise than url.PathEscape does, and an
// escaped slash stays inside its segment.
func samePath(u *url.URL, segments []string) bool {
	parts := strings.Split(u.EscapedPath(), "/")
	if len(parts) != len(segments) {
		return false
	}
	for i, part := range parts {
		n, err := url.PathUnescape(part)
		if err != nil || n != segments[i] {
			return false
		}
	}
	return true
}

// navigationOf is the navigation decision of a window: a console page's
// when it shows one, a tool's otherwise.
func navigationOf(origin string, page *consolePageAt, target string) (allow, handOut bool) {
	if page != nil {
		return consolePageNavigation(origin, page, target)
	}
	return toolNavigation(origin, target)
}

// errNoConsolePage is the refusal where console pages do not open in a
// window: the page opens in a browser tab instead.
var errNoConsolePage = fmt.Errorf("%w: this console does not open its pages in a window of their own", api.ErrConflict)

// pagesFor sets what console page windows need. Called once, before the
// native window is drawn.
func (t *toolWindows) pagesFor(origin string, mint func(next string) (string, error)) {
	if t == nil || mint == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pages = &consolePages{origin: origin, mint: mint}
}

// OpenConsolePage opens one allow-listed console page, signed in, in a tool
// window.
func (t *toolWindows) OpenConsolePage(path string) error {
	page, err := consolePage(path, t.known)
	if err != nil {
		return err
	}
	t.mu.Lock()
	pages, host := t.pages, t.host
	t.mu.Unlock()
	if pages == nil {
		return errNoConsolePage
	}
	if host == nil {
		return errNoToolWindow
	}

	// The window's place is taken before its code is minted, so a refusal at
	// the limit leaves no code waiting.
	t.mu.Lock()
	if t.host == nil {
		t.mu.Unlock()
		return errNoToolWindow
	}
	if len(t.open) >= maxToolWindows {
		t.mu.Unlock()
		return fmt.Errorf("%w: %d tool windows are open; close one first", api.ErrConflict, maxToolWindows)
	}
	t.next++
	n := t.next
	// Opening until the window is asked for: a sweep while the code is minted
	// leaves the slot alone rather than forget it and close a window not yet
	// drawn, which the platform would then draw untracked.
	t.open[n] = toolWindowEntry{cluster: page.cluster, opening: true}
	host = t.host
	t.mu.Unlock()

	code, err := pages.mint(page.address())
	if err != nil {
		t.refused(n)
		return fmt.Errorf("%w: the window could not be signed in (%v)", api.ErrConflict, err)
	}
	// The cluster may have left the kubeconfig during the mint, the gap sweep
	// was kept out of: nothing is drawn for it. The code minted lapses unspent.
	if t.known != nil && !t.known(page.cluster) {
		t.refused(n)
		return fmt.Errorf("%w: no cluster %s in the kubeconfig", api.ErrConflict, page.cluster)
	}
	// The console's window may have closed during the mint too: attach(nil)
	// forgets every slot, this one included, so a slot gone means the host it
	// was taken on is gone, whatever was attached since. Nothing is drawn.
	t.mu.Lock()
	_, slotHeld := t.open[n]
	t.mu.Unlock()
	if !slotHeld {
		return errNoToolWindow
	}
	raw := pages.origin + auth.LaunchPath + "?" + url.Values{auth.LaunchCodeParam: {code}}.Encode()
	target := toolWindowTarget{URL: raw, Origin: pages.origin, Title: page.title, Page: &page}

	log.Printf("[kubetower] opening %s in a window (%s)", page.path, target.Title)
	if err := host.openToolWindow(n, target); err != nil {
		t.refused(n)
		return fmt.Errorf("%w: %v", api.ErrConflict, err)
	}
	// Asked for, and tracked: from here a sweep closes it like any other, so a
	// cluster that leaves between the checks above and now closes it at the
	// next sweep. The host is not held across openToolWindow, whose platform
	// side calls back into t; a console window that closes in that last gap
	// takes its tool windows with it, and the slot it forgot stays gone.
	t.mu.Lock()
	if entry, ok := t.open[n]; ok {
		entry.opening = false
		t.open[n] = entry
	}
	t.mu.Unlock()
	return nil
}
