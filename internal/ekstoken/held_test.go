package ekstoken

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
)

// service is what gives credentials: what it answers next, and how often it was
// asked.
type service struct {
	mu    sync.Mutex
	asked int
	life  time.Duration
	err   error
	takes time.Duration
}

func (s *service) held() *held {
	return &held{open: opens(s)}
}

// opens is a cluster whose exchanges ask p.
func opens(p aws.CredentialsProvider) opener {
	return func(context.Context) (opened, error) { return opened{provider: p}, nil }
}

func (s *service) Retrieve(ctx context.Context) (aws.Credentials, error) {
	s.mu.Lock()
	s.asked++
	n, life, err, takes := s.asked, s.life, s.err, s.takes
	s.mu.Unlock()
	select {
	case <-time.After(takes):
	case <-ctx.Done():
		return aws.Credentials{}, ctx.Err()
	}
	if err != nil {
		return aws.Credentials{}, err
	}
	return aws.Credentials{AccessKeyID: strings.Repeat("K", n), SecretAccessKey: fakeSecret,
		CanExpire: true, Expires: time.Now().Add(life)}, nil
}

func (s *service) set(life time.Duration, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.life, s.err = life, err
}

func (s *service) asks() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.asked
}

var errDown = errors.New("no answer")

// Good credentials sign to their end when the service refuses to renew them,
// and it is asked once a minute, not once a request.
func TestGoodCredentialsOutliveARefusedRenewal(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &service{life: time.Hour}
		h := s.held()
		if _, err := h.Retrieve(t.Context()); err != nil {
			t.Fatal(err)
		}
		s.set(0, errDown)
		time.Sleep(time.Hour - 4*time.Minute)
		for range 4*60 - 1 { // a request a second, to a second before the end
			creds, err := h.Retrieve(t.Context())
			if err != nil || creds.AccessKeyID != "K" {
				t.Fatalf("good credentials were refused: %q, %v", creds.AccessKeyID, err)
			}
			time.Sleep(time.Second)
			synctest.Wait()
		}
		if n := s.asks() - 1; n < 1 || n > 5 {
			t.Errorf("the service was asked %d times in four minutes, want about one a minute", n)
		}
		time.Sleep(time.Second)
		if creds, err := h.Retrieve(t.Context()); !errors.Is(err, errDown) || creds.HasKeys() {
			t.Errorf("after the end: %q, %v, want the refusal and no credentials", creds.AccessKeyID, err)
		}
		s.set(time.Hour, nil)
		if _, err := h.Retrieve(t.Context()); err != nil {
			t.Errorf("the service is back and the next request still fails: %v", err)
		}
	})
}

// Credentials are renewed before their end, and no request waits for it.
func TestCredentialsAreRenewedBeforeTheirEnd(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &service{life: time.Hour, takes: 10 * time.Second}
		h := s.held()
		_, _ = h.Retrieve(t.Context())
		time.Sleep(56 * time.Minute)
		start := time.Now()
		if creds, err := h.Retrieve(t.Context()); err != nil || creds.AccessKeyID != "K" || time.Since(start) != 0 {
			t.Errorf("a request waited %s for a renewal ahead of time: %q, %v", time.Since(start), creds.AccessKeyID, err)
		}
		time.Sleep(11 * time.Second)
		if creds, _ := h.Retrieve(t.Context()); creds.AccessKeyID != "KK" {
			t.Errorf("the renewed credentials are not used: %q", creds.AccessKeyID)
		}
	})
}

// Expired credentials are none, even when the provider hands them over with no
// error, as the SDK's own caches do.
func TestExpiredCredentialsAreNone(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &service{life: -time.Second}
		if creds, err := s.held().Retrieve(t.Context()); !errors.Is(err, errExpired) || creds.HasKeys() {
			t.Errorf("expired credentials: %q, %v", creds.AccessKeyID, err)
		}
	})
}

// Requests made at once share one exchange and its answer, a refusal included.
func TestRequestsAtOnceShareOneExchange(t *testing.T) {
	for _, err := range []error{nil, errDown} {
		synctest.Test(t, func(t *testing.T) {
			s := &service{life: time.Hour, err: err, takes: time.Second}
			h := s.held()
			var all sync.WaitGroup
			for range 20 {
				all.Go(func() {
					if _, got := h.Retrieve(t.Context()); !errors.Is(got, err) {
						t.Errorf("Retrieve: %v, want %v", got, err)
					}
				})
			}
			all.Wait()
			if s.asks() != 1 {
				t.Errorf("20 requests made %d exchanges, want 1 (%v)", s.asks(), err)
			}
		})
	}
}

// A request leaves at its own deadline, and the exchange it started goes on
// for the next one.
func TestAWaitingRequestLeavesAtItsOwnDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &service{life: time.Hour, takes: 6 * time.Second}
		h := s.held()
		start := time.Now()
		short, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if _, err := h.Retrieve(short); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != time.Second {
			t.Errorf("left after %s with %v, want its own second", time.Since(start), err)
		}
		if _, err := h.Retrieve(t.Context()); err != nil || time.Since(start) != 6*time.Second || s.asks() != 1 {
			t.Errorf("after %s, %d exchanges, %v; want the first one's answer", time.Since(start), s.asks(), err)
		}
	})
}

// A service that never answers does not hold the next exchange for ever.
func TestAnExchangeEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &service{takes: 24 * time.Hour}
		h := s.held()
		start := time.Now()
		if _, err := h.Retrieve(t.Context()); err == nil || time.Since(start) != askLimit {
			t.Errorf("ended after %s with %v, want %s", time.Since(start), err, askLimit)
		}
	})
}

// A panic in the SDK is a failure for those who wait, not a wait without end.
func TestAPanicInAnExchangeIsAFailure(t *testing.T) {
	h := &held{open: func(context.Context) (opened, error) { panic("made up") }}
	for range 2 {
		if _, err := h.Retrieve(t.Context()); err == nil {
			t.Error("a panic gave credentials")
		}
	}
}

// Credentials that live less than the renewal's margin are not asked for at
// each request.
func TestShortCredentialsAreNotAskedForAtEachRequest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &service{life: 2 * time.Minute}
		h := s.held()
		for range 30 {
			if _, err := h.Retrieve(t.Context()); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Second)
			synctest.Wait()
		}
		if s.asks() != 1 {
			t.Errorf("30 requests in 30 s asked %d times, want 1", s.asks())
		}
	})
}

// Credentials about to end do not sign: the token would be refused before it is
// replaced.
func TestCredentialsAboutToEndWaitForTheNext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &service{life: time.Hour, takes: time.Second}
		h := s.held()
		_, _ = h.Retrieve(t.Context())
		time.Sleep(time.Hour - mintInterval/2)
		if creds, err := h.Retrieve(t.Context()); err != nil || creds.AccessKeyID != "KK" {
			t.Errorf("%q, %v, want the renewed ones", creds.AccessKeyID, err)
		}
	})
}

// deaf is a provider that does not stop when its context ends.
type deaf struct{ until chan struct{} }

func (d deaf) Retrieve(context.Context) (aws.Credentials, error) {
	<-d.until
	return aws.Credentials{AccessKeyID: "LATE", SecretAccessKey: fakeSecret}, nil
}

// An exchange that never stops does not keep the next one from starting, and
// its late answer does not replace a newer one.
func TestAnExchangeThatDoesNotStopIsLeftBehind(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		stuck := deaf{until: make(chan struct{})}
		good := &service{life: time.Hour}
		var count atomic.Int32
		h := &held{open: func(ctx context.Context) (opened, error) {
			if count.Add(1) == 1 {
				return opens(stuck)(ctx)
			}
			return opens(good)(ctx)
		}}
		if _, err := h.Retrieve(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("the stuck exchange: %v, want its limit", err)
		}
		if creds, err := h.Retrieve(t.Context()); err != nil || creds.AccessKeyID != "K" {
			t.Errorf("the next request: %q, %v", creds.AccessKeyID, err)
		}
		close(stuck.until)
		synctest.Wait()
		if creds, _ := h.Retrieve(t.Context()); creds.AccessKeyID != "K" {
			t.Errorf("the late answer replaced the newer one: %q", creds.AccessKeyID)
		}
	})
}
