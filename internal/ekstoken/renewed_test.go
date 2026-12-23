package ekstoken

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
)

// A request that went away leaves what is held in place: the SDK finishes
// fetching the credentials for the next request, and starting over each time
// would never let a slow exchange end.
func TestACanceledRequestDoesNotStartTheCredentialsOver(t *testing.T) {
	reads := 0
	failing := aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		return aws.Credentials{}, errors.New("no answer")
	})
	r := &renewed{held: failing, reading: 1, read: func(context.Context) (aws.CredentialsProvider, error) {
		reads++
		return failing, nil
	}}

	gone, cancel := context.WithCancel(context.Background())
	cancel()
	for range 2 {
		if _, err := r.Retrieve(gone); err == nil {
			t.Fatal("credentials with no answer")
		}
	}
	if reads != 0 {
		t.Errorf("a canceled request had the configuration read %d times, want none", reads)
	}
	for range 2 {
		if _, err := r.Retrieve(context.Background()); err == nil {
			t.Fatal("credentials with no answer")
		}
	}
	if reads != 1 {
		t.Errorf("after one failure the next request read the configuration %d times, want once", reads)
	}
}

// Two requests that fail on the same reading have it replaced once, and the
// second does not throw away what replaced it.
func TestOneFailureIsNotCountedAgainstWhatReplacedIt(t *testing.T) {
	r := &renewed{reading: 2, held: aws.AnonymousCredentials{}}
	r.drop(1)
	if r.held == nil {
		t.Error("a failure of the first reading dropped the second")
	}
	r.drop(2)
	if r.held != nil {
		t.Error("a failure of the second reading left it held")
	}
}

// The profile edited while its credentials could not be had: the identity
// shown is the one that signs, never the one before.
func TestTheIdentityIsTheOneThatSigns(t *testing.T) {
	const keyA, keyB = "AKIAEXAMPLEACCOUNTAAA", "AKIAEXAMPLEACCOUNTBBB"
	var down atomic.Bool
	signedIn(t, func(w http.ResponseWriter, _ *http.Request) {
		if down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		roleCredentials(w, keyA, time.Now().Add(2*time.Second))
	})
	accounts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		account := "111111111111"
		if strings.Contains(r.Header.Get("Authorization"), keyB) {
			account = "222222222222"
		}
		w.Header().Set("Content-Type", "text/xml")
		_, _ = w.Write([]byte(`<GetCallerIdentityResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><GetCallerIdentityResult>` +
			`<Arn>arn:aws:iam::` + account + `:user/ops</Arn><UserId>u</UserId><Account>` + account + `</Account>` +
			`</GetCallerIdentityResult></GetCallerIdentityResponse>`))
	}))
	defer accounts.Close()
	t.Setenv("AWS_ENDPOINT_URL_STS", accounts.URL)

	provider, err := New(context.Background(), Spec{Cluster: "prod", Region: "eu-west-3", Profile: "prod-devops"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if url, err := signedNow(provider); err != nil || !strings.Contains(url, keyA) {
		t.Fatalf("the first account did not sign: %v", err)
	}
	if who, err := provider.Identity(context.Background()); err != nil || who.Account != "111111111111" {
		t.Fatalf("Identity = %+v, %v", who, err)
	}
	if known := provider.KnownIdentity(); !strings.Contains(known, "111111111111") {
		t.Fatalf("KnownIdentity = %q", known)
	}

	down.Store(true)
	time.Sleep(2100 * time.Millisecond)
	if _, err := signedNow(provider); err == nil {
		t.Fatal("a token was signed with expired credentials")
	}
	awsFiles(t, "[profile prod-devops]\nregion = eu-west-3\n",
		"[prod-devops]\naws_access_key_id = "+keyB+"\naws_secret_access_key = "+fakeSecret+"\n")
	if url, err := signedNow(provider); err != nil || !strings.Contains(url, keyB) {
		t.Fatalf("the edited profile did not sign: %v", err)
	}
	if known := provider.KnownIdentity(); known != "" {
		t.Errorf("the second account signs and the page still says %q", known)
	}
	if who, err := provider.Identity(context.Background()); err != nil || who.Account != "222222222222" {
		t.Errorf("Identity = %+v, %v, want the account that signs", who, err)
	}
}

// A configuration refused when it is read again says so.
func TestAConfigurationRefusedOnTheSecondReadIsSaidAsSuch(t *testing.T) {
	awsFiles(t, ssoSessionProfile, "")
	t.Setenv("HOME", t.TempDir())
	for _, role := range []string{"", fakeRole} {
		awsFiles(t, ssoSessionProfile, "")
		provider, err := New(context.Background(), Spec{Cluster: "prod", Region: "eu-west-3", Profile: "prod-devops", RoleARN: role})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		if _, err := signedNow(provider); err == nil {
			t.Fatal("a token was signed with no SSO session")
		}
		awsFiles(t, "[profile another]\nregion = eu-west-3\n", "")
		_, err = signedNow(provider)
		if err == nil || !strings.HasPrefix(err.Error(), `reading the AWS configuration for "prod"`) ||
			strings.Contains(strings.ToLower(err.Error()), "sso") {
			t.Errorf("role %q: the refused configuration reads as %v", role, err)
		}
	}
}

// Tokens and identities asked at once while credentials fail and come back:
// for the race detector, and no token is ever held for another reading.
func TestTokensAndIdentitiesAskedAtOnce(t *testing.T) {
	var asked atomic.Int32
	answer := aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
		if asked.Add(1)%3 == 0 {
			return aws.Credentials{}, errors.New("no answer")
		}
		return aws.Credentials{AccessKeyID: fakeKeyID, SecretAccessKey: fakeSecret, Source: "test"}, nil
	})
	awsFiles(t, ssoSessionProfile, "")
	provider, err := New(context.Background(), Spec{Cluster: "prod", Region: "eu-west-3", Profile: "prod-devops"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	provider.base.held = answer
	provider.base.read = func(context.Context) (aws.CredentialsProvider, error) { return answer, nil }
	provider.identities = &stubIdentities{arn: "arn:aws:iam::111111111111:user/ops", acct: "111111111111"}

	var all sync.WaitGroup
	for range 8 {
		all.Go(func() {
			for range 50 {
				_, _ = signedNow(provider)
				_, _ = provider.Identity(context.Background())
				_ = provider.KnownIdentity()
			}
		})
	}
	all.Wait()
	provider.mu.Lock()
	defer provider.mu.Unlock()
	if provider.token != "" && provider.signedAt > provider.base.current() {
		t.Errorf("a token of reading %d, of %d", provider.signedAt, provider.base.current())
	}
}

// Twenty requests at the moment the credentials expire: one exchange when the
// service answers, one when it refuses, whose error they all get, and one
// reading of the configuration after it.
func TestRequestsAtTheMomentOfExpiryShareOneExchange(t *testing.T) {
	const requests = 20
	var exchanges atomic.Int32
	var down atomic.Bool
	// The first credentials are about to expire. The others last: within a minute
	// of the end the SDK exchanges again each time it is asked, twice a signature.
	var life atomic.Int64
	var gate atomic.Value // chan struct{}: the service answers once it is closed
	open := make(chan struct{})
	close(open)
	gate.Store(open)
	signedIn(t, func(w http.ResponseWriter, _ *http.Request) {
		exchanges.Add(1)
		<-gate.Load().(chan struct{})
		if down.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		roleCredentials(w, fakeKeyID, time.Now().Add(time.Duration(life.Load())))
	})
	var provider *Provider
	var reads atomic.Int32
	// expired is a console whose credentials have just run out.
	expired := func() {
		t.Helper()
		down.Store(false)
		gate.Store(open)
		life.Store(int64(1500 * time.Millisecond))
		var err error
		provider, err = New(context.Background(), Spec{Cluster: "prod", Region: "eu-west-3", Profile: "prod-devops"})
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		read := provider.base.read
		provider.base.read = func(ctx context.Context) (aws.CredentialsProvider, error) {
			reads.Add(1)
			return read(ctx)
		}
		if _, err := provider.Token(context.Background()); err != nil {
			t.Fatalf("the first credentials did not sign: %v", err)
		}
		time.Sleep(1600 * time.Millisecond)
		provider.mu.Lock()
		provider.token = ""
		provider.mu.Unlock()
		life.Store(int64(time.Hour))
		exchanges.Store(0)
		reads.Store(0)
	}
	// atOnce has them all waiting on the service before it answers.
	atOnce := func() (signed int) {
		closed := make(chan struct{})
		gate.Store(closed)
		var ok atomic.Int32
		var all sync.WaitGroup
		for range requests {
			all.Go(func() {
				if _, err := provider.Token(context.Background()); err == nil {
					ok.Add(1)
				}
			})
		}
		time.Sleep(300 * time.Millisecond)
		close(closed)
		all.Wait()
		return int(ok.Load())
	}

	expired()
	if signed := atOnce(); signed != requests || exchanges.Load() != 1 || reads.Load() != 0 {
		t.Errorf("the service answering: %d of %d signed, %d exchanges, %d readings, want all, 1 and 0",
			signed, requests, exchanges.Load(), reads.Load())
	}
	expired()
	down.Store(true)
	if signed := atOnce(); signed != 0 || exchanges.Load() != 1 || reads.Load() != 0 {
		t.Errorf("the service refusing: %d signed, %d exchanges, %d readings, want none, 1 and 0",
			signed, exchanges.Load(), reads.Load())
	}
	down.Store(false)
	exchanges.Store(0)
	if signed := atOnce(); signed != requests || exchanges.Load() != 1 || reads.Load() != 1 {
		t.Errorf("the service back: %d of %d signed, %d exchanges, %d readings, want all, 1 and 1",
			signed, requests, exchanges.Load(), reads.Load())
	}
}

// A service that does not answer holds nobody past their own deadline, and a
// request that gives up does not fail the ones that wait on.
func TestAServiceThatDoesNotAnswerHoldsNobodyPastTheirDeadline(t *testing.T) {
	for _, role := range []string{"", fakeRole} {
		answer := make(chan struct{})
		var answered sync.Once
		release := func() { answered.Do(func() { close(answer) }) }
		signedIn(t, func(w http.ResponseWriter, _ *http.Request) {
			<-answer
			roleCredentials(w, fakeKeyID, time.Now().Add(time.Hour))
		})
		t.Cleanup(release) // before the server's own, which waits for the handler
		assumeRole(t, func(w http.ResponseWriter) { assumed(w, fakeKeyID, time.Now().Add(time.Hour)) })
		provider, err := New(context.Background(), Spec{Cluster: "prod", Region: "eu-west-3", Profile: "prod-devops", RoleARN: role})
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		patient := make(chan error, 1)
		var short sync.WaitGroup
		started := time.Now()
		for i := range 10 {
			short.Go(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
				defer cancel()
				if _, err := provider.Token(ctx); err == nil {
					t.Errorf("role %q: request %d was signed with no answer", role, i)
				}
			})
		}
		time.Sleep(50 * time.Millisecond)
		go func() { _, err := provider.Token(context.Background()); patient <- err }()
		short.Wait()
		if took := time.Since(started); took > 2*time.Second {
			t.Errorf("role %q: requests with 300 ms waited %v", role, took)
		}
		// The patient one is waiting for the service: one that joins it keeps its
		// own deadline.
		time.Sleep(100 * time.Millisecond)
		joined := make(chan error, 1)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			_, err := provider.Token(ctx)
			joined <- err
		}()
		select {
		case err := <-joined:
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("role %q: the request that joined got %v, want its own deadline", role, err)
			}
		case <-time.After(2 * time.Second):
			t.Errorf("role %q: the request that joined waits past its deadline", role)
		}
		_ = provider.KnownIdentity()
		release()
		select {
		case err := <-patient:
			if err != nil {
				t.Errorf("role %q: the request that waited failed: %v", role, err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("role %q: the request that waited never came back", role)
		}
	}
}

// Nothing signed at one reading of the configuration is kept for the next: a
// held token goes with it, and what was under way when it changed is done again.
func TestNothingOutlivesTheReadingItCameFrom(t *testing.T) {
	keyed := func(id string) aws.CredentialsProvider {
		return aws.CredentialsProviderFunc(func(context.Context) (aws.Credentials, error) {
			return aws.Credentials{AccessKeyID: id, SecretAccessKey: fakeSecret}, nil
		})
	}
	awsFiles(t, ssoSessionProfile, "")
	provider, err := New(context.Background(), Spec{Cluster: "prod", Region: "eu-west-3", Profile: "prod-devops"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	const keyA, keyB = "AKIAEXAMPLEACCOUNTAAA", "AKIAEXAMPLEACCOUNTBBB"
	provider.base.held = keyed(keyA)
	provider.base.read = func(context.Context) (aws.CredentialsProvider, error) { return keyed(keyB), nil }
	again := func() {
		provider.base.drop(provider.base.current())
		if _, _, err := provider.base.ready(context.Background()); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := provider.Token(context.Background()); err != nil {
		t.Fatalf("the first account did not sign: %v", err)
	}
	again()
	token, err := provider.Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if url, _ := DecodeForDiagnosis(token); !strings.Contains(url, keyB) {
		t.Error("a token of the reading before is still handed out")
	}

	runs := 0
	at, err := provider.base.during(context.Background(), func() error {
		if runs++; runs == 1 {
			again()
		}
		return nil
	})
	if err != nil || runs != 2 || at != provider.base.current() {
		t.Errorf("done %d times, for reading %d of %d (%v), want twice and the last", runs, at, provider.base.current(), err)
	}
}
