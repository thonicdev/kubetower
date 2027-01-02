package ekstoken

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
)

const granted = `<AssumeRoleResponse><AssumeRoleResult><Credentials><AccessKeyId>%s</AccessKeyId>` +
	`<SecretAccessKey>%s</SecretAccessKey><SessionToken>s</SessionToken><Expiration>%s</Expiration></Credentials>` +
	`</AssumeRoleResult></AssumeRoleResponse>`

// roles answers AssumeRole with status for each request, and keeps what was
// asked, with the key that signed it.
func roles(t *testing.T, status func(region string) int) (asked func() []string) {
	t.Helper()
	var mu sync.Mutex
	var all []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		form, _ := url.ParseQuery(string(body))
		signer, rest, _ := strings.Cut(strings.TrimPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 Credential="), "/")
		mu.Lock()
		all = append(all, signer+" "+form.Encode())
		mu.Unlock()
		w.Header().Set("Content-Type", "text/xml")
		if code := status(strings.Split(rest, "/")[1]); code != http.StatusOK {
			w.WriteHeader(code)
			return
		}
		_, _ = fmt.Fprintf(w, granted, keyB, fakeSecret, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
	}))
	t.Cleanup(server.Close)
	t.Setenv("AWS_ENDPOINT_URL_STS", server.URL)
	t.Setenv("AWS_MAX_ATTEMPTS", "1")
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), all...)
	}
}

// AWS that does not answer about a role is not a role refused. Over a program
// the next request asks again with what it gave, and it is run once.
func TestAWSThatDoesNotAnswerAboutARolePasses(t *testing.T) {
	for _, role := range []string{"", deployRole} {
		for _, code := range []int{http.StatusServiceUnavailable, http.StatusTooManyRequests, 0} {
			t.Run(fmt.Sprint(role, code), func(t *testing.T) {
				command, starts := made(t, prints(keyA))
				config := programProfile("login", command) + "[profile ops]\nrole_arn = " + deployRole + "\nsource_profile = login\n"
				profile := "ops"
				if role != "" {
					profile = "login"
				}
				awsFiles(t, config, "")
				var up atomic.Bool
				roles(t, func(string) int {
					switch {
					case up.Load():
						return http.StatusOK
					case code == 0:
						panic(http.ErrAbortHandler)
					}
					return code
				})
				p, err := New(context.Background(), Spec{Cluster: "prod", Region: "eu-west-3", Profile: profile, RoleARN: role})
				if err != nil {
					t.Fatal(err)
				}
				for range 5 {
					if _, err := signedNow(p); errors.Is(err, ErrSignInNeeded) || !errors.Is(err, ErrNoAnswer) || p.SigningIn() {
						t.Fatalf("AWS is down: %v", err)
					}
				}
				up.Store(true)
				if url, err := signedNow(p); err != nil || !strings.Contains(url, keyB) {
					t.Errorf("AWS is back: %v", err)
				}
				if starts() != 1 {
					t.Errorf("the program started %d times, want 1", starts())
				}
			})
		}
	}
}

// The same over an SSO session.
func TestAWSThatDoesNotAnswerOverASessionPasses(t *testing.T) {
	signedInWith(t, sourceProfile, func(w http.ResponseWriter, _ *http.Request) {
		roleCredentials(w, keyA, time.Now().Add(time.Hour))
	})
	roles(t, func(string) int { return http.StatusServiceUnavailable })
	if _, err := signedNow(prod(t, "")); errors.Is(err, ErrSignInNeeded) || !errors.Is(err, ErrNoAnswer) {
		t.Errorf("AWS is down: %v", err)
	}
}

// A region where AWS does not answer keeps no cluster of another region out.
func TestARegionThatIsDownKeepsNoOtherOut(t *testing.T) {
	command, starts := made(t, prints(keyA))
	awsFiles(t, programProfile("login", command)+"[profile ops]\nrole_arn = "+deployRole+"\nsource_profile = login\n", "")
	roles(t, func(region string) int {
		if region == "us-east-1" {
			return http.StatusServiceUnavailable
		}
		return http.StatusOK
	})
	all := clusters(t, new(Shared), "ops", 2)
	if _, err := signedNow(all[1]); !errors.Is(err, ErrNoAnswer) {
		t.Fatalf("the region that is down: %v", err)
	}
	if _, err := signedNow(all[0]); err != nil {
		t.Errorf("the other region: %v", err)
	}
	if starts() != 1 {
		t.Errorf("the program started %d times, want 1", starts())
	}
}

// The same when both ask at once, and when the region that is down hangs.
func TestARegionThatHangsKeepsNoOtherWaiting(t *testing.T) {
	command, starts := made(t, prints(keyA))
	awsFiles(t, programProfile("login", command)+"[profile ops]\nrole_arn = "+deployRole+"\nsource_profile = login\n", "")
	stop, reached := make(chan struct{}), make(chan struct{}, 1)
	roles(t, func(region string) int {
		if region == "us-east-1" {
			reached <- struct{}{}
			<-stop
			return http.StatusServiceUnavailable
		}
		return http.StatusOK
	})
	t.Cleanup(func() { close(stop) })
	all := clusters(t, new(Shared), "ops", 2)
	go func() { _, _ = signedNow(all[1]) }()
	<-reached
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if _, err := all[0].Token(ctx); err != nil {
		t.Errorf("the other region: %v", err)
	}
	if starts() != 1 {
		t.Errorf("the program started %d times, want 1", starts())
	}
}

// A person who asks to sign in again while AWS does not answer about the role is
// not asked for a passphrase again: the program has given its part.
func TestASignInOverASilentAWSLeavesTheProgram(t *testing.T) {
	command, starts := made(t, prints(keyA))
	awsFiles(t, programProfile("login", command)+"[profile ops]\nrole_arn = "+deployRole+"\nsource_profile = login\n", "")
	var code atomic.Int32
	code.Store(http.StatusServiceUnavailable)
	roles(t, func(string) int { return int(code.Load()) })
	var s Shared
	p := clusters(t, &s, "ops", 1)[0]
	old := func() {
		program := p.base.held().under()
		program.mu.Lock()
		defer program.mu.Unlock()
		program.since = program.since.Add(-2 * renewAgain)
	}
	_, _ = signedNow(p)
	old()
	s.SignInAgain(p.spec)
	if _, err := signedNow(p); !errors.Is(err, ErrNoAnswer) || starts() != 1 {
		t.Errorf("%d starts, %v; want the one there was", starts(), err)
	}
	// Refused is another matter: the person may be somebody else this time.
	code.Store(http.StatusForbidden)
	_, _ = signedNow(p)
	s.SignInAgain(p.spec)
	if _, _ = signedNow(p); starts() != 2 {
		t.Errorf("after a refusal: %d starts, want 2", starts())
	}
}

// A machine with no credentials at all asks its metadata address, and nobody
// answers there: that is not AWS that is down.
func TestNoCredentialsIsNotAnAWSThatIsDown(t *testing.T) {
	awsFiles(t, "", "")
	t.Setenv("AWS_EC2_METADATA_DISABLED", "false")
	t.Setenv("AWS_MAX_ATTEMPTS", "1")
	t.Setenv("AWS_EC2_METADATA_SERVICE_ENDPOINT", "http://127.0.0.1:1")
	p, err := New(t.Context(), Spec{Cluster: "c", Region: "eu-west-3"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := signedNow(p); err == nil || errors.Is(err, ErrNoAnswer) {
		t.Errorf("no credentials: %v", err)
	}
}

// Over a program, the roles of a profile are asked for as the SDK asks: the
// same requests, at the same address, in the same order, signed with the same
// keys. What the profile says of an address and of a name is the SDK's to use or
// to leave.
func TestTheRolesOverAProgramAreAskedForAsTheSDKDoes(t *testing.T) {
	command, _ := made(t, prints(keyA))
	login := programProfile("login", command)
	over := login + "[profile ops]\nrole_arn = " + deployRole + "\nrole_session_name = console\nsource_profile = login\n"
	for name, config := range map[string]string{
		"three": login + `[profile middle]
role_arn = arn:aws:iam::111122223333:role/middle
role_session_name = middle
source_profile = login
[profile ops]
role_arn = ` + deployRole + `
role_session_name = console
external_id = partner
duration_seconds = 7200
source_profile = middle
`,
		"an address for all": over + "endpoint_url = https://all.example.test\n",
		"an address for sts": over + "services = s\n[services s]\nsts =\n  endpoint_url = https://sts.example.test\n",
		"a name":             over + "sdk_ua_app_id = corp\n",
		"fips":               over + "use_fips_endpoint = true\n",
		"retries":            over + "retry_mode = adaptive\nmax_attempts = 2\n",
		"short":              over + "duration_seconds = 900\n",
	} {
		t.Run(name, func(t *testing.T) {
			awsFiles(t, config, "")
			spec := Spec{Cluster: "prod", Region: "eu-west-3", Profile: "ops"}
			cfg, err := load(context.Background(), spec)
			if err != nil {
				t.Fatal(err)
			}
			wire := new(recorder)
			cfg.HTTPClient = wire
			sdk := withClient(t, spec, wire)
			if _, err := sdk.Retrieve(t.Context()); err != nil {
				t.Fatal(err)
			}
			want := wire.all
			wire.all = nil
			from := openedFrom(cfg, spec)
			if from.over == nil {
				t.Fatal("the program of the profile is not seen")
			}
			if _, err := from.over(from.provider).Retrieve(t.Context()); err != nil {
				t.Fatal(err)
			}
			if len(want) == 0 || !reflect.DeepEqual(wire.all, want) {
				t.Errorf("asked\n%q\nand the SDK\n%q", wire.all, want)
			}
		})
	}
}

// withClient is the SDK's own credentials of this profile, over this wire.
func withClient(t *testing.T, spec Spec, wire aws.HTTPClient) aws.CredentialsProvider {
	t.Helper()
	cfg, err := config.LoadDefaultConfig(t.Context(), config.WithRegion(spec.Region),
		config.WithSharedConfigProfile(spec.Profile), config.WithHTTPClient(wire))
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Credentials
}

// recorder grants each role, the second time it is asked, and keeps what was
// asked and by whom.
type recorder struct{ all []string }

func (r *recorder) Do(q *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(q.Body)
	signer, _, _ := strings.Cut(q.Header.Get("Authorization"), "/")
	r.all = append(r.all, fmt.Sprintf("%s %s %s app=%v", q.URL, body, signer, strings.Contains(q.UserAgent(), "app/")))
	code := http.StatusOK
	if len(r.all)%2 == 1 {
		code = http.StatusInternalServerError
	}
	return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"text/xml"}}, Request: q,
		Body: io.NopCloser(strings.NewReader(fmt.Sprintf(granted, keyB, fakeSecret, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))))}, nil
}
