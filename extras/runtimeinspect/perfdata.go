package runtimeinspect

import (
	"errors"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/thonicdev/kubetower/extension"
)

// `POST /pod/{namespace}/{name}/{container}/perfdata?pid=`: a JVM read from
// its performance file (hsperf.go), with no jcmd, no attach and no signal.
// The JVM tab falls back to it when jcmd is absent or refused.
//
// Two commands run in the container, both reading files: a shell script that
// lists the performance files of live processes, and the Java processes with
// no file, telling an OpenJ9 one apart (it maps libj9vm, and writes no such
// file); then `cat` of the one file chosen. The JVM's command line is never
// read: the file's name is the process id.
//
// A container with no sh is read from a tool container beside it
// (`?via=tools`, toolbox.go): the same two commands, wrapped by
// ToolContainer.Command, reach the target's /tmp through /proc/<pid>/root.
// The tool container is added only through the toolbox route, once
// confirmed; this route only reuses one that runs.

// The problems only this route answers.
const (
	// CodeNoPerfData: a HotSpot JVM runs and has no performance file it can
	// be read from: -XX:-UsePerfData, -XX:+PerfDisableSharedMem, or a /tmp
	// that is not this container's. The state is named, not the cause.
	CodeNoPerfData = "no_perfdata"
	// CodeNotHotSpot: the JVM is OpenJ9, which writes no performance file.
	CodeNotHotSpot = "not_hotspot"
	// CodePerfUnreadable: the file is there and could not be read or parsed.
	CodePerfUnreadable = "perf_unreadable"
	// CodeNeedsTools: the container has no sh, and tool containers are on:
	// the file is read from a tool container, added through the toolbox
	// route once confirmed.
	CodeNeedsTools = "needs_tools"
)

// perfToolsTimeout bounds each command in the tool container.
const perfToolsTimeout = 20 * time.Second

// perfListScript prints `perf <pid> <path>` for each performance file whose
// process is alive, then `j9 <pid>` or `java <pid>` for each process whose
// executable is a java. Every command is a shell builtin or readlink.
const perfListScript = `for f in /tmp/hsperfdata_*/[0-9]*; do
  [ -f "$f" ] && [ ! -L "$f" ] || continue
  p=${f##*/}
  [ -d "/proc/$p" ] && echo "perf $p $f"
done
for d in /proc/[0-9]*; do
  p=${d#/proc/}
  [ "$p" = "$$" ] && continue
  e=$(readlink "$d/exe" 2>/dev/null) || continue
  case "$e" in */java) ;; *) continue;; esac
  k=java
  { while read -r a b c2 d2 e2 f _; do
    case "$f" in *libj9vm*) k=j9; break;; esac
  done < "$d/maps"; } 2>/dev/null
  echo "$k $p"
done
exit 0
`

// perfToolsListScript is perfListScript run from a tool container, which
// shares the target's processes: each process's /tmp is reached through its
// /proc/<pid>/root.
const perfToolsListScript = `for f in /proc/[0-9]*/root/tmp/hsperfdata_*/[0-9]*; do
  [ -f "$f" ] && [ ! -L "$f" ] || continue
  p=${f#/proc/}
  p=${p%%/*}
  [ "${f##*/}" = "$p" ] && echo "perf $p $f"
done
for d in /proc/[0-9]*; do
  p=${d#/proc/}
  [ "$p" = "$$" ] && continue
  e=$(readlink "$d/exe" 2>/dev/null) || continue
  case "$e" in */java) ;; *) continue;; esac
  k=java
  { while read -r a b c2 d2 e2 f _; do
    case "$f" in *libj9vm*) k=j9; break;; esac
  done < "$d/maps"; } 2>/dev/null
  echo "$k $p"
done
exit 0
`

// perfReadScript reads the one file chosen, checking again, as it opens it,
// that it is a regular file and not a link.
const perfReadScript = `[ -f "$1" ] && [ ! -L "$1" ] || exit 3
exec cat "$1"`

// perfPath is a performance file's path as the script prints it: the user
// directory under /tmp, and the process id.
var perfPath = regexp.MustCompile(`^/tmp/hsperfdata_[A-Za-z0-9._-]{1,64}/[0-9]{1,8}$`)

// perfToolsPath is one as the tool container's script prints it, under the
// process's own root.
var perfToolsPath = regexp.MustCompile(`^/proc/([0-9]{1,8})/root/tmp/hsperfdata_[A-Za-z0-9._-]{1,64}/([0-9]{1,8})$`)

// perfFilePath is whether path is a performance file's path for pid, as the
// container's script (tools false) or the tool container's prints it.
func perfFilePath(path string, pid string, tools bool) bool {
	if !tools {
		return perfPath.MatchString(path) && strings.HasSuffix(path, "/"+pid)
	}
	m := perfToolsPath.FindStringSubmatch(path)
	return m != nil && m[1] == pid && m[2] == pid
}

// perfArgv is the argv of the route's two commands: with no path the
// listing, else cat of a performance file's path, which must look like one.
// With a tool container, both are its scripts, wrapped by its Command.
func perfArgv(path string, tools *extension.ToolContainer) ([]string, error) {
	script, valid := perfListScript, perfPath
	if tools != nil {
		script, valid = perfToolsListScript, perfToolsPath
	}
	argv := []string{"sh", "-c", script}
	if path != "" {
		if !valid.MatchString(path) {
			return nil, errors.New("not a performance file's path")
		}
		argv = []string{"sh", "-c", perfReadScript, "sh", path}
	}
	if tools != nil {
		return tools.Command(perfToolsTimeout, argv...), nil
	}
	return argv, nil
}

// perfListing is what the script found.
type perfListing struct {
	files map[int]string
	java  map[int]bool
	j9    map[int]bool
}

func parsePerfListing(out string, tools bool) perfListing {
	l := perfListing{files: map[int]string{}, java: map[int]bool{}, j9: map[int]bool{}}
	for _, line := range strings.Split(out, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		pid, err := strconv.Atoi(f[1])
		if err != nil || pid <= 0 {
			continue
		}
		switch {
		case f[0] == "perf" && len(f) == 3 && perfFilePath(f[2], f[1], tools):
			l.files[pid] = f[2]
		case f[0] == "java" && len(f) == 2:
			l.java[pid] = true
		case f[0] == "j9" && len(f) == 2:
			l.j9[pid] = true
		}
	}
	// A file is read only for a process that is a java now: a stale file
	// whose pid another process took is left.
	for pid := range l.files {
		if !l.java[pid] {
			delete(l.files, pid)
		}
	}
	return l
}

// perfAnswer is the route's answer.
type perfAnswer struct {
	Cluster   string `json:"cluster"`
	Namespace string `json:"namespace"`
	Pod       string `json:"pod"`
	Container string `json:"container"`
	// State is `read`, or `choose` when several JVMs have a file and no
	// `?pid=` chose one: PIDs is then the list.
	State  string `json:"state"`
	PIDs   []int  `json:"pids,omitempty"`
	PID    int    `json:"pid,omitempty"`
	Source string `json:"source"`
	// Via is "tools" when the file was read from a tool container.
	Via string `json:"via,omitempty"`
	// SharedProcesses: read from a tool container in a pod whose containers
	// share their processes, so the JVM may be another container's.
	SharedProcesses bool `json:"sharedProcesses,omitempty"`
	// NoFile is the other JVMs found with no performance file.
	NoFile []int `json:"noFile,omitempty"`
	// Policy is the collector policy the JVM names (sun.gc.policy.name).
	Policy  string       `json:"policy,omitempty"`
	Memory  *memoryBar   `json:"memory,omitempty"`
	GC      *gcWork      `json:"gc,omitempty"`
	Runtime *perfRuntime `json:"runtime,omitempty"`
}

func (JVM) perfData(h extension.Host) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chosen, err := pidParam(r)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, CodeBadRequest, err.Error(), nil)
			return
		}
		via := r.URL.Query().Get("via")
		if via != "" && via != "tools" {
			writeProblem(w, http.StatusBadRequest, CodeBadRequest, quote(via)+" is not a way to read the file.", nil)
			return
		}
		t, ok := resolve(w, r, h)
		if !ok {
			return
		}
		// Through a tool container: only one that already runs, found by a
		// plan, which adds nothing.
		var tools *extension.ToolContainer
		if via == "tools" {
			tc, err := toolContainer(h, r, t, extension.ToolsJVM, true)
			if err != nil {
				writeToolsFailure(w, t.cluster, err)
				return
			}
			if !tc.Reused || tc.Name == "" {
				writeProblem(w, http.StatusConflict, CodeNeedsTools, "No tool container runs beside this container.", nil)
				return
			}
			tools = &tc
		}
		// The one call to Exec, with an argv perfArgv built: the listing, or
		// cat of a path the listing gave, in the container or its tool
		// container.
		run := func(path string) (extension.ExecResult, error) {
			argv, err := perfArgv(path, tools)
			if err != nil {
				return extension.ExecResult{}, err
			}
			q := extension.ExecQuery{Namespace: t.namespace, Pod: t.name, Container: t.container, Command: argv}
			if tools != nil {
				q.Container, q.Timeout = tools.Name, perfToolsTimeout+5*time.Second
			}
			return h.Exec(r, t.cluster, q)
		}
		res, err := run("")
		if err == nil && res.ExitCode == 127 {
			err = extension.ErrNoSuchCommand
		}
		if errors.Is(err, extension.ErrNoSuchCommand) {
			if tools == nil && toolsAllowed(h, r, t.cluster) {
				writeProblem(w, http.StatusConflict, CodeNeedsTools, "No sh in this container: read it from a tool container.", nil)
				return
			}
			writeProblem(w, http.StatusUnprocessableEntity, CodeNoProcessReader,
				"This container has no sh to list its JVMs with.", nil)
			return
		}
		if err != nil {
			writePythonExecFailure(w, t.cluster, err)
			return
		}
		listed := parsePerfListing(string(res.Stdout), tools != nil)
		out := perfAnswer{Cluster: t.cluster, Namespace: t.namespace, Pod: t.name, Container: t.container,
			State: "read", Source: "hsperfdata", Via: via}

		pid := chosen
		switch {
		case chosen > 0:
			if _, ok := listed.files[chosen]; !ok {
				writeNoPerfFile(w, listed, chosen)
				return
			}
		case len(listed.files) == 0:
			writeNoPerfFile(w, listed, 0)
			return
		case len(listed.files) > 1:
			for p := range listed.files {
				out.PIDs = append(out.PIDs, p)
			}
			sort.Ints(out.PIDs)
			out.State = "choose"
			writeJSON(w, http.StatusOK, out)
			return
		default:
			for p := range listed.files {
				pid = p
			}
		}
		out.PID = pid
		out.SharedProcesses = tools != nil && t.sharedPIDs
		for p := range listed.java {
			if _, ok := listed.files[p]; !ok {
				out.NoFile = append(out.NoFile, p)
			}
		}
		for p := range listed.j9 {
			out.NoFile = append(out.NoFile, p)
		}
		sort.Ints(out.NoFile)

		res, err = run(listed.files[pid])
		if err != nil {
			writePythonExecFailure(w, t.cluster, err)
			return
		}
		if res.ExitCode != 0 || res.Truncated {
			writeProblem(w, http.StatusBadGateway, CodePerfUnreadable, "The JVM's performance file could not be read.", nil)
			return
		}
		counters, err := parsePerfData(res.Stdout)
		if err != nil {
			// The error is the parser's own words, never a byte of the file.
			writeProblem(w, http.StatusBadGateway, CodePerfUnreadable, "The JVM's performance file could not be read.", err)
			return
		}
		heap := counters.heap()
		m := &memoryBar{Segments: []segment{}, Markers: []marker{}, Notes: []string{}}
		hi := heapInfo{Recognised: heap.Recognised, Used: heap.Used, Committed: heap.Committed,
			Metaspace: heap.Metaspace, MetaspaceUsed: heap.MetaspaceUsed, MetaspaceCommitted: heap.MetaspaceCap}
		if heap.Recognised {
			m.HeapUsed, m.HeapCommitted = figure(heap.Used), figure(heap.Committed)
			if heap.Max > 0 {
				m.HeapMax = figure(heap.Max)
				of := func(v int64) float64 { return round(min(100, float64(v)/float64(heap.Max)*100), 1) }
				m.HeapGauge = &gauge{UsedPct: of(heap.Used), CommittedPct: of(heap.Committed)}
			}
		}
		if heap.Metaspace {
			m.MetaspaceUsed, m.MetaspaceCommitted = figure(heap.MetaspaceUsed), figure(heap.MetaspaceCap)
		}
		out.Memory = drawBar(r, h, t, m, hi, codeCache{}, nmt{}, ".")
		out.Memory.Source = "hsperfdata"
		if gc, ok := counters.gc(); ok {
			out.GC = &gc
		}
		rt := counters.runtime()
		out.Runtime = &rt
		out.Policy = counters.strings[perfPolicy]
		writeJSON(w, http.StatusOK, out)
	})
}

// writeNoPerfFile answers a container with no performance file for the JVM
// asked: OpenJ9, a HotSpot JVM run without one, or no JVM at all.
func writeNoPerfFile(w http.ResponseWriter, l perfListing, pid int) {
	j9 := len(l.j9) > 0 && (pid == 0 || l.j9[pid])
	switch {
	case j9:
		writeProblem(w, http.StatusUnprocessableEntity, CodeNotHotSpot, "OpenJ9 writes no performance file.", nil)
	case len(l.java) > 0 && (pid == 0 || l.java[pid]):
		writeProblem(w, http.StatusUnprocessableEntity, CodeNoPerfData,
			"No performance file for this JVM.", nil)
	default:
		writeProblem(w, http.StatusNotFound, CodeNoJVM, "No JVM runs in this container.", nil)
	}
}
