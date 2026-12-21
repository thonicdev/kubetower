package ekstoken

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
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

// `aws sso login` in a terminal, then Refresh, on a provider built while the
// session had lapsed: the next token is signed, with no restart.
//
// Nothing about the session may be held from the failed attempt: the provider
// is built once per context and lives as long as the process, so a failure
// kept anywhere in it would be the same "session expired" until the console is
// restarted. The SSO portal is a local server (AWS_ENDPOINT_URL_SSO); the
// token cache is the file the CLI writes.
//
// Three shapes, because each puts the SDK's own caches, which keep a lapsed
// session's error for a few seconds, somewhere else: the profile itself, a role
// assumed on top of it by `--role-arn`, and a role the profile assumes with
// another profile's session.
func TestALoginAfterAFailureIsUsedByTheSameProvider(t *testing.T) {
	const role = "arn:aws:iam::111122223333:role/deploy"
	for _, shape := range []struct {
		name   string
		config string
		spec   Spec
		keyID  string
	}{
		{"the profile's session", ssoSessionProfile,
			Spec{Cluster: "prod", Region: "eu-west-3", Profile: "prod-devops"}, fakeKeyID},
		{"a role assumed with it", ssoSessionProfile,
			Spec{Cluster: "prod", Region: "eu-west-3", Profile: "prod-devops", RoleARN: role}, fakeRoleKeyID},
		{"a profile's source_profile", ssoSessionProfile + "\n[profile deploy]\nrole_arn = " + role + "\nsource_profile = prod-devops\n",
			Spec{Cluster: "prod", Region: "eu-west-3", Profile: "deploy"}, fakeRoleKeyID},
	} {
		t.Run(shape.name, func(t *testing.T) {
			loginAfterAFailure(t, shape.config, shape.spec, shape.keyID)
		})
	}
}

// fakeRoleKeyID is the key the test's STS answers AssumeRole with.
const fakeRoleKeyID = "ASIAEXAMPLEFAKEROLE12"

func loginAfterAFailure(t *testing.T, config string, spec Spec, wantKeyID string) {
	t.Helper()
	awsFiles(t, config, "")
	home := t.TempDir()
	t.Setenv("HOME", home)

	const accessToken = "fixture-access-token"
	var asked atomic.Int32
	portal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if r.URL.Path != "/federation/credentials" || r.Header.Get("x-amz-sso_bearer_token") != accessToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"Session token not found or invalid"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"roleCredentials":{"accessKeyId":%q,"secretAccessKey":%q,"sessionToken":"s","expiration":%d}}`,
			fakeKeyID, fakeSecret, time.Now().Add(time.Hour).UnixMilli())
	}))
	defer portal.Close()
	t.Setenv("AWS_ENDPOINT_URL_SSO", portal.URL)

	tokens := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/xml")
		_, _ = fmt.Fprintf(w, `<AssumeRoleResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><AssumeRoleResult>`+
			`<Credentials><AccessKeyId>%s</AccessKeyId><SecretAccessKey>%s</SecretAccessKey>`+
			`<SessionToken>s</SessionToken><Expiration>%s</Expiration></Credentials>`+
			`</AssumeRoleResult></AssumeRoleResponse>`,
			fakeRoleKeyID, fakeSecret, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	}))
	defer tokens.Close()
	t.Setenv("AWS_ENDPOINT_URL_STS", tokens.URL)

	provider, err := New(context.Background(), spec)
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	// No session yet: refused before anything reaches the portal, in the words
	// internal/health classifies as an SSO session to renew.
	if _, err := provider.Token(context.Background()); err == nil {
		t.Fatal("a token was signed with no SSO session")
	} else if msg := strings.ToLower(err.Error()); !strings.Contains(msg, "signing a token for") ||
		!strings.Contains(msg, "cached sso token") {
		t.Fatalf("the failure does not read as a lapsed session: %v", err)
	}

	// `aws sso login --sso-session corp` (or `--profile prod-devops`).
	cache := filepath.Join(home, ".aws", "sso", "cache")
	if err := os.MkdirAll(cache, 0o700); err != nil {
		t.Fatal(err)
	}
	sum := sha1.Sum([]byte("corp"))
	body, _ := json.Marshal(map[string]string{
		"accessToken": accessToken,
		"expiresAt":   time.Now().Add(8 * time.Hour).UTC().Format(time.RFC3339),
		"region":      "eu-west-1",
		"startUrl":    "https://example.awsapps.com/start",
	})
	if err := os.WriteFile(filepath.Join(cache, hex.EncodeToString(sum[:])+".json"), body, 0o600); err != nil {
		t.Fatal(err)
	}

	// Refresh.
	token, err := provider.Token(context.Background())
	if err != nil {
		t.Fatalf("the same provider still fails after the login: %v", err)
	}
	if !strings.HasPrefix(token, tokenPrefix) || asked.Load() == 0 {
		t.Fatalf("token %.20q…, portal asked %d times", token, asked.Load())
	}
	url, err := DecodeForDiagnosis(token)
	if err != nil || !strings.Contains(url, wantKeyID) {
		t.Fatalf("the token was not signed with the session's role credentials: %v", err)
	}
}

// A request that went away leaves what the provider holds in place: the SDK
// finishes fetching the credentials for the next request, and starting over
// each time would never let a slow exchange end.
func TestACanceledRequestDoesNotStartTheCredentialsOver(t *testing.T) {
	awsFiles(t, ssoSessionProfile, "")
	t.Setenv("HOME", t.TempDir())
	provider, err := New(context.Background(), Spec{Cluster: "prod", Region: "eu-west-3", Profile: "prod-devops"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	held := provider.credentials

	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := provider.Token(gone); err == nil {
		t.Fatal("a token was signed with no SSO session")
	}
	if _, err := provider.Token(gone); err == nil || provider.credentials != held {
		t.Fatalf("a canceled request replaced the credentials (err %v)", err)
	}

	if _, err := provider.Token(context.Background()); err == nil {
		t.Fatal("a token was signed with no SSO session")
	}
	if _, err := provider.Token(context.Background()); err == nil || provider.credentials == held {
		t.Fatalf("a failure left the same credentials (err %v)", err)
	}
}
