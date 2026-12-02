package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// A sign-out another site started is refused, and the session it named still
// stands: the Lax cookie rides a request from any page, and a link must not
// sign a person out. The console's own page signs out.
func TestASignOutAnotherSiteStartedIsRefusedAndTheSessionStands(t *testing.T) {
	f := newFakeIdP(t, "/dex")
	a := ssoAuth(t, f, nil)
	ready(t, a)
	alice := signInAs(t, a, f, "code-alice", func(c map[string]any) { c["email"] = "alice@example.com" })

	standing := func() bool {
		req := httptest.NewRequest(http.MethodGet, consoleOrigin+"/api/session", nil)
		req.AddCookie(alice)
		_, ok := a.Current(req)
		return ok
	}
	if !standing() {
		t.Fatal("alice is not signed in: the test measures nothing")
	}

	for name, headers := range map[string]map[string]string{
		// The marker and the console's Origin, so only the browser's word on
		// who started it is left to refuse.
		"cross-site":     {"Sec-Fetch-Site": "cross-site"},
		"same-site":      {"Sec-Fetch-Site": "same-site"},
		"foreign origin": {"Origin": "https://elsewhere.example"},
	} {
		req := logoutForm(alice)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		a.Logout(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Errorf("a sign-out from %s answered %d, want 403", name, rec.Code)
		}
		if !standing() {
			t.Fatalf("a sign-out from %s ended alice's session", name)
		}
	}

	req := logoutForm(alice)
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	rec := httptest.NewRecorder()
	a.Logout(rec, req)
	if rec.Code != http.StatusFound {
		t.Fatalf("the console's own sign-out answered %d, want 302", rec.Code)
	}
	if standing() {
		t.Fatal("the console's own sign-out left alice's session standing")
	}
}
