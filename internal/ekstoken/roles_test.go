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
	"testing"
	"time"
)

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
		_, _ = fmt.Fprintf(w, `<AssumeRoleResponse><AssumeRoleResult><Credentials><AccessKeyId>%s</AccessKeyId>`+
			`<SecretAccessKey>%s</SecretAccessKey><SessionToken>s</SessionToken><Expiration>%s</Expiration></Credentials>`+
			`</AssumeRoleResult></AssumeRoleResponse>`, keyB, fakeSecret, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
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
// it is a sign-in to do again, which ends by itself when AWS answers, and the
// program is run once.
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
				up := false
				roles(t, func(string) int {
					switch {
					case up:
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
					if _, err := signedNow(p); !errors.Is(err, ErrSignInNeeded) || !errors.Is(err, ErrNoAnswer) ||
						strings.Contains(err.Error(), "AssumeRole") || p.SigningIn() {
						t.Fatalf("AWS is down: %v", err)
					}
				}
				up = true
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

// The same over an SSO session: no program, so no sign-in to do again.
func TestAWSThatDoesNotAnswerIsNotASignInWithoutAProgram(t *testing.T) {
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
	if _, err := signedNow(all[1]); !errors.Is(err, ErrSignInNeeded) {
		t.Fatalf("the region that is down: %v", err)
	}
	if _, err := signedNow(all[0]); err != nil {
		t.Errorf("the other region: %v", err)
	}
	if starts() != 1 {
		t.Errorf("the program started %d times, want 1", starts())
	}
}

// Over a program, the roles of a profile are asked for as the SDK asks: the
// same requests, in the same order, signed with the same keys.
func TestTheRolesOverAProgramAreAskedForAsTheSDKDoes(t *testing.T) {
	command, _ := made(t, prints(keyA))
	awsFiles(t, programProfile("login", command)+`[profile middle]
role_arn = arn:aws:iam::111122223333:role/middle
role_session_name = middle
source_profile = login
[profile ops]
role_arn = `+deployRole+`
role_session_name = console
external_id = partner
duration_seconds = 7200
source_profile = middle
`, "")
	asked := roles(t, func(string) int { return http.StatusOK })
	cfg, err := load(context.Background(), Spec{Cluster: "prod", Region: "eu-west-3", Profile: "ops"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.Credentials.Retrieve(context.Background()); err != nil {
		t.Fatal(err)
	}
	sdk := asked()
	from := openedFrom(cfg)
	if from.over == nil {
		t.Fatal("the program of the profile is not seen")
	}
	if _, err := from.over(from.provider).Retrieve(context.Background()); err != nil {
		t.Fatal(err)
	}
	if own := asked()[len(sdk):]; len(sdk) != 2 || !reflect.DeepEqual(own, sdk) {
		t.Errorf("asked\n%q\nand the SDK\n%q", own, sdk)
	}
}
