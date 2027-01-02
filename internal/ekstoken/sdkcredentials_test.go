package ekstoken

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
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

const (
	keyA = "AKIAEXAMPLEACCOUNTAAA"
	keyB = "AKIAEXAMPLEACCOUNTBBB"
)

// prod is the provider of the profile the fixtures write.
func prod(t *testing.T, role string) *Provider {
	t.Helper()
	p, err := New(context.Background(), Spec{Cluster: "prod", Region: "eu-west-3", Profile: "prod-devops", RoleARN: role})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return p
}

// signedNow is the URL of a new token, as when the last one is too old.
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

// expire leaves what h holds with this much time, and a renewal due.
func expire(h *held, left time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.creds.CanExpire, h.creds.Expires, h.again = true, time.Now().Add(left), time.Time{}
}

// stsServer answers for STS: the account of a key, and AssumeRole with status.
func stsServer(t *testing.T, assumed *atomic.Int32, role func() (status int)) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "text/xml")
		if r.Form.Get("Action") == "AssumeRole" {
			assumed.Add(1)
			if status := role(); status != http.StatusOK {
				w.WriteHeader(status)
				_, _ = w.Write([]byte(`<ErrorResponse><Error><Type>Sender</Type><Code>AccessDenied</Code>` +
					`<Message>not authorized to perform: sts:AssumeRole</Message></Error></ErrorResponse>`))
				return
			}
			_, _ = fmt.Fprintf(w, `<AssumeRoleResponse><AssumeRoleResult><Credentials><AccessKeyId>%s</AccessKeyId>`+
				`<SecretAccessKey>%s</SecretAccessKey><SessionToken>s</SessionToken><Expiration>%s</Expiration></Credentials>`+
				`</AssumeRoleResult></AssumeRoleResponse>`, keyB, fakeSecret, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
			return
		}
		account := "111111111111"
		if strings.Contains(r.Header.Get("Authorization"), keyB) {
			account = "222222222222"
		}
		_, _ = fmt.Fprintf(w, `<GetCallerIdentityResponse><GetCallerIdentityResult><Arn>arn:aws:iam::%s:user/ops</Arn>`+
			`<UserId>u</UserId><Account>%s</Account></GetCallerIdentityResult></GetCallerIdentityResponse>`, account, account)
	}))
	t.Cleanup(server.Close)
	t.Setenv("AWS_ENDPOINT_URL_STS", server.URL)
}

const (
	deployRole = "arn:aws:iam::111122223333:role/deploy"

	// sourceProfile is prod-devops as a role of the SSO profile under it.
	sourceProfile = `[profile prod-devops]
role_arn = ` + deployRole + `
source_profile = login
region = eu-west-3

[profile login]
sso_session = corp
sso_account_id = 111122223333
sso_role_name = DevOps

[sso-session corp]
sso_start_url = https://example.awsapps.com/start
sso_region = eu-west-1
`
)

// Expired credentials that cannot be renewed are an error and never sign, and
// the next request asks again.
func TestExpiredCredentialsAreNotSignedWith(t *testing.T) {
	var down atomic.Bool
	key := atomic.Value{}
	key.Store(keyA)
	signedIn(t, func(w http.ResponseWriter, _ *http.Request) {
		if down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		roleCredentials(w, key.Load().(string), time.Now().Add(time.Hour))
	})
	p := prod(t, "")
	if url, err := signedNow(p); err != nil || !strings.Contains(url, keyA) {
		t.Fatalf("the first credentials did not sign: %v", err)
	}
	down.Store(true)
	expire(p.base.from, -time.Second)
	if _, err := signedNow(p); err == nil {
		t.Error("a token was signed with expired credentials")
	}
	down.Store(false)
	key.Store(keyB)
	if url, err := signedNow(p); err != nil || !strings.Contains(url, keyB) {
		t.Errorf("the renewed credentials did not sign the next token: %v", err)
	}
}

// A refused role costs one SSO exchange with `--role-arn`, whatever the number
// of requests; with a `source_profile`, which the SDK reads by itself, no more
// than one a request.
func TestARefusedRoleKeepsTheSourceCredentials(t *testing.T) {
	const requests = 20
	for _, c := range []struct {
		name, config, role string
		most               int32
	}{
		{"--role-arn", ssoSessionProfile, deployRole, 1},
		{"source_profile", sourceProfile, "", requests},
	} {
		t.Run(c.name, func(t *testing.T) {
			var exchanges, assumed atomic.Int32
			signedIn(t, func(w http.ResponseWriter, _ *http.Request) {
				exchanges.Add(1)
				roleCredentials(w, keyA, time.Now().Add(time.Hour))
			})
			awsFiles(t, c.config, "")
			stsServer(t, &assumed, func() int { return http.StatusForbidden })
			p := prod(t, c.role)
			for range requests {
				if _, err := p.Token(context.Background()); err == nil {
					t.Fatal("a token was signed with a refused role")
				}
			}
			if exchanges.Load() > c.most || assumed.Load() == 0 {
				t.Errorf("%d requests made %d SSO exchanges and %d AssumeRole calls, want at most %d exchanges and a refusal",
					requests, exchanges.Load(), assumed.Load(), c.most)
			}
		})
	}
}

// A role refused while its keys are good for four more minutes: they go on
// signing, and the role is not asked for again at each request.
func TestARoleRefusedBeforeItsEndStillSigns(t *testing.T) {
	for _, c := range []struct{ name, config, role string }{
		{"--role-arn", ssoSessionProfile, deployRole},
		{"source_profile", sourceProfile, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			var assumed, status atomic.Int32
			status.Store(http.StatusOK)
			signedIn(t, func(w http.ResponseWriter, _ *http.Request) {
				roleCredentials(w, keyA, time.Now().Add(time.Hour))
			})
			awsFiles(t, c.config, "")
			stsServer(t, &assumed, func() int { return int(status.Load()) })
			p := prod(t, c.role)
			if url, err := signedNow(p); err != nil || !strings.Contains(url, keyB) {
				t.Fatalf("the role did not sign: %v", err)
			}
			status.Store(http.StatusForbidden)
			signing, own := p.credentials.(*held)
			if !own {
				signing = p.base.from
			}
			expire(signing, 4*time.Minute)
			for range 20 {
				if url, err := signedNow(p); err != nil || !strings.Contains(url, keyB) {
					t.Fatalf("keys good for four minutes no longer sign: %v", err)
				}
			}
			if n := assumed.Load(); n > 2 {
				t.Errorf("AssumeRole was called %d times, want the first and one renewal", n)
			}
		})
	}
}

// The identity shown is that of the key that signs, when a renewal or an
// edited profile changes the account, with no failure in between.
func TestTheIdentityIsTheOneThatSigns(t *testing.T) {
	edited := "[prod-devops]\naws_access_key_id = " + keyB + "\naws_secret_access_key = " + fakeSecret + "\n"
	for _, c := range []struct {
		name string
		// change makes the next credentials the second account's.
		change func(*testing.T, *atomic.Value)
	}{
		{"a renewal", func(_ *testing.T, key *atomic.Value) { key.Store(keyB) }},
		{"an edited profile", func(t *testing.T, _ *atomic.Value) {
			awsFiles(t, "[profile prod-devops]\nregion = eu-west-3\n", edited)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var key atomic.Value
			key.Store(keyA)
			signedIn(t, func(w http.ResponseWriter, _ *http.Request) {
				roleCredentials(w, key.Load().(string), time.Now().Add(time.Hour))
			})
			stsServer(t, new(atomic.Int32), nil)
			p := prod(t, "")
			said := make(chan string, 8)
			p.OnRefusal(func(note string) { said <- note })
			rt := &RoundTripper{Provider: p, Base: answering(http.StatusUnauthorized)}
			refusedAs := func(account string) {
				t.Helper()
				req, _ := http.NewRequest(http.MethodGet, "https://example/version", nil)
				if _, err := rt.RoundTrip(req); err != nil {
					t.Fatalf("RoundTrip: %v", err)
				}
				if note := waitForReport(t, said); !strings.Contains(note, account) {
					t.Errorf("the refusal names %q, want account %s", note, account)
				}
				if known := p.KnownIdentity(); !strings.Contains(known, account) {
					t.Errorf("KnownIdentity = %q, want account %s", known, account)
				}
			}
			refusedAs("111111111111")

			c.change(t, &key)
			expire(p.base.from, -time.Second)
			if url, err := signedNow(p); err != nil || !strings.Contains(url, keyB) {
				t.Fatalf("the second account did not sign: %v", err)
			}
			if known := p.KnownIdentity(); known != "" {
				t.Errorf("the second account signs and the page still says %q", known)
			}
			refusedAs("222222222222")
		})
	}
}

// A key renewed for the same account is looked up again, for the page, and the
// log does not repeat its line.
func TestARenewedKeyIsLookedUpWithoutRepeatingTheLog(t *testing.T) {
	ids := &stubIdentities{arn: "arn:aws:iam::1:user/x", acct: "1"}
	p := provider(t, ids, "SSOProvider")
	said := make(chan string, 8)
	p.OnRefusal(func(note string) { said <- note })
	p.refused(p.signer)
	waitForReport(t, said)

	p.mu.Lock()
	p.signer.AccessKeyID = keyB
	p.mu.Unlock()
	for range 3 {
		p.refused(p.signer)
	}
	for deadline := time.Now().Add(5 * time.Second); p.KnownIdentity() == ""; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the renewed key was never looked up")
		}
	}
	if ids.calls.Load() != 2 || len(said) != 0 {
		t.Errorf("%d lookups and %d more lines, want 2 and none", ids.calls.Load(), len(said))
	}
}

// A configuration that can no longer be used once the console runs leaves the
// cluster the one it started with, and signs as the same identity.
func TestAConfigurationBrokenWhileRunningLosesNoCluster(t *testing.T) {
	for name, edit := range map[string]func(*testing.T){
		"static keys written over the SSO session": func(t *testing.T) { awsFiles(t, ssoSessionProfile, staticKeys("prod-devops")) },
		"the profile is gone":                      func(t *testing.T) { awsFiles(t, "[profile another]\nregion = eu-west-3\n", "") },
		"a file that does not parse":               func(t *testing.T) { awsFiles(t, "[profile prod-devops\n", "") },
	} {
		for _, role := range []string{"", deployRole} {
			t.Run(name+" "+role, func(t *testing.T) {
				var key atomic.Value
				key.Store(keyA)
				signedIn(t, func(w http.ResponseWriter, _ *http.Request) {
					roleCredentials(w, key.Load().(string), time.Now().Add(time.Hour))
				})
				stsServer(t, new(atomic.Int32), func() int { return http.StatusOK })
				p := prod(t, role)
				if _, err := signedNow(p); err != nil {
					t.Fatal(err)
				}
				edit(t)
				if _, err := load(context.Background(), p.spec); err == nil {
					t.Fatal("the edited configuration is accepted, so this proves nothing")
				}
				key.Store(keyB)
				expire(p.base.from, -time.Second)
				if h, ok := p.credentials.(*held); ok {
					expire(h, -time.Second)
				}
				if _, err := signedNow(p); err != nil {
					t.Fatalf("the cluster is lost: %v", err)
				}
				if got := p.base.from.creds.AccessKeyID; got != keyB {
					t.Errorf("it signs with %q, not the SSO session's", got)
				}
			})
		}
	}
}

// A 401 that comes after a renewal names who signed the refused token.
func TestARefusalNamesWhoSignedTheRefusedToken(t *testing.T) {
	ids := &stubIdentities{arn: "arn:aws:iam::1:user/x", acct: "1"}
	p := provider(t, ids, "SSOProvider")
	said := make(chan string, 1)
	p.OnRefusal(func(note string) { said <- note })
	rt := &RoundTripper{Provider: p, Base: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		p.mu.Lock()
		p.signer = aws.Credentials{AccessKeyID: keyB}
		p.mu.Unlock()
		return answering(http.StatusUnauthorized)(r)
	})}
	req, _ := http.NewRequest(http.MethodGet, "https://example/version", nil)
	if _, err := rt.RoundTrip(req); err != nil {
		t.Fatal(err)
	}
	waitForReport(t, said)
	if got := ids.asked.Load(); got != fakeKeyID {
		t.Errorf("STS was asked as %v, want the key of the refused token", got)
	}
	if known := p.KnownIdentity(); known != "" {
		t.Errorf("the page names %q, which no longer signs", known)
	}
}

// The diagnosis of a role names what it was assumed with.
func TestTheIdentityNamesTheBaseOfARole(t *testing.T) {
	p := provider(t, &stubIdentities{arn: "arn:aws:iam::1:user/x", acct: "1"}, "AssumeRoleProvider")
	p.base = &lease{from: &held{creds: aws.Credentials{Source: "SSOProvider"}}}
	if found, err := p.Identity(context.Background()); err != nil || found.Base != "SSOProvider" {
		t.Errorf("Identity: base %q, %v", found.Base, err)
	}
}

// A token is not handed out once the credentials that signed it have ended.
func TestATokenEndsWithItsCredentials(t *testing.T) {
	p := provider(t, &stubIdentities{}, "SSOProvider")
	p.credentials = (&service{err: errDown}).held()
	if _, err := p.Token(context.Background()); err != nil {
		t.Fatalf("a recent token was not reused: %v", err)
	}
	p.signer.CanExpire, p.signer.Expires = true, time.Now().Add(-time.Second)
	if _, err := p.Token(context.Background()); !errors.Is(err, errDown) {
		t.Errorf("Token: %v, want new credentials asked for", err)
	}
}

// Requests whose deadline is short return at it while another waits for a
// service that does not answer.
func TestATokenDoesNotWaitForAnotherRequest(t *testing.T) {
	stop := make(chan struct{})
	signedIn(t, func(w http.ResponseWriter, _ *http.Request) {
		<-stop
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	t.Cleanup(func() { close(stop) }) // before the server closes
	p := prod(t, "")

	long, leave := context.WithTimeout(context.Background(), 6*time.Second)
	defer leave()
	first := make(chan struct{})
	go func() { defer close(first); _, _ = p.Token(long) }()
	time.Sleep(50 * time.Millisecond)

	start := time.Now()
	var all sync.WaitGroup
	for range 5 {
		all.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			if _, err := p.Token(ctx); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("Token: %v, want its own deadline", err)
			}
		})
	}
	all.Wait()
	if waited := time.Since(start); waited > 2*time.Second {
		t.Errorf("requests with 200 ms waited %s", waited)
	}
	leave()
	<-first
}
