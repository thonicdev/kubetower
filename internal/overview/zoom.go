package overview

import "strings"

// The series a zoom can be of. Strings because they travel through a query
// parameter and back. Network is missing on purpose; see ZoomSeriesFor.
const (
	ZoomSeriesCPU    = "cpu"
	ZoomSeriesMemory = "memory"
	ZoomSeriesDisk   = "disk"
)

// ZoomSeriesFor reads a series out of a chart's title or key: "CPU" or "CPU
// used", "Memory" or "Memory used", "Container filesystem", "Node filesystem"
// or `disk`.
//
// Not the network chart, which is one chart of two Histories. Anything else is
// unrecognized rather than guessed: a zoom of the wrong series looks right and
// is about something else.
func ZoomSeriesFor(hint string) (string, bool) {
	h := strings.ToLower(strings.TrimSpace(hint))
	switch {
	case h == "":
		return "", false
	case strings.Contains(h, "cpu"):
		return ZoomSeriesCPU, true
	case strings.Contains(h, "mem"):
		return ZoomSeriesMemory, true
	case strings.Contains(h, "filesystem"), strings.Contains(h, "disk"):
		return ZoomSeriesDisk, true
	default:
		return "", false
	}
}
