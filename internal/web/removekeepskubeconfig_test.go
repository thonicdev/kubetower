package web

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/internal/api"
	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/hotbars"
)

// removalServer is a server over kubeconfig whose rail is kept in state, as the
// desktop keeps it across restarts.
func removalServer(t *testing.T, kubeconfig, state string) *Server {
	t.Helper()
	manager, err := cluster.NewManager(kubeconfig)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	server, err := New(Options{Clusters: manager, Hotbars: hotbars.New(state, t.Logf)})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return server
}

func hiddenIn(t *testing.T, server *Server, name string) bool {
	t.Helper()
	listed, fail := apiClusters{server}.List(context.Background())
	if fail != nil {
		t.Fatalf("list: %+v", fail.Reason)
	}
	for _, entry := range listed {
		if entry.Name == name {
			return entry.Hidden
		}
	}
	t.Fatalf("%s is not listed: %+v", name, listed)
	return false
}

// Remove, as the rail tile's menu makes it - the tile hidden, the cluster
// disconnected - is the console's own preference: the kubeconfig is the same
// file, byte for byte and untouched, after it, after a restart and after the
// cluster is shown again; the removal survives the restart, and Reveal brings
// the tile back.
//
// It calls what the menu's two routes run (`POST /api/preferences/rail/hide`
// and `POST /api/c/{cluster}/disconnect` reach SetRailHidden and Connection),
// not the routes themselves. It holds Remove and Reveal only: Connect builds a
// client, and client-go may write a refreshed token back to the kubeconfig
// for a user whose auth-provider refreshes itself (the manager hands it the
// loading rules as ConfigAccess). Nothing tests that write-back, here or with
// Connect.
func TestRemovingAClusterLeavesTheKubeconfigByteIdentical(t *testing.T) {
	dir := t.TempDir()
	kubeconfig := filepath.Join(dir, "config")
	if err := os.WriteFile(kubeconfig, []byte(`apiVersion: v1
kind: Config
current-context: "prod"
clusters:
- name: remote
  cluster:
    server: https://prod.example:6443
- name: other
  cluster:
    server: https://staging.example:6443
contexts:
- name: "prod"
  context: {cluster: remote, user: none}
- name: "staging"
  context: {cluster: other, user: none}
users:
- name: none
  user: {token: none}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	// An old modification time, so a write made in the same second still shows.
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(kubeconfig, old, old); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(kubeconfig)
	if err != nil {
		t.Fatal(err)
	}
	same := func(when string) {
		t.Helper()
		after, err := os.ReadFile(kubeconfig)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(before, after) {
			t.Fatalf("%s the kubeconfig changed:\n%s", when, after)
		}
		info, err := os.Stat(kubeconfig)
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().Equal(old) {
			t.Fatalf("%s the kubeconfig was written: modified %s, was %s", when, info.ModTime(), old)
		}
	}

	state := filepath.Join(dir, "state")
	server := removalServer(t, kubeconfig, state)
	if err := (apiPrefs{server}).SetRailHidden("prod", true, true); err != nil {
		t.Fatal(err)
	}
	if _, fail := (apiClusters{server}).Connection(context.Background(), "prod", api.ActDisconnect); fail != nil {
		t.Fatalf("disconnect: %+v", fail.Reason)
	}
	same("after Remove,")

	restarted := removalServer(t, kubeconfig, state)
	if !hiddenIn(t, restarted, "prod") {
		t.Fatal("the removed cluster is back on the rail after a restart")
	}
	if hiddenIn(t, restarted, "staging") {
		t.Fatal("a cluster nobody removed is hidden")
	}
	same("after a restart,")

	if got := restarted.bars.Removed(restarted.clusters.Contexts()); len(got) != 1 || got[0] != "prod" {
		t.Fatalf("removed %v after a restart, want [prod]", got)
	}
	// Connect leaves a removed cluster disconnected and marked: only putting
	// it back on the rail (Reveal here) brings it back.
	_, _ = (apiClusters{restarted}).Connection(context.Background(), "prod", api.ActConnect)
	if got := restarted.bars.Removed(restarted.clusters.Contexts()); len(got) != 1 || got[0] != "prod" {
		t.Fatalf("removed %v after Connect, want [prod]", got)
	}
	same("after Connect,")
	if err := (apiPrefs{restarted}).SetRailHidden("prod", false, false); err != nil {
		t.Fatal(err)
	}
	if hiddenIn(t, restarted, "prod") {
		t.Fatal("Reveal left the cluster hidden")
	}
	if got := restarted.bars.Removed(restarted.clusters.Contexts()); len(got) != 0 {
		t.Fatalf("removed %v after Reveal, want none", got)
	}
	same("after Reveal,")
}
