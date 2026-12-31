package web

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/health"
)

// A console started with no kubeconfig refuses writes on a cluster of
// KT_READONLY_CLUSTERS once its file is there, and the page stops saying that
// the entry matches nothing.
func TestAReadOnlyClusterThatArrivesAfterTheStartIsReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	manager := cluster.NewWaitingManager(path)
	marks := manager.ReadOnlyMarkings("prod")
	server, err := New(Options{Clusters: manager, ReadOnly: marks.Has, ReadOnlyUnmatched: marks.Unmatched})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got := (apiProfile{server}).readOnly().Unmatched; !slices.Equal(got, []string{"prod"}) {
		t.Fatalf("unmatched %v with no kubeconfig, want prod", got)
	}

	body := `{"apiVersion":"v1","kind":"Config",
"clusters":[{"name":"c","cluster":{"server":"https://127.0.0.1:1"}}],
"users":[{"name":"u","user":{}}],
"contexts":[{"name":"prod","context":{"cluster":"c","user":"u"}},{"name":"dev","context":{"cluster":"c","user":"u"}}]}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if changed, err := manager.ReloadIfChanged(); !changed || err != nil {
		t.Fatalf("ReloadIfChanged: changed=%v err=%v", changed, err)
	}

	if ok, why := server.writable("prod"); ok || !strings.Contains(why, "read-only") {
		t.Errorf("prod: writable %v (%q), want refused", ok, why)
	}
	if ok, why := server.writable("dev"); !ok {
		t.Errorf("dev refused: %q", why)
	}
	if got := (apiProfile{server}).readOnly().Unmatched; len(got) != 0 {
		t.Errorf("unmatched %v, and prod is there", got)
	}
}

// Nothing a page or the health answer says of a kubeconfig that does not read
// repeats a value of it, wherever the file breaks.
func TestAKubeconfigThatDoesNotReadIsNeverQuoted(t *testing.T) {
	const token, password = "tok-Zq81invented", "pw-Zq82invented"
	for name, body := range map[string]string{
		"unclosed list":           "users:\n- name: [u\n  user:\n    token: " + token + "\n    password: " + password + "\n",
		"two values":              "users:\n- name: u\n  user:\n    token: a: " + token + "\n    password: " + password + "\n",
		"unknown alias":           "users:\n- name: u\n  user:\n    token: *" + token + "\n    password: *" + password + "\n",
		"a value for a list":      "apiVersion: v1\nkind: Config\nusers: " + token + "\ncontexts: " + password + "\n",
		"a value for a user":      "apiVersion: v1\nkind: Config\nusers:\n- name: u\n  user: " + token + " " + password + "\n",
		"another kind":            "apiVersion: v1\nkind: " + token + password + "\n",
		"another version":         "apiVersion: " + token + password + "\nkind: Config\n",
		"the value alone":         token + " " + password,
		"bytes that are not text": "users:\n  token: " + token + "\x00" + password + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			path := write(t, "config", body)
			manager := cluster.NewWaitingManager(path)
			problem := manager.Survey().Files[0].Problem
			if problem == "" {
				t.Fatal("this file reads: the case proves nothing")
			}
			t.Logf("the parser quotes a value: %v", strings.Contains(problem, token) || strings.Contains(problem, password))

			server, err := New(Options{Clusters: manager, Setup: SetupInfo{Kubeconfig: manager.Survey()}})
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			_, fail := apiClusters{server}.List(context.Background())
			if fail == nil {
				t.Fatal("the page says nothing of a file that does not read")
			}
			settings := apiSettings{s: server}
			said, err := json.Marshal([]any{fail, settings.Settings(), settings.KubeconfigContexts()})
			if err != nil {
				t.Fatal(err)
			}
			probe := health.New(health.Options{Clusters: manager, Kubeconfig: cluster.Kubeconfig{path}, StartsEmpty: true})
			all := string(said) + probe.Readiness(context.Background()).Reason
			if !strings.Contains(all, path) {
				t.Errorf("the file is not named: %s", all)
			}
			for _, value := range []string{token, password} {
				if strings.Contains(strings.ToLower(all), strings.ToLower(value)) {
					t.Errorf("a value of the file is shown: %s", all)
				}
			}
		})
	}
}
