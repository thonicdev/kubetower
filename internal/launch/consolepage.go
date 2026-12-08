package launch

import (
	"fmt"
	"log"
	"maps"
	"net/url"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/auth"
	"github.com/thonicdev/kubetower/internal/statefile"
	"github.com/thonicdev/kubetower/safego"
)

// A console page opened from the desktop's native window in the default
// browser, signed in (#321, #460). The browser has no session of its own, and
// the loopback desktop has no password, so it is handed one:
//
//   - **An allow-list of pages**, one today: a CNPG table alone
//     (`/w/c/<cluster>/x/cnpg/clusters/<namespace>/<name>/table?db=&schema=&table=`).
//     Its cluster is in the kubeconfig, each name fits; a cluster's name may
//     hold an escaped slash (EKS ARNs, OpenShift contexts). Anything else is
//     refused before a code exists.
//   - **Signed in by a one-time code bound to that page** (auth.IssuePageCode):
//     the sign-in lands on the page kept with the code, never on one the
//     request names.
//   - **The code is never on a command line**: it is written in a 0600 page
//     of the state directory that forwards to the sign-in, and the browser is
//     handed that page's file:// address, as a browser window's launch code is
//     (launchpage.go).
//   - Only while the console is in the native window: in a browser the page
//     opens in a tab of that browser, which is already signed in.

// consolePageAt is one allow-listed page, checked: its cluster and its
// canonical path and query.
type consolePageAt struct {
	cluster, path string
	query         url.Values
}

// maxPageName bounds a Postgres name in a page's query, in bytes.
const maxPageName = 63

// consolePage checks raw, a path and query the page asks for, against the
// allow-list, and returns it canonical.
func consolePage(raw string, known func(string) bool) (consolePageAt, error) {
	refused := func(why string) (consolePageAt, error) {
		return consolePageAt{}, fmt.Errorf("%w: %s", api.ErrInvalid, why)
	}
	if len(raw) > maxConsolePagePath || !strings.HasPrefix(raw, "/w/") || strings.ContainsAny(raw, "\\#") {
		return refused("not a page that opens signed in")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "" || u.Host != "" || u.User != nil || u.Opaque != "" {
		return refused("not a page that opens signed in")
	}
	parts := strings.Split(u.EscapedPath(), "/")
	// "", "w", "c", cluster, "x", "cnpg", "clusters", namespace, name, "table"
	if len(parts) != 10 || parts[1] != "w" || parts[2] != "c" || parts[4] != "x" || parts[5] != "cnpg" ||
		parts[6] != "clusters" || parts[9] != "table" {
		return refused("not a page that opens signed in")
	}
	var names [3]string
	for i, at := range []int{3, 7, 8} {
		n, err := url.PathUnescape(parts[at])
		if err != nil || !pageName(n, 253) || n == "." || n == ".." {
			return refused("not a page that opens signed in")
		}
		// A cluster is a kubeconfig context, and a context may hold a slash:
		// an EKS ARN ("arn:aws:eks:…:cluster/prod"), an OpenShift context
		// ("ns/api-host:6443/user"). It arrives escaped (%2F), stays inside
		// its segment and is escaped again in the canonical path. Each piece
		// between slashes is still a name, so nothing in it reads as a dot
		// segment or an empty one once decoded. A namespace and a CNPG
		// cluster's name never hold one.
		if i > 0 && strings.Contains(n, "/") {
			return refused("not a page that opens signed in")
		}
		for _, piece := range strings.Split(n, "/") {
			if piece == "" || piece == "." || piece == ".." {
				return refused("not a page that opens signed in")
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
	return consolePageAt{cluster: cluster, path: path, query: q}, nil
}

// pageName is a name that fits: not empty, at most max bytes, UTF-8, no
// control character.
func pageName(n string, max int) bool {
	return n != "" && len(n) <= max && utf8.ValidString(n) && strings.IndexFunc(n, unicode.IsControl) < 0
}

// address is the page's path and query, as the sign-in lands on it.
func (p consolePageAt) address() string { return p.path + "?" + p.query.Encode() }

// maxConsolePagePath bounds the path and query a page may ask for.
const maxConsolePagePath = 1024

// consolePages opens allow-listed console pages in the default browser,
// signed in: api.ConsolePages.
type consolePages struct {
	known func(cluster string) bool

	mu sync.Mutex
	// origin and mint are set once the console listens (pagesFor).
	origin string
	mint   func(next string) (string, error)
	// inWindow is the console being in the native window now (attach).
	inWindow bool
	// open hands the browser an address; openInDefaultBrowser outside tests.
	open func(address string)
	// dir is where the forwarding page is written; when "", where the default
	// browser can read it (defaultBrowserPageDir), else the state directory.
	dir string
}

func newConsolePages(known func(string) bool) *consolePages {
	return &consolePages{known: known, open: openInDefaultBrowser}
}

// pagesFor sets the console's origin and what mints a page code. Called once,
// before the native window is drawn.
func (c *consolePages) pagesFor(origin string, mint func(next string) (string, error)) {
	if c == nil || mint == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.origin, c.mint = origin, mint
}

// attach is the native window saying it is drawn (true) or has closed.
func (c *consolePages) attach(inWindow bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.inWindow = inWindow
}

// Available reports whether a page opens signed in: the console is in the
// desktop's own native window.
func (c *consolePages) Available() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.inWindow && c.mint != nil
}

// errNoConsolePage is the refusal where the console is not in the native
// window: the page opens in a tab of the browser it is in.
var errNoConsolePage = fmt.Errorf("%w: this console is not in the desktop window, so a page opens in a browser tab", api.ErrConflict)

// OpenConsolePage opens one allow-listed console page in the default browser,
// signed in by a one-time code bound to it.
func (c *consolePages) OpenConsolePage(path string) error {
	page, err := consolePage(path, c.known)
	if err != nil {
		return err
	}
	c.mu.Lock()
	origin, mint, inWindow, open, dir := c.origin, c.mint, c.inWindow, c.open, c.dir
	c.mu.Unlock()
	if !inWindow || mint == nil {
		return errNoConsolePage
	}
	code, err := mint(page.address())
	if err != nil {
		return fmt.Errorf("%w: the page could not be signed in (%v)", api.ErrConflict, err)
	}
	if dir == "" {
		dir = defaultBrowserPageDir()
	}
	if dir == "" {
		dir = statefile.Dir()
	}
	signIn := origin + auth.LaunchPath + "?" + url.Values{auth.LaunchCodeParam: {code}}.Encode()
	forwarding, err := writeLaunchPage(dir, signIn, time.Now())
	if err != nil {
		// The code lapses unspent: nothing else holds it.
		return fmt.Errorf("%w: the page that signs the browser in could not be written (%v)", api.ErrConflict, err)
	}
	safego.AfterFunc("console page: removing its launch page", launchPageLife, func() { _ = os.Remove(forwarding) })
	pendingPages.add(forwarding)
	log.Printf("[kubetower] opening %s in the browser, signed in", page.path)
	open(fileURL(forwarding))
	return nil
}

// startConsolePages is the console pages where a native window can be drawn
// (Windows and macOS), nil elsewhere.
func startConsolePages(known func(string) bool) *consolePages {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		return nil
	}
	return newConsolePages(known)
}

// setupConsolePages is pages as the API takes it: a nil interface, not a nil
// pointer in one, where there are none.
func setupConsolePages(pages *consolePages) api.ConsolePages {
	if pages == nil {
		return nil
	}
	return pages
}
