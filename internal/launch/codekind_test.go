package launch

// Which kind of one-time code each opener asks for is what a session's
// nativeWindow rests on: a native window's code marks its session as the
// window, a browser's does not. These pin each opener to its kind.

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// kindMint answers a code naming the kind asked for, and records each ask.
func kindMint(asked *[]bool) func(native bool) (string, error) {
	return func(native bool) (string, error) {
		*asked = append(*asked, native)
		if native {
			return "code-for-the-native-window", nil
		}
		return "code-for-a-browser", nil
	}
}

func TestTheNativeWindowIsHandedANativeCode(t *testing.T) {
	t.Setenv("KT_STATE_DIR", t.TempDir())
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	listen := strings.TrimPrefix(srv.URL, "http://")

	previousNative, previousStart := drawNative, startProcess
	t.Cleanup(func() { drawNative, startProcess = previousNative, previousStart })
	var drawn string
	drawNative = func(url string, _ windowSources) bool { drawn = url; return true }
	startProcess = func(string, ...string) error { t.Error("a process was started beside a drawn window"); return nil }

	var asked []bool
	if !openWindow(context.Background(), listen, kindMint(&asked), windowSources{}) {
		t.Fatal("openWindow says no native window closed, but one was drawn")
	}
	if !strings.Contains(drawn, "code-for-the-native-window") {
		t.Errorf("the native window was opened on %q, not on a native code", drawn)
	}
	if len(asked) != 1 || !asked[0] {
		t.Errorf("codes asked %v, want one native code", asked)
	}
}

func TestEveryBrowserIsHandedABrowserCode(t *testing.T) {
	t.Setenv("KT_STATE_DIR", t.TempDir())
	var asked []bool
	target := browserTarget("127.0.0.1:5823", kindMint(&asked), t.TempDir())
	if target == consoleURL("127.0.0.1:5823") {
		t.Fatal("no page was written, so this test proves nothing")
	}
	if len(asked) != 1 || asked[0] {
		t.Errorf("codes asked %v, want one browser code", asked)
	}
}
