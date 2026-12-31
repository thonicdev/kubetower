package launch

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/thonicdev/kubetower/internal/cluster"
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
