package launch

import "testing"

func TestFitWindow(t *testing.T) {
	// A 13-inch MacBook: 1280×800 points, a 25-point menu bar on top and a
	// 75-point Dock below, origin bottom-left as AppKit's.
	usable := screenRect{X: 0, Y: 75, W: 1280, H: 700}
	for _, tc := range []struct {
		name  string
		frame screenRect
		want  screenRect
	}{
		{"the opening size, centred", screenRect{X: -80, Y: -78, W: 1440, H: 928}, screenRect{X: 0, Y: 75, W: 1280, H: 700}},
		{"one that fits stays", screenRect{X: 100, Y: 200, W: 900, H: 500}, screenRect{X: 100, Y: 200, W: 900, H: 500}},
		{"under the Dock", screenRect{X: 100, Y: 10, W: 900, H: 500}, screenRect{X: 100, Y: 75, W: 900, H: 500}},
		{"past the right edge", screenRect{X: 700, Y: 200, W: 900, H: 500}, screenRect{X: 380, Y: 200, W: 900, H: 500}},
		{"above the menu bar", screenRect{X: 0, Y: 400, W: 900, H: 500}, screenRect{X: 0, Y: 275, W: 900, H: 500}},
		{"left from a larger screen", screenRect{X: 1500, Y: 900, W: 2400, H: 1300}, screenRect{X: 0, Y: 75, W: 1280, H: 700}},
		{"no usable area read", screenRect{X: 1, Y: 2, W: 3, H: 4}, screenRect{X: 1, Y: 2, W: 3, H: 4}},
	} {
		u := usable
		if tc.name == "no usable area read" {
			u = screenRect{}
		}
		if got := fitWindow(tc.frame, u); got != tc.want {
			t.Errorf("%s: fitWindow(%v) = %v, want %v", tc.name, tc.frame, got, tc.want)
		}
	}
}
