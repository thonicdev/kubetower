package runtimeinspect

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// tree writes each file of files, by its path under root.
func tree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for path, body := range files {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// links makes each link of links, by its path under root, to its target.
func links(t *testing.T, root string, links map[string]string) {
	t.Helper()
	for path, target := range links {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, full); err != nil {
			t.Fatal(err)
		}
	}
}

// runScript runs script in a real sh with args, and answers what it printed
// and its exit code.
func runScript(t *testing.T, script string, args ...string) (string, int) {
	t.Helper()
	out, err := exec.Command("sh", append([]string{"-c", script, "sh"}, args...)...).Output()
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		return string(out), exit.ExitCode()
	case err != nil:
		t.Fatal(err)
	}
	return string(out), 0
}

// underRoot is script with /tmp and /proc under root.
func underRoot(script, root string) string {
	return strings.NewReplacer("/tmp", root+"/tmp", "/proc", root+"/proc").Replace(script)
}

func needSh(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
}

// The pause read takes a regular file under the root, through no link: not
// /tmp, not the hsperfdata_ directory, not the file.
func TestThePauseReadFollowsNoLink(t *testing.T) {
	needSh(t)
	for name, c := range map[string]struct {
		files, links map[string]string
		want         string
	}{
		"a file":             {files: map[string]string{"tmp/hsperfdata_app/7": "data"}, want: "data"},
		"a linked file":      {files: map[string]string{"x/7": "x"}, links: map[string]string{"tmp/hsperfdata_app/7": "../../x/7"}},
		"a linked directory": {files: map[string]string{"x/7": "x"}, links: map[string]string{"tmp/hsperfdata_app": "../x"}},
		"a linked /tmp":      {files: map[string]string{"x/hsperfdata_app/7": "x"}, links: map[string]string{"tmp": "x"}},
		"nothing":            {files: map[string]string{"tmp/hsperfdata_app/8": "x"}},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			tree(t, root, c.files)
			links(t, root, c.links)
			out, code := runScript(t, pauseScript, "7", root)
			if c.want != "" && (code != 0 || out != c.want) || c.want == "" && (code != 3 || out != "") {
				t.Errorf("%q, exit %d", out, code)
			}
		})
	}
}

// Both listings skip a file reached through a link, on the file, its
// directory or /tmp.
func TestTheListingsSkipALinkedFile(t *testing.T) {
	needSh(t)
	for name, c := range map[string]struct {
		files, links map[string]string
		listed       bool
	}{
		"a file":             {files: map[string]string{"tmp/hsperfdata_app/7": "x"}, listed: true},
		"a linked file":      {files: map[string]string{"x/7": "x"}, links: map[string]string{"tmp/hsperfdata_app/7": "../../x/7"}},
		"a linked directory": {files: map[string]string{"x/7": "x"}, links: map[string]string{"tmp/hsperfdata_app": "../x"}},
		"a linked /tmp":      {files: map[string]string{"x/hsperfdata_app/7": "x"}, links: map[string]string{"tmp": "x"}},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			tree(t, root, c.files)
			links(t, root, c.links)
			if err := os.MkdirAll(filepath.Join(root, "proc", "7"), 0o755); err != nil {
				t.Fatal(err)
			}
			out, _ := runScript(t, underRoot(perfListScript, root))
			if got := strings.Contains(out, "perf 7 "); got != c.listed {
				t.Errorf("the listing: %q", out)
			}
			// From a tool container: the same tree under /proc/7/root.
			tools := t.TempDir()
			tree(t, filepath.Join(tools, "proc", "7", "root"), c.files)
			links(t, filepath.Join(tools, "proc", "7", "root"), c.links)
			out, _ = runScript(t, strings.ReplaceAll(perfToolsListScript, "/proc", tools+"/proc"))
			if got := strings.Contains(out, "perf 7 "); got != c.listed {
				t.Errorf("the tools listing: %q", out)
			}
		})
	}
}
