package launch

import (
	"fmt"
	"os"
	"testing"
)

// TestMain points the cache directory at one of this run's own. The console's
// start-up sweeps the AWS homes under it and marks itself live there
// (cluster.SweepAWSHomes), and tests here that open clusters would otherwise
// sweep and mark the developer's real ~/.cache/kubetower/aws, where a running
// KubeTower's homes are.
func TestMain(m *testing.M) {
	root, err := os.MkdirTemp("", "kubetower-launch-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "making the test's cache directory:", err)
		os.Exit(1)
	}
	_ = os.Setenv("XDG_CACHE_HOME", root)
	_ = os.Setenv("LocalAppData", root)
	code := m.Run()
	_ = os.RemoveAll(root)
	os.Exit(code)
}
