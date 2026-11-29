package auth

import (
	"testing"

	"github.com/thonicdev/kubetower/extension"
)

// The extras' held reads key on the session cookie by its name
// (extension.Person): it is the one the console sets.
func TestTheSessionCookieIsTheConsoles(t *testing.T) {
	if extension.SessionCookie != defaultCookieName {
		t.Errorf("extension.SessionCookie is %q, the console sets %q", extension.SessionCookie, defaultCookieName)
	}
}
