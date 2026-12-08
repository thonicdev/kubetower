package web

import (
	"testing"

	"github.com/thonicdev/kubetower/internal/identity"
)

// windowFixture is the desktop's native window, drawn or not.
type windowFixture struct{ drawn bool }

func (f windowFixture) Drawn() bool { return f.drawn }

// capabilities.nativeWindow is true only for the native window's own session,
// while it is drawn, and never under the server profile.
func TestTheNativeWindowCapabilityFollowsTheNativeWindow(t *testing.T) {
	cases := []struct {
		name       string
		inCluster  bool
		replicated bool
		window     NativeWindow
		offered    bool
		capability bool
	}{
		{"the desktop window drawn", false, false, windowFixture{drawn: true}, true, true},
		{"the browser fallback", false, false, windowFixture{}, true, false},
		{"no native window on this platform", false, false, nil, false, false},
		{"the server profile", true, false, windowFixture{drawn: true}, false, false},
		{"several replicas", false, true, windowFixture{drawn: true}, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			server := serverFor(t, c.inCluster)
			server.replicated = c.replicated
			server.setup.NativeWindow = c.window

			if got := server.nativeWindow() != nil; got != c.offered {
				t.Errorf("the native window is read: %v, want %v", got, c.offered)
			}
			window := signedIn(identity.Who{Name: "shared", Method: identity.Launch, Window: true})
			if got := (apiProfile{server}).Capabilities(window).NativeWindow; got != c.capability {
				t.Errorf("capabilities.nativeWindow = %v, want %v", got, c.capability)
			}
			// A browser on the same desktop is another session: its ⧉ is
			// offered.
			browser := signedIn(identity.Who{Name: "shared", Method: identity.Launch})
			if (apiProfile{server}).Capabilities(browser).NativeWindow {
				t.Error("a session that is not the native window's is told nativeWindow")
			}
			if (apiProfile{server}).Capabilities(nil).NativeWindow {
				t.Error("no session is told nativeWindow")
			}
		})
	}
}
