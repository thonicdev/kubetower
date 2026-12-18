package web

import (
	"testing"

	"github.com/thonicdev/kubetower/internal/identity"
)

// capabilities.nativeWindow is true for a native window's own session, and
// only there: whether this process drew the window or a second launch drew
// its own on this server (the first instance fell back to a browser), the
// session opened by the window's one-time code is told so. A browser on the
// same desktop is another session, and nothing is told under the server
// profile.
func TestTheNativeWindowCapabilityFollowsTheWindowsSession(t *testing.T) {
	cases := []struct {
		name       string
		inCluster  bool
		replicated bool
		capability bool
	}{
		{"the desktop", false, false, true},
		{"the server profile", true, false, false},
		{"several replicas", false, true, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			server := serverFor(t, c.inCluster)
			server.replicated = c.replicated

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
