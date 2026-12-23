package runtimeinspect

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/extension"
)

// The end of a tool container's command: the timeout around it, or something
// else that stopped it.

// toolsEnd is one way a command ends: its exit code, how long it ran, and
// whether that is its own timeout.
type toolsEnd struct {
	code    int
	took    time.Duration
	timeout bool
}

// toolsEnds is each code at the limit, at the margin, just under it and early.
func toolsEnds(limit time.Duration) []toolsEnd {
	var ends []toolsEnd
	for _, code := range []int{124, 143} {
		ends = append(ends, toolsEnd{code, limit, true}, toolsEnd{code, limit - toolsTimeoutMargin, true},
			toolsEnd{code, limit - toolsTimeoutMargin - time.Millisecond, false}, toolsEnd{code, time.Second, false})
	}
	return ends
}

// execTakes makes every command of the test take d.
func execTakes(t *testing.T, d time.Duration) {
	t.Helper()
	was := sinceExec
	sinceExec = func(time.Time) time.Duration { return d }
	t.Cleanup(func() { sinceExec = was })
}

func TestAToolCommandTimedOutOnlyOnceItsLimitIsReached(t *testing.T) {
	tc := &extension.ToolContainer{Budget: extension.ToolBudgets[extension.ToolsProc]}
	const limit = 20 * time.Second
	argv := tc.Command(limit, "ls")
	for _, c := range toolsEnds(limit) {
		execTakes(t, c.took)
		if got := toolsTimedOut(tc, argv, time.Now(), c.code); got != c.timeout {
			t.Errorf("exit %d after %s: timed out %t", c.code, c.took, got)
		}
		if toolsTimedOut(nil, argv, time.Now(), c.code) {
			t.Errorf("exit %d after %s timed out without a tool container", c.code, c.took)
		}
	}
	execTakes(t, time.Hour)
	for _, code := range []int{0, 1, 127, 137} {
		if toolsTimedOut(tc, argv, time.Now(), code) {
			t.Errorf("exit %d timed out", code)
		}
	}
}

// The performance file's two commands: the listing and the read.
func TestThePerformanceFilesToolTimeoutIsATimeout(t *testing.T) {
	const path = "/proc/1/root/tmp/hsperfdata_app/1"
	for name, file := range map[string]string{"the listing": "", "the read": path} {
		for _, c := range toolsEnds(perfToolsTimeout) {
			h, tc := toolsPerfHost(t, "perf 1 "+path+"\njava 1\n", map[string][]byte{path: perfFile(t, "jdk21-g1")})
			argv, err := perfArgv(file, &tc)
			if err != nil {
				t.Fatal(err)
			}
			h.execs[strings.Join(argv, " ")] = execAnswer{res: extension.ExecResult{ExitCode: c.code}}
			execTakes(t, c.took)
			rec := post(t, h, perfPathPath+"?via=tools", "")
			if got := strings.Contains(rec.Body.String(), `"code":"`+CodeExecTimedOut+`"`); got != c.timeout ||
				got != (rec.Code == http.StatusGatewayTimeout) || rec.Code == http.StatusOK {
				t.Errorf("%s, exit %d after %s: answered %d %s", name, c.code, c.took, rec.Code, rec.Body)
			}
		}
	}
	// In the container itself, no code is a timeout.
	for _, code := range []int{124, 143} {
		h := perfHost(t, "", nil)
		h.execs[perfListArgv] = execAnswer{res: extension.ExecResult{ExitCode: code}}
		execTakes(t, time.Hour)
		if rec := post(t, h, perfPathPath, ""); strings.Contains(rec.Body.String(), CodeExecTimedOut) {
			t.Errorf("the container's own exit %d answered %d %s", code, rec.Code, rec.Body)
		}
	}
}

// A listing that ended with an error is not the whole list, whatever it printed.
func TestAPerformanceFileListingStoppedIsNotTheWholeList(t *testing.T) {
	const path = "/proc/1/root/tmp/hsperfdata_app/1"
	execTakes(t, time.Second)
	for _, res := range []extension.ExecResult{{ExitCode: 143}, {ExitCode: 137}, {ExitCode: 1}, {Truncated: true}} {
		for _, listing := range []string{"", "perf 1 " + path + "\njava 1\n"} {
			res.Stdout = []byte(listing)
			tools, tc := toolsPerfHost(t, "", map[string][]byte{path: perfFile(t, "jdk21-g1")})
			argv, err := perfArgv("", &tc)
			if err != nil {
				t.Fatal(err)
			}
			tools.execs[strings.Join(argv, " ")] = execAnswer{res: res}
			own := perfHost(t, "", nil)
			own.execs[perfListArgv] = execAnswer{res: res}
			for query, h := range map[string]*fakeHost{"?via=tools": tools, "": own} {
				rec := post(t, h, perfPathPath+query, "")
				if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), `"code":"`+CodePerfUnreadable+`"`) {
					t.Errorf("exit %d, cut %t, %q printed%s: answered %d %s", res.ExitCode, res.Truncated, listing, query, rec.Code, rec.Body)
				}
			}
		}
	}
}

// The Python view's three commands: the search, the stacks and the record. Each
// one that stopped is a timeout only once its limit is reached, and never a
// container with no Python process.
func TestAPythonCommandStoppedIsNeverAnAnswer(t *testing.T) {
	stacks := []string{"sh", "-c", pyspyStacksScript, "sh", "1", "14", "15"}
	for _, c := range []struct {
		name, path string
		limit      time.Duration
		argv       []string
		early      string // the code of an early stop
		printed    []string
	}{
		{"the search, stacks", pyStacksPath, pyspyStacksTimeout, []string{"sh", "-c", pyspyFind}, CodeProcessReadFailed,
			[]string{"", "@@scope 1\n", "@@scope 1\n@@python 1 0\n"}},
		{"the search, record", pyRecordPath + "?seconds=10&confirm=word", pyspyStacksTimeout, []string{"sh", "-c", pyspyFind},
			CodeProcessReadFailed, []string{"", "@@scope 1\n@@python 1 0\n"}},
		{"the stacks", pyStacksPath, pyspyStacksTimeout, stacks, CodeExecFailed, []string{"", "@@dump 1\n", "@@dump 1\n[{\"pid\""}},
		{"the record", pyRecordPath + "?seconds=10&confirm=word", 40 * time.Second,
			[]string{"sh", "-c", pyspyRecordScript, "sh", "10", "50", "1", "children"}, CodeRecordUnreadable,
			[]string{"", "@@record 1\n{\"shared\""}},
	} {
		for _, end := range toolsEnds(c.limit) {
			for _, printed := range c.printed {
				h, key := pyspyHost(t)
				h.execs[key(c.limit, c.argv...)] = execAnswer{res: extension.ExecResult{ExitCode: end.code, Stdout: []byte(printed)}}
				execTakes(t, end.took)
				want, status := c.early, http.StatusBadGateway
				if end.timeout {
					want, status = CodeExecTimedOut, http.StatusGatewayTimeout
				}
				rec := post(t, h, c.path, "")
				if rec.Code != status || !strings.Contains(rec.Body.String(), `"code":"`+want+`"`) {
					t.Errorf("%s, exit %d after %s, %q printed: answered %d %s", c.name, end.code, end.took, printed, rec.Code, rec.Body)
				}
			}
		}
	}
	h, key := pyspyHost(t)
	h.execs[key(pyspyStacksTimeout, "sh", "-c", pyspyFind)] =
		execAnswer{res: extension.ExecResult{Stdout: []byte("@@scope 1\n@@python 1 0\n"), Truncated: true}}
	if rec := post(t, h, pyStacksPath, ""); !strings.Contains(rec.Body.String(), `"code":"`+CodeProcessReadFailed+`"`) {
		t.Errorf("a search cut at the output bound answered %d %s", rec.Code, rec.Body)
	}
}

// The stacks read before the limit are kept, and the others said to be left.
func TestTheStacksReadBeforeTheLimitAreKept(t *testing.T) {
	h, key := pyspyHost(t)
	execTakes(t, pyspyStacksTimeout)
	h.execs[key(pyspyStacksTimeout, "sh", "-c", pyspyStacksScript, "sh", "1", "14", "15")] = execAnswer{res: extension.ExecResult{
		ExitCode: exitToolsTerminated,
		Stdout:   []byte("@@dump 1\n[{\"pid\":1,\"frames\":[]}]\n@@rc 0\n@@dump 14\n[{"),
	}}
	rec := post(t, h, pyStacksPath, "")
	got := decode[pyStacksAnswer](t, rec)
	if rec.Code != http.StatusOK || got.Threads != 1 || len(got.Processes) != 2 || !got.More || got.Processes[1].Problem != CodeExecFailed {
		t.Fatalf("answered %d %s", rec.Code, rec.Body)
	}
}

// endedStream is a streamer whose command ends with a code and writes nothing.
type endedStream int

func (c endedStream) ExecStream(*http.Request, string, extension.ExecQuery, io.Writer, int64) (extension.ExecStreamResult, error) {
	return extension.ExecStreamResult{ExitCode: int(c)}, nil
}

// A dump read back from a tool container, stopped before its first byte.
func TestAFileReadBackPastItsToolTimeoutIsATimeout(t *testing.T) {
	inner, _ := toolsDeadlines(heapReadTimeout, extension.MaxExecStreamTimeout)
	tc := &extension.ToolContainer{Name: "kt-tools-jvm-abcde", Budget: extension.ToolBudgets[extension.ToolsJVM]}
	for _, c := range toolsEnds(inner) {
		for _, tools := range []*extension.ToolContainer{tc, nil} {
			tg := target{cluster: "kind", namespace: "shop", name: "billing-0", container: "app", tools: tools}
			execTakes(t, c.took)
			rec := httptest.NewRecorder()
			streamFile(rec, httptest.NewRequest(http.MethodPost, "/", nil), endedStream(c.code), tg, "/tmp/kubetower-1.hprof", ".hprof", 0, 1<<20)
			want, status := CodeHeapDumpFailed, http.StatusBadGateway
			if tools != nil && c.timeout {
				want, status = CodeExecTimedOut, http.StatusGatewayTimeout
			}
			if rec.Code != status || !strings.Contains(rec.Body.String(), `"code":"`+want+`"`) {
				t.Errorf("exit %d after %s, tools %t: answered %d %s", c.code, c.took, tools != nil, rec.Code, rec.Body)
			}
		}
	}
}

// Against the real timeout, when KT_TEST_TOOLS_IMAGE is set: the pinned tools
// image, or the image it names, runs wrapped commands in a container with no
// network and 1 GiB. Skipped otherwise, as it pulls an image:
//
//	KT_TEST_TOOLS_IMAGE=pinned go test ./extras/runtimeinspect/ -run LiveToolsTimeout -v
func TestLiveToolsTimeout(t *testing.T) {
	image := os.Getenv("KT_TEST_TOOLS_IMAGE")
	if image == "" {
		t.Skip("KT_TEST_TOOLS_IMAGE names no tools image")
	}
	if image == "pinned" {
		image = defaultToolsImage
	}
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("no docker")
	}
	id, err := exec.Command("docker", "run", "-d", "--rm", "--memory=1g", "--network=none", "--entrypoint=sh", image, //nolint:gosec // the test's own image
		"-c", "sleep 120").Output()
	if err != nil {
		t.Fatal(err)
	}
	container := strings.TrimSpace(string(id))
	t.Cleanup(func() { _ = exec.Command("docker", "rm", "-f", container).Run() }) //nolint:gosec // the container just made
	tc := &extension.ToolContainer{Budget: extension.ToolBudgets[extension.ToolsProc]}
	for _, c := range []struct {
		name    string
		limit   time.Duration
		argv    []string
		timeout bool
	}{
		{"its limit reached", 2 * time.Second, []string{"sleep", "30"}, true},
		{"a SIGTERM after a second", 20 * time.Second, []string{"sh", "-c", "(sleep 1; kill -TERM $$) & exec sleep 30"}, false},
	} {
		argv := tc.Command(c.limit, c.argv...)
		started := time.Now()
		err := exec.Command("docker", append([]string{"exec", container}, argv...)...).Run() //nolint:gosec // the test's own arguments
		took := time.Since(started)
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("%s: %v", c.name, err)
		}
		t.Logf("%s, of %s: exit %d after %s", c.name, c.limit, exit.ExitCode(), took.Round(time.Millisecond))
		if got := toolsTimedOut(tc, argv, started, exit.ExitCode()); got != c.timeout {
			t.Errorf("%s: read as a timeout: %t", c.name, got)
		}
	}
}
