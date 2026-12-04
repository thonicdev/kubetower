package launch

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/hotbars"
	"github.com/thonicdev/kubetower/internal/statefile"
	"github.com/thonicdev/kubetower/internal/update"
)

type fakeConnections struct {
	contexts []string
	refuse   string
	off      []string
}

func (f *fakeConnections) Contexts() []string { return f.contexts }

func (f *fakeConnections) Disconnect(name string) error {
	if name == f.refuse {
		return errors.New("refused")
	}
	f.off = append(f.off, name)
	return nil
}

// A cluster removed from the rail is hidden on disk and disconnected in
// memory; after a restart it is disconnected again, so nothing asks it.
func TestARemovedClusterStaysDisconnectedAfterARestart(t *testing.T) {
	dir := t.TempDir()
	contexts := []string{"a", "b", "c"}
	if _, err := hotbars.New(dir, nil).Remove("b", contexts); err != nil {
		t.Fatal(err)
	}
	restarted := hotbars.New(dir, nil)
	conns := &fakeConnections{contexts: contexts}
	got := disconnectHidden(conns, restarted, false)
	if !slices.Equal(got, []string{"b"}) || !slices.Equal(conns.off, []string{"b"}) {
		t.Fatalf("disconnected %v (said %v), want [b]", conns.off, got)
	}
}

// Under the server profile a disconnect would be every person's: nothing.
func TestTheServerProfileDisconnectsNothingAtStartup(t *testing.T) {
	dir := t.TempDir()
	contexts := []string{"a", "b"}
	if _, err := hotbars.New(dir, nil).Remove("a", contexts); err != nil {
		t.Fatal(err)
	}
	conns := &fakeConnections{contexts: contexts}
	if got := disconnectHidden(conns, hotbars.New(dir, nil), true); len(got) != 0 || len(conns.off) != 0 {
		t.Fatalf("disconnected %v under the server profile", conns.off)
	}
}

// One refusal does not stop the others, and is not reported as done.
func TestARefusedDisconnectIsNotCountedAndTheOthersGoOn(t *testing.T) {
	dir := t.TempDir()
	contexts := []string{"a", "b", "c"}
	store := hotbars.New(dir, nil)
	for _, name := range []string{"a", "c"} {
		if _, err := store.Remove(name, contexts); err != nil {
			t.Fatal(err)
		}
	}
	conns := &fakeConnections{contexts: contexts, refuse: "a"}
	if got := disconnectHidden(conns, hotbars.New(dir, nil), false); !slices.Equal(got, []string{"c"}) {
		t.Fatalf("said %v, want [c]", got)
	}
}

// twoContexts writes a kubeconfig of the contexts a and b.
func twoContexts(t *testing.T) string {
	t.Helper()
	kubeconfig := filepath.Join(t.TempDir(), "config")
	body := `apiVersion: v1
kind: Config
clusters:
- name: a
  cluster: {server: "https://a.example:6443"}
- name: b
  cluster: {server: "https://b.example:6443"}
contexts:
- name: a
  context: {cluster: a, user: u}
- name: b
  context: {cluster: b, user: u}
users:
- name: u
  user: {token: TEST-TOKEN}
current-context: a
`
	if err := os.WriteFile(kubeconfig, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return kubeconfig
}

// Startup opens the rail through openRail: a cluster hidden in the state
// directory comes up disconnected in the real manager, the others connected.
func TestStartupLeavesAHiddenClusterDisconnected(t *testing.T) {
	state := t.TempDir()
	t.Setenv("KT_STATE_DIR", state)
	clusters, err := cluster.NewManager(twoContexts(t))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hotbars.New(state, nil).Remove("b", clusters.Contexts()); err != nil {
		t.Fatal(err)
	}
	openRail(clusters, false)
	if !clusters.Disconnected("b") || clusters.Disconnected("a") {
		t.Errorf("b disconnected %v, a disconnected %v: want b alone", clusters.Disconnected("b"), clusters.Disconnected("a"))
	}
}

// The profile the desktop starts with opens the rail through openRail, not
// openPreferences alone: a cluster removed before the start is disconnected
// in the profile's own manager.
func TestOpenProfileLeavesARemovedClusterDisconnected(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state")
	t.Setenv("HOME", dir)
	t.Setenv(statefile.EnvDir, state)
	t.Setenv(update.EnvEnabled, "off")
	t.Setenv(cluster.EnvKubeconfig, twoContexts(t))
	if _, err := hotbars.New(state, nil).Remove("b", []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}

	p, err := openProfile(false)
	if err != nil {
		t.Fatalf("openProfile(false): %v", err)
	}
	if !p.clusters.Disconnected("b") || p.clusters.Disconnected("a") {
		t.Errorf("b disconnected %v, a disconnected %v: want b alone, as Remove left it",
			p.clusters.Disconnected("b"), p.clusters.Disconnected("a"))
	}
}

// A tile only hidden in Arrange is asked again after a restart.
func TestAHiddenClusterIsConnectedAfterARestart(t *testing.T) {
	dir := t.TempDir()
	contexts := []string{"a", "b"}
	if _, err := hotbars.New(dir, nil).Hide("a", contexts); err != nil {
		t.Fatal(err)
	}
	conns := &fakeConnections{contexts: contexts}
	if got := disconnectHidden(conns, hotbars.New(dir, nil), false); len(got) != 0 {
		t.Fatalf("disconnected %v: a hide does not last past a restart", got)
	}
}
