package health

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/internal/cluster"
)

// Three reasons for a console with no cluster, three answers. On a computer it
// is ready all the same, as a restart would change nothing; elsewhere it is not.
func TestReadinessTellsWhyThereIsNoCluster(t *testing.T) {
	const parses = "apiVersion: v1\nkind: Config\n"
	for _, tc := range []struct{ name, body, reason string }{
		{"none", "", "no kubeconfig: "},
		{"not readable", "contexts: [unclosed\n", "the kubeconfig does not read: "},
		{"no context", parses, "declares no contexts"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config")
			if tc.body != "" {
				if err := os.WriteFile(path, []byte(tc.body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			opts := Options{Clusters: cluster.NewWaitingManager(path), Kubeconfig: cluster.Kubeconfig{path}}
			if got := New(opts).Readiness(context.Background()); got.OK {
				t.Errorf("ready outside a computer: %q", got.Reason)
			}
			opts.StartsEmpty = true
			got := New(opts).Readiness(context.Background())
			if !got.OK || !strings.Contains(got.Reason, tc.reason) {
				t.Errorf("ready=%v %q, want ready with %q", got.OK, got.Reason, tc.reason)
			}
		})
	}
}

// A computer's file that breaks while its clusters are in use is still said.
func TestAFileBrokenInUseIsDegradedOnAComputerToo(t *testing.T) {
	path := kubeconfigNaming(t, filepath.Join(t.TempDir(), "config"), "works")
	h := New(Options{Clusters: cluster.NewWaitingManager(path), Kubeconfig: cluster.Kubeconfig{path}, StartsEmpty: true})
	if err := os.WriteFile(path, []byte("contexts: [unclosed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := h.Readiness(context.Background()); got.OK || !strings.Contains(got.Reason, "no longer reads") {
		t.Errorf("ready=%v %q, want degraded", got.OK, got.Reason)
	}
}
