package runtimeinspect

import (
	"strconv"
)

// The pause an action took. A thread dump, a class histogram and a heap dump
// stop the JVM at a safepoint; how long it stood still is the growth of
// sun.rt.safepointTime across the command, read from the JVM's performance
// file just before and just after it. Two reads of a file, no attach: where
// the JVM writes none (-XX:-UsePerfData, OpenJ9) the pause is not said.

// pauseScript cats the performance file of the JVM whose own pid is $1,
// under the root $2 ("" in its own container, /proc/<pid>/root from a tool
// container): a regular file, no link on its directory or itself, nor on /tmp
// but in the container's own root, $3 (empty but in a test), as perfReadScript
// allows. They are checked before it is opened and again once it is, then read through that
// descriptor, as perfReadScript does.
const pauseScript = `tmp() { [ "$own" = y ] || [ ! -L "$1/tmp" ]; }
[ "$2" = "$3" ] && own=y || own=
[ -d "$2/tmp" ] && tmp "$2" || exit 3
for f in "$2"/tmp/hsperfdata_*/"$1"; do
  [ -f "$f" ] && [ ! -L "$f" ] && [ ! -L "${f%/*}" ] || continue
  { command exec 3< "$f"; } 2>/dev/null || continue
  tmp "$2" && [ ! -L "${f%/*}" ] && [ ! -L "$f" ] || exit 3
  exec cat <&3
done
exit 3`

// safepointRead is one read of the safepoint counter.
type safepointRead struct {
	ticks, frequency int64
	ok               bool
}

// safepoint reads the counter of pid's JVM, once its way in is decided.
func (x *runner) safepoint(pid int) safepointRead {
	d := x.decide(pid)
	if d.err != nil {
		return safepointRead{}
	}
	root := ""
	if x.tools != nil {
		root = "/proc/" + strconv.Itoa(pid) + "/root"
	}
	res, err := x.exec([]string{"sh", "-c", pauseScript, "sh", strconv.Itoa(d.nspidOr(pid)), root}, listTimeout)
	if err != nil || res.ExitCode != 0 || res.Truncated {
		return safepointRead{}
	}
	c, err := parsePerfData(res.Stdout)
	if err != nil {
		return safepointRead{}
	}
	ticks, ok1 := c.longs[perfSafepointTime]
	freq, ok2 := c.longs[perfFrequency]
	return safepointRead{ticks: ticks, frequency: freq, ok: ok1 && ok2 && freq > 0}
}

// pauseSeconds is the safepoint time between two reads, in seconds; nil
// where either read failed, or the two do not belong to one JVM's life.
func pauseSeconds(before, after safepointRead) *float64 {
	if !before.ok || !after.ok || before.frequency != after.frequency || after.ticks < before.ticks {
		return nil
	}
	v := float64(after.ticks-before.ticks) / float64(before.frequency)
	return &v
}

// HeaderPauseSeconds carries a heap dump's pause beside its download.
const HeaderPauseSeconds = "X-Pause-Seconds"
