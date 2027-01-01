package ekstoken

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/thonicdev/kubetower/safego"

	"github.com/aws/aws-sdk-go-v2/aws"
)

const (
	// renewBefore is how long before their end credentials are renewed, while
	// they still sign.
	renewBefore = 5 * time.Minute

	// renewAgain is how long a renewal that failed waits before the next one,
	// while the credentials held are still good.
	renewAgain = time.Minute

	// askLimit bounds one exchange. Nobody waits that long for it: a request
	// leaves at its own deadline. It is above the minute the SDK gives a
	// `credential_process`. An exchange that does not stop then is left behind.
	askLimit = 90 * time.Second
)

var errExpired = errors.New("the AWS credentials have expired and could not be renewed")

// held keeps credentials until they end, and asks for new ones once for
// everybody who waits.
//
// The SDK has caches of its own, and they also keep failures: a lapsed SSO
// session's for a few seconds, and expired credentials, returned with no error,
// for a minute or more after a renewal that did not go through. Some cannot be
// reached from here (a profile's `source_profile` has its own). So each
// exchange starts from a provider open has just made, with nothing kept from
// the last one, and what is good is kept here.
//
// A profile whose credentials come from a program (`credential_process`) is
// not asked again after a failure: the program may be asking a person for a
// passphrase. The failure stays until Shared.SignInAgain.
type held struct {
	open opener

	mu    sync.Mutex
	creds aws.Credentials
	// since is when creds came.
	since time.Time
	// refused is the program's failure, nil when nothing failed.
	refused *exchange
	// again is when a renewal may next be tried ahead of time.
	again time.Time
	// asking is the exchange under way, nil when there is none.
	asking *exchange
}

// opener makes the provider of one exchange.
type opener func(context.Context) (aws.CredentialsProvider, error)

// exchange is one attempt. creds and err are written before done is closed.
type exchange struct {
	done  chan struct{}
	creds aws.Credentials
	err   error
	// program is whether this attempt runs a program, under the mutex of held.
	program bool
}

// Retrieve never answers expired credentials, and never waits past ctx.
func (h *held) Retrieve(ctx context.Context) (aws.Credentials, error) {
	return h.retrieve(ctx, h.open)
}

// retrieve is Retrieve with the provider of the cluster that asks.
func (h *held) retrieve(ctx context.Context, open opener) (aws.Credentials, error) {
	creds, asking := h.ready(ctx, open)
	if asking == nil {
		return creds, nil
	}
	select {
	case <-asking.done:
		return asking.creds, asking.err
	case <-ctx.Done():
		return aws.Credentials{}, fmt.Errorf("waiting for the AWS credentials: %w", ctx.Err())
	}
}

// ready is the credentials to use now, or the exchange to wait for.
func (h *held) ready(ctx context.Context, open opener) (aws.Credentials, *exchange) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	left := h.left(now)
	if left > renewBefore || left > 0 && (h.refused != nil || now.Before(h.again)) {
		return h.creds, nil
	}
	if h.refused != nil {
		return aws.Credentials{}, h.refused
	}
	if h.asking == nil {
		h.ask(ctx, open)
	}
	// Good for longer than a token is reused: they sign while the others come.
	if left > mintInterval {
		return h.creds, nil
	}
	return aws.Credentials{}, h.asking
}

// left is how long the credentials are still good, under h.mu.
func (h *held) left(now time.Time) time.Duration {
	switch {
	case !h.creds.HasKeys():
		return 0
	case !h.creds.CanExpire:
		return renewBefore + time.Second
	}
	return h.creds.Expires.Sub(now)
}

// ask starts an exchange, under h.mu. It outlives the request that started it:
// the next one finds its answer.
func (h *held) ask(ctx context.Context, open opener) {
	asking := &exchange{done: make(chan struct{})}
	h.asking = asking
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), askLimit)
	limit := safego.AfterFunc("eks token: leaving a late exchange behind", askLimit, func() {
		h.answered(asking, aws.Credentials{}, context.DeadlineExceeded)
	})
	var creds aws.Credentials
	safego.Go("eks token: asking for AWS credentials", func() error {
		provider, err := open(ctx)
		if err != nil {
			return err
		}
		h.mu.Lock()
		asking.program = runsAProgram(provider)
		h.mu.Unlock()
		if creds, err = provider.Retrieve(ctx); err == nil && creds.Expired() {
			err = errExpired
		}
		return profileError(err)
	}, func(err error) {
		h.answered(asking, creds, err)
		limit.Stop()
		cancel()
	})
}

// answered ends an exchange with its first answer; a later one is dropped.
func (h *held) answered(asking *exchange, creds aws.Credentials, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.asking != asking {
		return
	}
	h.asking = nil
	now := time.Now()
	if err != nil && asking.program {
		err = signInNeeded(err)
		h.refused = &exchange{done: make(chan struct{}), err: err}
		close(h.refused.done)
	}
	switch {
	case err == nil:
		h.creds, h.since = creds, now
		// Credentials that live less than renewBefore are not asked for at each
		// request either.
		h.again = now.Add(renewAgain)
	case h.left(now) > 0:
		// Not renewed yet, and still good.
		creds, err = h.creds, nil
		h.again = now.Add(renewAgain)
	default:
		creds = aws.Credentials{}
	}
	asking.creds, asking.err = creds, err
	close(asking.done)
}

// spent is whether these credentials no longer sign, or never did.
func (h *held) spent() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.left(time.Now()) <= mintInterval
}

// keeps is whether a person who asks to sign in again gets what is here: the
// exchange under way, or credentials that have just come.
func (h *held) keeps() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.asking != nil ||
		h.refused == nil && h.creds.HasKeys() && time.Since(h.since) < renewAgain
}

// waiting is whether a program is running and there is nothing to sign with.
func (h *held) waiting() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.asking != nil && h.asking.program && h.left(time.Now()) <= mintInterval
}

// source is where the credentials held came from, asking nothing.
func (h *held) source() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.creds.Source
}
