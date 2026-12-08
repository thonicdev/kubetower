package launch

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/auth"
)

const tablePage = "/w/c/kind-demo/x/cnpg/clusters/db/pg/table?db=shop&schema=public&table=orders"

func knownDemo(c string) bool { return c == "kind-demo" }

func TestOnlyAnAllowListedPageOpensSignedIn(t *testing.T) {
	page, err := consolePage(tablePage, knownDemo)
	if err != nil {
		t.Fatalf("the table page was refused: %v", err)
	}
	if page.cluster != "kind-demo" || page.address() != tablePage {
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

func TestAConsolePageOpensInTheBrowserSignedInOnItsPage(t *testing.T) {
	var minted, opened []string
	mint := func(next string) (string, error) { minted = append(minted, next); return "c0de", nil }
	pages := newConsolePages(knownDemo)
	pages.open = func(address string) { opened = append(opened, address) }
	pages.dir = t.TempDir()

	// Not signed in anywhere yet: a tab of the browser the console is in.
	pages.attach(true)
	if err := pages.OpenConsolePage(tablePage); !errors.Is(err, api.ErrConflict) || pages.Available() {
		t.Fatalf("without a mint: %v, available %v", err, pages.Available())
	}
	pages.attach(false)
	pages.pagesFor("http://127.0.0.1:8080", mint)
	// Not in the native window: refused before a code is minted.
	if err := pages.OpenConsolePage(tablePage); !errors.Is(err, api.ErrConflict) || len(minted) != 0 || pages.Available() {
		t.Fatalf("outside the window: %v, minted %v", err, minted)
	}
	pages.attach(true)
	if !pages.Available() {
		t.Fatal("not available in the native window")
	}
	// A page off the list: no code, nothing opened.
	if err := pages.OpenConsolePage("/c/kind-demo/secrets"); !errors.Is(err, api.ErrInvalid) || len(minted) != 0 || len(opened) != 0 {
		t.Fatalf("off the list: %v, minted %v, opened %v", err, minted, opened)
	}

	if err := pages.OpenConsolePage("/w/c/kind-demo/x/cnpg/clusters/db/pg/table?table=orders&schema=public&db=shop"); err != nil {
		t.Fatal(err)
	}
	if len(minted) != 1 || minted[0] != tablePage {
		t.Fatalf("minted for %v, want the canonical page", minted)
	}
	// The browser is handed a local page, never the code itself.
	if len(opened) != 1 || !strings.HasPrefix(opened[0], "file://") || strings.Contains(opened[0], "c0de") {
		t.Fatalf("opened %v", opened)
	}
	u, err := url.Parse(opened[0])
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.FromSlash(strings.TrimPrefix(u.Path, "/"))
	if !filepath.IsAbs(path) {
		path = u.Path
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("the page is %v, want 0600", info.Mode().Perm())
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	signIn := "http://127.0.0.1:8080" + auth.LaunchPath + "?" + url.Values{auth.LaunchCodeParam: {"c0de"}}.Encode()
	if !strings.Contains(string(body), signIn) {
		t.Errorf("the page does not forward to %s:\n%s", signIn, body)
	}

	// A failed mint opens nothing.
	pages.pagesFor("http://127.0.0.1:8080", func(string) (string, error) { return "", errors.New("no") })
	if err := pages.OpenConsolePage(tablePage); !errors.Is(err, api.ErrConflict) || len(opened) != 1 {
		t.Errorf("a failed mint: %v, opened %d", err, len(opened))
	}
	// The native window closed: refused again.
	pages.pagesFor("http://127.0.0.1:8080", mint)
	pages.attach(false)
	if err := pages.OpenConsolePage(tablePage); !errors.Is(err, api.ErrConflict) || len(opened) != 1 {
		t.Errorf("after the window closed: %v, opened %d", err, len(opened))
	}
	var none *consolePages
	if none.Available() {
		t.Error("a nil set is available")
	}
}

// A cluster whose kubeconfig context holds a slash - an EKS ARN, an
// OpenShift context - opens its page, escaped in the canonical path.
func TestAClusterNameWithASlashOpensItsPage(t *testing.T) {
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
