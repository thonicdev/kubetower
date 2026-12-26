package overview

import (
	"context"
	"testing"
)

func TestZoomSeriesForReadsBothSpellings(t *testing.T) {
	for _, c := range []struct {
		hint string
		want string
		ok   bool
	}{
		{"CPU", ZoomSeriesCPU, true},
		{"CPU used", ZoomSeriesCPU, true},
		{"cpu", ZoomSeriesCPU, true},
		{"Memory", ZoomSeriesMemory, true},
		{"Memory used", ZoomSeriesMemory, true},
		{"  memory  ", ZoomSeriesMemory, true},
		{"", "", false},
		// The filesystem chart, under all three names it can arrive as: the pod
		// panel's caption, the node panel's, and the bare key a rebuilt link
		// carries.
		{"Container filesystem", ZoomSeriesDisk, true},
		{"Node filesystem", ZoomSeriesDisk, true},
		{"Filesystem", ZoomSeriesDisk, true},
		{"disk", ZoomSeriesDisk, true},
		{"Disk", ZoomSeriesDisk, true},
		// Guessed rather than refused, each of these is a chart that looks right
		// and is about something else. The network ones are refused *by design*
		// and not by omission — see TestTheNetworkChartStaysUnzoomable.
		{"Network", "", false},
		{"Network in", "", false},
		{"Pod network", "", false},
		{"Pods by phase", "", false},
	} {
		got, ok := ZoomSeriesFor(c.hint)
		if got != c.want || ok != c.ok {
			t.Errorf("ZoomSeriesFor(%q) = %q, %v; want %q, %v", c.hint, got, ok, c.want, c.ok)
		}
	}
}

// The captions this resolves are not written here — they are written by the
// series specs in object.go, and a rename there is invisible to the test above.
//
// So the labels come from `Options()` on a real history, which is the same
// method the panel's selector reads and the same string it puts in
// `data-chart-zoom`. Rename "Container filesystem" and this fails; add a fifth
// chart and it fails too, which is the point — a chart the panel offers must
// either open or be knowingly listed here as one that does not.
func TestEveryChartThePanelOffersEitherOpensOrIsKnowinglyRefused(t *testing.T) {
	// Non-nil metrics so `fill` runs and stamps each series with its real title.
	// What it answers does not matter; nothing here reads a point.
	m := &recordingMetrics{answer: matrix(t, [2]any{1.0, "1"}), probe: everyCounter(t)}

	want := map[string]string{
		ChartCPU:    ZoomSeriesCPU,
		ChartMemory: ZoomSeriesMemory,
		ChartDisk:   ZoomSeriesDisk,
		// Empty means "must not resolve". See TestTheNetworkChartStaysUnzoomable.
		ChartNetwork: "",
	}

	for _, h := range []ObjectHistory{
		PodHistory(context.Background(), m, "any", "kube-system", "coredns-abc", WindowFor("1h")),
		NodeHistory(context.Background(), m, "any", "ip-10-0-1-7", WindowFor("1h")),
	} {
		for _, option := range h.Options() {
			got, ok := ZoomSeriesFor(option.Label)
			expected, listed := want[option.Key]
			if !listed {
				t.Errorf("the panel offers a chart called %q (%s) that this test has never heard of; "+
					"decide whether the overlay opens it before shipping it", option.Key, option.Label)
				continue
			}
			if expected == "" {
				if ok {
					t.Errorf("%q (%s) resolved to %q; it is refused on purpose and now opens an overlay",
						option.Key, option.Label, got)
				}
				continue
			}
			if !ok || got != expected {
				t.Errorf("ZoomSeriesFor(%q) = %q, %v; the panel marks this chart %s and the overlay must open it",
					option.Label, got, ok, expected)
			}
		}
	}
}

// Network is one chart and two Histories, and that is why it does not open.
//
// Zooming it as one series would mean picking in or out and discarding the
// comparison the shared axes exist for. This is deliberate, and it is a test
// because the obvious extension is to add network beside the filesystem chart.
func TestTheNetworkChartStaysUnzoomable(t *testing.T) {
	for _, label := range []string{"Network", "Network in", "Network out", "Pod network", "Pod network in"} {
		if series, ok := ZoomSeriesFor(label); ok {
			t.Errorf("ZoomSeriesFor(%q) = %q; the overlay draws one series and this chart is two, "+
				"so opening it throws away the in-versus-out reading that is the only reason they share axes",
				label, series)
		}
	}
}
