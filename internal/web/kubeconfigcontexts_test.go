package web

import (
	"encoding/json"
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

// kubeconfigNames is the list Settings › Clusters shows, one entry a row.
func kubeconfigNames(server *Server) string {
	var out []string
	for _, c := range (apiSettings{server}).KubeconfigContexts() {
		if c.Unreadable {
			out = append(out, "unreadable:"+c.File)
			continue
		}
		out = append(out, c.Name)
	}
	return strings.Join(out, ",")
}

// Settings › Clusters' list follows the kubeconfig the rail does: a context
// added after the start is listed once the manager has applied it, and a file
// that cannot be read is a row of its own, never a silent gap.
func TestTheKubeconfigListFollowsTheManagersKubeconfig(t *testing.T) {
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
	if got := kubeconfigNames(server); got != "prod" {
		t.Fatalf("contexts %q, want prod", got)
	}

	added := strings.Replace(oneContext, "contexts:\n", "contexts:\n- name: lab\n  context: {cluster: prod, user: u}\n", 1)
	if err := os.WriteFile(good, []byte(added), 0o600); err != nil {
		t.Fatal(err)
	}
	if changed, err := manager.ReloadIfChanged(); !changed || err != nil {
		t.Fatalf("ReloadIfChanged: changed=%v err=%v", changed, err)
	}
	if got := kubeconfigNames(server); got != "lab,prod" {
		t.Errorf("after the file changed: %q, want lab listed", got)
	}

	if err := os.WriteFile(broken, []byte(brokenKubeconfig), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := kubeconfigNames(server); got != "lab,prod,unreadable:"+broken {
		t.Fatalf("contexts %q, want lab and prod then the broken file", got)
	}
	for _, c := range (apiSettings{server}).KubeconfigContexts() {
		if c.Unreadable && (c.Name != "" || c.Server != "") {
			t.Errorf("unreadable row %+v, want the file alone", c)
		}
		if c.Unreadable != (c.Reason != nil) {
			t.Errorf("row %+v: a reason on the unreadable row and on no other", c)
		}
	}
}

// A broken file's row says where it breaks, and repeats nothing it holds; the
// good file beside it keeps its rows.
func TestAnUnreadableKubeconfigSaysWhyAndQuotesNothing(t *testing.T) {
	const token, password = "tok-Zq81invented", "pw-Zq82invented"
	for _, tc := range []struct{ name, body, want string }{
		{"a key at the wrong depth", "users:\n- name: u\n  user:\n    token: " + token + "\n   password: " + password + "\n", "Line 5: did not find expected key"},
		{"an unclosed list", "users:\n- name: [u\n  user:\n    token: " + token + "\n    password: " + password + "\n", "Line 3: did not find expected ',' or ']'"},
		{"an unknown alias", "users:\n- name: u\n  user:\n    token: *" + token + "\n    password: *" + password + "\n", "Not a kubeconfig"},
		{"a value for a list", "apiVersion: v1\nkind: Config\nusers: " + token + "\ncontexts: " + password + "\n", "Not a kubeconfig"},
		{"the value alone", token + " " + password, "Not a kubeconfig"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			good, broken := write(t, "config", oneContext), write(t, "broken", tc.body)
			manager := cluster.NewWaitingManager(good, broken)
			server, err := New(Options{Clusters: manager, Setup: SetupInfo{Kubeconfig: manager.Survey()}})
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			if got := kubeconfigNames(server); got != "prod,unreadable:"+broken {
				t.Fatalf("contexts %q, want prod then the broken file", got)
			}
			rows := (apiSettings{server}).KubeconfigContexts()
			reason := rows[len(rows)-1].Reason
			if reason == nil || reason.Detail != "" || !strings.HasPrefix(reason.Message, tc.want) {
				t.Fatalf("reason %+v, want %q…", reason, tc.want)
			}
			said, err := json.Marshal(rows)
			if err != nil {
				t.Fatal(err)
			}
			for _, value := range []string{token, password} {
				if strings.Contains(string(said), value) {
					t.Errorf("a value of the file is sent: %s", said)
				}
			}
		})
	}
}

// Breaking the only file leaves the contexts the manager kept listed, beside
// the file's unreadable row: the rail still shows those clusters connected,
// and the list keeps their rows and their Remove.
func TestBreakingTheOnlyFileKeepsItsContextsBesideTheUnreadableRow(t *testing.T) {
	path := write(t, "config", oneContext)
	manager, err := cluster.NewManager(path)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	server, err := New(Options{Clusters: manager, Setup: SetupInfo{Kubeconfig: cluster.Kubeconfig{path}.Survey()}})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := os.WriteFile(path, []byte(brokenKubeconfig), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.ReloadIfChanged(); err == nil {
		t.Fatal("a file that does not parse was read")
	}
	if got := kubeconfigNames(server); got != "prod,unreadable:"+path {
		t.Errorf("contexts %q, want prod beside the unreadable file", got)
	}
}
