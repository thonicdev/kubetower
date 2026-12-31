package launch

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/thonicdev/kubetower/internal/cluster"
	"github.com/thonicdev/kubetower/internal/extras"
	"github.com/thonicdev/kubetower/internal/health"
	"github.com/thonicdev/kubetower/internal/hotbars"
	"github.com/thonicdev/kubetower/internal/statefile"
	"github.com/thonicdev/kubetower/internal/update"
)

// inAContainer answers inContainer for one test: the image runs these tests in
// a container, a computer does not.
func inAContainer(t *testing.T, yes bool) {
	t.Helper()
	was := inContainer
	inContainer = func() bool { return yes }
	t.Cleanup(func() { inContainer = was })
}

// startsWith is a home whose kubeconfig is as each case leaves it, and the file
// the console then waits for.
var startsWith = []struct {
	name  string
	start func(t *testing.T, home string) string
}{
	{"no ~/.kube", func(_ *testing.T, home string) string {
		return filepath.Join(home, ".kube", "config")
	}},
	{"an empty ~/.kube", func(t *testing.T, home string) string {
		if err := os.Mkdir(filepath.Join(home, ".kube"), 0o700); err != nil {
			t.Fatal(err)
		}
		return filepath.Join(home, ".kube", "config")
	}},
	{"a file that does not parse", func(t *testing.T, home string) string {
		path := filepath.Join(home, "broken")
		if err := os.WriteFile(path, []byte("contexts: [unclosed\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv(cluster.EnvKubeconfig, path)
		return path
	}},
	{"KUBECONFIG naming a missing file", func(t *testing.T, home string) string {
		path := filepath.Join(home, "elsewhere", "config")
		t.Setenv(cluster.EnvKubeconfig, path)
		return path
	}},
}

func aHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(cluster.EnvKubeconfig, "")
	t.Setenv(statefile.EnvDir, filepath.Join(home, "state"))
	t.Setenv(update.EnvEnabled, "off")
	return home
}

// A computer with no kubeconfig opens its console, and lists the clusters once
// the file is there; one taken off the rail before stays disconnected.
func TestTheDesktopStartsWithoutAKubeconfig(t *testing.T) {
	inAContainer(t, false)
	for _, tc := range startsWith {
		t.Run(tc.name, func(t *testing.T) {
			home := aHome(t)
			path := tc.start(t, home)
			if _, err := hotbars.New(filepath.Join(home, "state"), nil).Remove("b", []string{"a", "b"}); err != nil {
				t.Fatal(err)
			}

			p, err := openProfile(false)
			if err != nil {
				t.Fatalf("openProfile(false): %v", err)
			}
			if got := p.clusters.Contexts(); len(got) != 0 {
				t.Fatalf("contexts %v, want none", got)
			}

			body, err := os.ReadFile(twoContexts(t))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, body, 0o600); err != nil {
				t.Fatal(err)
			}
			if changed, err := p.clusters.ReloadIfChanged(); !changed || err != nil {
				t.Fatalf("ReloadIfChanged: changed=%v err=%v", changed, err)
			}
			if got := p.clusters.Contexts(); !slices.Equal(got, []string{"a", "b"}) {
				t.Errorf("contexts %v, want a and b", got)
			}
			if p.clusters.Disconnected("a") || !p.clusters.Disconnected("b") {
				t.Errorf("a disconnected %v, b disconnected %v: want b alone, off the rail",
					p.clusters.Disconnected("a"), p.clusters.Disconnected("b"))
			}
		})
	}
}

// In a container the same four are refused: an empty mount is a mistake to say.
func TestTheContainerStillRefusesToStartWithoutAKubeconfig(t *testing.T) {
	inAContainer(t, true)
	for _, tc := range startsWith {
		t.Run(tc.name, func(t *testing.T) {
			tc.start(t, aHome(t))
			if _, _, _, err := openClusters(false); err == nil {
				t.Error("the container started with no kubeconfig")
			}
		})
	}
}

// The same beside a file that stays broken: the cluster taken off the rail is
// not asked when its file arrives.
func TestARemovedClusterStaysDisconnectedBesideABrokenFile(t *testing.T) {
	inAContainer(t, false)
	home := aHome(t)
	broken, later := filepath.Join(home, "broken"), filepath.Join(home, "later")
	t.Setenv(cluster.EnvKubeconfig, broken+string(os.PathListSeparator)+later)
	if err := os.WriteFile(broken, []byte("contexts: [unclosed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := hotbars.New(filepath.Join(home, "state"), nil).Remove("b", []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	p, err := openProfile(false)
	if err != nil {
		t.Fatalf("openProfile(false): %v", err)
	}
	body, err := os.ReadFile(twoContexts(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(later, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if changed, err := p.clusters.ReloadIfChanged(); !changed || err == nil {
		t.Fatalf("ReloadIfChanged: changed=%v err=%v, want the change and the broken file said", changed, err)
	}
	if !p.clusters.Known("a") || p.clusters.Disconnected("a") || !p.clusters.Disconnected("b") {
		t.Errorf("contexts %v, a disconnected %v, b disconnected %v: want b alone, off the rail",
			p.clusters.Contexts(), p.clusters.Disconnected("a"), p.clusters.Disconnected("b"))
	}
}

// No cluster yet is ready on a computer alone.
func TestOnlyAComputerIsReadyWithNoCluster(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		container, inCluster bool
		ready                bool
	}{
		{"a computer", false, false, true},
		{"a container", true, false, false},
		{"a cluster", true, true, false},
		{"a cluster, no container seen", false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inAContainer(t, tc.container)
			path := filepath.Join(t.TempDir(), "config")
			probe := health.New(probeOptions(cluster.NewWaitingManager(path), cluster.Kubeconfig{path}, tc.inCluster))
			if got := probe.Readiness(context.Background()); got.OK != tc.ready {
				t.Errorf("ready=%v %q, want %v", got.OK, got.Reason, tc.ready)
			}
		})
	}
}

// An extras file of the oldest format is converted against the clusters there
// are, so not before the first ones are known: an extension turned off on every
// cluster would otherwise be on for good.
func TestAnOldExtrasFileWaitsForTheFirstClusters(t *testing.T) {
	inAContainer(t, false)
	extras.Register(extras.Extra{Key: "alfa", Label: "Alfa page", Summary: "A fixture page.", Needs: "nothing"})
	t.Cleanup(extras.Reset)
	t.Setenv(extras.EnvExtras, "")
	home := aHome(t)
	const old = `{"enabled":{"alfa":true},"off":{"a":{"alfa":true},"b":{"alfa":true}}}`
	path := filepath.Join(home, "state", extras.FileName)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	kubeconfig := filepath.Join(home, ".kube", "config")
	clusters := cluster.NewWaitingManager(kubeconfig)
	_, _, _, xtra := openRail(clusters, false)
	if got, err := os.ReadFile(path); err != nil || string(got) != old {
		t.Fatalf("the file with no cluster known is %q (%v), want it as it was", got, err)
	}

	body, err := os.ReadFile(twoContexts(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(kubeconfig), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(kubeconfig, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if changed, err := clusters.ReloadIfChanged(); !changed || err != nil {
		t.Fatalf("ReloadIfChanged: changed=%v err=%v", changed, err)
	}
	if xtra.Enabled("alfa") {
		t.Error("an extension turned off on every cluster came on")
	}
	if got, err := os.ReadFile(path); err != nil || string(got) == old {
		t.Errorf("the file was not converted: %q (%v)", got, err)
	}
}
