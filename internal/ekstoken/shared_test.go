package ekstoken

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials/processcreds"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"
)

// made is a program that writes a line in count each time it starts, then runs
// body.
func made(t *testing.T, body string) (command string, starts func() int) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fixture is a shell script")
	}
	dir := t.TempDir()
	count, script := filepath.Join(dir, "count"), filepath.Join(dir, "program")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho x >> "+count+"\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return script, func() int {
		lines, err := os.ReadFile(count)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		return strings.Count(string(lines), "x")
	}
}

// prints is the body of a program that answers with key.
func prints(key string) string {
	return fmt.Sprintf(`echo '{"Version":1,"AccessKeyId":"%s","SecretAccessKey":"%s","Expiration":"%s"}'`,
		key, fakeSecret, time.Now().Add(time.Hour).UTC().Format(time.RFC3339))
}

func programProfile(name, command string) string {
	return "[profile " + name + "]\nregion = eu-west-3\ncredential_process = " + command + "\n"
}

// clusters are n clusters of one profile, in two regions.
func clusters(t *testing.T, s *Shared, profile string, n int) []*Provider {
	t.Helper()
	out := make([]*Provider, n)
	for i := range out {
		p, err := s.New(context.Background(), Spec{Cluster: fmt.Sprintf("c%d", i), Profile: profile,
			Region: []string{"eu-west-3", "us-east-1"}[i%2]})
		if err != nil {
			t.Fatal(err)
		}
		out[i] = p
	}
	return out
}

// ask makes four requests to each cluster, all at once, and returns the errors.
func ask(all []*Provider) []error {
	var wg sync.WaitGroup
	errs := make([]error, 4*len(all))
	for i := range errs {
		wg.Go(func() { _, errs[i] = signedNow(all[i%len(all)]) })
	}
	wg.Wait()
	return errs
}

// A program that fails starts once for the clusters of its profile, however
// many requests come, and once more when a person asks.
func TestAProgramThatFailsStartsOnce(t *testing.T) {
	command, starts := made(t, "exit 1")
	awsFiles(t, programProfile("ops", command), "")
	var s Shared
	all := clusters(t, &s, "ops", 5)
	for want := 1; want <= 2; want++ {
		for range 3 {
			for _, err := range ask(all) {
				if !errors.Is(err, ErrSignInNeeded) || !errors.Is(err, errProcessFailed) {
					t.Fatalf("a request: %v, want a sign-in needed", err)
				}
			}
		}
		if got := starts(); got != want {
			t.Fatalf("the program started %d times, want %d", got, want)
		}
		s.SignInAgain(Spec{Profile: "ops"})
	}
}

// The same over five minutes, on a clock of its own.
func TestAProgramThatFailsIsNotStartedAgainInTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &program{service{err: errProcessFailed}}
		shared, all := s.shared(5)
		for range 5 * 60 {
			for _, l := range all {
				if _, err := l.Retrieve(t.Context()); !errors.Is(err, ErrSignInNeeded) {
					t.Fatal(err)
				}
			}
			time.Sleep(time.Second)
		}
		if s.asks() != 1 {
			t.Errorf("five minutes made %d starts, want 1", s.asks())
		}
		s.set(time.Hour, nil)
		shared.SignInAgain(Spec{Profile: "ops"})
		for _, l := range all {
			if _, err := l.Retrieve(t.Context()); err != nil {
				t.Errorf("after the sign-in: %v", err)
			}
		}
		if s.asks() != 2 {
			t.Errorf("the sign-in made %d starts, want one more", s.asks()-1)
		}
	})
}

// A program that answers starts once for the clusters of its profile.
func TestAProgramThatAnswersStartsOnce(t *testing.T) {
	command, starts := made(t, prints(keyA))
	awsFiles(t, programProfile("ops", command), "")
	all := clusters(t, new(Shared), "ops", 5)
	for range 3 {
		for _, err := range ask(all) {
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := starts(); got != 1 {
		t.Errorf("the program started %d times, want 1", got)
	}
}

// program is a service a profile reaches as its `credential_process`.
type program struct{ service }

func (p *program) opens(context.Context) (opened, error) {
	return opened{provider: p, over: func(under aws.CredentialsProvider) aws.CredentialsProvider { return under }}, nil
}

// shared is n clusters on this program.
func (p *program) shared(n int) (*Shared, []*lease) {
	s := &Shared{current: map[signIn]*held{{profile: "ops"}: {}}}
	all := make([]*lease, n)
	for i := range all {
		all[i] = &lease{shared: s, of: signIn{profile: "ops"}, from: s.current[signIn{profile: "ops"}], open: p.opens}
	}
	return s, all
}

// A program is run again before its credentials end, once for all. When that
// fails it is tried three times while they are good, spaced, and then no more.
func TestAProgramIsTriedThreeTimesBeforeTheEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &program{service{life: time.Hour}}
		_, all := s.shared(5)
		each := func(want error) {
			t.Helper()
			for _, l := range all {
				if _, err := l.Retrieve(t.Context()); !errors.Is(err, want) {
					t.Fatalf("Retrieve: %v, want %v", err, want)
				}
				synctest.Wait()
			}
		}
		starts := func(want int, when string) {
			t.Helper()
			if s.asks() != want {
				t.Fatalf("%s: %d starts, want %d", when, s.asks(), want)
			}
		}
		minutes := func(n int) {
			t.Helper()
			for range n * 6 {
				time.Sleep(10 * time.Second)
				each(nil)
			}
		}
		each(nil)
		minutes(54)
		starts(1, "six minutes before the end")
		minutes(2)
		starts(2, "four minutes before the end")

		// One failure, and the next try answers.
		s.set(0, errProcessFailed)
		minutes(54)
		starts(3, "a renewal that failed")
		s.set(time.Hour, nil)
		minutes(1)
		starts(3, "a minute after it")
		minutes(2)
		starts(4, "three minutes after it")

		s.set(0, errProcessFailed)
		for range 70 * 60 / 10 {
			time.Sleep(10 * time.Second)
			for _, l := range all {
				if _, err := l.Retrieve(t.Context()); err != nil && !errors.Is(err, ErrSignInNeeded) {
					t.Fatal(err)
				}
			}
		}
		each(ErrSignInNeeded)
		starts(7, "after the end")
	})
}

// What one cluster signs in with serves the others when theirs is to be
// renewed: none of them runs the program again.
func TestASignInServesTheRenewalOfTheOthers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &program{service{life: time.Hour}}
		shared, all := s.shared(3)
		each := func(want string) {
			t.Helper()
			for _, l := range all {
				if creds, err := l.Retrieve(t.Context()); err != nil || creds.AccessKeyID != want {
					t.Fatalf("signs with %q, %v; want %q", creds.AccessKeyID, err, want)
				}
				synctest.Wait()
			}
		}
		each("K")
		time.Sleep(30 * time.Minute)
		shared.SignInAgain(Spec{Profile: "ops"})
		again := &lease{shared: shared, of: signIn{profile: "ops"}, open: s.opens, from: shared.current[signIn{profile: "ops"}]}
		if creds, _ := again.Retrieve(t.Context()); creds.AccessKeyID != "KK" {
			t.Fatalf("the cluster that signed in has %q", creds.AccessKeyID)
		}
		each("K")
		time.Sleep(26 * time.Minute)
		each("KK")
		if s.asks() != 2 {
			t.Errorf("%d starts, want 2", s.asks())
		}
	})
}

// A failure that a later renewal made good is forgotten: credentials that ended
// while nobody asked start the program, as on the first day.
func TestAFailureMadeGoodIsForgotten(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &program{service{life: time.Hour}}
		_, all := s.shared(1)
		next := func(after time.Duration) error {
			time.Sleep(after)
			_, err := all[0].Retrieve(t.Context())
			synctest.Wait()
			return err
		}
		_ = next(0)
		s.set(0, errProcessFailed)
		_ = next(56 * time.Minute)
		s.set(time.Hour, nil)
		_ = next(150 * time.Second)
		if err := next(2 * time.Hour); err != nil || s.asks() != 4 {
			t.Errorf("%d starts, %v; want 4 and credentials", s.asks(), err)
		}
	})
}

// Credentials about to end, met again by a renewal that failed, have not just
// come: a person who signs in again starts the program.
func TestARenewalThatFailedIsNotASignIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &program{service{life: time.Hour}}
		shared, all := s.shared(1)
		_, _ = all[0].Retrieve(t.Context())
		s.set(0, errProcessFailed)
		for range 2 {
			time.Sleep(28*time.Minute + 30*time.Second)
			_, _ = all[0].Retrieve(t.Context())
			synctest.Wait()
		}
		if s.asks() != 2 {
			t.Fatalf("%d starts, want a renewal", s.asks())
		}
		shared.SignInAgain(Spec{Profile: "ops"})
		if shared.current[all[0].of] == all[0].from {
			t.Error("the sign-in started nothing")
		}
	})
}

// The same when that sign-in failed: the others sign to their end, and run
// nothing either.
func TestASignInThatFailedStartsNothingForTheOthers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &program{service{life: time.Hour}}
		shared, all := s.shared(3)
		_, _ = all[0].Retrieve(t.Context())
		time.Sleep(30 * time.Minute)
		s.set(0, errProcessFailed)
		shared.SignInAgain(Spec{Profile: "ops"})
		again := &lease{shared: shared, of: signIn{profile: "ops"}, open: s.opens, from: shared.current[signIn{profile: "ops"}]}
		_, _ = again.Retrieve(t.Context())
		for range 29 {
			time.Sleep(time.Minute)
			for _, l := range all {
				if creds, err := l.Retrieve(t.Context()); err != nil || creds.AccessKeyID != "K" {
					t.Fatalf("good credentials were lost: %q, %v", creds.AccessKeyID, err)
				}
			}
			synctest.Wait()
		}
		time.Sleep(time.Minute)
		if _, err := all[1].Retrieve(t.Context()); !errors.Is(err, ErrSignInNeeded) {
			t.Errorf("after the end: %v", err)
		}
		if s.asks() != 2 {
			t.Errorf("%d starts, want 2", s.asks())
		}
	})
}

// A person signs in again while a request meets the failure once more: that
// request is not the sign-in they asked for.
func TestARequestThatMeetsTheFailureIsNotASignIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &program{service{err: errProcessFailed}}
		shared, all := s.shared(1)
		_, _ = all[0].Retrieve(t.Context())
		slow := &lease{shared: shared, of: all[0].of, from: all[0].from, open: func(ctx context.Context) (opened, error) {
			time.Sleep(time.Second)
			return s.opens(ctx)
		}}
		go func() { _, _ = slow.Retrieve(t.Context()) }()
		synctest.Wait()
		shared.SignInAgain(Spec{Profile: "ops"})
		if shared.current[all[0].of] == all[0].from {
			t.Error("the sign-in started nothing")
		}
		time.Sleep(2 * time.Second)
	})
}

// Two profiles never share credentials: not two names, not a name and none at
// all, not one name whose settings were edited between two clusters.
func TestTwoProfilesShareNothing(t *testing.T) {
	a, startsA := made(t, prints(keyA))
	b, startsB := made(t, prints(keyB))
	signs := func(p *Provider, key string) {
		t.Helper()
		if url, err := signedNow(p); err != nil || !strings.Contains(url, key) {
			t.Errorf("%q does not sign with its own key: %v", p.spec.Profile, err)
		}
	}
	var s Shared
	awsFiles(t, programProfile("a", a)+programProfile("b", b), "")
	first, second := clusters(t, &s, "a", 2), clusters(t, &s, "b", 2)
	ask(append(first, second...))
	signs(first[1], keyA)
	signs(second[1], keyB)

	// None: the process's own keys come first, and the profile does not.
	t.Setenv("AWS_PROFILE", "a")
	t.Setenv("AWS_ACCESS_KEY_ID", keyB)
	t.Setenv("AWS_SECRET_ACCESS_KEY", fakeSecret)
	signs(clusters(t, &s, "", 1)[0], keyB)
	signs(first[0], keyA)
	t.Setenv("AWS_ACCESS_KEY_ID", "")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "")
	if startsA() != 1 || startsB() != 1 {
		t.Errorf("%d and %d starts, want 1 each", startsA(), startsB())
	}

	// Edited: a cluster opened now is the new one, and its neighbour follows at
	// the end of what it holds.
	awsFiles(t, programProfile("a", b), "")
	edited := clusters(t, &s, "a", 1)[0]
	signs(edited, keyB)
	signs(first[0], keyA)
	expire(first[0].base.from, -time.Second)
	signs(first[0], keyB)
}

// A sign-in serves a new cluster only when it was read from the settings that
// cluster opens with, whatever the files said when it was first opened.
func TestASignInIsSharedForTheSettingsItWasReadWith(t *testing.T) {
	a, startsA := made(t, prints(keyA))
	b, _ := made(t, prints(keyB))
	signs := func(p *Provider, key string) {
		t.Helper()
		if url, err := signedNow(p); err != nil || !strings.Contains(url, key) {
			t.Errorf("does not sign with its own key: %v", err)
		}
	}
	var s Shared
	awsFiles(t, programProfile("a", a), "")
	first := clusters(t, &s, "a", 1)[0]
	signs(first, keyA)
	awsFiles(t, programProfile("a", b), "")
	expire(first.base.from, -time.Second)
	signs(first, keyB)

	awsFiles(t, programProfile("a", a), "")
	back := clusters(t, &s, "a", 2)
	signs(back[0], keyA)
	signs(back[1], keyA)
	signs(first, keyB)
	if startsA() != 2 {
		t.Errorf("%d starts of the first program, want 2", startsA())
	}

	// Renewed from other settings while a cluster opens: what the exchange under
	// way reads counts too.
	synctest.Test(t, func(t *testing.T) {
		of, before, after := signIn{profile: "a"}, &config.SharedConfig{Region: "1"}, &config.SharedConfig{Region: "2"}
		slow := &service{life: time.Hour, takes: time.Second}
		open := func(context.Context) (opened, error) { return opened{provider: slow, settings: after}, nil }
		var s Shared
		one := s.lease(t.Context(), of, before, open)
		go func() { _, _ = one.Retrieve(t.Context()) }()
		synctest.Wait()
		if other := s.lease(t.Context(), of, before, open); other.from == one.from {
			t.Error("a cluster joined an exchange that reads other settings")
		}
		time.Sleep(2 * time.Second)

		// The same before it has said what it reads.
		var late Shared
		first := late.lease(t.Context(), of, before, func(ctx context.Context) (opened, error) {
			time.Sleep(time.Second)
			return open(ctx)
		})
		go func() { _, _ = first.Retrieve(t.Context()) }()
		synctest.Wait()
		if other := late.lease(t.Context(), of, before, open); other.from == first.from {
			t.Error("a cluster joined an exchange before it read its settings")
		}
		time.Sleep(2 * time.Second)
	})
}

// A person who signs in again and is refused takes nothing from the clusters
// whose credentials are good, and the exchange under way is theirs.
func TestSignInAgainLeavesGoodCredentials(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &program{service{life: time.Hour, takes: time.Second}}
		shared, all := s.shared(2)
		_, _ = all[0].Retrieve(t.Context())
		_, _ = all[1].Retrieve(t.Context())
		shared.SignInAgain(Spec{Profile: "ops"})
		if shared.current[signIn{profile: "ops"}] != all[0].from {
			t.Error("credentials that have just come were dropped")
		}
		time.Sleep(2 * time.Minute)
		s.set(0, errProcessFailed)
		shared.SignInAgain(Spec{Profile: "ops"})
		again := &lease{shared: shared, of: signIn{profile: "ops"}, open: all[0].open, from: shared.current[signIn{profile: "ops"}]}
		go func() { _, _ = again.Retrieve(t.Context()) }()
		synctest.Wait()
		if !again.from.waiting() || all[0].from.waiting() {
			t.Error("only the cluster that signs in waits for the program")
		}
		shared.SignInAgain(Spec{Profile: "ops"})
		if _, err := again.Retrieve(t.Context()); !errors.Is(err, ErrSignInNeeded) {
			t.Errorf("the cluster signed in again: %v", err)
		}
		if _, err := all[1].Retrieve(t.Context()); err != nil {
			t.Errorf("the other cluster lost good credentials: %v", err)
		}
		if s.asks() != 2 {
			t.Errorf("%d starts, want 2: the one under way was not joined", s.asks())
		}
	})
}

// A program that outlives its time is too slow, and not a failure of AWS: when
// the SDK stops it, and when it does not stop.
func TestASlowProgramIsSaidToBeSlow(t *testing.T) {
	command, _ := made(t, "exec sleep 20")
	slow := processcreds.NewProvider(command, func(o *processcreds.Options) { o.Timeout = 50 * time.Millisecond })
	if _, err := slow.Retrieve(t.Context()); !errors.Is(profileError(err), errProcessTimeout) {
		t.Errorf("stopped by the SDK: %v", profileError(err))
	}
	synctest.Test(t, func(t *testing.T) {
		s := &program{service{takes: 24 * time.Hour}}
		_, all := s.shared(1)
		if _, err := all[0].Retrieve(t.Context()); !errors.Is(err, ErrSignInNeeded) || !errors.Is(err, errProcessTimeout) {
			t.Errorf("left behind: %v", err)
		}
	})
}

// The late answer of an exchange left behind does not end the one under way.
func TestALateAnswerLeavesTheExchangeUnderWay(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stuck := deaf{until: make(chan struct{})}
		good := &service{life: time.Hour, takes: 10 * time.Second}
		var count atomic.Int32
		h := &held{open: func(ctx context.Context) (opened, error) {
			if count.Add(1) == 1 {
				return opens(stuck)(ctx)
			}
			return opens(good)(ctx)
		}}
		_, _ = h.Retrieve(t.Context())
		got := make(chan aws.Credentials, 1)
		go func() { creds, _ := h.Retrieve(t.Context()); got <- creds }()
		synctest.Wait()
		close(stuck.until)
		synctest.Wait()
		if len(got) != 0 {
			t.Error("the late answer ended the exchange under way")
		}
		if !h.spent() {
			t.Error("the late answer signs")
		}
		if creds := <-got; creds.AccessKeyID != "K" {
			t.Errorf("signed with %q, want the second exchange's", creds.AccessKeyID)
		}
	})
}

// A role refused over a program is AWS's refusal, in AWS's words, and the
// program is not started again for it. An SSO profile is asked at each request,
// as `aws sso login` may have been run.
func TestWhatIsAskedAgainAfterARefusal(t *testing.T) {
	command, starts := made(t, prints(keyA))
	signedIn(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) })
	awsFiles(t, programProfile("login", command)+"[profile ops]\nrole_arn = "+deployRole+"\nsource_profile = login\n", "")
	refused := atomic.Bool{}
	refused.Store(true)
	stsServer(t, new(atomic.Int32), func() int {
		if refused.Load() {
			return http.StatusForbidden
		}
		return http.StatusOK
	})
	all := clusters(t, new(Shared), "ops", 5)
	for _, err := range ask(all) {
		if errors.Is(err, ErrSignInNeeded) || !strings.Contains(fmt.Sprint(err), "AccessDenied") {
			t.Fatalf("a refused role: %v", err)
		}
	}
	refused.Store(false)
	for _, err := range ask(all) {
		if err != nil {
			t.Fatalf("the role is granted and still refused: %v", err)
		}
	}
	if got := starts(); got != 1 {
		t.Errorf("the program started %d times, want 1", got)
	}

	var portal atomic.Int32
	signedIn(t, func(w http.ResponseWriter, _ *http.Request) {
		if portal.Add(1) == 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		roleCredentials(w, keyA, time.Now().Add(time.Hour))
	})
	p := prod(t, "")
	if _, err := signedNow(p); err == nil || errors.Is(err, ErrSignInNeeded) {
		t.Errorf("a refused SSO session: %v", err)
	}
	if _, err := signedNow(p); err != nil {
		t.Errorf("signed in, and the next request still fails: %v", err)
	}
}

// Two blocks that name one profile and give different files, or keys, sign in
// apart; two that give the same share.
func TestABlockWithItsOwnFilesSignsInApart(t *testing.T) {
	program, starts := made(t, prints(keyA))
	awsFiles(t, programProfile("ops", program), "")
	var s Shared
	block := func(env ...clientcmdapi.ExecEnvVar) Spec {
		t.Helper()
		spec, ok := Parse(&clientcmdapi.ExecConfig{Command: "aws", Env: env, Args: []string{
			"--region", "eu-west-3", "eks", "get-token", "--cluster-name", "c", "--profile", "ops"}})
		if !ok {
			t.Fatal("not an EKS block")
		}
		return spec
	}
	one := block(clientcmdapi.ExecEnvVar{Name: "AWS_CONFIG_FILE", Value: "/one"})
	for i, spec := range []Spec{
		block(), one,
		block(clientcmdapi.ExecEnvVar{Name: "AWS_CONFIG_FILE", Value: "/two"}),
		block(clientcmdapi.ExecEnvVar{Name: "AWS_SHARED_CREDENTIALS_FILE", Value: "/one"}),
		block(clientcmdapi.ExecEnvVar{Name: "AWS_ACCESS_KEY_ID", Value: keyB}),
	} {
		for range 2 {
			p, err := s.New(context.Background(), spec)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := signedNow(p); err != nil {
				t.Fatal(err)
			}
		}
		if got := starts(); got != i+1 {
			t.Errorf("after block %d: %d starts, want %d", i, got, i+1)
		}
	}
}
