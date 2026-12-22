package runtimeinspect

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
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
			// The container's own root: the same, but that /tmp may be a link.
			want := c.want
			if name == "a linked /tmp" {
				want = "x"
			}
			if out, code := runScript(t, pauseScript, "7", root, root); out != want || (code == 0) != (want != "") {
				t.Errorf("in the container's own root: %q, exit %d", out, code)
			}
		})
	}
}

// Both listings skip a file reached through a link, on the file or its
// directory; a tool container's, on /tmp too, which leads out of the target's
// root there and nowhere else in the container's own.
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
			if got := strings.Contains(out, "perf 7 "); got != (c.listed || name == "a linked /tmp") {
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

// Both listings say what a file's process is: a java, OpenJ9, another
// launcher's JVM, no JVM, or nothing where it could not be read; and nothing
// of a process that is no java and has no file.
func TestTheListingsTellWhatAFilesProcessIs(t *testing.T) {
	needSh(t)
	const mapped = "7f00-7f01 r-xp 00000000 08:01 12 "
	const hotspot, j9 = mapped + "/opt/jdk/lib/server/libjvm.so\n", mapped + "/opt/j9/lib/default/libj9vm29.so\n"
	procs := map[string]struct{ exe, maps, kind string }{
		"11": {"/opt/jdk/bin/java", hotspot, "java"},
		"12": {"/opt/j9/bin/java", mapped + "/lib/libc.so\n" + j9, "j9"},
		"13": {"/usr/bin/jsvc", mapped + "/lib/libc.so\n" + hotspot, "jvm"},
		"14": {"/bin/sh", mapped + "/lib/libc.so\n", "nojvm"},
		"15": {"", "", ""},             // its executable and its mappings unreadable
		"16": {"/usr/bin/app", "", ""}, // its mappings alone
		"17": {"/usr/bin/jsvc", mapped + "/opt/j9/lib/j9vm/libjvm.so\n" + j9, "j9"},
		"18": {"", mapped + "/lib/libc.so\n" + hotspot, ""}, // its executable alone
		// A path is the rest of the line, whatever it holds.
		"21": {"/opt/my jdk/launch", mapped + "/lib/libc.so\n" + mapped + "/opt/my jdk/lib/server/libjvm.so\n", "jvm"},
		"22": {"/opt/my j9/launch", mapped + "/lib/libc.so\n" + mapped + "/opt/my j9/lib/libj9vm29.so\n", "j9"},
		"23": {"/usr/bin/jsvc", mapped + "/opt/jdk/lib/server/libjvm.so (deleted)\n", "jvm"},
		"24": {"/usr/bin/jsvc", mapped + "/opt/a\\040b  c\\012d/libjvm.so\n", "jvm"},
		"25": {"/usr/bin/app", mapped + "/opt/libjvm.so notes/data\n", "nojvm"},
	}
	for name, script := range map[string]string{"the container's": perfListScript, "the tool container's": perfToolsListScript} {
		root := t.TempDir()
		for pid, p := range procs {
			dir := filepath.Join("proc", pid)
			at := filepath.Join(dir, "root")
			if script == perfListScript {
				at = ""
			}
			tree(t, root, map[string]string{filepath.Join(at, "tmp/hsperfdata_app", pid): "x", filepath.Join(dir, "comm"): "x"})
			if p.exe != "" {
				links(t, root, map[string]string{filepath.Join(dir, "exe"): p.exe})
			}
			if p.maps != "" {
				tree(t, root, map[string]string{filepath.Join(dir, "maps"): p.maps})
			}
		}
		// No file: a JVM of another launcher is not listed.
		links(t, root, map[string]string{"proc/20/exe": "/usr/bin/jsvc"})
		tree(t, root, map[string]string{"proc/20/maps": hotspot})
		if script == perfListScript {
			script = underRoot(script, root)
		} else {
			script = strings.ReplaceAll(script, "/proc", root+"/proc")
		}
		out, code := runScript(t, script)
		got := map[string]string{}
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			if kind, pid, _ := strings.Cut(line, " "); kind != "perf" {
				got[pid] = kind
			}
		}
		want := map[string]string{}
		for pid, p := range procs {
			if p.kind != "" {
				want[pid] = p.kind
			}
		}
		if code != 0 || !reflect.DeepEqual(got, want) {
			t.Errorf("%s listing told %v, want %v:\n%s", name, got, want, out)
		}
	}
}

// A JVM killed and not yet reaped is a zombie: its file stays, with the last
// figures it had, and is not one of a live JVM. The state is read after the
// command's name, which may hold a parenthesis. It is the first thread's: a
// JVM whose main thread has ended runs on in the others.
func TestTheListingSkipsAZombiesFile(t *testing.T) {
	needSh(t)
	root := t.TempDir()
	for pid, stat := range map[string]string{
		"7":  "7 (java) Z 1 7 7 0 -1 4227084 0\n",
		"8":  "8 (java) S 1 8 8 0 -1 4194304 0\n",
		"9":  "9 (a) Z b) S 1 9 9 0 -1 4194304 0\n",
		"10": "10 (a) S b) Z 1 10 10 0 -1 4227084 0\n",
		"11": "",
		"12": "12 (jvm) Z 1 12 12 0 -1 4227084 0\n",
		"13": "13 (jvm) Z 1 13 13 0 -1 4227084 0\n",
		"14": "14 (jvm) Z 1 14 14 0 -1 4227084 0\n",
	} {
		tree(t, root, map[string]string{"tmp/hsperfdata_app/" + pid: "x", filepath.Join("proc", pid, "comm"): "x"})
		if stat != "" {
			tree(t, root, map[string]string{filepath.Join("proc", pid, "stat"): stat})
		}
	}
	tree(t, root, map[string]string{
		"proc/12/task/12/stat": "12 (jvm) Z 1 12 12 0 -1 4227084 0\n",
		"proc/12/task/15/stat": "15 (a) Z b) S 1 12 12 0 -1 4194304 0\n",
		"proc/13/task/13/stat": "13 (jvm) Z 1 13 13 0 -1 4227084 0\n",
		// A thread that went while it was read is not a live one.
		"proc/14/task/14/stat": "14 (jvm) Z 1 14 14 0 -1 4227084 0\n",
		"proc/14/task/16/stat": "",
	})
	out, code := runScript(t, underRoot(perfListScript, root))
	for pid, listed := range map[string]bool{"7": false, "8": true, "9": true, "10": false, "11": true,
		"12": true, "13": false, "14": false} {
		if got := strings.Contains(out, "perf "+pid+" "); code != 0 || got != listed {
			t.Errorf("process %s: listed %t, want %t:\n%s", pid, got, listed, out)
		}
	}
}
