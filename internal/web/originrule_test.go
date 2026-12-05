package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/thonicdev/kubetower/internal/auth"
	"github.com/thonicdev/kubetower/internal/extras"
)

// TestEveryGuardAnswersAnOriginAlike: four guards stand in front of a request
// the session cookie rides - a core reveal (sameSite), a socket channel
// (upgrade), an extension route and sign-out (both RefuseForged, outside the
// router). Given the same Origin they give the same answer, or the day one of
// them reads its own rule a page refused by the core reaches an extension, or
// signs a person out.
//
// Every request carries the marker, so the Origin is the only thing that
// differs from one row to the next.
func TestEveryGuardAnswersAnOriginAlike(t *testing.T) {
	t.Setenv(extras.EnvExtras, "")
	const here = "prod"
	server := navFixture(t, here)
	server.claude = execReached{}
	server.extras = extras.New(t.TempDir(), []string{here}, nil)
	if err := server.extras.SetOn(here, fixtureKey, true); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	server.mountAPI(mux)
	server.mountExtensions(mux)

	hash, err := bcrypt.GenerateFromPassword([]byte("not-used-here"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("preparing the test hash: %v", err)
	}
	door, err := auth.New(auth.Config{
		User:         "operator",
		PasswordHash: string(hash),
		SessionKey:   []byte("a-thirty-two-byte-key-for-tests!"),
		SessionIdle:  time.Hour,
		SessionMax:   12 * time.Hour,
	})
	if err != nil {
		t.Fatalf("auth.New: %v", err)
	}
	mux.HandleFunc(auth.LogoutPath, door.Logout)

	guards := []struct{ name, method, path string }{
		{"the core reveal", http.MethodGet, "/api/c/" + here + "/env?kind=secrets&namespace=shop&name=db&key=password"},
		{"the exec channel", http.MethodGet, "/api/c/" + here + "/ws/exec?namespace=shop&pod=db-0&container=db"},
		{"the extension route", http.MethodGet, "/x/" + here + "/" + fixtureKey + "/panel"},
		{"sign-out", http.MethodPost, auth.LogoutPath},
	}
	refused := func(method, path, origin string) bool {
		request := httptest.NewRequest(method, path, nil)
		request.Header.Set("X-KubeTower-Request", "1")
		if origin != "" {
			request.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, request)
		return rec.Code == http.StatusForbidden && strings.Contains(rec.Body.String(), "origin_rejected")
	}

	// httptest's requests are addressed to example.com.
	for _, origin := range []struct {
		origin string
		want   string // "refused", "served", or "" where only agreement is asserted
	}{
		{"http://example.com", "served"},
		// No Origin at all: a client that is not a browser, let through.
		{"", "served"},
		{"https://evil.example", "refused"},
		{"http://example.com:8443", "refused"},
		{"http://sub.example.com", "refused"},
		{"http://evil-example.com", "refused"},
		{"http://example.com.evil.example", "refused"},
		{"null", "refused"},
		{"https://example.com", ""},
	} {
		answers := map[bool][]string{}
		for _, g := range guards {
			verdict := refused(g.method, g.path, origin.origin)
			answers[verdict] = append(answers[verdict], g.name)
		}
		if len(answers) > 1 {
			t.Errorf("Origin %q is refused by %v and let through by %v", origin.origin, answers[true], answers[false])
			continue
		}
		if origin.want == "refused" && len(answers[true]) == 0 {
			t.Errorf("Origin %q is let through by every guard", origin.origin)
		}
		if origin.want == "served" && len(answers[false]) == 0 {
			if origin.origin == "" {
				t.Errorf("a request sent with no Origin is refused by every guard")
			} else {
				t.Errorf("the console's own Origin %q is refused by every guard", origin.origin)
			}
		}
	}
}

// execReached is a build that offers the exec channel and answers its upgrade
// with a plain 200, so a request the guard lets through ends there.
type execReached struct{ shellsPresent }

func (execReached) FramedExecHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("reached exec")) })
}
