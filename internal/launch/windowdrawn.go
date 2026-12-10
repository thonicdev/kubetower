package launch

import (
	"runtime"
	"sync"

	"github.com/thonicdev/kubetower/internal/web"
)

// windowDrawn is whether the desktop's own native window is drawn now: its
// session is told so (`capabilities.nativeWindow`), and the pages hide what
// only opens in a browser of its own there, a CNPG table's ⧉ (#460).
type windowDrawn struct {
	mu    sync.Mutex
	drawn bool
}

// attach is the native window saying it is drawn (true) or has closed.
func (w *windowDrawn) attach(drawn bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.drawn = drawn
}

// Drawn is web.NativeWindow.
func (w *windowDrawn) Drawn() bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.drawn
}

// startWindowDrawn is the fact where a native window can be drawn (Windows
// and macOS), nil elsewhere.
func startWindowDrawn() *windowDrawn {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		return nil
	}
	return &windowDrawn{}
}

// setupNativeWindow is w as the server takes it: a nil interface, not a nil
// pointer in one, where no native window can be drawn.
func setupNativeWindow(w *windowDrawn) web.NativeWindow {
	if w == nil {
		return nil
	}
	return w
}
