package runtimeinspect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/thonicdev/kubetower/extension"
	"github.com/thonicdev/kubetower/textutil"
)

// Python's stacks and a bounded flame graph, read by py-spy from the tool
// container of purpose python beside the container (toolbox.go): the only
// purpose given SYS_PTRACE, as root, since a non-root process loses the
// capability at exec. py-spy reads the interpreter's memory from outside and,
// with --nonblocking, never pauses it; --locals, --native and every blocking
// mode are never asked for.
//
//   - `POST …/{container}/python/stacks[?pid=]` dumps every Python process of
//     the container (or the one named and its Python descendants), at most
//     pyspyMaxProcesses, each with `py-spy dump --nonblocking --json`, and
//     groups the threads whose stacks are equal.
//   - `POST …/{container}/python/record?seconds=&confirm=[&pid=]` samples the
//     first Python process (or the one named) for 10, 30 or 60 seconds at
//     pyspyRate a second, with --subprocesses when it has Python children,
//     and answers the samples as a tree for the flame graph.
//
// Both need a tool container already running: the page adds it first, behind
// its plan. Both run one fixed script through Host.Exec in the tool container,
// which bounds it by its purpose's address space and the exec's deadline.

// The problems only py-spy answers.
const (
	// CodePtraceDenied is the kernel refusing py-spy the process: Yama's
	// ptrace_scope 3, or a seccomp profile that refuses ptrace.
	CodePtraceDenied = "ptrace_denied"
	// CodePythonUnsupported is a process py-spy cannot read: a Python version
	// it does not know, or no interpreter it can find.
	CodePythonUnsupported = "python_unsupported"
	// CodeNoPythonProcess is a container with no Python process to read.
	CodeNoPythonProcess = "no_python_process"
	// CodeBadDuration is a record asked for another duration than 10, 30 or 60
	// seconds.
	CodeBadDuration = "bad_duration"
	// CodeRecordUnreadable is a record py-spy finished whose output could not
	// be read.
	CodeRecordUnreadable = "record_unreadable"
)

const (
	// pyspyMaxProcesses is the most Python processes one stacks read dumps.
	pyspyMaxProcesses = 16
	// pyspyRate is the samples a second a record takes.
	pyspyRate = 50
	// pyspyStacksTimeout bounds the stacks script in the tool container.
	pyspyStacksTimeout = 60 * time.Second
	// pyspyRecordSlack is the deadline a record gets past its duration.
	pyspyRecordSlack = 30 * time.Second
	// pyspyExecSetup is what opening the two execs of a record costs on top
	// of their own deadlines: the API server's upgrade and the kubelet's.
	pyspyExecSetup = 30 * time.Second
	// flameMinShare is the smallest share of the samples a frame is drawn at;
	// smaller ones are left out, and their samples stay in their parent's
	// total.
	flameMinShare = 0.002
	// flameMaxDepth is the deepest frame drawn.
	flameMaxDepth = 128
	// flameMaxNodes bounds the tree after the small frames are left out.
	flameMaxNodes = 5000
)

// pyspyDurations are the durations a record may take, in seconds.
var pyspyDurations = map[int]bool{10: true, 30: true, pyspyLongestRecord: true}

// pyspyLongestRecord is the longest record, in seconds.
const pyspyLongestRecord = 60

// pyspyFind lists the container's Python processes, as seen from the tool
// container, which shares the target's process namespace: `@@python <pid>
// <parent>` for each process whose executable is named python or pypy, and
// first `@@scope <n>`, the node's kernel.yama.ptrace_scope. Its parent is read
// past the command's closing parenthesis, so a name with spaces does not shift
// it.
const pyspyFind = `echo "@@scope $(cat /proc/sys/kernel/yama/ptrace_scope 2>/dev/null)"
for p in /proc/[0-9]*; do
  e=$(readlink "$p/exe" 2>/dev/null) || continue
  case "${e##*/}" in python*|pypy*) ;; *) continue ;; esac
  s=$(cat "$p/stat" 2>/dev/null) || continue
  s=${s##*) }
  set -- $s
  echo "@@python ${p#/proc/} $2"
done
exit 0
`

// pyspyStacksScript dumps each pid it is given, one section each.
const pyspyStacksScript = `for pid in "$@"; do
  echo "@@dump $pid"
  py-spy dump --nonblocking --json --pid "$pid" 2>&1
  echo "@@rc $?"
done
`

// pyspyRecordScript records one pid for $1 seconds at $2 a second, with
// --subprocesses when $4 is "children".
const pyspyRecordScript = `secs=$1 rate=$2 pid=$3 kids=$4
set -- record --nonblocking --rate "$rate" --duration "$secs" --format speedscope --output /dev/stdout --pid "$pid"
[ "$kids" = children ] && set -- "$@" --subprocesses
echo "@@record $pid"
py-spy "$@" 2>&1
echo "@@rc $?"
`

// pyProcess is one Python process the tool container sees.
type pyProcess struct {
	pid, parent int
}

// pyFound is what pyspyFind printed.
type pyFound struct {
	scope     string
	processes []pyProcess
}

func parsePyFound(out string) pyFound {
	var f pyFound
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		switch {
		case len(fields) >= 1 && fields[0] == "@@scope":
			if len(fields) == 2 {
				f.scope = fields[1]
			}
		case len(fields) == 3 && fields[0] == "@@python":
			pid, err1 := strconv.Atoi(fields[1])
			parent, err2 := strconv.Atoi(fields[2])
			if err1 == nil && err2 == nil && pid > 0 {
				f.processes = append(f.processes, pyProcess{pid: pid, parent: parent})
			}
		}
	}
	sort.Slice(f.processes, func(i, j int) bool { return f.processes[i].pid < f.processes[j].pid })
	return f
}

// roots are the processes whose parent is no Python process of the list: a
// gunicorn master, not its workers.
func (f pyFound) roots() []int {
	python := map[int]bool{}
	for _, p := range f.processes {
		python[p.pid] = true
	}
	var out []int
	for _, p := range f.processes {
		if !python[p.parent] {
			out = append(out, p.pid)
		}
	}
	return out
}

// tree is pid and its Python descendants, pid first.
func (f pyFound) tree(pid int) []int {
	out := []int{pid}
	for i := 0; i < len(out); i++ {
		for _, p := range f.processes {
			if p.parent == out[i] {
				out = append(out, p.pid)
			}
		}
	}
	return out
}

func (f pyFound) has(pid int) bool {
	for _, p := range f.processes {
		if p.pid == pid {
			return true
		}
	}
	return false
}

// --- py-spy dump ----------------------------------------------------------

// pyspyThread is one thread of `py-spy dump --json`, as far as it is read.
type pyspyThread struct {
	PID        int          `json:"pid"`
	ThreadID   uint64       `json:"thread_id"`
	ThreadName *string      `json:"thread_name"`
	OSThreadID *int64       `json:"os_thread_id"`
	Active     bool         `json:"active"`
	OwnsGIL    bool         `json:"owns_gil"`
	Frames     []pyspyFrame `json:"frames"`
}

type pyspyFrame struct {
	Name          string `json:"name"`
	Filename      string `json:"filename"`
	ShortFilename string `json:"short_filename"`
	Line          int    `json:"line"`
}

// PyFrame is one frame of a stack, innermost first.
type PyFrame struct {
	Name string `json:"name"`
	// File is the file as py-spy shortens it (the package's path); Path is
	// the whole of it.
	File string `json:"file"`
	Path string `json:"path"`
	Line int    `json:"line"`
}

// PyStackGroup is the threads, across the processes read, whose stacks are
// equal and that are in the same state.
type PyStackGroup struct {
	Count int `json:"count"`
	// Active is a thread py-spy saw running rather than waiting; OwnsGIL one
	// that held the GIL.
	Active  bool `json:"active"`
	OwnsGIL bool `json:"ownsGil"`
	// Threads are the threads' names, each once, in the order met.
	Threads []string `json:"threads"`
	// PIDs are the processes the threads are in, each once.
	PIDs   []int     `json:"pids"`
	Frames []PyFrame `json:"frames"`
}

// PyDumped is one process a stacks read reached, and what came of it.
type PyDumped struct {
	PID     int `json:"pid"`
	Parent  int `json:"parent"`
	Threads int `json:"threads"`
	// Problem is the code of a process py-spy could not read, with Detail,
	// py-spy's own line; empty when it was read.
	Problem string `json:"problem,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

// pyStacksAnswer is `POST …/python/stacks`.
type pyStacksAnswer struct {
	Processes []PyDumped     `json:"processes"`
	Groups    []PyStackGroup `json:"groups"`
	Threads   int            `json:"threads"`
	// More is a container with more Python processes than were read.
	More bool `json:"more"`
	// Scope is the node's kernel.yama.ptrace_scope, empty when unread.
	Scope string `json:"scope"`
}

// pyspySection is one `@@dump`/`@@record` section: its pid, what py-spy
// printed, and its exit code (-1 when the section was cut).
type pyspySection struct {
	pid  int
	body string
	rc   int
}

func parsePyspySections(out, marker string) []pyspySection {
	var sections []pyspySection
	var cur *pyspySection
	var body strings.Builder
	for _, line := range strings.SplitAfter(out, "\n") {
		trimmed := strings.TrimRight(line, "\n")
		switch {
		case strings.HasPrefix(trimmed, marker+" "):
			if cur != nil {
				cur.body = body.String()
				sections = append(sections, *cur)
			}
			// A header the output bound cut (`@@dump 14` cut to `@@dump 1`,
			// with no line end) names no process: its section is dropped, and
			// the answer says more was left unread.
			pid, err := strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(trimmed, marker+" ")))
			if err != nil || pid <= 0 || !strings.HasSuffix(line, "\n") {
				cur = nil
				continue
			}
			cur, body = &pyspySection{pid: pid, rc: -1}, strings.Builder{}
		case strings.HasPrefix(trimmed, "@@rc ") && cur != nil:
			if rc, err := strconv.Atoi(strings.TrimPrefix(trimmed, "@@rc ")); err == nil {
				cur.rc = rc
			}
			cur.body = body.String()
			sections = append(sections, *cur)
			cur = nil
		case cur != nil:
			body.WriteString(line)
		}
	}
	if cur != nil {
		cur.body = body.String()
		sections = append(sections, *cur)
	}
	return sections
}

// pyspyProblem classifies what py-spy printed when it did not read a process:
// the code and its own line.
func pyspyProblem(body string) (string, string) {
	line := pyspyErrorLine(body)
	lower := strings.ToLower(body)
	switch {
	case strings.Contains(lower, "permission denied") || strings.Contains(lower, "operation not permitted"):
		return CodePtraceDenied, line
	case strings.Contains(lower, "check that the process is running") || strings.Contains(lower, "no such process"):
		return CodeProcessGone, line
	case strings.Contains(lower, "python version") || strings.Contains(lower, "unsupported") ||
		strings.Contains(lower, "interpreter"):
		return CodePythonUnsupported, line
	}
	return CodeExecFailed, line
}

// pyspyErrorLine is py-spy's `Error: …` line, or its first line that says
// something.
func pyspyErrorLine(body string) string {
	first := ""
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "py-spy>") {
			continue
		}
		if strings.HasPrefix(line, "Error:") {
			return strings.TrimSpace(strings.TrimPrefix(line, "Error:"))
		}
		if first == "" {
			first = line
		}
	}
	return first
}

// readDumps groups the threads of every section py-spy read.
func readDumps(sections []pyspySection, parents map[int]int) pyStacksAnswer {
	out := pyStacksAnswer{Processes: []PyDumped{}, Groups: []PyStackGroup{}}
	index := map[string]int{}
	for _, s := range sections {
		d := PyDumped{PID: s.pid, Parent: parents[s.pid]}
		var threads []pyspyThread
		switch {
		case s.rc == -1:
			// Cut before its @@rc, by the output bound or the deadline: what
			// it holds is part of an answer, never an error py-spy said.
			d.Problem, d.Detail = CodeExecFailed, "py-spy's answer was cut before its end"
		case s.rc != 0:
			d.Problem, d.Detail = pyspyProblem(s.body)
		default:
			if err := json.Unmarshal([]byte(jsonPart(s.body)), &threads); err != nil {
				d.Problem, d.Detail = CodeExecFailed, "py-spy's answer could not be read: "+err.Error()
			}
		}
		d.Threads = len(threads)
		out.Processes = append(out.Processes, d)
		for _, t := range threads {
			out.Threads++
			frames := make([]PyFrame, 0, len(t.Frames))
			for _, f := range t.Frames {
				frames = append(frames, PyFrame{Name: f.Name, File: f.ShortFilename, Path: f.Filename, Line: f.Line})
			}
			key := stackKey(t.Active, t.OwnsGIL, frames)
			i, ok := index[key]
			if !ok {
				i = len(out.Groups)
				index[key] = i
				out.Groups = append(out.Groups, PyStackGroup{Active: t.Active, OwnsGIL: t.OwnsGIL, Threads: []string{},
					PIDs: []int{}, Frames: frames})
			}
			g := &out.Groups[i]
			g.Count++
			name := threadName(t)
			if !containsString(g.Threads, name) {
				g.Threads = append(g.Threads, name)
			}
			if !containsInt(g.PIDs, t.PID) {
				g.PIDs = append(g.PIDs, t.PID)
			}
		}
	}
	// The busiest first: running threads, then the largest groups.
	sort.SliceStable(out.Groups, func(i, j int) bool {
		a, b := out.Groups[i], out.Groups[j]
		if a.Active != b.Active {
			return a.Active
		}
		return a.Count > b.Count
	})
	return out
}

// jsonPart is body from its first `[` or `{`: py-spy writes nothing before its
// JSON today, and a warning line before it would otherwise fail the read.
func jsonPart(body string) string {
	if i := strings.IndexAny(body, "[{"); i > 0 {
		return body[i:]
	}
	return body
}

func stackKey(active, gil bool, frames []PyFrame) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%v|%v", active, gil)
	for _, f := range frames {
		fmt.Fprintf(&b, "\x00%s\x01%s\x01%d", f.Name, f.Path, f.Line)
	}
	return b.String()
}

func threadName(t pyspyThread) string {
	if t.ThreadName != nil && *t.ThreadName != "" {
		return *t.ThreadName
	}
	if t.OSThreadID != nil {
		return "thread " + strconv.FormatInt(*t.OSThreadID, 10)
	}
	return "thread " + strconv.FormatUint(t.ThreadID, 10)
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func containsInt(list []int, n int) bool {
	for _, v := range list {
		if v == n {
			return true
		}
	}
	return false
}

// --- py-spy record --------------------------------------------------------

// speedscope is the part of py-spy's speedscope file read here.
type speedscope struct {
	Shared struct {
		Frames []struct {
			Name string `json:"name"`
			File string `json:"file"`
			Line *int   `json:"line"`
		} `json:"frames"`
	} `json:"shared"`
	Profiles []struct {
		Name    string  `json:"name"`
		Samples [][]int `json:"samples"`
	} `json:"profiles"`
}

// FlameNode is one frame of the flame graph: Total is the samples it was on
// the stack in, Self those in which it was the innermost frame.
type FlameNode struct {
	Name     string       `json:"name"`
	File     string       `json:"file,omitempty"`
	Line     int          `json:"line,omitempty"`
	Total    int          `json:"total"`
	Self     int          `json:"self"`
	Children []*FlameNode `json:"children,omitempty"`
}

// pyRecordAnswer is `POST …/python/record`.
type pyRecordAnswer struct {
	PID     int `json:"pid"`
	Seconds int `json:"seconds"`
	Rate    int `json:"rate"`
	// Subprocesses is a record that followed the process's Python children.
	Subprocesses bool `json:"subprocesses"`
	// Samples is the stacks py-spy took, Errors those it could not read.
	Samples int `json:"samples"`
	Errors  int `json:"errors"`
	// Threads is how many threads were seen running.
	Threads int        `json:"threads"`
	Root    *FlameNode `json:"root"`
	// Left is how many samples' frames were left out as too small to draw, or
	// past flameMaxDepth.
	Left int `json:"left"`
}

var pyspyWrote = regexp.MustCompile(`Samples: (\d+) Errors: (\d+)`)

// processFrame is the frame --subprocesses puts at the root of each process's
// stacks: `process 14:"<its command line>"`.
var processFrame = regexp.MustCompile(`^process (\d+):`)

// readRecord builds the flame graph out of what py-spy record printed.
func readRecord(body string) (pyRecordAnswer, error) {
	var out pyRecordAnswer
	start := strings.Index(body, "{")
	if start < 0 {
		return out, errors.New("no speedscope document in py-spy's output")
	}
	dec := json.NewDecoder(strings.NewReader(body[start:]))
	var doc speedscope
	if err := dec.Decode(&doc); err != nil {
		return out, err
	}
	if m := pyspyWrote.FindStringSubmatch(body[start+int(dec.InputOffset()):]); m != nil {
		out.Errors, _ = strconv.Atoi(m[2])
	}
	frames := make([]FlameNode, len(doc.Shared.Frames))
	for i, f := range doc.Shared.Frames {
		n := FlameNode{Name: f.Name, File: f.File}
		if f.Line != nil {
			n.Line = *f.Line
		}
		if m := processFrame.FindStringSubmatch(f.Name); m != nil {
			n.Name, n.File, n.Line = "process "+m[1], textFirstLine(strings.TrimPrefix(f.Name, m[0])), 0
		}
		frames[i] = n
	}
	root := &FlameNode{Name: "all"}
	for _, p := range doc.Profiles {
		if len(p.Samples) > 0 {
			out.Threads++
		}
		for _, stack := range p.Samples {
			root.Total++
			node, whole := root, true
			for depth, idx := range stack {
				if idx < 0 || idx >= len(frames) {
					return out, fmt.Errorf("a sample names frame %d of %d", idx, len(frames))
				}
				if depth >= flameMaxDepth {
					whole = false
					break
				}
				node = childOf(node, frames[idx])
				node.Total++
			}
			if whole {
				node.Self++
			}
		}
	}
	out.Samples = root.Total
	prune(root, int(float64(root.Total)*flameMinShare))
	if countNodes(root) > flameMaxNodes {
		prune(root, threshold(root, flameMaxNodes))
	}
	// Each sample is the Self of its innermost frame: what the kept frames do
	// not hold was left out, once each, whichever bound cut it.
	out.Left = root.Total - selfSamples(root)
	sortChildren(root)
	out.Root = root
	return out, nil
}

func textFirstLine(s string) string {
	return textutil.FirstLineN(strings.Trim(s, `"`), 200)
}

func childOf(n *FlameNode, f FlameNode) *FlameNode {
	for _, c := range n.Children {
		if c.Name == f.Name && c.File == f.File && c.Line == f.Line {
			return c
		}
	}
	c := &FlameNode{Name: f.Name, File: f.File, Line: f.Line}
	n.Children = append(n.Children, c)
	return c
}

// prune leaves out every frame on fewer than min samples.
func prune(n *FlameNode, min int) {
	kept := n.Children[:0]
	for _, c := range n.Children {
		if c.Total < min || c.Total == 0 {
			continue
		}
		prune(c, min)
		kept = append(kept, c)
	}
	n.Children = kept
	if len(n.Children) == 0 {
		n.Children = nil
	}
}

func selfSamples(n *FlameNode) int {
	total := n.Self
	for _, c := range n.Children {
		total += selfSamples(c)
	}
	return total
}

func countNodes(n *FlameNode) int {
	total := 1
	for _, c := range n.Children {
		total += countNodes(c)
	}
	return total
}

// threshold is the smallest Total that keeps at most max nodes.
func threshold(root *FlameNode, max int) int {
	var totals []int
	var walk func(*FlameNode)
	walk = func(n *FlameNode) {
		for _, c := range n.Children {
			totals = append(totals, c.Total)
			walk(c)
		}
	}
	walk(root)
	sort.Sort(sort.Reverse(sort.IntSlice(totals)))
	if len(totals) < max {
		return 0
	}
	return totals[max-1] + 1
}

func sortChildren(n *FlameNode) {
	sort.SliceStable(n.Children, func(i, j int) bool { return n.Children[i].Total > n.Children[j].Total })
	for _, c := range n.Children {
		sortChildren(c)
	}
}

// --- the routes -----------------------------------------------------------

// pyspyRun is a stacks or record route's way into its tool container.
type pyspyRun struct {
	h     extension.Host
	r     *http.Request
	t     pythonTarget
	tools extension.ToolContainer
}

// pyspyTools is the python tool container already running beside the
// container, or a problem written.
func pyspyTools(w http.ResponseWriter, r *http.Request, h extension.Host) (pyspyRun, bool) {
	t, ok := resolvePython(w, r, h)
	if !ok {
		return pyspyRun{}, false
	}
	tc, err := toolContainer(h, r, t.target, extension.ToolsPython, true)
	if err != nil {
		writeToolsFailure(w, t.cluster, err)
		return pyspyRun{}, false
	}
	if !tc.Reused || tc.Name == "" {
		writeProblem(w, http.StatusConflict, CodeNeedsTools, "No tool container runs beside this container.", nil)
		return pyspyRun{}, false
	}
	return pyspyRun{h: h, r: r, t: t, tools: tc}, true
}

// exec runs argv in the tool container. One ended by the tool container's own
// timeout, which fires before the exec's, is ErrExecTimedOut beside what it
// printed until then.
func (p pyspyRun) exec(timeout time.Duration, argv ...string) (extension.ExecResult, error) {
	q := extension.ExecQuery{Namespace: p.t.namespace, Pod: p.t.name, Container: p.tools.Name,
		Command: p.tools.Command(timeout, argv...), Timeout: timeout + 5*time.Second}
	started := time.Now()
	res, err := p.h.Exec(p.r, p.t.cluster, q)
	if err == nil && toolsTimedOut(&p.tools, q.Command, started, res.ExitCode) {
		err = extension.ErrExecTimedOut
	}
	return res, err
}

// find lists the Python processes and the scope, or writes a problem.
func (p pyspyRun) find(w http.ResponseWriter) (pyFound, bool) {
	res, err := p.exec(pyspyStacksTimeout, "sh", "-c", pyspyFind)
	if err != nil {
		writePyspyExecFailure(w, p.t.cluster, err)
		return pyFound{}, false
	}
	if res.ExitCode != 0 || res.Truncated {
		// The script ends in exit 0: it was stopped, and what it printed is not
		// the whole list.
		writeProblem(w, http.StatusBadGateway, CodeProcessReadFailed, "The container's processes could not be read.",
			errors.New(firstLine(strings.TrimSpace(string(res.Stderr)))))
		return pyFound{}, false
	}
	found := parsePyFound(string(res.Stdout))
	if len(found.processes) == 0 {
		writeProblem(w, http.StatusNotFound, CodeNoPythonProcess, "No Python process runs in this container.", nil)
		return pyFound{}, false
	}
	return found, true
}

// chosenPID is `?pid=`, 0 when absent, or a problem written.
func chosenPID(w http.ResponseWriter, r *http.Request, found pyFound) (int, bool) {
	raw := r.URL.Query().Get("pid")
	if raw == "" {
		return 0, true
	}
	pid, err := strconv.Atoi(raw)
	if err != nil || pid < 1 {
		writeProblem(w, http.StatusBadRequest, CodeBadRequest, quote(raw)+" is not a process id.", nil)
		return 0, false
	}
	if !found.has(pid) {
		writeProblem(w, http.StatusNotFound, CodeProcessGone, fmt.Sprintf("No Python process %d runs in this container.", pid), nil)
		return 0, false
	}
	return pid, true
}

func (JVM) pythonStacks(h extension.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*pyspyStacksTimeout)
		defer cancel()
		r = r.WithContext(ctx)
		run, ok := pyspyTools(w, r, h)
		if !ok {
			return
		}
		found, ok := run.find(w)
		if !ok {
			return
		}
		pid, ok := chosenPID(w, r, found)
		if !ok {
			return
		}
		var pids []int
		if pid > 0 {
			pids = found.tree(pid)
		} else {
			for _, p := range found.processes {
				pids = append(pids, p.pid)
			}
		}
		more := len(pids) > pyspyMaxProcesses
		if more {
			pids = pids[:pyspyMaxProcesses]
		}
		argv := []string{"sh", "-c", pyspyStacksScript, "sh"}
		for _, p := range pids {
			argv = append(argv, strconv.Itoa(p))
		}
		res, err := run.exec(pyspyStacksTimeout, argv...)
		sections := parsePyspySections(string(res.Stdout), "@@dump")
		// Past its deadline, the processes read until then are answered, and
		// the others said to be left (More); with not one read, it timed out.
		if none := len(sections) == 0 || sections[0].rc == -1; err != nil && (none || !errors.Is(err, extension.ErrExecTimedOut)) {
			writePyspyExecFailure(w, run.t.cluster, err)
			return
		}
		if len(sections) == 0 {
			writePyspyProblem(w, CodeExecFailed, firstLine(strings.TrimSpace(string(res.Stderr))), found.scope)
			return
		}
		parents := map[int]int{}
		for _, p := range found.processes {
			parents[p.pid] = p.parent
		}
		out := readDumps(sections, parents)
		// A process the output bound or the deadline left unreached is one
		// more than was read, not one with nothing to say.
		out.More, out.Scope = more || res.Truncated || len(sections) < len(pids), found.scope
		// Not one process read: the refusal is the answer.
		if out.Threads == 0 && len(out.Processes) > 0 && out.Processes[0].Problem != "" {
			writePyspyProblem(w, out.Processes[0].Problem, out.Processes[0].Detail, found.scope)
			return
		}
		writeJSON(w, http.StatusOK, out)
	})
}

func (JVM) pythonRecord(h extension.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seconds, err := strconv.Atoi(r.URL.Query().Get("seconds"))
		if err != nil || !pyspyDurations[seconds] {
			writeProblem(w, http.StatusBadRequest, CodeBadDuration, "A record takes 10, 30 or 60 seconds.", nil)
			return
		}
		if confirm := r.URL.Query()["confirm"]; len(confirm) != 1 || confirm[0] != h.ConfirmToken(r) {
			writeProblem(w, http.StatusBadRequest, CodeNotConfirmed, "A record is taken only once it is confirmed.", nil)
			return
		}
		timeout := time.Duration(seconds)*time.Second + pyspyRecordSlack
		ctx, cancel := context.WithTimeout(r.Context(), timeout+pyspyStacksTimeout+pyspyExecSetup)
		defer cancel()
		r = r.WithContext(ctx)
		run, ok := pyspyTools(w, r, h)
		if !ok {
			return
		}
		found, ok := run.find(w)
		if !ok {
			return
		}
		pid, ok := chosenPID(w, r, found)
		if !ok {
			return
		}
		if pid == 0 {
			pid = found.processes[0].pid
			if roots := found.roots(); len(roots) > 0 {
				pid = roots[0]
			}
		}
		kids := ""
		if len(found.tree(pid)) > 1 {
			kids = "children"
		}
		res, err := run.exec(timeout, "sh", "-c", pyspyRecordScript, "sh",
			strconv.Itoa(seconds), strconv.Itoa(pyspyRate), strconv.Itoa(pid), kids)
		if err != nil {
			writePyspyExecFailure(w, run.t.cluster, err)
			return
		}
		// Before its sections: a record cut at the output bound has no @@rc,
		// and its JSON is not an error py-spy said.
		if res.Truncated {
			writeProblem(w, http.StatusBadGateway, CodeRecordUnreadable, "py-spy's record was larger than the console reads.", nil)
			return
		}
		sections := parsePyspySections(string(res.Stdout), "@@record")
		if len(sections) != 1 {
			writeProblem(w, http.StatusBadGateway, CodeRecordUnreadable, "py-spy's record could not be read.",
				errors.New(firstLine(strings.TrimSpace(string(res.Stdout)))))
			return
		}
		s := sections[0]
		if s.rc == -1 {
			writeProblem(w, http.StatusBadGateway, CodeRecordUnreadable, "py-spy's record was cut before its end.", nil)
			return
		}
		if s.rc != 0 {
			code, detail := pyspyProblem(s.body)
			writePyspyProblem(w, code, detail, found.scope)
			return
		}
		out, err := readRecord(s.body)
		if err != nil {
			writeProblem(w, http.StatusBadGateway, CodeRecordUnreadable, "py-spy's record could not be read.", err)
			return
		}
		out.PID, out.Seconds, out.Rate, out.Subprocesses = pid, seconds, pyspyRate, kids != ""
		writeJSON(w, http.StatusOK, out)
	})
}

// writePyspyProblem answers a process py-spy did not read, one code per
// remedy.
func writePyspyProblem(w http.ResponseWriter, code, detail, scope string) {
	var err error
	if detail != "" {
		err = errors.New(detail)
	}
	switch code {
	case CodePtraceDenied:
		message := "The kernel refused py-spy the process."
		if scope != "" {
			message = "The kernel refused py-spy the process: ptrace_scope " + scope + "."
		}
		writeProblem(w, http.StatusForbidden, CodePtraceDenied, message, err)
	case CodePythonUnsupported:
		writeProblem(w, http.StatusUnprocessableEntity, CodePythonUnsupported, "py-spy cannot read this Python.", err)
	case CodeProcessGone:
		writeProblem(w, http.StatusNotFound, CodeProcessGone, "The process ended before py-spy read it.", err)
	default:
		writeProblem(w, http.StatusBadGateway, CodeExecFailed, "py-spy could not read the process.", err)
	}
}

// writePyspyExecFailure is writeExecFailure, worded for py-spy.
func writePyspyExecFailure(w http.ResponseWriter, cluster string, err error) {
	switch {
	case errors.Is(err, extension.ErrUnknownCluster):
		writeProblem(w, http.StatusNotFound, CodeUnknownCluster, extension.UnknownClusterText(cluster), err)
	case errors.Is(err, context.Canceled):
	case errors.Is(err, extension.ErrReadOnly):
		writeReadOnly(w, cluster, err)
	case errors.Is(err, extension.ErrDenied):
		writeProblem(w, http.StatusForbidden, CodeExecForbidden, execDeniedText, err)
	case errors.Is(err, extension.ErrUnreviewable):
		writeProblem(w, http.StatusServiceUnavailable, CodeExecUnreviewed,
			"The console could not ask the cluster whether you may run commands in this pod, so it ran none. Try again.", err)
	case errors.Is(err, extension.ErrExecBusy):
		writeProblem(w, http.StatusTooManyRequests, CodeExecBusy,
			"Too many commands run by extensions are already running; try again in a moment.", err)
	case errors.Is(err, extension.ErrExecTimedOut):
		writeProblem(w, http.StatusGatewayTimeout, CodeExecTimedOut, "py-spy did not finish within its deadline and was stopped.", err)
	default:
		writeProblem(w, http.StatusBadGateway, CodeExecFailed, "py-spy could not be run in the tool container.", err)
	}
}
