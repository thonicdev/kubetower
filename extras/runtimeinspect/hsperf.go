package runtimeinspect

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/thonicdev/kubetower/textutil"
)

// Reading a HotSpot JVM's performance file, /tmp/hsperfdata_<user>/<pid>:
// the counters jstat reads, written by the JVM into a shared file it maps.
// Reading it sends the JVM no signal and attaches nothing, so it works on a
// JRE with no jcmd and on a JVM that refuses the attach.
//
// **Only the counters named here are kept; every other entry is dropped where
// it is parsed.** The file also holds java.property.*, sun.rt.javaCommand (the
// main class and its arguments) and the JVM's arguments (java.rt.vmArgs,
// sun.rt.jvmArgs…), any of which can hold a password. Their names are skipped
// without their values being read, nothing of the file goes into a failure
// sentence, and the test checks that no other value leaves the route.
//
// The layout is the PerfDataPrologue of HotSpot's perfMemory.hpp, version
// 2.0, unchanged from JDK 5 to 25:
//
//	magic u4 (0xcafec0c0, big-endian), byte order u1 (0 big, 1 little),
//	major u1, minor u1, accessible u1, used i4, overflow i4, mod time i8,
//	entry offset i4, entry count i4
//
// then the entries, each a PerfDataEntry:
//
//	length i4, name offset i4, vector length i4, type u1, flags u1,
//	units u1, variability u1, data offset i4
//
// with its name, nul-terminated, and its data at offsets from the entry's
// start: a long (type 'J') when the vector length is 0, else a byte vector
// (type 'B'), a nul-padded string.

// The largest file read: the JVM sizes it with -XX:PerfDataMemorySize, 32
// KiB by default.
const maxPerfData = 1 << 20

var (
	errNotPerfData   = errors.New("not a HotSpot performance file")
	errPerfTooLarge  = errors.New("the performance file is larger than 1 MiB")
	errPerfVersion   = errors.New("a performance file version this page does not read")
	errPerfMalformed = errors.New("the performance file's entries run past its end")
	// errPerfNotReady is a file whose JVM has not finished writing it: its
	// prologue's accessible byte is still 0.
	errPerfNotReady = errors.New("the performance file is not ready: its JVM is still starting")
)

const perfMagic = 0xcafec0c0

// perfKeep says whether a counter is one this page reads, by its exact name:
// the heap and metaspace per generation, each collector, threads, classes,
// the compiler's time, safepoints and the clock.
func perfKeep(name string) bool {
	switch name {
	case perfFrequency, perfTicks, perfPolicy,
		"java.threads.live", "java.threads.livePeak", "java.threads.daemon",
		"java.cls.loadedClasses", "java.cls.unloadedClasses",
		perfCompileTime, "sun.rt.safepoints", perfSafepointTime, perfApplicationTime,
		"sun.gc.metaspace.used", "sun.gc.metaspace.capacity", "sun.gc.metaspace.maxCapacity",
		"sun.gc.compressedclassspace.used", "sun.gc.compressedclassspace.capacity",
		"sun.gc.compressedclassspace.maxCapacity":
		return true
	}
	if rest, ok := strings.CutPrefix(name, perfCollector); ok {
		idx, field, ok := strings.Cut(rest, ".")
		return ok && smallIndex(idx, maxCollectors) && (field == "name" || field == "invocations" || field == "time")
	}
	if rest, ok := strings.CutPrefix(name, "sun.gc.generation."); ok {
		idx, field, ok := strings.Cut(rest, ".")
		if !ok || !smallIndex(idx, maxGenerations) {
			return false
		}
		switch field {
		case "name", "capacity", "maxCapacity":
			return true
		}
		sp, ok := strings.CutPrefix(field, "space.")
		if !ok {
			return false
		}
		sidx, sfield, ok := strings.Cut(sp, ".")
		return ok && smallIndex(sidx, maxSpaces) && (sfield == "name" || sfield == "used" || sfield == "capacity")
	}
	return false
}

// The counters of time other than the collectors': the JIT compiler's, the
// safepoints' and the application's between them, in ticks of the clock.
const (
	perfCompileTime     = "java.ci.totalTime"
	perfSafepointTime   = "sun.rt.safepointTime"
	perfApplicationTime = "sun.rt.applicationTime"
)

// uptimeTicks is the ticks since the JVM started: sun.os.hrt.ticks, which
// JDK 25 no longer writes, else the application's time and the safepoints'
// added, which tile the JVM's life to within a few percent.
// uptimeTicks is the JVM's clock since it started. Where the file has no
// sun.os.hrt.ticks (JDK 25), it is the application time plus the safepoint
// time, which leaves out the time before the first and is said estimated.
func (c perfCounters) uptimeTicks() (ticks int64, ok, estimated bool) {
	if v, found := c.longs[perfTicks]; found {
		return v, true, false
	}
	app, ok1 := c.longs[perfApplicationTime]
	sp, ok2 := c.longs[perfSafepointTime]
	return app + sp, ok1 && ok2, true
}

// The most generations and spaces read; HotSpot has two generations, and
// three spaces in the young one.
const (
	maxGenerations = 4
	maxSpaces      = 4
)

func smallIndex(s string, limit int) bool {
	n, err := strconv.Atoi(s)
	return err == nil && n >= 0 && n < limit && strconv.Itoa(n) == s
}

// perfCounters is what was kept of a performance file: the longs and the
// strings, by name.
type perfCounters struct {
	longs   map[string]int64
	strings map[string]string
}

// parsePerfData reads the counters perfKeep names out of a performance file.
func parsePerfData(b []byte) (perfCounters, error) {
	if len(b) > maxPerfData {
		return perfCounters{}, errPerfTooLarge
	}
	if len(b) < 32 || binary.BigEndian.Uint32(b[0:4]) != perfMagic {
		return perfCounters{}, errNotPerfData
	}
	var order binary.ByteOrder
	switch b[4] {
	case 0:
		order = binary.BigEndian
	case 1:
		order = binary.LittleEndian
	default:
		return perfCounters{}, errNotPerfData
	}
	if b[5] != 2 {
		return perfCounters{}, fmt.Errorf("%w: %d.%d", errPerfVersion, b[5], b[6])
	}
	if b[7] == 0 {
		return perfCounters{}, errPerfNotReady
	}
	entryOffset := int64(int32(order.Uint32(b[24:28])))
	count := int64(int32(order.Uint32(b[28:32])))
	size := int64(len(b))
	if entryOffset < 32 || entryOffset > size || count < 0 || count > size/20 {
		return perfCounters{}, errPerfMalformed
	}
	out := perfCounters{longs: map[string]int64{}, strings: map[string]string{}}
	at := entryOffset
	for range count {
		if at+20 > size {
			return perfCounters{}, errPerfMalformed
		}
		length := int64(int32(order.Uint32(b[at:])))
		nameOffset := int64(int32(order.Uint32(b[at+4:])))
		vector := int64(int32(order.Uint32(b[at+8:])))
		kind := b[at+12]
		dataOffset := int64(int32(order.Uint32(b[at+16:])))
		if length < 20 || at+length > size || nameOffset < 20 || nameOffset >= length ||
			dataOffset < 0 || dataOffset > length || vector < 0 {
			return perfCounters{}, errPerfMalformed
		}
		entry := b[at : at+length]
		name := entry[nameOffset:]
		end := 0
		for end < len(name) && name[end] != 0 {
			end++
		}
		if end == len(name) {
			return perfCounters{}, errPerfMalformed
		}
		at += length
		// The name decides first: a value under a name not kept is never
		// read, so it cannot reach anything below.
		key := string(name[:end])
		if !perfKeep(key) {
			continue
		}
		switch {
		case vector == 0 && kind == 'J':
			if dataOffset+8 > length {
				return perfCounters{}, errPerfMalformed
			}
			out.longs[key] = int64(order.Uint64(entry[dataOffset:]))
		case vector > 0 && kind == 'B':
			if dataOffset+vector > length {
				return perfCounters{}, errPerfMalformed
			}
			v := entry[dataOffset : dataOffset+vector]
			n := 0
			for n < len(v) && v[n] != 0 {
				n++
			}
			out.strings[key] = textutil.Clip(string(v[:n]), 80)
		}
	}
	return out, nil
}

// perfHeap is the heap and metaspace the counters give.
type perfHeap struct {
	// Recognised is false when no generation gave a capacity.
	Recognised     bool
	Used           int64
	Committed      int64
	Max            int64
	Generations    []perfGeneration
	Metaspace      bool
	MetaspaceUsed  int64
	MetaspaceCap   int64
	MetaspaceMax   int64
	ClassSpace     bool
	ClassSpaceUsed int64
	ClassSpaceCap  int64
}

// perfGeneration is one generation of the heap: its name, the sum of its
// spaces' used bytes, what it committed and its maximum.
type perfGeneration struct {
	Name      string `json:"name"`
	Used      Figure `json:"used"`
	Committed Figure `json:"committed"`
	Max       Figure `json:"max"`
}

// heap reads the generations and the metaspace. Under G1 every generation's
// maximum is the whole heap's, so the heap's maximum is the largest of them;
// under the other collectors it is their sum.
func (c perfCounters) heap() perfHeap {
	var h perfHeap
	g1 := c.strings[perfPolicy] == "GarbageFirst"
	for g := range maxGenerations {
		prefix := "sun.gc.generation." + strconv.Itoa(g) + "."
		capacity, ok := c.longs[prefix+"capacity"]
		if !ok {
			continue
		}
		maxCap := c.longs[prefix+"maxCapacity"]
		var used int64
		for s := range maxSpaces {
			used += c.longs[prefix+"space."+strconv.Itoa(s)+".used"]
		}
		h.Recognised = true
		h.Used += used
		h.Committed += capacity
		if g1 {
			h.Max = max(h.Max, maxCap)
		} else {
			h.Max += maxCap
		}
		h.Generations = append(h.Generations, perfGeneration{Name: c.strings[prefix+"name"],
			Used: *figure(used), Committed: *figure(capacity), Max: *figure(maxCap)})
	}
	if used, ok := c.longs["sun.gc.metaspace.used"]; ok {
		h.Metaspace, h.MetaspaceUsed = true, used
		h.MetaspaceCap, h.MetaspaceMax = c.longs["sun.gc.metaspace.capacity"], c.longs["sun.gc.metaspace.maxCapacity"]
	}
	if used, ok := c.longs["sun.gc.compressedclassspace.used"]; ok {
		h.ClassSpace, h.ClassSpaceUsed, h.ClassSpaceCap = true, used, c.longs["sun.gc.compressedclassspace.capacity"]
	}
	return h
}

// gc is the GC gauge, read from the same counters PerfCounter.print prints.
func (c perfCounters) gc() (gcWork, bool) {
	lines := make([]string, 0, len(c.longs)+len(c.strings))
	for k, v := range c.longs {
		if k == perfFrequency || strings.HasPrefix(k, perfCollector) {
			lines = append(lines, k+"="+strconv.FormatInt(v, 10))
		}
	}
	if ticks, ok, _ := c.uptimeTicks(); ok {
		lines = append(lines, perfTicks+"="+strconv.FormatInt(ticks, 10))
	}
	for k, v := range c.strings {
		if k == perfPolicy || strings.HasPrefix(k, perfCollector) {
			lines = append(lines, k+`="`+v+`"`)
		}
	}
	return parseGC(lines)
}

// perfRuntime is the rest of the counters: threads, classes, the JIT
// compiler's time, safepoints. A field is nil where the file did not have it.
type perfRuntime struct {
	ThreadsLive      *int64   `json:"threadsLive"`
	ThreadsPeak      *int64   `json:"threadsPeak"`
	ThreadsDaemon    *int64   `json:"threadsDaemon"`
	ClassesLoaded    *int64   `json:"classesLoaded"`
	ClassesUnloaded  *int64   `json:"classesUnloaded"`
	CompileSeconds   *float64 `json:"compileSeconds"`
	Safepoints       *int64   `json:"safepoints"`
	SafepointSeconds *float64 `json:"safepointSeconds"`
	// Uptime is the seconds since the JVM started, by its own clock;
	// UptimeEstimated when it is the application and safepoint times added,
	// a little short of it.
	Uptime          *float64 `json:"uptime"`
	UptimeEstimated bool     `json:"uptimeEstimated,omitempty"`
	// Generations is the heap's generations, in the file's order.
	Generations []perfGeneration `json:"generations"`
}

func (c perfCounters) runtime() perfRuntime {
	long := func(k string) *int64 {
		if v, ok := c.longs[k]; ok {
			return &v
		}
		return nil
	}
	freq := c.longs[perfFrequency]
	ticks := func(v int64, ok bool, places int) *float64 {
		if !ok || freq <= 0 {
			return nil
		}
		s := round(float64(v)/float64(freq), places)
		return &s
	}
	seconds := func(k string, places int) *float64 {
		v, ok := c.longs[k]
		return ticks(v, ok, places)
	}
	up, upOK, estimated := c.uptimeTicks()
	return perfRuntime{
		ThreadsLive: long("java.threads.live"), ThreadsPeak: long("java.threads.livePeak"),
		ThreadsDaemon: long("java.threads.daemon"), ClassesLoaded: long("java.cls.loadedClasses"),
		ClassesUnloaded: long("java.cls.unloadedClasses"), CompileSeconds: seconds(perfCompileTime, 3),
		Safepoints: long("sun.rt.safepoints"), SafepointSeconds: seconds(perfSafepointTime, 3),
		Uptime: ticks(up, upOK, 1), UptimeEstimated: upOK && estimated, Generations: c.heap().Generations,
	}
}
