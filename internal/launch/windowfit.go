package launch

// screenRect is a window frame or a screen's usable area, in the screen's
// points, origin at either corner as long as both rects share it.
type screenRect struct {
	X, Y, W, H float64
}

// fitWindow brings a window frame inside a screen's usable area (the menu
// bar and the Dock taken away on a Mac): no larger than it, then moved back
// inside it. A 1440×900 window on a 13-inch screen otherwise opens with its
// bottom, and a dialog's buttons, under the Dock or off the screen, and the
// frame it was left at is restored on the next launch. A frame that already
// fits is returned as it is.
func fitWindow(frame, usable screenRect) screenRect {
	if usable.W <= 0 || usable.H <= 0 {
		return frame
	}
	fit := frame
	fit.W = min(fit.W, usable.W)
	fit.H = min(fit.H, usable.H)
	fit.X = max(usable.X, min(fit.X, usable.X+usable.W-fit.W))
	fit.Y = max(usable.Y, min(fit.Y, usable.Y+usable.H-fit.H))
	return fit
}
