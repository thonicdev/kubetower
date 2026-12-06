package runtimeinspect

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"

	"github.com/thonicdev/kubetower/extension"
)

// The performance file's route: the files listed, one read with cat, and
// nothing of the file but the named counters in the answer.

const perfPathPath = "/x/kind/runtime/pod/shop/billing-0/app/perfdata"

var perfListArgv = "sh -c " + perfListScript

func perfHost(t *testing.T, listing string, files map[string][]byte) *fakeHost {
	h := newHost(t, pod("shop", "billing-0", memory(corev1.Container{Name: "app", Image: "eclipse-temurin:21-jre"}, "", "256Mi")))
	h.execs = map[string]execAnswer{perfListArgv: {res: extension.ExecResult{Stdout: []byte(listing)}}}
	for path, b := range files {
		h.execs["cat "+path] = execAnswer{res: extension.ExecResult{Stdout: b}}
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
	if len(h.ran) != 2 || strings.Join(h.ran[0], " ") != perfListArgv || strings.Join(h.ran[1], " ") != "cat /tmp/hsperfdata_app/1" {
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
		h := perfHost(t, "perf 7 /tmp/hsperfdata_root/7\n", map[string][]byte{"/tmp/hsperfdata_root/7": perfFile(t, name)})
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
		h := perfHost(t, "perf 1 /tmp/hsperfdata_app/1\n", nil)
		h.execs["cat /tmp/hsperfdata_app/1"] = answer
		rec := post(t, h, perfPathPath, "")
		if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), CodePerfUnreadable) ||
			strings.Contains(rec.Body.String(), "planted") {
			t.Errorf("%s answered %d %s", name, rec.Code, rec.Body.String())
		}
	}
}

func TestAContainerWithNoShellSaysSo(t *testing.T) {
	h := perfHost(t, "", nil)
	h.execs[perfListArgv] = execAnswer{err: extension.ErrNoSuchCommand}
	rec := post(t, h, perfPathPath, "")
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), CodeNoProcessReader) {
		t.Errorf("answered %d %s", rec.Code, rec.Body.String())
	}
}

// The script signals nothing and reads no command line: it lists files and
// reads exe links and maps, nothing else.
func TestTheListingScriptReadsNoCommandLineAndSendsNoSignal(t *testing.T) {
	for _, word := range []string{"cmdline", "kill", "environ", "jcmd", "jattach", ".attach_pid"} {
		if strings.Contains(perfListScript, word) {
			t.Errorf("the script holds %q", word)
		}
	}
}

func TestPerfArgvCatsOnlyAPerformanceFile(t *testing.T) {
	for _, bad := range []string{"/etc/passwd", "/tmp/hsperfdata_app/../x/1", "/tmp/hsperfdata_app/1;id", "/tmp/hsperfdata_/1",
		"/proc/1/environ", "/tmp/hsperfdata_app/1 /etc/shadow"} {
		if argv, err := perfArgv(bad); err == nil {
			t.Errorf("%q gave %q", bad, argv)
		}
	}
	if argv, err := perfArgv("/tmp/hsperfdata_app/1"); err != nil || strings.Join(argv, " ") != "cat /tmp/hsperfdata_app/1" {
		t.Errorf("%q %v", argv, err)
	}
}
