package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestTheCleanUpIsCheckedByARealStart. ci.yml's go-windows job starts the
// tree's own kubetower.exe beside a released one set aside and a person's text
// file (#781). Its script is run here against a kubetower.exe that cleans up
// rightly and ones that do not, and against downloads that are not the
// release: only the first passes. What Windows and the real program do is the
// job's to say.
func TestTheCleanUpIsCheckedByARealStart(t *testing.T) {
	base := workflowJobs(t, "ci.yml")["go-windows"]
	if base == nil {
		t.Fatal("ci.yml has no go-windows job")
	}
	for _, problem := range cleanUpProblems(t, base) {
		t.Error(problem)
	}
}

// cleanUpProblems is what is wrong with the job's clean-up step;
// TestTheCleanUpRuleRefusesEachBreak holds it.
func cleanUpProblems(t *testing.T, job map[string]any) []string {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skipf("no bash here, so the clean-up step's script is UNCHECKED: %v", err)
	}
	i := stepWhere(job, runs("go build"))
	if i < 0 {
		return []string{"the go-windows job has no step that builds kubetower.exe and starts it"}
	}
	step := steps(job)[i]
	script, _ := step["run"].(string)
	env, _ := step["env"].(map[string]any)
	var problems []string
	if step["shell"] != "bash" {
		problems = append(problems, fmt.Sprintf("the clean-up step runs under shell %v, not bash", step["shell"]))
	}
	if v := fmt.Sprint(env["RELEASED"]); !regexp.MustCompile(`^\d+\.\d+\.\d+$`).MatchString(v) {
		problems = append(problems, fmt.Sprintf("the clean-up step takes release %q, not one fixed version", v))
	}
	if v := fmt.Sprint(env["RELEASED_SHA256"]); !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(v) {
		problems = append(problems, fmt.Sprintf("the clean-up step's RELEASED_SHA256 is %q, not a digest written there", v))
	}

	// The release: a zip whose kubetower.exe is not the one built below.
	var archive bytes.Buffer
	z := zip.NewWriter(&archive)
	w, err := z.Create("kubetower.exe")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("a released KubeTower")); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	release := archive.Bytes()

	stub := t.TempDir()
	for name, content := range map[string]string{
		// The last argument is the address, kept for the version it names.
		"curl": `while [ $# -gt 0 ]; do [ "$1" = -o ] && out=$2; url=$1; shift; done
echo "$url" > "$FAKES/url"
[ "$DOWNLOAD" = fails ] && exit 22
cat "$FAKES/$DOWNLOAD" > "$out"`,
		"unzip": `while [ $# -gt 0 ]; do [ "$1" = -d ] && d=$2; shift; done
printf 'a released KubeTower' > "$d/kubetower.exe"`,
		// The kubetower.exe it builds does CLEANS a moment after its start,
		// says it is done, then goes on running.
		"go": `while [ $# -gt 0 ]; do [ "$1" = -o ] && out=$2; shift; done
printf '#!/bin/sh\ncd "${0%%/*}" || exit 1\n/bin/sleep 0.1\n%s\n: > "$FAKES/done"\nexec /bin/sleep 5\n' "$CLEANS" > "$out"
chmod 755 "$out"`,
		// No real wait once that kubetower.exe is done.
		"sleep": `i=0; while [ ! -e "$FAKES/done" ] && [ $i -lt 500 ]; do i=$((i+1)); /bin/sleep 0.02; done
: > "$FAKES/done"`,
	} {
		if err := os.WriteFile(filepath.Join(stub, name), []byte("#!/bin/sh\n"+content+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	const rightly = "rm -f kubetower.exe.old kubetower.exe.2.old"
	for _, tc := range []struct {
		what, download, cleans string
		passes                 bool
	}{
		{"the start removes both executables and leaves the text file", "release", rightly, true},
		{"the start removes the text file too", "release", "rm -f kubetower.exe.old kubetower.exe.1.old kubetower.exe.2.old", false},
		{"the start changes the text file", "release", "echo x >> kubetower.exe.1.old; " + rightly, false},
		{"the start removes nothing", "release", ":", false},
		{"the start leaves kubetower.exe.old", "release", "rm -f kubetower.exe.2.old", false},
		{"the start stops at the text file", "release", "rm -f kubetower.exe.old", false},
		{"kubetower.exe does not start", "release", `: > "$FAKES/done"; exit 1`, false},
		{"the download is another file", "another", rightly, false},
		{"the download is empty", "empty", rightly, false},
		{"the download fails", "fails", rightly, false},
	} {
		dir := t.TempDir()
		for name, content := range map[string][]byte{"release": release, "another": append(slices.Clone(release), 0), "empty": nil} {
			if err := os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command(bash, "--noprofile", "--norc", "-eo", "pipefail", "-c", script)
		cmd.Env = append(os.Environ(), "PATH="+stub+string(os.PathListSeparator)+os.Getenv("PATH"),
			"FAKES="+dir, "DOWNLOAD="+tc.download, "CLEANS="+tc.cleans, "RUNNER_TEMP="+dir,
			fmt.Sprintf("RELEASED=%v", env["RELEASED"]), fmt.Sprintf("RELEASED_SHA256=%x", sha256.Sum256(release)))
		out, err := cmd.CombinedOutput()
		if passed := err == nil; passed != tc.passes {
			return append(problems, fmt.Sprintf("the clean-up step passed %v, want %v, when %s:\n%s", passed, tc.passes, tc.what, out))
		}
		want := fmt.Sprintf("https://github.com/thonicdev/kubetower/releases/download/%[1]v/kubetower-%[1]v-win-x64.zip\n", env["RELEASED"])
		if url, err := os.ReadFile(filepath.Join(dir, "url")); err != nil || string(url) != want {
			return append(problems, fmt.Sprintf("the clean-up step downloads %q (%v), want %q", url, err, want))
		}
	}
	return problems
}

// TestTheCleanUpRuleRefusesEachBreak: each way the step could pass without
// having seen the release, a start or the text file is refused.
func TestTheCleanUpRuleRefusesEachBreak(t *testing.T) {
	base := workflowJobs(t, "ci.yml")["go-windows"]
	raw, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string][2]string{
		"the digest not checked":        {`(cd "$d" && echo "$RELEASED_SHA256  released.zip" | sha256sum --check --strict)`, ":"},
		"a wrong digest let through":    {"sha256sum --check --strict)", "sha256sum --check --strict) || true"},
		"a failed download let through": {`-win-x64.zip"`, `-win-x64.zip" || exit 0`},
		"the text file not checked":     {`exe.1.old, a person's text file, is gone or changed after a start"; failed=1`, `exe.1.old, a person's text file, is gone or changed after a start"`},
		"the text file only there":      {`[ "$(cat "$d/kubetower.exe.1.old" 2>/dev/null)" != "my notes" ]`, `[ ! -e "$d/kubetower.exe.1.old" ]`},
		"the executables not checked":   {`is still there after a start"; failed=1`, `is still there after a start"`},
		"no wait for the last name":     {`[ -e "$d/kubetower.exe.old" ] || [ -e "$d/kubetower.exe.2.old" ] || break`, "break"},
		"exit 0":                        {`exit "$failed"`, "exit 0"},
		"the start left out":            {`KUBECONFIG="$d/kubeconfig" KT_STATE_DIR="$d/state" "$d/kubetower.exe" > /dev/null 2>&1 &`, ": &"},
	} {
		var job map[string]any
		if err := json.Unmarshal(raw, &job); err != nil {
			t.Fatal(err)
		}
		i := stepWhere(job, runs("go build"))
		if i < 0 {
			t.Fatal("no step runs go build")
		}
		step := steps(job)[i]
		script, _ := step["run"].(string)
		if strings.Count(script, change[0]) != 1 {
			t.Errorf("%s: the step does not hold %q once, so the break was not applied", name, change[0])
			continue
		}
		step["run"] = strings.Replace(script, change[0], change[1], 1)
		if len(cleanUpProblems(t, job)) == 0 {
			t.Errorf("%s: the step is accepted", name)
		}
	}
	for name, value := range map[string]string{"RELEASED": "latest", "RELEASED_SHA256": "$(cat checksums.txt)"} {
		var job map[string]any
		if err := json.Unmarshal(raw, &job); err != nil {
			t.Fatal(err)
		}
		steps(job)[stepWhere(job, runs("go build"))]["env"].(map[string]any)[name] = value
		if len(cleanUpProblems(t, job)) == 0 {
			t.Errorf("%s=%s: the step is accepted", name, value)
		}
	}
}
