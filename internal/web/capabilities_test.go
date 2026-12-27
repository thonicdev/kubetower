package web

import "testing"

// A build with no terminal layer at all offers no shell, and `claude` being nil
// is a real configuration rather than a defensive check.
func TestNoTerminalLayerOffersNoShell(t *testing.T) {
	caps := apiProfile{&Server{}}.Capabilities(nil)
	if caps.LocalShell {
		t.Fatalf("localShell=%v on a build with no terminal layer", caps.LocalShell)
	}
	if caps.Mode != "container" {
		t.Fatalf("mode = %q", caps.Mode)
	}
}
