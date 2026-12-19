package runtimeinspect

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thonicdev/kubetower/extension"
)

// The pyspy-* testdata are real: the three scripts of pyspy.go, run as written
// in a tool container of the kubetower-tools image (py-spy 0.4.4) as root with
// SYS_PTRACE, beside python:3.10-slim to python:3.14-slim, each running a
// worker thread in a loop and a main thread that sleeps; beside
// python:3.13-slim that started two Python children (`-children`); beside a
// target of uid 1000 from a tool container of the same uid, which keeps no
// capability (`-denied`); and on the tool container's own sleep and a pid that
// does not exist (`-unreadable`).

var pythonVersions = []string{"3.10", "3.11", "3.12", "3.13", "3.14"}

func TestEveryPythonVersionsDumpIsGroupedByStack(t *testing.T) {
	for _, v := range pythonVersions {
		t.Run(v, func(t *testing.T) {
			found := parsePyFound(readTestdata(t, "pyspy-find-"+v+".txt"))
			if found.scope != "1" || len(found.processes) != 1 || found.processes[0].pid != 1 {
				t.Fatalf("found %+v", found)
			}
			out := readDumps(parsePyspySections(readTestdata(t, "pyspy-dump-"+v+".txt"), "@@dump"), map[int]int{1: 0})
			if out.Threads != 2 || len(out.Processes) != 1 || out.Processes[0].Problem != "" || out.Processes[0].Threads != 2 {
				t.Fatalf("read %+v", out)
			}
			worker, main := groupOf(out, "worker"), groupOf(out, "MainThread")
			if worker == nil || main == nil || worker.Count != 1 || main.Count != 1 {
				t.Fatalf("groups %+v", out.Groups)
			}
			if f := worker.Frames; len(f) < 3 || (f[0].Name != "work" && f[0].Name != "leaf") || !strings.HasSuffix(f[len(f)-1].Name, "_bootstrap") ||
				f[len(f)-1].File != "threading.py" || !strings.HasSuffix(f[len(f)-1].Path, "/threading.py") || f[len(f)-1].Line == 0 {
				t.Errorf("worker's frames %+v", f)
			}
			if f := main.Frames; len(f) != 1 || f[0].Name != "<module>" || f[0].File != "<string>" || f[0].Line == 0 {
				t.Errorf("main's frames %+v", f)
			}
		})
	}
}

func groupOf(out pyStacksAnswer, thread string) *PyStackGroup {
	for i, g := range out.Groups {
		if containsString(g.Threads, thread) {
			return &out.Groups[i]
		}
	}
	return nil
}

func TestEveryPythonVersionsRecordIsAFlameGraph(t *testing.T) {
	for _, v := range pythonVersions {
		t.Run(v, func(t *testing.T) {
			sections := parsePyspySections(readTestdata(t, "pyspy-record-"+v+".txt"), "@@record")
			if len(sections) != 1 || sections[0].rc != 0 || sections[0].pid != 1 {
				t.Fatalf("sections %+v", sections)
			}
			out, err := readRecord(sections[0].body)
			if err != nil {
				t.Fatal(err)
			}
			// The main thread is seen running in some records, waking from its sleep.
			if out.Samples == 0 || out.Root.Total != out.Samples || out.Errors != 0 || out.Threads < 1 || out.Threads > 2 {
				t.Fatalf("record %+v", out)
			}
			// Python 3.10 names a method without its class.
			path := flamePath(out.Root, "Thread._bootstrap", "Thread._bootstrap_inner", "Thread.run", "work")
			if v == "3.10" {
				path = flamePath(out.Root, "_bootstrap", "_bootstrap_inner", "run", "work")
			}
			if path == nil {
				t.Errorf("no path to work: %s", flameText(out.Root))
			}
			checkTotals(t, out.Root)
		})
	}
}

// flamePath is the node reached through names from root's children, nil when
// one is missing.
func flamePath(root *FlameNode, names ...string) *FlameNode {
	n := root
	for _, name := range names {
		var next *FlameNode
		for _, c := range n.Children {
			if c.Name == name {
				next = c
			}
		}
		if next == nil {
			return nil
		}
		n = next
	}
	return n
}

func flameText(n *FlameNode) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// checkTotals asserts every node holds at least its children and its own.
func checkTotals(t *testing.T, n *FlameNode) {
	t.Helper()
	sum := n.Self
	for i, c := range n.Children {
		sum += c.Total
		if i > 0 && c.Total > n.Children[i-1].Total {
			t.Errorf("%s's children are not largest first", n.Name)
		}
		checkTotals(t, c)
	}
	if sum > n.Total {
		t.Errorf("%s holds %d samples and its children and itself %d", n.Name, n.Total, sum)
	}
}

func TestAProcessWithPythonChildrenIsReadWithThem(t *testing.T) {
	found := parsePyFound(readTestdata(t, "pyspy-find-children.txt"))
	if roots := found.roots(); len(roots) != 1 || roots[0] != 1 {
		t.Errorf("roots %v", roots)
	}
	if tree := found.tree(1); len(tree) != 3 || tree[1] != 14 || tree[2] != 15 {
		t.Errorf("tree %v", tree)
	}
	if tree := found.tree(14); len(tree) != 1 {
		t.Errorf("a child's tree %v", tree)
	}
	out := readDumps(parsePyspySections(readTestdata(t, "pyspy-dump-children.txt"), "@@dump"), map[int]int{1: 0, 14: 1, 15: 1})
	if len(out.Processes) != 3 || out.Processes[1].Parent != 1 || out.Threads != 3 {
		t.Fatalf("read %+v", out)
	}
	// The two children run the same code: one group, both processes.
	var twins *PyStackGroup
	for i, g := range out.Groups {
		if g.Count == 2 {
			twins = &out.Groups[i]
		}
	}
	// A child's thread has no name in py-spy's dump: it is named by its id.
	if twins == nil || len(twins.PIDs) != 2 || twins.PIDs[0] != 14 || twins.PIDs[1] != 15 ||
		len(twins.Threads) != 2 || twins.Threads[0] != "thread 14" {
		t.Errorf("groups %+v", out.Groups)
	}
	sections := parsePyspySections(readTestdata(t, "pyspy-record-children.txt"), "@@record")
	record, err := readRecord(sections[0].body)
	if err != nil {
		t.Fatal(err)
	}
	parent := flamePath(record.Root, "process 1")
	if parent == nil || !strings.HasPrefix(parent.File, "python -u -c") || strings.Contains(parent.File, "\n") {
		t.Fatalf("the parent's frame: %s", flameText(record.Root))
	}
	if flamePath(record.Root, "process 1", "process 14") == nil || flamePath(record.Root, "process 1", "process 15") == nil {
		t.Errorf("the children are not under their parent: %s", flameText(record.Root))
	}
	checkTotals(t, record.Root)
}

func TestPyspysRefusalsAreNamed(t *testing.T) {
	denied := readDumps(parsePyspySections(readTestdata(t, "pyspy-dump-denied.txt"), "@@dump"), nil)
	if p := denied.Processes; len(p) != 1 || p[0].Problem != CodePtraceDenied || !strings.HasPrefix(p[0].Detail, "Permission Denied") {
		t.Errorf("denied %+v", denied.Processes)
	}
	unreadable := readDumps(parsePyspySections(readTestdata(t, "pyspy-dump-unreadable.txt"), "@@dump"), nil)
	if p := unreadable.Processes; len(p) != 2 || p[0].Problem != CodePythonUnsupported ||
		p[0].Detail != "Failed to find python version from target process" || p[1].Problem != CodeProcessGone {
		t.Errorf("unreadable %+v", unreadable.Processes)
	}
	for _, c := range []struct{ body, code string }{
		{"Error: Unsupported version of Python: 3.15.0a1\n", CodePythonUnsupported},
		{"Error: Operation not permitted (os error 1)\n", CodePtraceDenied},
		{"Error: something else\n", CodeExecFailed},
	} {
		if code, _ := pyspyProblem(c.body); code != c.code {
			t.Errorf("%q is %s, not %s", c.body, code, c.code)
		}
	}
}

func TestACutSectionIsAFailureNotAnEmptyProcess(t *testing.T) {
	sections := parsePyspySections("@@dump 7\n[{\"pid\": 7", "@@dump")
	if len(sections) != 1 || sections[0].rc != -1 {
		t.Fatalf("sections %+v", sections)
	}
	out := readDumps(sections, nil)
	if out.Processes[0].Problem == "" {
		t.Errorf("a section cut short read as %+v", out.Processes[0])
	}
}

// A sample is left out once, though a frame of it goes in the first prune and
// the frame above in the second, which keeps flameMaxNodes frames.
func TestASampleLeftOutByBothPrunesIsCountedOnce(t *testing.T) {
	const chains, length = 50, 120 // 6000 frames, above flameMaxNodes
	frames, samples := []string{}, []string{}
	for c := range chains {
		stack := make([]string, length)
		for i := range stack {
			stack[i] = strconv.Itoa(len(frames))
			frames = append(frames, fmt.Sprintf(`{"name":"f%d"}`, c*length+i))
		}
		// The first chains are the rarest: the second prune takes them.
		for range 20 + c {
			samples = append(samples, "["+strings.Join(stack, ",")+"]")
		}
		if c == 0 {
			frames = append(frames, `{"name":"rare"}`)
			samples = append(samples, "["+stack[0]+","+strconv.Itoa(len(frames)-1)+"]")
		}
	}
	out, err := readRecord(`{"shared":{"frames":[` + strings.Join(frames, ",") + `]},"profiles":[{"samples":[` + strings.Join(samples, ",") + `]}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if flamePath(out.Root, "f0") != nil || len(out.Root.Children) == 0 {
		t.Fatalf("the rarest chain is drawn, or none is: %d chains", len(out.Root.Children))
	}
	drawn := 0
	for _, c := range out.Root.Children {
		drawn += c.Total
	}
	if out.Samples != len(samples) || out.Left != out.Samples-drawn {
		t.Errorf("%d samples, %d drawn, %d left", out.Samples, drawn, out.Left)
	}
}

// The output bound cut inside a section's header: `@@dump 14` read as
// `@@dump 1` would name another process. A header with no line end, or no
// pid, starts no section.
func TestACutHeaderNamesNoProcess(t *testing.T) {
	whole := "@@dump 7\n[]\n@@rc 0\n"
	for _, tail := range []string{"@@dump 1", "@@dump ", "@@dump 0\n", "@@dump x\n[]\n@@rc 0\n", "@@dump 99999999999999999999\n[]\n@@rc 0\n"} {
		sections := parsePyspySections(whole+tail, "@@dump")
		if len(sections) != 1 || sections[0].pid != 7 || sections[0].rc != 0 {
			t.Errorf("%q: sections %+v", tail, sections)
		}
		for _, p := range readDumps(sections, nil).Processes {
			if p.PID != 7 {
				t.Errorf("%q: listed process %d", tail, p.PID)
			}
		}
	}
	// After a section that was cut itself, a header that names no process ends
	// it there, once.
	if sections := parsePyspySections("@@dump 7\n[]\n@@dump x\n[1]\n@@rc 0\n", "@@dump"); len(sections) != 1 ||
		sections[0].pid != 7 || sections[0].rc != -1 || sections[0].body != "[]\n" {
		t.Errorf("after a cut section: %+v", sections)
	}
	if sections := parsePyspySections(whole+"@@dump 14\n", "@@dump"); len(sections) != 2 || sections[1].pid != 14 {
		t.Errorf("a whole header: %+v", sections)
	}
}

// A frame on fewer than one sample in 500 is left out, and its samples are
// counted (rare's, and the deep stack's, itself one sample); a stack deeper
// than flameMaxDepth stops there.
func TestTheFlameGraphIsBounded(t *testing.T) {
	var samples []string
	for range 999 {
		samples = append(samples, "[0, 1]")
	}
	samples = append(samples, "[0, 2]")
	deep := make([]string, flameMaxDepth+10)
	for i := range deep {
		deep[i] = "0"
	}
	doc := `py-spy> Sampling\n{"shared":{"frames":[{"name":"main","file":"a.py","line":1},{"name":"hot","file":"a.py","line":2},` +
		`{"name":"rare","file":"a.py","line":3}]},"profiles":[{"name":"t","samples":[` + strings.Join(samples, ",") + `]},` +
		`{"name":"deep","samples":[[` + strings.Join(deep, ",") + `]]}]}` + "\npy-spy> Wrote speedscope file to '/dev/stdout'. Samples: 1001 Errors: 3\n"
	out, err := readRecord(doc)
	if err != nil {
		t.Fatal(err)
	}
	if out.Samples != 1001 || out.Errors != 3 || out.Threads != 2 || out.Left != 2 {
		t.Errorf("record %+v", out)
	}
	if flamePath(out.Root, "main", "rare") != nil || flamePath(out.Root, "main", "hot") == nil {
		t.Errorf("tree %s", flameText(out.Root))
	}
	deepOnly, err := readRecord(`{"shared":{"frames":[{"name":"f"}]},"profiles":[{"samples":[[` + strings.Join(deep, ",") + `]]}]}`)
	if err != nil {
		t.Fatal(err)
	}
	depth := 0
	for n := deepOnly.Root; len(n.Children) > 0; n = n.Children[0] {
		depth++
	}
	if depth != flameMaxDepth || deepOnly.Left != 1 {
		t.Errorf("a stack drawn %d deep, %d left", depth, deepOnly.Left)
	}
	// Deep stacks that stay drawn, beside short ones: each counts as left.
	var mixed []string
	for range 10 {
		mixed = append(mixed, "["+strings.Join(deep, ",")+"]")
	}
	for range 5 {
		mixed = append(mixed, "[0]")
	}
	cut, err := readRecord(`{"shared":{"frames":[{"name":"f"}]},"profiles":[{"samples":[` + strings.Join(mixed, ",") + `]}]}`)
	if err != nil {
		t.Fatal(err)
	}
	if cut.Samples != 15 || cut.Left != 10 {
		t.Errorf("%d samples, %d left, want 10 cut at the depth bound", cut.Samples, cut.Left)
	}
	if self := selfSamples(cut.Root); self != 5 {
		t.Errorf("%d samples end in a drawn frame, want the 5 short ones", self)
	}
	if _, err := readRecord(`{"shared":{"frames":[]},"profiles":[{"samples":[[3]]}]}`); err == nil {
		t.Error("a sample naming a frame that does not exist was read")
	}
	if _, err := readRecord("py-spy> nothing\n"); err == nil {
		t.Error("an output with no document was read")
	}
}

// --- the routes ---

const pyStacksPath = "/x/kind/runtime/pod/shop/py-0/app/python/stacks"
const pyRecordPath = "/x/kind/runtime/pod/shop/py-0/app/python/record"

func pyspyHost(t *testing.T) (*fakeHost, func(timeout time.Duration, argv ...string) string) {
	h := newHost(t, pythonPod(nil, pythonContainer()))
	tc := extension.ToolContainer{Name: "kt-tools-python-abcde", Reused: true, Planned: true, UserKnown: true,
		Budget: extension.ToolBudgets[extension.ToolsPython], Capabilities: []string{"SYS_PTRACE"}}
	h.tools = tc
	h.token = "word"
	key := func(timeout time.Duration, argv ...string) string {
		return strings.Join(tc.Command(timeout, argv...), " ")
	}
	h.execs = map[string]execAnswer{
		key(pyspyStacksTimeout, "sh", "-c", pyspyFind): {res: extension.ExecResult{Stdout: []byte(readTestdata(t, "pyspy-find-children.txt"))}},
	}
	return h, key
}

func TestTheStacksRouteDumpsEveryPythonProcessInTheToolContainer(t *testing.T) {
	h, key := pyspyHost(t)
	h.execs[key(pyspyStacksTimeout, "sh", "-c", pyspyStacksScript, "sh", "1", "14", "15")] =
		execAnswer{res: extension.ExecResult{Stdout: []byte(readTestdata(t, "pyspy-dump-children.txt"))}}
	rec := post(t, h, pyStacksPath, "")
	got := decode[pyStacksAnswer](t, rec)
	if rec.Code != http.StatusOK || got.Threads != 3 || len(got.Processes) != 3 || got.Scope != "1" || got.More {
		t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
	}
	if len(h.toolsAsked) != 1 || !h.toolsAsked[0].Plan || h.toolsAsked[0].Purpose != extension.ToolsPython {
		t.Errorf("asked %+v", h.toolsAsked)
	}
	for i, argv := range h.ran {
		if h.containers[i] != h.tools.Name || !extension.IsToolCommand(extension.ToolsPython, argv) {
			t.Errorf("%q in %q is not a bounded tool command", argv, h.containers[i])
		}
		for _, word := range argv {
			if strings.Contains(word, "--locals") || strings.Contains(word, "--native") || strings.Contains(word, " -l") {
				t.Errorf("%q asks py-spy for more than stacks", argv)
			}
		}
	}
	if !strings.Contains(pyspyStacksScript, "--nonblocking") || !strings.Contains(pyspyRecordScript, "--nonblocking") {
		t.Error("a script may pause the process")
	}
}

func TestAtMostSixteenProcessesAreDumped(t *testing.T) {
	h, key := pyspyHost(t)
	find, pids, dumps := "@@scope 1\n", []string{"sh", "-c", pyspyStacksScript, "sh"}, ""
	for pid := 100; pid < 120; pid++ {
		find += fmt.Sprintf("@@python %d 1\n", pid)
		if pid < 100+pyspyMaxProcesses {
			pids = append(pids, strconv.Itoa(pid))
			dumps += fmt.Sprintf("@@dump %d\n[]\n@@rc 0\n", pid)
		}
	}
	h.execs[key(pyspyStacksTimeout, "sh", "-c", pyspyFind)] = execAnswer{res: extension.ExecResult{Stdout: []byte(find)}}
	h.execs[key(pyspyStacksTimeout, pids...)] = execAnswer{res: extension.ExecResult{Stdout: []byte(dumps)}}
	rec := post(t, h, pyStacksPath, "")
	got := decode[pyStacksAnswer](t, rec)
	if rec.Code != http.StatusOK || len(got.Processes) != 16 || !got.More {
		t.Fatalf("20 processes answered %d %s", rec.Code, rec.Body.String())
	}
}

func TestOneProcessIsDumpedWithItsChildrenOnly(t *testing.T) {
	h, key := pyspyHost(t)
	h.execs[key(pyspyStacksTimeout, "sh", "-c", pyspyStacksScript, "sh", "14")] =
		execAnswer{res: extension.ExecResult{Stdout: []byte("@@dump 14\n[]\n@@rc 0\n")}}
	if rec := post(t, h, pyStacksPath+"?pid=14", ""); rec.Code != http.StatusOK {
		t.Errorf("answered %d %s", rec.Code, rec.Body.String())
	}
	if rec := post(t, h, pyStacksPath+"?pid=99", ""); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), CodeProcessGone) {
		t.Errorf("an unknown pid answered %d %s", rec.Code, rec.Body.String())
	}
	if rec := post(t, h, pyStacksPath+"?pid=x", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("a pid that is no number answered %d", rec.Code)
	}
}

func TestNoToolContainerNoPythonAndARefusalAreNamed(t *testing.T) {
	none := newHost(t, pythonPod(nil, pythonContainer()))
	none.tools = extension.ToolContainer{Planned: true}
	if rec := post(t, none, pyStacksPath, ""); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), CodeNeedsTools) || len(none.ran) != 0 {
		t.Errorf("with none running answered %d %s", rec.Code, rec.Body.String())
	}

	empty, key := pyspyHost(t)
	empty.execs[key(pyspyStacksTimeout, "sh", "-c", pyspyFind)] = execAnswer{res: extension.ExecResult{Stdout: []byte("@@scope 1\n")}}
	if rec := post(t, empty, pyStacksPath, ""); rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), CodeNoPythonProcess) {
		t.Errorf("no python answered %d %s", rec.Code, rec.Body.String())
	}

	denied, key := pyspyHost(t)
	denied.execs[key(pyspyStacksTimeout, "sh", "-c", pyspyFind)] = execAnswer{res: extension.ExecResult{Stdout: []byte("@@scope 3\n@@python 1 0\n")}}
	denied.execs[key(pyspyStacksTimeout, "sh", "-c", pyspyStacksScript, "sh", "1")] =
		execAnswer{res: extension.ExecResult{Stdout: []byte(readTestdata(t, "pyspy-dump-denied.txt"))}}
	rec := post(t, denied, pyStacksPath, "")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), CodePtraceDenied) || !strings.Contains(rec.Body.String(), "ptrace_scope 3") {
		t.Errorf("a refusal answered %d %s", rec.Code, rec.Body.String())
	}

	pss := newHost(t, pythonPod(nil, pythonContainer()))
	pss.toolsErr = errors.Join(extension.ErrPodSecurity, errors.New(`pods "py-0" is forbidden: violates PodSecurity "baseline:latest": non-default capabilities`))
	rec = post(t, pss, pyStacksPath, "")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), CodePodSecurity) || !strings.Contains(rec.Body.String(), "level: baseline.") {
		t.Errorf("pod security answered %d %s", rec.Code, rec.Body.String())
	}
}

func TestARecordIsConfirmedBoundedAndFollowsChildren(t *testing.T) {
	h, key := pyspyHost(t)
	h.execs[key(40*time.Second, "sh", "-c", pyspyRecordScript, "sh", "10", "50", "1", "children")] =
		execAnswer{res: extension.ExecResult{Stdout: []byte(readTestdata(t, "pyspy-record-children.txt"))}}
	for _, bad := range []string{"", "?seconds=10", "?seconds=10&confirm=nope"} {
		if rec := post(t, h, pyRecordPath+bad, ""); rec.Code != http.StatusBadRequest || len(h.ran) != 0 {
			t.Errorf("%q answered %d after %d commands", bad, rec.Code, len(h.ran))
		}
	}
	for _, bad := range []string{"5", "120", "x"} {
		if rec := post(t, h, pyRecordPath+"?confirm=word&seconds="+bad, ""); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), CodeBadDuration) {
			t.Errorf("%s seconds answered %d %s", bad, rec.Code, rec.Body.String())
		}
	}
	rec := post(t, h, pyRecordPath+"?seconds=10&confirm=word", "")
	got := decode[pyRecordAnswer](t, rec)
	if rec.Code != http.StatusOK || got.PID != 1 || got.Seconds != 10 || got.Rate != 50 || !got.Subprocesses || got.Root == nil || got.Samples == 0 {
		t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
	}
	if h.timeouts[len(h.timeouts)-1] != 45*time.Second {
		t.Errorf("the record's exec deadline is %s", h.timeouts[len(h.timeouts)-1])
	}
	// The python tool container is reused only with the longest record, its
	// slack and the find still left: one with 61 s left is not, so a 60 s
	// record never starts in a container that ends under it.
	for _, q := range h.toolsAsked {
		if q.Purpose != extension.ToolsPython || q.Left < 60*time.Second+pyspyRecordSlack+pyspyStacksTimeout {
			t.Errorf("the record asked a tool container with %s left: %+v", q.Left, q)
		}
	}
	if len(h.toolsAsked) == 0 {
		t.Error("the record asked for no tool container")
	}
	if !strings.Contains(pyspyRecordScript, `--rate "$rate"`) || !strings.Contains(pyspyRecordScript, `--duration "$secs"`) {
		t.Error("the record script does not bound its rate and duration")
	}
}

// A record cut at the output bound, or before its @@rc by the deadline, is a
// record that could not be read: its JSON is never read as py-spy's error,
// whatever a file name in it says ("interpreter" reads as unsupported).
func TestACutRecordIsUnreadableNotARefusal(t *testing.T) {
	cut := "@@record 1\n{\"shared\":{\"frames\":[{\"name\":\"run\",\"file\":\"/usr/lib/python3/interpreter.py\""
	for _, res := range []extension.ExecResult{
		{Stdout: []byte(cut), Truncated: true},
		{Stdout: []byte(cut)},
	} {
		h, key := pyspyHost(t)
		h.execs[key(40*time.Second, "sh", "-c", pyspyRecordScript, "sh", "10", "50", "1", "children")] = execAnswer{res: res}
		rec := post(t, h, pyRecordPath+"?seconds=10&confirm=word", "")
		if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), CodeRecordUnreadable) {
			t.Errorf("a record cut (truncated %v) answered %d %s", res.Truncated, rec.Code, rec.Body.String())
		}
		if larger := strings.Contains(rec.Body.String(), "larger than the console reads"); larger != res.Truncated {
			t.Errorf("a record cut (truncated %v) says %s", res.Truncated, rec.Body.String())
		}
	}
}

// A dump cut before its end is a process py-spy's answer did not reach whole,
// never one it refused; and a process past the cut is one more than was read.
func TestACutDumpIsNeitherARefusalNorTheLastProcess(t *testing.T) {
	h, key := pyspyHost(t)
	h.execs[key(pyspyStacksTimeout, "sh", "-c", pyspyStacksScript, "sh", "1", "14", "15")] = execAnswer{res: extension.ExecResult{
		Stdout:    []byte("@@dump 1\n[]\n@@rc 0\n@@dump 14\n[{\"pid\":14,\"frames\":[{\"name\":\"run\",\"filename\":\"/usr/lib/python3/interpreter.py\""),
		Truncated: true,
	}}
	rec := post(t, h, pyStacksPath, "")
	got := decode[pyStacksAnswer](t, rec)
	if rec.Code != http.StatusOK || len(got.Processes) != 2 || !got.More {
		t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
	}
	if p := got.Processes[1]; p.PID != 14 || p.Problem != CodeExecFailed {
		t.Errorf("the cut process read as %+v", p)
	}
	h.execs[key(pyspyStacksTimeout, "sh", "-c", pyspyStacksScript, "sh", "1", "14", "15")] = execAnswer{res: extension.ExecResult{
		Stdout: []byte("@@dump 1\n[]\n@@rc 0\n@@dump 14\n[]\n@@rc 0\n"),
	}}
	if got := decode[pyStacksAnswer](t, post(t, h, pyStacksPath, "")); !got.More {
		t.Errorf("a process the deadline left unread is not said: %+v", got)
	}
}

// Two threads with the same frames, one holding the GIL, are two rows.
func TestTheGILSplitsAStack(t *testing.T) {
	body := `[{"pid":1,"thread_id":1,"active":true,"owns_gil":true,"frames":[{"name":"run","filename":"/a.py","short_filename":"a.py","line":3}]},` +
		`{"pid":1,"thread_id":2,"active":true,"owns_gil":false,"frames":[{"name":"run","filename":"/a.py","short_filename":"a.py","line":3}]}]`
	out := readDumps([]pyspySection{{pid: 1, body: body}}, nil)
	if len(out.Groups) != 2 || out.Threads != 2 {
		t.Errorf("groups %+v", out.Groups)
	}
}
