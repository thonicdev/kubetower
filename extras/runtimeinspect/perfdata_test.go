package runtimeinspect

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"github.com/thonicdev/kubetower/extension"
)

// The performance file's route: the files listed, one read with cat, and
// nothing of the file but the named counters in the answer.

const perfPathPath = "/x/kind/runtime/pod/shop/billing-0/app/perfdata"

var perfListArgv = "sh -c " + perfListScript

// readArgv is the argv that reads path in the container.
func readArgv(path string) string { return "sh -c " + perfReadScript + " sh " + path }

func perfHost(t *testing.T, listing string, files map[string][]byte) *fakeHost {
	h := newHost(t, pod("shop", "billing-0", memory(corev1.Container{Name: "app", Image: "eclipse-temurin:21-jre"}, "", "256Mi")))
	h.execs = map[string]execAnswer{perfListArgv: {res: extension.ExecResult{Stdout: []byte(listing)}}}
	for path, b := range files {
		h.execs[readArgv(path)] = execAnswer{res: extension.ExecResult{Stdout: b}}
	}
	return h
}

func TestOneJVMIsReadFromItsPerformanceFileAlone(t *testing.T) {
	file := perfFile(t, "jdk21-g1")
	h := perfHost(t, "perf 1 /tmp/hsperfdata_app/1\njava 1\n", map[string][]byte{"/tmp/hsperfdata_app/1": file})
	rec := post(t, h, perfPathPath, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
	}
	if len(h.ran) != 2 || strings.Join(h.ran[0], " ") != perfListArgv || strings.Join(h.ran[1], " ") != readArgv("/tmp/hsperfdata_app/1") {
		t.Errorf("ran %q", h.ran)
	}
	var got perfAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.State != "read" || got.PID != 1 || got.Source != "hsperfdata" || got.Policy != "GarbageFirst" {
		t.Errorf("answered %+v", got)
	}
	m := got.Memory
	if m == nil || m.Source != "hsperfdata" || m.HeapMax == nil || m.HeapMax.Bytes != 64<<20 || m.HeapUsed == nil ||
		m.MetaspaceUsed == nil || m.HeapGauge == nil || len(m.Segments) < 2 {
		t.Errorf("memory %+v", m)
	}
	if got.GC == nil || len(got.GC.Collectors) != 3 || got.GC.Policy != "GarbageFirst" {
		t.Errorf("gc %+v", got.GC)
	}
	rt := got.Runtime
	if rt == nil || rt.ThreadsLive == nil || rt.ClassesLoaded == nil || rt.CompileSeconds == nil || rt.Uptime == nil ||
		len(rt.Generations) != 2 {
		t.Errorf("runtime %+v", rt)
	}
}

// Every value of the file outside the named counters stays out of the
// answer: the planted properties, the command line, the arguments.
func TestNoValueOfTheFileOutsideTheNamedCountersLeavesTheRoute(t *testing.T) {
	for _, name := range perfFiles {
		h := perfHost(t, "perf 7 /tmp/hsperfdata_root/7\njava 7\n", map[string][]byte{"/tmp/hsperfdata_root/7": perfFile(t, name)})
		rec := post(t, h, perfPathPath, "")
		body := rec.Body.String()
		if rec.Code != http.StatusOK {
			t.Fatalf("%s answered %d %s", name, rec.Code, body)
		}
		for _, leak := range []string{"planted", "-Xmx", "-XX", "java.property", "PerfDataSaveFile", "/tmp/c", "A.java",
			"hsperfdata_root"} {
			if strings.Contains(body, leak) {
				t.Errorf("%s: the answer holds %q", name, leak)
			}
		}
	}
}

func TestSeveralJVMsAreListedForAChoiceAndOneIsReadOnceChosen(t *testing.T) {
	listing := "perf 12 /tmp/hsperfdata_app/12\nperf 1 /tmp/hsperfdata_app/1\njava 1\njava 12\n"
	h := perfHost(t, listing, map[string][]byte{"/tmp/hsperfdata_app/12": perfFile(t, "jdk17-serial")})
	rec := post(t, h, perfPathPath, "")
	var got perfAnswer
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusOK || got.State != "choose" || len(got.PIDs) != 2 || got.PIDs[0] != 1 || got.PIDs[1] != 12 ||
		got.Memory != nil || len(h.ran) != 1 {
		t.Fatalf("answered %d %s, ran %q", rec.Code, rec.Body.String(), h.ran)
	}
	rec = post(t, h, perfPathPath+"?pid=12", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"pid":12`) {
		t.Errorf("chosen answered %d %s", rec.Code, rec.Body.String())
	}
	rec = post(t, h, perfPathPath+"?pid=99", "")
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), CodeNoJVM) {
		t.Errorf("a pid with no file answered %d %s", rec.Code, rec.Body.String())
	}
}

func TestAContainerWithNoFileSaysWhy(t *testing.T) {
	for _, c := range []struct {
		listing string
		status  int
		code    string
	}{
		{"java 1\n", http.StatusUnprocessableEntity, CodeNoPerfData},
		{"j9 1\n", http.StatusUnprocessableEntity, CodeNotHotSpot},
		{"", http.StatusNotFound, CodeNoJVM},
		// A path the script would never print is not read.
		{"perf 1 /tmp/hsperfdata_app/../../etc/passwd\njava 1\n", http.StatusUnprocessableEntity, CodeNoPerfData},
		{"perf 2 /tmp/hsperfdata_app/1\n", http.StatusNotFound, CodeNoJVM},
	} {
		h := perfHost(t, c.listing, nil)
		rec := post(t, h, perfPathPath, "")
		if rec.Code != c.status || !strings.Contains(rec.Body.String(), `"code":"`+c.code+`"`) || len(h.ran) != 1 {
			t.Errorf("%q answered %d %s, ran %q", c.listing, rec.Code, rec.Body.String(), h.ran)
		}
	}
}

func TestAFileThatCannotBeReadIsNamedAndNotQuoted(t *testing.T) {
	for name, answer := range map[string]execAnswer{
		"refused":   {res: extension.ExecResult{ExitCode: 1, Stderr: []byte("cat: Permission denied")}},
		"garbage":   {res: extension.ExecResult{Stdout: []byte("planted-secret-value and more text than a prologue holds")}},
		"truncated": {res: extension.ExecResult{Stdout: perfFile(t, "jdk11-serial"), Truncated: true}},
	} {
		h := perfHost(t, "perf 1 /tmp/hsperfdata_app/1\njava 1\n", nil)
		h.execs[readArgv("/tmp/hsperfdata_app/1")] = answer
		rec := post(t, h, perfPathPath, "")
		if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), CodePerfUnreadable) ||
			strings.Contains(rec.Body.String(), "planted") {
			t.Errorf("%s answered %d %s", name, rec.Code, rec.Body.String())
		}
	}
}

// A container with no sh: a tool container reads it where they are on, and
// nothing is added by this route.
func TestAContainerWithNoShellAsksForAToolContainer(t *testing.T) {
	h := perfHost(t, "", nil)
	h.execs[perfListArgv] = execAnswer{err: extension.ErrNoSuchCommand}
	rec := post(t, h, perfPathPath, "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"code":"`+CodeNeedsTools+`"`) ||
		len(h.toolsAsked) != 0 {
		t.Errorf("answered %d %s, asked %+v", rec.Code, rec.Body.String(), h.toolsAsked)
	}
	off := &toolboxHost{fakeHost: perfHost(t, "", nil), settings: map[string]string{SettingTools: toolsOff}}
	off.execs[perfListArgv] = execAnswer{err: extension.ErrNoSuchCommand}
	rec = post(t, off, perfPathPath, "")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), CodeNoProcessReader) {
		t.Errorf("tools off answered %d %s", rec.Code, rec.Body.String())
	}
}

// toolsPerfHost is a host whose container has no sh, beside a running tool
// container of the jvm purpose.
func toolsPerfHost(t *testing.T, listing string, files map[string][]byte) (*fakeHost, extension.ToolContainer) {
	h := newHost(t, pod("shop", "billing-0", memory(corev1.Container{Name: "app", Image: "distroless/java21"}, "", "256Mi")))
	tc := extension.ToolContainer{Name: "kt-tools-jvm-abcde", Reused: true, Planned: true, UserKnown: true, User: 1000,
		Group: 1000, Budget: extension.ToolBudgets[extension.ToolsJVM], Stays: true}
	h.tools = tc
	list, _ := perfArgv("", &tc)
	h.execs = map[string]execAnswer{strings.Join(list, " "): {res: extension.ExecResult{Stdout: []byte(listing)}}}
	for path, b := range files {
		argv, err := perfArgv(path, &tc)
		if err != nil {
			t.Fatal(err)
		}
		h.execs[strings.Join(argv, " ")] = execAnswer{res: extension.ExecResult{Stdout: b}}
	}
	return h, tc
}

func TestAToolContainerReadsTheFileThroughTheProcessRoot(t *testing.T) {
	path := "/proc/1/root/tmp/hsperfdata_app/1"
	h, _ := toolsPerfHost(t, "perf 1 "+path+"\njava 1\n", map[string][]byte{path: perfFile(t, "jdk21-g1")})
	rec := post(t, h, perfPathPath+"?via=tools", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"via":"tools"`) ||
		strings.Contains(rec.Body.String(), "planted") {
		t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
	}
	if len(h.toolsAsked) != 1 || !h.toolsAsked[0].Plan || h.toolsAsked[0].Purpose != extension.ToolsJVM ||
		h.toolsAsked[0].Target != "app" {
		t.Errorf("asked %+v", h.toolsAsked)
	}
	if len(h.ran) != 2 || h.containers[0] != "kt-tools-jvm-abcde" || h.containers[1] != "kt-tools-jvm-abcde" {
		t.Fatalf("ran %q in %q", h.ran, h.containers)
	}
	for _, argv := range h.ran {
		if !extension.IsToolCommand(extension.ToolsJVM, argv) {
			t.Errorf("%q is not bounded", argv)
		}
	}
	if last := h.ran[1]; last[len(last)-3] != perfReadScript || last[len(last)-1] != path {
		t.Errorf("read with %q", last)
	}
}

// The route never adds a tool container: with none running, it says so.
func TestWithNoToolContainerRunningTheRouteAddsNone(t *testing.T) {
	h, tc := toolsPerfHost(t, "", nil)
	tc.Reused, tc.Name = false, ""
	h.tools = tc
	rec := post(t, h, perfPathPath+"?via=tools", "")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), CodeNeedsTools) || len(h.ran) != 0 {
		t.Errorf("answered %d %s, ran %q", rec.Code, rec.Body.String(), h.ran)
	}
	for _, q := range h.toolsAsked {
		if !q.Plan {
			t.Errorf("asked to add %+v", q)
		}
	}
	off := &toolboxHost{fakeHost: h, settings: map[string]string{SettingTools: toolsOff}}
	if rec := post(t, off, perfPathPath+"?via=tools", ""); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), CodeToolsOff) {
		t.Errorf("tools off answered %d %s", rec.Code, rec.Body.String())
	}
	if rec := post(t, h, perfPathPath+"?via=elsewhere", ""); rec.Code != http.StatusBadRequest {
		t.Errorf("an unknown via answered %d", rec.Code)
	}
}

func TestAToolContainerListingNamesOnlyAProcesssOwnFile(t *testing.T) {
	for listing, want := range map[string]int{
		"perf 7 /proc/7/root/tmp/hsperfdata_app/7\njava 7\n":       1,
		"perf 7 /proc/8/root/tmp/hsperfdata_app/7\njava 7\n":       0,
		"perf 7 /proc/7/root/tmp/hsperfdata_app/8\njava 7\n":       0,
		"perf 7 /tmp/hsperfdata_app/7\njava 7\n":                   0,
		"perf 7 /proc/7/root/tmp/hsperfdata_app/../../7\njava 7\n": 0,
		"perf 7 /proc/7/root/etc/hsperfdata_app/7\njava 7\n":       0,
		"perf 7 /proc/7/root/tmp/hsperfdata_app/7 extra\njava 7\n": 0,
	} {
		if got := len(parsePerfListing(listing, true).files); got != want {
			t.Errorf("%q listed %d files", listing, got)
		}
	}
	if len(parsePerfListing("perf 7 /proc/7/root/tmp/hsperfdata_app/7\njava 7\n", false).files) != 0 {
		t.Error("the container's own listing took a tool container's path")
	}
}

// The script signals nothing and reads no command line: it lists files and
// reads exe links and maps, nothing else.
func TestTheListingScriptReadsNoCommandLineAndSendsNoSignal(t *testing.T) {
	for _, script := range []string{perfListScript, perfToolsListScript} {
		for _, word := range []string{"cmdline", "kill", "environ", "jcmd", "jattach", ".attach_pid"} {
			if strings.Contains(script, word) {
				t.Errorf("the script holds %q", word)
			}
		}
	}
}

func TestPerfArgvCatsOnlyAPerformanceFile(t *testing.T) {
	for _, bad := range []string{"/etc/passwd", "/tmp/hsperfdata_app/../x/1", "/tmp/hsperfdata_app/1;id", "/tmp/hsperfdata_/1",
		"/proc/1/environ", "/tmp/hsperfdata_app/1 /etc/shadow"} {
		if argv, err := perfArgv(bad, nil); err == nil {
			t.Errorf("%q gave %q", bad, argv)
		}
	}
	if argv, err := perfArgv("/tmp/hsperfdata_app/1", nil); err != nil || strings.Join(argv, " ") != readArgv("/tmp/hsperfdata_app/1") {
		t.Errorf("%q %v", argv, err)
	}
	tc := &extension.ToolContainer{Budget: extension.ToolBudgets[extension.ToolsJVM]}
	for _, bad := range []string{"/tmp/hsperfdata_app/1", "/proc/1/root/etc/shadow", "/proc/1/root/tmp/hsperfdata_app/1;id"} {
		if argv, err := perfArgv(bad, tc); err == nil {
			t.Errorf("%q gave %q in a tool container", bad, argv)
		}
	}
}

// A file whose pid is no java now - a stale file, its pid reused - is not
// read; a JVM with no file beside the one read is named.
func TestOnlyAJavaProcesssFileIsReadAndTheOthersAreNamed(t *testing.T) {
	listing := "perf 1 /tmp/hsperfdata_app/1\nperf 9 /tmp/hsperfdata_app/9\njava 1\njava 4\nj9 6\n"
	h := perfHost(t, listing, map[string][]byte{"/tmp/hsperfdata_app/1": perfFile(t, "jdk21-g1")})
	rec := post(t, h, perfPathPath, "")
	var got perfAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("answered %d %s", rec.Code, rec.Body.String())
	}
	if got.State != "read" || got.PID != 1 || len(got.NoFile) != 2 || got.NoFile[0] != 4 || got.NoFile[1] != 6 ||
		got.SharedProcesses {
		t.Errorf("answered %+v", got)
	}
	if l := parsePerfListing("perf 9 /tmp/hsperfdata_app/9\njava 1\n", false); len(l.files) != 0 || l.other[9] == "" {
		t.Errorf("a file beside a java, whose process is not one, kept %+v, other %+v", l.files, l.other)
	}
}

// A JVM another launcher started (jsvc, a binary that loads libjvm) is no
// java: with no java listed, its file is read.
func TestAJVMOfAnotherLauncherIsReadWhenNoJavaIsListed(t *testing.T) {
	h := perfHost(t, "perf 9 /tmp/hsperfdata_app/9\n", map[string][]byte{"/tmp/hsperfdata_app/9": perfFile(t, "jdk21-g1")})
	rec := post(t, h, perfPathPath, "")
	var got perfAnswer
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK || got.State != "read" || got.PID != 9 {
		t.Errorf("answered %d %s", rec.Code, rec.Body.String())
	}
	// Beside an OpenJ9 one, it is not.
	if l := parsePerfListing("perf 9 /tmp/hsperfdata_app/9\nj9 4\n", false); len(l.files) != 0 || l.other[9] == "" {
		t.Errorf("beside an OpenJ9 JVM: files %+v, other %+v", l.files, l.other)
	}
}

// Beside a java with no file, a file whose process is not a java is named,
// not read, and asked for by its pid it says why.
func TestAFileWhoseProcessIsNotAJavaIsNamed(t *testing.T) {
	h := perfHost(t, "perf 12 /tmp/hsperfdata_app/12\nperf 9 /tmp/hsperfdata_app/9\njvm 12\njava 4\njvm 9\n", nil)
	rec := post(t, h, perfPathPath, "")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), CodeNoPerfData) ||
		!strings.Contains(rec.Body.String(), "The files of processes 9, 12 are not read: they are not a java.") {
		t.Errorf("answered %d %s", rec.Code, rec.Body.String())
	}
	rec = post(t, h, perfPathPath+"?pid=12", "")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), CodeNoPerfData) ||
		!strings.Contains(rec.Body.String(), "Process 12 has a performance file, not read: it is not a java.") {
		t.Errorf("pid 12 answered %d %s", rec.Code, rec.Body.String())
	}
}

// What is known of a left file's process is what is said of it, and a process
// that could not be read is not called anything.
func TestAFileLeftIsNamedByWhatIsKnownOfItsProcess(t *testing.T) {
	file := func(pids ...string) string {
		var out strings.Builder
		for _, pid := range pids {
			out.WriteString("perf " + pid + " /tmp/hsperfdata_app/" + pid + "\n")
		}
		return out.String()
	}
	for name, c := range map[string]struct {
		listing, query string
		status         int
		code, says     string
	}{
		"a stale file alone is not the JVM": {file("1") + "nojvm 1\n", "", http.StatusNotFound, CodeNoJVM,
			"No JVM runs in this container. The file of process 1 is not read: it is not a JVM."},
		"a stale file asked for": {file("1") + "nojvm 1\n", "?pid=1", http.StatusUnprocessableEntity, CodeNoPerfData,
			"Process 1 has a performance file, not read: it is not a JVM."},
		"each kind beside a java": {file("5", "6", "7", "8") + "java 4\njvm 5\nnojvm 6\n", "", http.StatusUnprocessableEntity, CodeNoPerfData,
			"No performance file for this JVM. The file of process 5 is not read: it is not a java." +
				" The file of process 6 is not read: it is not a JVM." +
				" The files of processes 7, 8 are not read: their executable could not be read."},
		"unread, asked for": {file("7") + "java 4\n", "?pid=7", http.StatusUnprocessableEntity, CodeNoPerfData,
			"Process 7 has a performance file, not read: its executable could not be read."},
		"beside an OpenJ9 one": {file("5") + "j9 4\njvm 5\n", "", http.StatusUnprocessableEntity, CodeNotHotSpot,
			"OpenJ9 writes no performance file. The file of process 5 is not read: it is not a java."},
		"another pid than the one JVM's": {file("9") + "jvm 9\n", "?pid=5", http.StatusNotFound, CodeNoJVM,
			"No JVM runs as process 5."},
		"another pid than the java's": {file("4") + "java 4\n", "?pid=5", http.StatusNotFound, CodeNoJVM,
			"No JVM runs as process 5."},
	} {
		rec := post(t, perfHost(t, c.listing, nil), perfPathPath+c.query, "")
		var got problem
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != c.status || got.Code != c.code || got.Message != c.says {
			t.Errorf("%s: answered %d %s", name, rec.Code, rec.Body.String())
		}
	}
	// With no java listed, a process that runs a JVM and one that could not be
	// read are the JVMs there are to read; a stale one is not.
	l := parsePerfListing(file("5", "6", "7")+"jvm 5\nnojvm 6\n", false)
	if len(l.files) != 2 || l.files[5] == "" || l.files[7] == "" || len(l.other) != 1 || l.other[6] == "" {
		t.Errorf("files %+v, other %+v", l.files, l.other)
	}
}

// Read from a tool container in a pod whose containers share their
// processes, the JVM may be another container's, and the answer says so.
func TestAToolContainerInASharedPodSaysTheJVMMayBeAnothers(t *testing.T) {
	path := "/proc/1/root/tmp/hsperfdata_app/1"
	h, _ := toolsPerfHost(t, "perf 1 "+path+"\njava 1\n", map[string][]byte{path: perfFile(t, "jdk21-g1")})
	if err := unstructured.SetNestedField(h.pods[0].Object, true, "spec", "shareProcessNamespace"); err != nil {
		t.Fatal(err)
	}
	rec := post(t, h, perfPathPath+"?via=tools", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"sharedProcesses":true`) {
		t.Errorf("answered %d %s", rec.Code, rec.Body.String())
	}
}
