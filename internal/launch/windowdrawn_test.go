package launch

import "testing"

// The native window's fact follows its attach and detach, and none is a
// window that is not drawn.
func TestTheNativeWindowIsDrawnBetweenItsAttachAndItsClose(t *testing.T) {
	var none *windowDrawn
	if none.Drawn() || setupNativeWindow(nil) != nil {
		t.Fatal("no native window reads as drawn, or as a non-nil interface")
	}
	w := &windowDrawn{}
	if w.Drawn() {
		t.Error("drawn before the window attached")
	}
	w.attach(true)
	if !w.Drawn() || !setupNativeWindow(w).Drawn() {
		t.Error("not drawn once the window attached")
	}
	w.attach(false)
	if w.Drawn() {
		t.Error("still drawn after the window closed")
	}
}
