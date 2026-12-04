package web

import (
	"os"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/cluster"
)

const oneContext = `apiVersion: v1
kind: Config
clusters:
- name: prod
  cluster: {server: "https://prod.example:6443"}
contexts:
- name: prod
  context: {cluster: prod, user: u}
users:
- name: u
  user: {token: t}
`

// Settings › General's list follows the files as the rail does: a context
// added after the start is listed, and a file that cannot be read is a row
// of its own, never a silent gap.
func TestTheKubeconfigListIsReadFromTheFilesAsTheyAreNow(t *testing.T) {
	good := write(t, "config", oneContext)
	// Readable at the start, broken afterwards: a manager does not start on a
	// file that will not parse.
	broken := write(t, "broken", emptyKubeconfig)
	manager, err := cluster.NewManager(good, broken)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	server, err := New(Options{Clusters: manager, Setup: SetupInfo{Kubeconfig: cluster.Kubeconfig{good, broken}.Survey()}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	names := func() []string {
		var out []string
		for _, c := range (apiSettings{server}).KubeconfigContexts() {
			if c.Unreadable {
				out = append(out, "unreadable:"+c.File)
				continue
			}
			out = append(out, c.Name)
		}
		return out
	}
	if got := strings.Join(names(), ","); got != "prod" {
		t.Fatalf("contexts %q, want prod", got)
	}
	if err := os.WriteFile(broken, []byte(brokenKubeconfig), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(names(), ","); got != "prod,unreadable:"+broken {
		t.Fatalf("contexts %q, want prod then the broken file", got)
	}

	added := strings.Replace(oneContext, "contexts:\n", "contexts:\n- name: lab\n  context: {cluster: prod, user: u}\n", 1)
	if err := os.WriteFile(good, []byte(added), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(names(), ","); got != "lab,prod,unreadable:"+broken {
		t.Errorf("after the file changed: %q, want lab listed", got)
	}
	for _, c := range (apiSettings{server}).KubeconfigContexts() {
		if c.Unreadable && (c.Name != "" || c.Server != "") {
			t.Errorf("unreadable row %+v, want the file alone", c)
		}
	}
}
