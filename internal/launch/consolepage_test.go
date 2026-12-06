package launch

import (
	"errors"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/auth"
)

const tablePage = "/w/c/kind-demo/x/cnpg/clusters/db/pg/table?db=shop&schema=public&table=orders"

func knownDemo(c string) bool { return c == "kind-demo" }

func TestOnlyAnAllowListedPageOpensInAWindow(t *testing.T) {
	page, err := consolePage(tablePage, knownDemo)
	if err != nil {
		t.Fatalf("the table page was refused: %v", err)
	}
	if page.cluster != "kind-demo" || page.address() != tablePage || page.title != "KubeTower · kind-demo · pg · public.orders" {
		t.Errorf("read as %+v (%s)", page, page.address())
	}
	// Spelled otherwise, the same page: its query in another order.
	if p, err := consolePage("/w/c/kind-demo/x/cnpg/clusters/db/pg/table?table=orders&db=shop&schema=public", knownDemo); err != nil || p.address() != tablePage {
		t.Errorf("reordered query: %v %q", err, p.address())
	}
	for _, raw := range []string{
		"",
		"/",
		"/c/kind-demo/pods",
		"/settings/general",
		"/w/c/kind-demo/x/cnpg",
		"/w/c/kind-demo/x/argocd/clusters/db/pg/table?db=a&schema=b&table=c",
		"/w/c/kind-demo/x/cnpg/clusters/db/pg/table",
		"/w/c/kind-demo/x/cnpg/clusters/db/pg/table?db=a&schema=b",
		"/w/c/kind-demo/x/cnpg/clusters/db/pg/table?db=a&schema=b&table=c&next=/",
		"/w/c/kind-demo/x/cnpg/clusters/db/pg/table?db=a&db=b&schema=b&table=c",
		"/w/c/kind-demo/x/cnpg/clusters/db/pg/table?db=&schema=b&table=c",
		"/w/c/kind-demo/x/cnpg/clusters/db/pg/table?db=" + strings.Repeat("a", 64) + "&schema=b&table=c",
		"/w/c/kind-demo/x/cnpg/clusters/db/pg/table?db=a%0A&schema=b&table=c",
		"/w/c/kind-demo/x/cnpg/clusters/db/pg/table/more?db=a&schema=b&table=c",
		"/w/c/kind-demo/x/cnpg/clusters/db%2Fx/pg/table?db=a&schema=b&table=c",
		"/w/c/kind-demo/x/cnpg/clusters/../pg/table?db=a&schema=b&table=c",
		"/w/c/kind-demo/x/cnpg/clusters/db/./table?db=a&schema=b&table=c",
		"/w/c/kind-demo/x/cnpg/clusters/%2e%2e/pg/table?db=a&schema=b&table=c",
		"/w/c/kind-demo/x/cnpg/clusters/db/%2E/table?db=a&schema=b&table=c",
		"/w/c/../x/cnpg/clusters/db/pg/table?db=a&schema=b&table=c",
		"/w/c/other/x/cnpg/clusters/db/pg/table?db=a&schema=b&table=c",
		"//evil.example/w/c/kind-demo/x/cnpg/clusters/db/pg/table?db=a&schema=b&table=c",
		"http://127.0.0.1:1/w/c/kind-demo/x/cnpg/clusters/db/pg/table?db=a&schema=b&table=c",
		"/w/c/kind-demo/x/cnpg/clusters/db/pg/table?db=a&schema=b&table=c#x",
		"/w/c/kind-demo/x/cnpg/clusters/db/pg/table\\?db=a&schema=b&table=c",
	} {
		if _, err := consolePage(raw, knownDemo); !errors.Is(err, api.ErrInvalid) {
			t.Errorf("%q: %v, want ErrInvalid", raw, err)
		}
	}
}

func TestAConsolePageWindowKeepsToItsPage(t *testing.T) {
	page, err := consolePage(tablePage, knownDemo)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "http://127.0.0.1:8080"
	for _, c := range []struct {
		target         string
		allow, handOut bool
	}{
		{"about:blank", true, false},
		{origin + auth.LaunchPath + "?code=abc", true, false},
		{origin + tablePage, true, false},
		{origin + "/w/c/kind-demo/x/cnpg/clusters/db/pg/table?schema=public&table=orders&db=shop", true, false},
		{origin + "/w/c/kind-demo/x/cnpg/clusters/db/pg/table?db=shop&schema=public&table=users", false, false},
		{origin + "/", false, false},
		{origin + "/c/kind-demo/secrets", false, false},
		{origin + auth.LoginPath, false, false},
		{"http://127.0.0.1:8091/", false, true},
		{"https://example.com/", false, true},
		{"http://user@127.0.0.1:8080" + tablePage, false, true},
		{"file:///etc/passwd", false, false},
		{"javascript:alert(1)", false, false},
	} {
		allow, handOut := navigationOf(origin, &page, c.target)
		if allow != c.allow || handOut != c.handOut {
			t.Errorf("%s: allow %v hand out %v, want %v %v", c.target, allow, handOut, c.allow, c.handOut)
		}
	}
	// A cluster whose name url.PathEscape escapes: its page loads, however
	// the engine escapes it, and another cluster's does not.
	odd := func(c string) bool { return c == "my cluster" || c == "café" || c == "a!'()*b" }
	for _, c := range []struct{ name, spelled string }{
		{"my cluster", "my%20cluster"},
		{"café", "caf%C3%A9"},
		{"café", "caf%c3%a9"},
		{"a!'()*b", "a%21%27%28%29%2Ab"},
		{"a!'()*b", "a!'()*b"},
	} {
		raw := "/w/c/" + url.PathEscape(c.name) + "/x/cnpg/clusters/db/pg/table?db=shop&schema=public&table=orders"
		p, err := consolePage(raw, odd)
		if err != nil {
			t.Fatalf("%q: %v", c.name, err)
		}
		for _, target := range []string{origin + p.address(), origin + "/w/c/" + c.spelled + "/x/cnpg/clusters/db/pg/table?db=shop&schema=public&table=orders"} {
			if allow, _ := navigationOf(origin, &p, target); !allow {
				t.Errorf("%s: the page of %q was canceled", target, c.name)
			}
		}
		if allow, _ := navigationOf(origin, &p, origin+tablePage); allow {
			t.Errorf("%q: another cluster's page loads", c.name)
		}
	}
	// An escaped slash stays inside its segment.
	if allow, _ := navigationOf(origin, &page, origin+"/w/c/kind-demo/x/cnpg/clusters/db%2Fpg/table?db=shop&schema=public&table=orders"); allow {
		t.Error("an escaped slash loads the page")
	}
	// A tool's window keeps the tools' rule.
	if allow, _ := navigationOf("http://127.0.0.1:8091", nil, "http://127.0.0.1:8091/anything"); !allow {
		t.Error("a tool window no longer keeps to its own origin")
	}
}

func TestAConsolePageOpensSignedInOnItsPage(t *testing.T) {
	tw := newToolWindows(&fakeTunnels{}, knownDemo)
	var minted []string
	mint := func(next string) (string, error) { minted = append(minted, next); return "c0de", nil }

	// No pages set: the page opens in a tab instead.
	tw.attach(&fakeHost{})
	if err := tw.OpenConsolePage(tablePage); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("without pages: %v, want ErrConflict", err)
	}

	tw = newToolWindows(&fakeTunnels{}, knownDemo)
	tw.pagesFor("http://127.0.0.1:8080", mint)
	// No native window: refused before a code is minted.
	if err := tw.OpenConsolePage(tablePage); !errors.Is(err, api.ErrConflict) || len(minted) != 0 {
		t.Fatalf("without a window: %v, minted %v", err, minted)
	}
	host := &fakeHost{}
	tw.attach(host)
	// A page off the list: no code, no window.
	if err := tw.OpenConsolePage("/c/kind-demo/secrets"); !errors.Is(err, api.ErrInvalid) || len(minted) != 0 || len(host.opened) != 0 {
		t.Fatalf("off the list: %v, minted %v, opened %v", err, minted, host.opened)
	}

	if err := tw.OpenConsolePage("/w/c/kind-demo/x/cnpg/clusters/db/pg/table?table=orders&schema=public&db=shop"); err != nil {
		t.Fatal(err)
	}
	if len(minted) != 1 || minted[0] != tablePage {
		t.Fatalf("minted for %v, want the canonical page", minted)
	}
	target := host.opened[1]
	u, err := url.Parse(target.URL)
	if err != nil || u.Path != auth.LaunchPath || u.Query().Get(auth.LaunchCodeParam) != "c0de" || target.Origin != "http://127.0.0.1:8080" {
		t.Errorf("opened %+v", target)
	}
	if target.Page == nil || target.Page.address() != tablePage || target.Title != "KubeTower · kind-demo · pg · public.orders" {
		t.Errorf("the window's page %+v, title %q", target.Page, target.Title)
	}

	// A failed mint opens nothing.
	tw.pagesFor("http://127.0.0.1:8080", func(string) (string, error) { return "", errors.New("no") })
	if err := tw.OpenConsolePage(tablePage); !errors.Is(err, api.ErrConflict) || len(host.opened) != 1 {
		t.Errorf("a failed mint: %v, opened %d", err, len(host.opened))
	}
}

func TestAConsolePageWindowClosesWithItsClusterAndCountsTowardsTheLimit(t *testing.T) {
	clusters := map[string]bool{"kind-demo": true}
	var mu sync.Mutex
	known := func(c string) bool { mu.Lock(); defer mu.Unlock(); return clusters[c] }
	tw := newToolWindows(&fakeTunnels{}, known)
	minted := 0
	tw.pagesFor("http://127.0.0.1:8080", func(string) (string, error) { minted++; return "c", nil })
	host := &fakeHost{}
	tw.attach(host)
	for i := range maxToolWindows {
		if err := tw.OpenConsolePage(tablePage); err != nil {
			t.Fatalf("window %d: %v", i+1, err)
		}
	}
	if err := tw.OpenConsolePage(tablePage); !errors.Is(err, api.ErrConflict) || minted != maxToolWindows {
		t.Fatalf("past the limit: %v, %d codes minted for %d windows", err, minted, maxToolWindows)
	}
	// No tunnel, and its cluster still there: it stays.
	if n := tw.sweep(); n != 0 {
		t.Fatalf("swept %d with the cluster known", n)
	}
	mu.Lock()
	delete(clusters, "kind-demo")
	mu.Unlock()
	if n := tw.sweep(); n != maxToolWindows || len(host.closed) != maxToolWindows {
		t.Fatalf("swept %d, closed %v once the cluster left", n, host.closed)
	}
	// Closing with the console: no window opens from then on.
	mu.Lock()
	clusters["kind-demo"] = true
	mu.Unlock()
	tw.attach(nil)
	if err := tw.OpenConsolePage(tablePage); !errors.Is(err, api.ErrConflict) {
		t.Error("a page opened with the console's window closed")
	}
}

// A mint that fails gives its slot back: failures never count towards the
// limit, so the window after them still opens.
func TestAFailedMintGivesItsSlotBack(t *testing.T) {
	tw := newToolWindows(&fakeTunnels{}, knownDemo)
	fail := true
	tw.pagesFor("http://127.0.0.1:8080", func(string) (string, error) {
		if fail {
			return "", errors.New("no")
		}
		return "c", nil
	})
	host := &fakeHost{}
	tw.attach(host)
	for i := range maxToolWindows {
		if err := tw.OpenConsolePage(tablePage); !errors.Is(err, api.ErrConflict) {
			t.Fatalf("failed mint %d: %v, want ErrConflict", i+1, err)
		}
	}
	fail = false
	if err := tw.OpenConsolePage(tablePage); err != nil {
		t.Fatalf("after %d failed mints: %v", maxToolWindows, err)
	}
	if len(host.opened) != 1 {
		t.Errorf("opened %d windows, want 1", len(host.opened))
	}
}

// A sweep during the mint neither forgets the slot nor closes a window not
// yet drawn. Where the cluster left the kubeconfig meanwhile, no window is
// drawn at all; where it stayed, the window opens tracked, and a later sweep
// closes it once the cluster leaves.
func TestASweepDuringTheMintNeverLeavesAWindowUntracked(t *testing.T) {
	clusters := map[string]bool{"kind-demo": true}
	var mu sync.Mutex
	known := func(c string) bool { mu.Lock(); defer mu.Unlock(); return clusters[c] }
	tw := newToolWindows(&fakeTunnels{}, known)
	leave := true
	swept := -1
	tw.pagesFor("http://127.0.0.1:8080", func(string) (string, error) {
		if leave {
			mu.Lock()
			delete(clusters, "kind-demo")
			mu.Unlock()
		}
		swept = tw.sweep()
		return "c", nil
	})
	host := &fakeHost{}
	tw.attach(host)

	if err := tw.OpenConsolePage(tablePage); !errors.Is(err, api.ErrConflict) {
		t.Fatalf("a cluster gone during the mint: %v, want ErrConflict", err)
	}
	if swept != 0 || len(host.opened) != 0 || len(host.closed) != 0 || len(tw.open) != 0 {
		t.Fatalf("a cluster gone during the mint: swept %d, opened %v, closed %v, tracked %v",
			swept, host.opened, host.closed, tw.open)
	}

	mu.Lock()
	clusters["kind-demo"] = true
	mu.Unlock()
	leave = false
	if err := tw.OpenConsolePage(tablePage); err != nil {
		t.Fatal(err)
	}
	if swept != 0 || len(host.opened) != 1 || len(tw.open) != 1 {
		t.Fatalf("a cluster kept: swept %d, opened %v, tracked %v", swept, host.opened, tw.open)
	}
	mu.Lock()
	delete(clusters, "kind-demo")
	mu.Unlock()
	if n := tw.sweep(); n != 1 || len(host.closed) != 1 {
		t.Errorf("once the cluster left: swept %d, closed %v", n, host.closed)
	}
}

// The console's window closing during the mint (attach(nil)) leaves nothing
// to draw on: no window is asked of the host that is gone, nor of one attached
// in its place, and no slot is left behind.
func TestAConsoleWindowClosedDuringTheMintDrawsNothing(t *testing.T) {
	for _, reattach := range []bool{false, true} {
		tw := newToolWindows(&fakeTunnels{}, knownDemo)
		host, next := &fakeHost{}, &fakeHost{}
		tw.pagesFor("http://127.0.0.1:8080", func(string) (string, error) {
			tw.attach(nil)
			if reattach {
				tw.attach(next)
			}
			return "c", nil
		})
		tw.attach(host)
		if err := tw.OpenConsolePage(tablePage); err == nil {
			t.Errorf("reattached %v: a window closed during the mint opened one", reattach)
		}
		if len(host.opened) != 0 || len(next.opened) != 0 || len(tw.open) != 0 {
			t.Errorf("reattached %v: opened %v then %v, tracked %v", reattach, host.opened, next.opened, tw.open)
		}
	}
}

// A console page window's request for a new window goes to the browser only
// for another origin; the console's own origin is refused, as a navigation to
// it is. A tool's request keeps going to the browser.
func TestANewWindowFromAConsolePageNeverHandsOutItsOwnOrigin(t *testing.T) {
	page, err := consolePage(tablePage, knownDemo)
	if err != nil {
		t.Fatal(err)
	}
	const origin = "http://127.0.0.1:8080"
	for target, want := range map[string]bool{
		origin + "/c/kind-demo/pods": false,
		origin + tablePage:           false,
		origin + auth.LaunchPath:     false,
		"https://cloudnative-pg.io/": true,
		"http://127.0.0.1:30001/":    true,
		"javascript:alert(1)":        false,
	} {
		if got := newWindowHandOut(origin, &page, target); got != want {
			t.Errorf("page window, %s: hand out = %v, want %v", target, got, want)
		}
	}
	if !newWindowHandOut(origin, nil, origin+"/anything") {
		t.Error("a tool window's new-window request is no longer handed out")
	}
}

// A cluster whose kubeconfig context holds a slash - an EKS ARN, an
// OpenShift context - opens its page in a window, escaped in the canonical
// path, and a navigation to that path keeps to it.
func TestAClusterNameWithASlashOpensInAWindow(t *testing.T) {
	const arn = "arn:aws:eks:eu-west-1:123456789012:cluster/prod"
	const openshift = "shop/api-ocp-example-com:6443/alice"
	known := func(c string) bool { return c == arn || c == openshift }
	for _, cluster := range []string{arn, openshift} {
		raw := "/w/c/" + url.PathEscape(cluster) + "/x/cnpg/clusters/db/pg/table?db=shop&schema=public&table=orders"
		page, err := consolePage(raw, known)
		if err != nil {
			t.Fatalf("%s: refused: %v", cluster, err)
		}
		if page.cluster != cluster || page.address() != raw || !strings.Contains(page.path, "%2F") {
			t.Errorf("%s: read as %+v (%s)", cluster, page, page.address())
		}
		const origin = "http://127.0.0.1:8080"
		if allow, _ := navigationOf(origin, &page, origin+raw); !allow {
			t.Errorf("%s: the page's own address does not load in its window", cluster)
		}
	}
	// A slash is kept only between two names: no empty piece and no dot
	// piece once decoded, whatever the kubeconfig holds (nil knows every
	// cluster).
	for _, cluster := range []string{"arn//prod", "arn/../prod", "arn/./prod", "/prod", "prod/"} {
		raw := "/w/c/" + url.PathEscape(cluster) + "/x/cnpg/clusters/db/pg/table?db=a&schema=b&table=c"
		if _, err := consolePage(raw, nil); !errors.Is(err, api.ErrInvalid) {
			t.Errorf("%q: %v, want ErrInvalid", raw, err)
		}
	}
	// Still a cluster of this kubeconfig.
	if _, err := consolePage("/w/c/"+url.PathEscape("arn:aws:eks:eu-west-1:123456789012:cluster/other")+
		"/x/cnpg/clusters/db/pg/table?db=a&schema=b&table=c", known); !errors.Is(err, api.ErrInvalid) {
		t.Errorf("an unknown cluster with a slash: %v, want ErrInvalid", err)
	}
}
