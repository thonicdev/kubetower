package runtimeinspect

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The performance files of testdata/hsperfdata, saved by JDK 8 to 25 with
// the serial, parallel and G1 collectors (README.md there says how).

func perfFile(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "hsperfdata", name+".hsperfdata"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

var perfFiles = []string{"jdk8-serial", "jdk8-g1", "jdk11-serial", "jdk11-parallel", "jdk17-serial", "jdk17-g1",
	"jdk21-serial", "jdk21-g1", "jdk25-serial", "jdk25-live"}

func TestEveryJDKsPerformanceFileGivesTheHeapGCThreadsAndClasses(t *testing.T) {
	for _, name := range perfFiles {
		t.Run(name, func(t *testing.T) {
			c, err := parsePerfData(perfFile(t, name))
			if err != nil {
				t.Fatal(err)
			}
			heap := c.heap()
			// -Xmx64m: the maximum is 64 MiB, give or take the alignment.
			if !heap.Recognised || heap.Max < 60<<20 || heap.Max > 68<<20 {
				t.Errorf("heap max %d, recognised %v", heap.Max, heap.Recognised)
			}
			// G1's regions round its committed bytes a few bytes past the maximum.
			if heap.Used <= 0 || heap.Used > heap.Committed || heap.Committed > heap.Max+1024 {
				t.Errorf("heap used %d, committed %d, max %d", heap.Used, heap.Committed, heap.Max)
			}
			if len(heap.Generations) != 2 || heap.Generations[1].Name != "old" {
				t.Errorf("generations %+v", heap.Generations)
			}
			if !heap.Metaspace || heap.MetaspaceUsed <= 0 || heap.MetaspaceUsed > heap.MetaspaceCap {
				t.Errorf("metaspace %+v", heap)
			}
			gc, ok := c.gc()
			if !ok || len(gc.Collectors) < 2 || !gc.Collectors[0].Young || gc.Collectors[0].Invocations == 0 || gc.Uptime < 2 {
				t.Errorf("gc %+v, %v", gc, ok)
			}
			rt := c.runtime()
			// A.java starts four threads besides main, two of them daemons:
			// the peak saw them, whether or not they still run.
			if rt.ThreadsLive == nil || rt.ThreadsPeak == nil || *rt.ThreadsPeak < *rt.ThreadsLive || *rt.ThreadsPeak < 5 ||
				rt.ThreadsDaemon == nil {
				t.Errorf("threads %v %v %v", rt.ThreadsLive, rt.ThreadsPeak, rt.ThreadsDaemon)
			}
			if rt.ClassesLoaded == nil || *rt.ClassesLoaded == 0 || rt.Uptime == nil || rt.Safepoints == nil ||
				rt.SafepointSeconds == nil || rt.CompileSeconds == nil {
				t.Errorf("runtime %+v", rt)
			}
		})
	}
}

func TestG1sHeapMaximumIsTheWholeHeapNotTheSumOfItsGenerations(t *testing.T) {
	c, err := parsePerfData(perfFile(t, "jdk21-g1"))
	if err != nil {
		t.Fatal(err)
	}
	h := c.heap()
	if c.strings[perfPolicy] != "GarbageFirst" || h.Max != 64<<20 {
		t.Errorf("policy %q, max %d", c.strings[perfPolicy], h.Max)
	}
}

// Only the counters named are kept: no property, no argument, no command
// line, and neither of the two planted values.
func TestNoValueOutsideTheNamedCountersIsKept(t *testing.T) {
	for _, name := range perfFiles {
		raw := perfFile(t, name)
		if !strings.Contains(string(raw), "planted-secret-value") {
			t.Fatalf("%s does not hold the planted value: the test would prove nothing", name)
		}
		c, err := parsePerfData(raw)
		if err != nil {
			t.Fatal(err)
		}
		for k := range c.longs {
			if !perfKeep(k) {
				t.Errorf("%s kept %s", name, k)
			}
		}
		for k, v := range c.strings {
			if !perfKeep(k) || strings.Contains(v, "planted") || strings.Contains(v, "-D") || strings.Contains(v, "/") {
				t.Errorf("%s kept %s = %q", name, k, v)
			}
		}
	}
}

func TestPerfKeepTakesOnlyExactNames(t *testing.T) {
	for _, name := range []string{"java.property.app.password", "sun.rt.javaCommand", "java.rt.vmArgs", "sun.rt.jvmArgs",
		"sun.gc.collector.0.name.x", "sun.gc.collector.08.time", "sun.gc.collector.9.time", "sun.gc.generation.0.space.0.name2",
		"sun.gc.generation.0.agetable.bytes.00", "sun.gc.metaspace.usedx", "java.threads.live.x", "sun.ci.totalTime"} {
		if perfKeep(name) {
			t.Errorf("%s is kept", name)
		}
	}
	for _, name := range []string{"sun.gc.collector.0.time", "sun.gc.generation.1.space.0.used", "sun.os.hrt.ticks",
		"java.threads.daemon", "sun.rt.safepointTime"} {
		if !perfKeep(name) {
			t.Errorf("%s is dropped", name)
		}
	}
}

// bigEndian rewrites a little-endian performance file in the other order:
// the prologue, each entry's header, and each long.
func bigEndian(t *testing.T, b []byte) []byte {
	t.Helper()
	out := append([]byte(nil), b...)
	le, be := binary.LittleEndian, binary.BigEndian
	flip32 := func(at int) { be.PutUint32(out[at:], le.Uint32(b[at:])) }
	out[4] = 0
	for _, at := range []int{8, 12, 24, 28} {
		flip32(at)
	}
	be.PutUint64(out[16:], le.Uint64(b[16:]))
	at := int(le.Uint32(b[24:]))
	for range int(le.Uint32(b[28:])) {
		length := int(le.Uint32(b[at:]))
		for _, f := range []int{0, 4, 8, 16} {
			flip32(at + f)
		}
		if le.Uint32(b[at+8:]) == 0 && b[at+12] == 'J' {
			d := at + int(le.Uint32(b[at+16:]))
			be.PutUint64(out[d:], le.Uint64(b[d:]))
		}
		at += length
	}
	return out
}

func TestABigEndianFileReadsTheSame(t *testing.T) {
	raw := perfFile(t, "jdk17-g1")
	little, err := parsePerfData(raw)
	if err != nil {
		t.Fatal(err)
	}
	big, err := parsePerfData(bigEndian(t, raw))
	if err != nil {
		t.Fatal(err)
	}
	if len(big.longs) != len(little.longs) || len(big.longs) < 20 {
		t.Fatalf("%d longs big-endian, %d little", len(big.longs), len(little.longs))
	}
	for k, v := range little.longs {
		if big.longs[k] != v {
			t.Errorf("%s: %d big-endian, %d little", k, big.longs[k], v)
		}
	}
	for k, v := range little.strings {
		if big.strings[k] != v {
			t.Errorf("%s: %q big-endian, %q little", k, big.strings[k], v)
		}
	}
}

func TestAFileThatIsNotOneIsRefusedWithoutItsBytes(t *testing.T) {
	raw := perfFile(t, "jdk21-serial")
	tooLarge := make([]byte, maxPerfData+1)
	copy(tooLarge, raw)
	cut := append([]byte(nil), raw[:200]...)
	wrongVersion := append([]byte(nil), raw...)
	wrongVersion[5] = 1
	badOrder := append([]byte(nil), raw...)
	badOrder[4] = 7
	hugeCount := append([]byte(nil), raw...)
	binary.LittleEndian.PutUint32(hugeCount[28:], 1<<30)
	badEntry := append([]byte(nil), raw...)
	at := binary.LittleEndian.Uint32(raw[24:])
	binary.LittleEndian.PutUint32(badEntry[at:], 1<<30)
	for _, c := range []struct {
		name string
		b    []byte
		want error
	}{
		{"empty", nil, errNotPerfData},
		{"text", []byte("planted-secret-value is not a performance file at all, and is long enough"), errNotPerfData},
		{"too large", tooLarge, errPerfTooLarge},
		{"cut", cut, errPerfMalformed},
		{"version 1", wrongVersion, errPerfVersion},
		{"byte order 7", badOrder, errNotPerfData},
		{"entry count", hugeCount, errPerfMalformed},
		{"entry length", badEntry, errPerfMalformed},
	} {
		_, err := parsePerfData(c.b)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
		if err != nil && strings.Contains(err.Error(), "planted") {
			t.Errorf("%s: the error quotes the file: %v", c.name, err)
		}
	}
}

// A JVM still starting has not set its prologue's accessible byte: the file
// is refused rather than read half written.
func TestAFileItsJVMHasNotFinishedIsNotRead(t *testing.T) {
	raw := append([]byte(nil), perfFile(t, "jdk21-serial")...)
	raw[7] = 0
	if _, err := parsePerfData(raw); !errors.Is(err, errPerfNotReady) {
		t.Errorf("an inaccessible file read %v", err)
	}
}

// A kept long whose eight bytes would run past its entry is refused, never
// read past the entry's end.
func TestALongRunningPastItsEntryIsRefused(t *testing.T) {
	raw := append([]byte(nil), perfFile(t, "jdk21-serial")...)
	le := binary.LittleEndian
	at := int(le.Uint32(raw[24:]))
	for range int(le.Uint32(raw[28:])) {
		length := int(le.Uint32(raw[at:]))
		nameAt := at + int(le.Uint32(raw[at+4:]))
		end := nameAt
		for raw[end] != 0 {
			end++
		}
		if perfKeep(string(raw[nameAt:end])) && raw[at+12] == 'J' && le.Uint32(raw[at+8:]) == 0 {
			le.PutUint32(raw[at+16:], uint32(length-4))
			if _, err := parsePerfData(raw); !errors.Is(err, errPerfMalformed) {
				t.Errorf("a long past its entry read %v", err)
			}
			return
		}
		at += length
	}
	t.Fatal("no kept long in the file")
}
