package runtimeinspect

import (
	"bytes"
	"encoding/binary"
	"math"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/thonicdev/kubetower/extension"
)

// withSafepoint is a JDK 21 performance file whose sun.rt.safepointTime is
// ticks: the counter's eight bytes found once in the file and replaced.
func withSafepoint(t *testing.T, ticks int64) []byte {
	t.Helper()
	b := perfFile(t, "jdk21-g1")
	c, err := parsePerfData(b)
	if err != nil {
		t.Fatal(err)
	}
	old := make([]byte, 8)
	binary.LittleEndian.PutUint64(old, uint64(c.longs[perfSafepointTime]))
	if bytes.Count(b, old) != 1 {
		t.Fatalf("the counter's bytes are in the file %d times", bytes.Count(b, old))
	}
	repl := make([]byte, 8)
	binary.LittleEndian.PutUint64(repl, uint64(ticks))
	return bytes.Replace(b, old, repl, 1)
}

// The pause is the safepoint counter's growth across the command, over the
// clock's frequency; nothing where a read failed or the JVM restarted.
func TestThePauseIsTheSafepointCountersGrowth(t *testing.T) {
	read := func(ticks int64) safepointRead {
		c, err := parsePerfData(withSafepoint(t, ticks))
		if err != nil {
			t.Fatal(err)
		}
		return safepointRead{ticks: c.longs[perfSafepointTime], frequency: c.longs[perfFrequency], ok: true}
	}
	before, after := read(1_000_000), read(1_000_000+250_000_000)
	got := pauseSeconds(before, after)
	want := 250_000_000 / float64(before.frequency)
	if got == nil || math.Abs(*got-want) > 1e-9 {
		t.Fatalf("pause %v, want %v (frequency %d)", got, want, before.frequency)
	}
	for name, c := range map[string][2]safepointRead{
		"before unread":     {{}, after},
		"after unread":      {before, {}},
		"counter went back": {after, before},
		"another clock":     {before, {ticks: after.ticks, frequency: before.frequency * 2, ok: true}},
	} {
		if p := pauseSeconds(c[0], c[1]); p != nil {
			t.Errorf("%s: %v", name, *p)
		}
	}
}

// A file with no sun.rt.safepointTime says no pause, rather than a pause of
// nothing.
func TestAFileWithNoSafepointCounterSaysNoPause(t *testing.T) {
	b := perfFile(t, "jdk21-g1")
	if bytes.Count(b, []byte(perfSafepointTime)) != 1 {
		t.Fatalf("the counter's name is in the file %d times", bytes.Count(b, []byte(perfSafepointTime)))
	}
	without := bytes.Replace(b, []byte(perfSafepointTime), []byte("sun.rt.safepointTimX"), 1)
	if c, err := parsePerfData(without); err != nil {
		t.Fatal(err)
	} else if _, found := c.longs[perfSafepointTime]; found {
		t.Fatal("the counter is still read")
	}
	h := threadsHost(t, "jdk21", "")
	h.pauses = []execAnswer{{res: extension.ExecResult{Stdout: without}}, {res: extension.ExecResult{Stdout: without}}}
	rec := post(t, h, threadsPath, "")
	if got := decode[threadsAnswer](t, rec); rec.Code != http.StatusOK || got.PauseSeconds != nil || len(h.pauseReads) != 2 {
		t.Errorf("answered %d, pause %v after %d reads", rec.Code, got.PauseSeconds, len(h.pauseReads))
	}
}

// A thread dump reads the file before and after jcmd, and says the pause;
// with no file it says nothing, and the dump is answered all the same.
func TestAThreadDumpSaysItsPause(t *testing.T) {
	h := threadsHost(t, "jdk21", "")
	h.pauses = []execAnswer{{res: extension.ExecResult{Stdout: withSafepoint(t, 5_000_000)}}, {res: extension.ExecResult{Stdout: withSafepoint(t, 5_000_000+1_000_000_000)}}}
	rec := post(t, h, threadsPath, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("answered %d %s", rec.Code, rec.Body)
	}
	got := decode[threadsAnswer](t, rec)
	if got.PauseSeconds == nil || *got.PauseSeconds <= 0 {
		t.Errorf("pause %v", got.PauseSeconds)
	}
	if len(h.pauseReads) != 2 || !slices.Equal(h.pauseReads[0], []string{"sh", "-c", pauseScript, "sh", "7", ""}) {
		t.Errorf("reads %q", h.pauseReads)
	}

	h = threadsHost(t, "jdk21", "")
	rec = post(t, h, threadsPath, "")
	if got := decode[threadsAnswer](t, rec); rec.Code != http.StatusOK || got.PauseSeconds != nil || strings.Contains(rec.Body.String(), "pauseSeconds") {
		t.Errorf("no file: %d, pause %v", rec.Code, got.PauseSeconds)
	}
}

// From a tool container the file is read under the JVM's root, by its own pid.
func TestAToolContainerReadsThePauseUnderTheJVMsRoot(t *testing.T) {
	h, tc := toolsPerfHost(t, "java 4242\n", nil)
	h.guard = &execAnswer{res: extension.ExecResult{Stdout: []byte("nspid 1\nuid 1000\nme 1000\nsigcgt 0000000000000004\nsocket\ntmpw\nflags\nmaps\nhotspot\n")}}
	attach, _ := jattachArgv([]string{"jcmd", "4242", "Thread.print", "-l"}, 1, wayJ1)
	h.execs[strings.Join(tc.Command(threadsTimeout, attach...), " ")] = execAnswer{res: extension.ExecResult{Stdout: append([]byte("Connected to remote JVM\nJVM response code = 0\n"), fixture(t, "jdk21-Thread-print_-l")...)}}
	h.pauses = []execAnswer{{res: extension.ExecResult{Stdout: withSafepoint(t, 1)}}, {res: extension.ExecResult{Stdout: withSafepoint(t, 2)}}}
	rec := post(t, h, threadsPath+"?via=tools", "")
	if rec.Code != http.StatusOK || decode[threadsAnswer](t, rec).PauseSeconds == nil {
		t.Fatalf("answered %d %s", rec.Code, rec.Body)
	}
	if len(h.pauseReads) != 2 || !extension.IsToolCommand(extension.ToolsJVM, h.pauseReads[0]) ||
		!slices.Contains(h.pauseReads[0], "/proc/4242/root") || !slices.Contains(h.pauseReads[0], "1") {
		t.Errorf("reads %q", h.pauseReads)
	}
}

// A heap dump's answer is its download: the pause rides in a header, and a
// dump with no file to read has none.
func TestAHeapDumpSaysItsPauseInAHeader(t *testing.T) {
	h := newHeapHost(t)
	h.pauses = []extension.ExecResult{{Stdout: withSafepoint(t, 10)}, {Stdout: withSafepoint(t, 10+3_000_000_000)}}
	rec := post(t, h, heapPath, "")
	if rec.Code != http.StatusOK || rec.Header().Get(HeaderPauseSeconds) == "" || rec.Header().Get(HeaderPauseSeconds) == "0.000000" {
		t.Fatalf("answered %d, pause %q", rec.Code, rec.Header().Get(HeaderPauseSeconds))
	}
	h = newHeapHost(t)
	if rec := post(t, h, heapPath, ""); rec.Code != http.StatusOK || rec.Header().Get(HeaderPauseSeconds) != "" {
		t.Errorf("no file: %d, pause %q", rec.Code, rec.Header().Get(HeaderPauseSeconds))
	}
}

// A class histogram says the pause of its full GC.
func TestAHistogramSaysItsPause(t *testing.T) {
	h := histogramHost(t)
	h.pauses = []execAnswer{{res: extension.ExecResult{Stdout: withSafepoint(t, 0)}}, {res: extension.ExecResult{Stdout: withSafepoint(t, 7_000_000)}}}
	rec := post(t, h, histogramPath, `{"confirmed":true}`)
	if rec.Code != http.StatusOK || decode[histogramAnswer](t, rec).PauseSeconds == nil {
		t.Fatalf("answered %d %s", rec.Code, rec.Body)
	}
}
