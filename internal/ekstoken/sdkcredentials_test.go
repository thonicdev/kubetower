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
	awsFiles(t, ssoSessionProfile, "")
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
// the next request asks again: for the profile itself, and for a role assumed
// with it.
func TestExpiredCredentialsAreNotSignedWith(t *testing.T) {
	for _, tc := range []struct{ name, config, profile, role string }{
		{name: "the profile", config: ssoSessionProfile, profile: "prod-devops"},
		{name: "a role assumed with it", config: ssoSessionProfile, profile: "prod-devops", role: fakeRole},
		{name: "a profile's source_profile", config: ssoSessionProfile + sourceProfile, profile: "deploy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var down atomic.Bool
			var life atomic.Int64 // of what is handed out
			life.Store(int64(2 * time.Second))
			var key atomic.Value
			key.Store(fakeKeyID)
			expires := func() time.Time { return time.Now().Add(time.Duration(life.Load())) }
			signedIn(t, func(w http.ResponseWriter, _ *http.Request) {
				if down.Load() {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				roleCredentials(w, key.Load().(string), expires())
			})
			awsFiles(t, tc.config, "")
			assumeRole(t, func(w http.ResponseWriter) {
				if down.Load() {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				assumed(w, key.Load().(string), expires())
			})
			provider, err := New(context.Background(), Spec{Cluster: "prod", Region: "eu-west-3", Profile: tc.profile, RoleARN: tc.role})
			if err != nil {
				t.Fatalf("New: %v", err)
			}

			if url, err := signedNow(provider); err != nil || !strings.Contains(url, fakeKeyID) {
				t.Fatalf("the first credentials did not sign: %v", err)
			}
			down.Store(true)
			time.Sleep(2100 * time.Millisecond)
			for range 3 {
				if _, err := signedNow(provider); err == nil {
					t.Fatal("a token was signed with expired credentials")
				}
			}
			const renewed = "AKIAEXAMPLERENEWEDKEY"
			key.Store(renewed)
			life.Store(int64(time.Hour))
			down.Store(false)
			if url, err := signedNow(provider); err != nil || !strings.Contains(url, renewed) {
				t.Errorf("the renewed credentials did not sign the next token: %v", err)
			}
		})
	}
}

// signedNow is the URL of a token signed now, as when mintInterval has passed.
func signedNow(p *Provider) (string, error) {
	p.mu.Lock()
	p.token = ""
	p.mu.Unlock()
	token, err := p.Token(context.Background())
	if err != nil {
		return "", err
	}
	return DecodeForDiagnosis(token)
}

const (
	fakeRole      = "arn:aws:iam::111122223333:role/deploy"
	sourceProfile = "\n[profile deploy]\nrole_arn = " + fakeRole + "\nsource_profile = prod-devops\n"
)

// assumeRole has answer stand for AWS's STS.
func assumeRole(t *testing.T, answer func(http.ResponseWriter)) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/xml")
		answer(w)
	}))
	t.Cleanup(server.Close)
	t.Setenv("AWS_ENDPOINT_URL_STS", server.URL)
}

func assumed(w http.ResponseWriter, keyID string, expires time.Time) {
	_, _ = fmt.Fprintf(w, `<AssumeRoleResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><AssumeRoleResult>`+
		`<Credentials><AccessKeyId>%s</AccessKeyId><SecretAccessKey>%s</SecretAccessKey>`+
		`<SessionToken>s</SessionToken><Expiration>%s</Expiration></Credentials>`+
		`</AssumeRoleResult></AssumeRoleResponse>`, keyID, fakeSecret, expires.UTC().Format(time.RFC3339Nano))
}

func denied(w http.ResponseWriter) {
	w.WriteHeader(http.StatusForbidden)
	_, _ = w.Write([]byte(`<ErrorResponse><Error><Type>Sender</Type><Code>AccessDenied</Code>` +
		`<Message>not authorized to perform: sts:AssumeRole</Message></Error></ErrorResponse>`))
}

// A role that is refused costs one SSO exchange or one run of the profile's
// credential_process, not one a request. A profile's own source_profile is
// inside the SDK: one exchange a request at most.
func TestARefusedRoleKeepsTheSourceCredentials(t *testing.T) {
	const requests = 20
	runs := filepath.Join(t.TempDir(), "runs")
	process := "[profile tool]\nregion = eu-west-3\ncredential_process = sh -c \"echo >> " + runs +
		`; echo '{\"Version\":1,\"AccessKeyId\":\"` + fakeKeyID + `\",\"SecretAccessKey\":\"` + fakeSecret + `\"}'"` + "\n"
	for _, tc := range []struct {
		name, config, profile, role string
		most                        int32
	}{
		{"the profile's session", ssoSessionProfile, "prod-devops", fakeRole, 1},
		{"a credential_process", process, "tool", fakeRole, 1},
		{"a profile's source_profile", ssoSessionProfile + sourceProfile, "deploy", "", requests},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var exchanges, refusals atomic.Int32
			signedIn(t, func(w http.ResponseWriter, _ *http.Request) {
				exchanges.Add(1)
				roleCredentials(w, fakeKeyID, time.Now().Add(time.Hour))
			})
			awsFiles(t, tc.config, "")
			assumeRole(t, func(w http.ResponseWriter) { refusals.Add(1); denied(w) })
			provider, err := New(context.Background(), Spec{Cluster: "prod", Region: "eu-west-3", Profile: tc.profile, RoleARN: tc.role})
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			for range requests {
				if _, err := provider.Token(context.Background()); err == nil {
					t.Fatal("a token was signed with a refused role")
				}
			}
			asked := exchanges.Load()
			if raw, err := os.ReadFile(runs); err == nil && tc.profile == "tool" {
				asked = int32(strings.Count(string(raw), "\n"))
			}
			if asked < 1 || asked > tc.most || refusals.Load() == 0 {
				t.Errorf("%d requests asked for the source credentials %d times and for the role %d times, want at most %d and a refusal",
					requests, asked, refusals.Load(), tc.most)
			}
		})
	}
}
