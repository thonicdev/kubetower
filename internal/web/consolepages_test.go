package web

import (
	"testing"

	"github.com/thonicdev/kubetower/internal/api"
)

// consolePagesFixture is the desktop's console pages, in the native window
// or not.
type consolePagesFixture struct{ drawn bool }

func (f consolePagesFixture) Available() bool { return f.drawn }

func (consolePagesFixture) OpenConsolePage(string) error { return nil }

// capabilities.nativeWindow is true only where the console is in the
// desktop's native window, and the API is handed the pages only where they
// can open: never under the server profile or with several replicas.
func TestTheNativeWindowCapabilityFollowsTheNativeWindow(t *testing.T) {
	cases := []struct {
		name       string
		inCluster  bool
		replicated bool
		pages      api.ConsolePages
		offered    bool
		capability bool
	}{
		{"the desktop window drawn", false, false, consolePagesFixture{drawn: true}, true, true},
		{"the browser fallback", false, false, consolePagesFixture{}, true, false},
		{"no native window on this platform", false, false, nil, false, false},
		{"the server profile", true, false, consolePagesFixture{drawn: true}, false, false},
		{"several replicas", false, true, consolePagesFixture{drawn: true}, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			server := serverFor(t, c.inCluster)
			server.replicated = c.replicated
			server.setup.ConsolePages = c.pages

			if got := server.consolePages() != nil; got != c.offered {
				t.Errorf("the API is handed the console pages: %v, want %v", got, c.offered)
			}
			if got := (apiProfile{server}).Capabilities(nil).NativeWindow; got != c.capability {
				t.Errorf("capabilities.nativeWindow = %v, want %v", got, c.capability)
			}
		})
	}
}
