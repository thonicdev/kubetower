package ekstoken

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// What this package takes from the AWS SDK's credentials handling, held here
// so that an SDK update that changes it fails a test.

// signedIn is a machine whose SSO session is live, with portal answering for
// AWS's.
func signedIn(t *testing.T, portal http.HandlerFunc) {
	t.Helper()
	signedInWith(t, ssoSessionProfile, portal)
}

func signedInWith(t *testing.T, config string, portal http.HandlerFunc) {
	t.Helper()
	awsFiles(t, config, "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("AWS_MAX_ATTEMPTS", "1")
	server := httptest.NewServer(portal)
	t.Cleanup(server.Close)
	t.Setenv("AWS_ENDPOINT_URL_SSO", server.URL)

	held := filepath.Join(home, ".aws", "sso", "cache")
	if err := os.MkdirAll(held, 0o700); err != nil {
		t.Fatal(err)
	}
	sum := sha1.Sum([]byte("corp"))
	body := `{"accessToken":"fixture-access-token","expiresAt":"` + time.Now().Add(time.Hour).UTC().Format(time.RFC3339) + `"}`
	if err := os.WriteFile(filepath.Join(held, hex.EncodeToString(sum[:])+".json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func roleCredentials(w http.ResponseWriter, keyID string, expires time.Time) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = fmt.Fprintf(w, `{"roleCredentials":{"accessKeyId":%q,"secretAccessKey":%q,"sessionToken":"s","expiration":%d}}`,
		keyID, fakeSecret, expires.UnixMilli())
}

// Authentication headers are not sent on to another host.
func TestAuthenticationHeadersStayOnTheirHost(t *testing.T) {
	const header = "x-amz-sso_bearer_token"
	var sent, sentOn atomic.Value
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sentOn.Store(r.Header.Get(header))
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer other.Close()
	signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		sent.Store(r.Header.Get(header))
		http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
	})

	provider, err := New(context.Background(), Spec{Cluster: "prod", Region: "eu-west-3", Profile: "prod-devops"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := provider.Token(context.Background()); err == nil {
		t.Fatal("a token was signed with no role credentials")
	}
	if sent.Load() != "fixture-access-token" {
		t.Fatalf("the first host got %v in %s, so this test proves nothing", sent.Load(), header)
	}
	if got := sentOn.Load(); got != "" {
		t.Errorf("the other host got %v in %s, want it reached with an empty one", got, header)
	}
}

// Expired credentials that cannot be renewed are an error and never sign, and
// the next request asks again.
func TestExpiredCredentialsAreNotSignedWith(t *testing.T) {
	const renewed = "AKIAEXAMPLERENEWEDKEY"
	var step atomic.Int32
	signedIn(t, func(w http.ResponseWriter, _ *http.Request) {
		switch step.Load() {
		case 0:
			roleCredentials(w, fakeKeyID, time.Now().Add(-time.Second))
		case 1:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			roleCredentials(w, renewed, time.Now().Add(time.Hour))
		}
	})
	provider, err := New(context.Background(), Spec{Cluster: "prod", Region: "eu-west-3", Profile: "prod-devops"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	sign := func() (string, error) {
		provider.token = "" // as when mintInterval has passed
		token, err := provider.Token(context.Background())
		if err != nil {
			return "", err
		}
		return DecodeForDiagnosis(token)
	}

	if url, err := sign(); err != nil || !strings.Contains(url, fakeKeyID) {
		t.Fatalf("the first credentials did not sign: %v", err)
	}
	step.Store(1)
	if _, err := sign(); err == nil {
		t.Error("a token was signed with expired credentials")
	}
	step.Store(2)
	if url, err := sign(); err != nil || !strings.Contains(url, renewed) {
		t.Errorf("the renewed credentials did not sign the next token: %v", err)
	}
}

// A role that is refused costs one SSO exchange, not one a request.
func TestARefusedRoleKeepsTheSourceCredentials(t *testing.T) {
	var exchanges, refusals atomic.Int32
	signedIn(t, func(w http.ResponseWriter, _ *http.Request) {
		exchanges.Add(1)
		roleCredentials(w, fakeKeyID, time.Now().Add(time.Hour))
	})
	tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		refusals.Add(1)
		w.Header().Set("Content-Type", "text/xml")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<ErrorResponse><Error><Type>Sender</Type><Code>AccessDenied</Code>` +
			`<Message>not authorized to perform: sts:AssumeRole</Message></Error></ErrorResponse>`))
	}))
	defer tokens.Close()
	t.Setenv("AWS_ENDPOINT_URL_STS", tokens.URL)

	provider, err := New(context.Background(), Spec{Cluster: "prod", Region: "eu-west-3", Profile: "prod-devops",
		RoleARN: "arn:aws:iam::111122223333:role/deploy"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	const requests = 20
	for range requests {
		if _, err := provider.Token(context.Background()); err == nil {
			t.Fatal("a token was signed with a refused role")
		}
	}
	if exchanges.Load() != 1 || refusals.Load() == 0 {
		t.Errorf("%d requests made %d SSO exchanges and %d AssumeRole calls, want one exchange and a refusal",
			requests, exchanges.Load(), refusals.Load())
	}
}
