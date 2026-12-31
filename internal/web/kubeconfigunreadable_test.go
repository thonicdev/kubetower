package web

// The landing page must not report an unreadable kubeconfig as an empty one.
//
// `Manager.Contexts()` is a bare walk of the merged config, so a file that
// failed to parse contributes nothing and zero comes back looking exactly like
// an operator who has never configured a cluster. The two need opposite acts:
// one writes a kubeconfig, the other fixes the one they have, at a line number
// the parser already named.
//
// The branch lives on the clusters endpoint, whose own contract
// (`internal/api/backend.go` on `Clusters.List`) says: *"The envelope's state covers
// reading the configuration - a KUBECONFIG naming five files, one of which
// cannot be parsed, is `unreadable` here, and that is a different fact from five
// clusters that are all down."*

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/cluster"
)

// A kubeconfig that parses and declares nothing. Valid YAML, valid Config, no
// contexts - the genuine "you have not set one up yet".
const emptyKubeconfig = `apiVersion: v1
kind: Config
clusters: []
contexts: []
users: []
`

// And one that does not parse at all. The shape a half-written merge or a
// truncated write leaves behind.
const brokenKubeconfig = `apiVersion: v1
kind: Config
contexts:
  - name: prod
   context: {cluster: c, user: u}
     bad indentation all the way down
`

// clustersOver builds a server over the kubeconfig files at paths, and returns
// the clusters endpoint's answer, with why there is none.
//
// Through `Server.Clusters`, the in-process door the macOS window's Cluster
// menu reads, which is `apiClusters.List` itself: every
// case below is then also a case of the menu's empty-versus-unreadable split.
func clustersOver(t *testing.T, paths ...string) ([]api.Cluster, *api.Failure, *api.Reason) {
	t.Helper()
	server, err := New(Options{Clusters: cluster.NewWaitingManager(paths...)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	items, fail := server.Clusters(context.Background())
	return items, fail, apiClusters{server}.WhyNone()
}

func write(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("writing %s: %v", name, err)
	}
	return path
}

func TestAKubeconfigThatWouldNotParseIsNotAKubeconfigWithNoClusters(t *testing.T) {
	good := write(t, "config", emptyKubeconfig)
	broken := write(t, "broken", brokenKubeconfig)

	items, fail, _ := clustersOver(t, good, broken)
	if fail == nil {
		t.Fatalf("List = %v, nil; a file that would not parse came back as an empty list, which is the whole finding", items)
	}
	if fail.State != api.StateUnreadable {
		t.Errorf("state = %q, want %q", fail.State, api.StateUnreadable)
	}
	if fail.Reason.Code != api.CodeUndecodable {
		t.Errorf("code = %q, want %q", fail.Reason.Code, api.CodeUndecodable)
	}
	// The path, because "a kubeconfig failed to parse" is not actionable when
	// KUBECONFIG names three files, and nothing the file holds.
	if !strings.HasPrefix(fail.Reason.Detail, broken+": line ") {
		t.Errorf("detail = %q, want %s and its line", fail.Reason.Detail, broken)
	}
	if strings.Contains(fail.Reason.Message, "restart") {
		t.Errorf("message = %q: a repaired file is read without a restart", fail.Reason.Message)
	}
}

// A repaired file has its clusters listed without a restart, and is no longer
// said to be unreadable.
func TestARepairedKubeconfigIsListedWithoutARestart(t *testing.T) {
	path := write(t, "config", brokenKubeconfig)
	manager := cluster.NewWaitingManager(path)
	server, err := New(Options{Clusters: manager, Setup: SetupInfo{Kubeconfig: manager.Survey()}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, fail := server.Clusters(context.Background()); fail == nil {
		t.Fatal("a file that does not parse was listed as an empty one")
	}
	if got := settingsInfoOf(server).KubeconfigFiles; len(got) != 1 || got[0] != path+" (not readable)" {
		t.Errorf("Settings names %q", got)
	}
	if err := os.WriteFile(path, []byte(oneContext), 0o600); err != nil {
		t.Fatal(err)
	}
	if changed, err := manager.ReloadIfChanged(); !changed || err != nil {
		t.Fatalf("ReloadIfChanged: changed=%v err=%v", changed, err)
	}
	items, fail := server.Clusters(context.Background())
	if fail != nil || len(items) != 1 || items[0].Name != "prod" {
		t.Errorf("List = %v, %+v, want prod", items, fail)
	}
	if got := settingsInfoOf(server).KubeconfigFiles; len(got) != 1 || got[0] != path {
		t.Errorf("Settings names %q, want the path alone", got)
	}
}

// The other half of the distinction. A kubeconfig that read perfectly well and
// declares no contexts is an empty list and not a failure, and reporting it as
// one would be the same collapse pointing the other way.
func TestAKubeconfigThatReadsAndDeclaresNothingIsStillEmpty(t *testing.T) {
	good := write(t, "config", emptyKubeconfig)

	items, fail, why := clustersOver(t, good)
	if fail != nil {
		t.Fatalf("List = _, %+v; nothing failed - there is genuinely no cluster configured", fail)
	}
	if len(items) != 0 {
		t.Errorf("List = %v, want none", items)
	}
	if why == nil || why.Code != api.CodeEmptyScope || why.Detail != good {
		t.Errorf("why = %+v, want a file with no context", why)
	}
}

// A file named by KUBECONFIG that is simply not there is skipped by the merge,
// exactly as kubectl skips it, and is not a problem. `Survey` keeps `Absent`
// apart from `Problem` for this reason and the branch has to honor it, or
// naming a path that does not exist yet would take the console down.
func TestAKubeconfigFileThatIsNotThereIsNotAFailure(t *testing.T) {
	good := write(t, "config", emptyKubeconfig)
	missing := filepath.Join(t.TempDir(), "never-written")

	if _, fail, _ := clustersOver(t, good, missing); fail != nil {
		t.Errorf("List = _, %+v; an absent file is skipped by the merge and is not a failure", fail)
	}
}

// No file at all is a third answer, neither a failure nor a file with nothing
// in it, and names where the kubeconfig is looked for.
func TestNoKubeconfigIsSaidAsSuch(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "never-written")
	items, fail, why := clustersOver(t, missing)
	if len(items) != 0 || fail != nil {
		t.Fatalf("List = %v, %+v, want an empty list", items, fail)
	}
	if why == nil || why.Code != api.CodeNoKubeconfig || why.Detail != missing {
		t.Errorf("why = %+v, want %s and %s", why, api.CodeNoKubeconfig, missing)
	}
}
