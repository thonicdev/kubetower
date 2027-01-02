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

	// A program of the profile (`credential_process`) may ask a person. Its
	// limit leaves an exchange the time to assume a role after it. A renewal that
	// failed waits longer for the next one, and after programTries it is left
	// alone.
	programLimit = 75 * time.Second
	programAgain = 2 * time.Minute
	programTries = 3
)

var errExpired = errors.New("the AWS credentials have expired and could not be renewed")

// held keeps credentials until they end, and asks for new ones once for
// everybody who waits.
//
// The SDK has caches of its own, and they also keep failures: a lapsed SSO
// session's for a few seconds, and expired credentials, returned with no error,
// for a minute or more after a renewal that did not go through. Some cannot be
// reached from here (a profile's `source_profile` has its own). So each
// exchange starts from a provider open has just made, or from the last one read
// with what it kept dropped, and what is good is kept here.
//
// What a program of the profile gives (`credential_process`) is held apart, with
// no role assumed yet. So a role that AWS refuses, or does not answer about, is
// asked for again without running the program. And the program is not run again
// after a failure, as it may be asking a person for a passphrase: that failure
// stays until Shared.SignInAgain. Only a failure met while the clusters still
// sign is tried again on its own, a few times, before they stop.
type held struct {
	// shared is where the program's is found, nil for what is not shared.
	shared *Shared
	open   opener
	// program is whether this is what a program gives, and nothing over it.
	program bool

	mu    sync.Mutex
	creds aws.Credentials
	// since is when creds came, and life how long they were good for then.
	since time.Time
	life  time.Duration
	// over is the settings of the program under this, nil when there is none.
	over *opened
	// replaced is whether another held took this one's place: it signs to its
	// end and asks for nothing more.
	replaced bool
	// refused is the program's failure, nil when nothing failed, and tries how
	// many there were in a row.
	refused *exchange
	tries   int
	// silent is whether the last exchange ended with AWS that did not answer.
	silent bool
	// again is when a renewal may next be tried ahead of time.
	again time.Time
	// asking is the exchange under way, nil when there is none.
	asking *exchange
	// used is when a cluster last came for this.
	used time.Time
}

// opener makes the provider of one exchange.
type opener func(context.Context) (opened, error)

// opened is where one exchange gets its credentials.
type opened struct {
	provider aws.CredentialsProvider
	// key names the settings the provider was made from, and programKey those of
	// the program alone.
	key, programKey key
	// over is the profile's roles over what its program gives, nil when it runs
	// none; provider is then the program alone.
	over func(aws.CredentialsProvider) aws.CredentialsProvider
}

// exchange is one attempt. creds and err are written before done is closed.
type exchange struct {
	done  chan struct{}
	creds aws.Credentials
	err   error
	// ahead is whether the clusters still sign without it.
	ahead bool
}

// stillSigns marks the context of an exchange made ahead of time, for what is
// asked under it.
type stillSigns struct{}

// Retrieve never answers expired credentials, and never waits past ctx.
func (h *held) Retrieve(ctx context.Context) (aws.Credentials, error) {
	return h.retrieve(ctx, h.open)
}

// retrieve is Retrieve with the provider of the cluster that asks.
func (h *held) retrieve(ctx context.Context, open opener) (aws.Credentials, error) {
	creds, asking := h.ready(ctx, open)
	if asking == nil {
		h.retry(ctx)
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
	switch {
	case left > h.before(), left > 0 && (h.replaced || now.Before(h.again)):
		return h.creds, nil
	case h.refused == nil || h.asking != nil || h.mayRetry(now, left > 0 || ctx.Value(stillSigns{}) != nil):
	case left > 0:
		return h.creds, nil
	default:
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

// mayRetry is whether the program that failed is run again with nobody asking
// for it, under h.mu.
func (h *held) mayRetry(now time.Time, ahead bool) bool {
	return ahead && !h.replaced && h.tries < programTries && !now.Before(h.again)
}

// retry runs the program under these credentials again when its renewal failed.
// What is over it may be good for long after the program's own end, and would
// not ask before its own.
func (h *held) retry(ctx context.Context) {
	program := h.under()
	if program == nil {
		return
	}
	program.mu.Lock()
	defer program.mu.Unlock()
	if program.refused != nil && program.asking == nil && program.mayRetry(time.Now(), true) {
		program.ask(context.WithValue(ctx, stillSigns{}, true), program.open)
	}
}

// under is what the program under this gives, nil when there is none.
func (h *held) under() *held {
	h.mu.Lock()
	over, shared := h.over, h.shared
	h.mu.Unlock()
	if over == nil {
		return nil
	}
	return shared.under(*over)
}

// runs notes the program of these settings.
func (h *held) runs(from opened) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if from.over != nil && h.over == nil {
		if h.shared == nil {
			h.shared = new(Shared)
		}
		h.over = &from
	}
}

// before is how long before their end these credentials are renewed, under h.mu:
// less for those that do not live long.
func (h *held) before() time.Duration {
	if h.life > 0 {
		return min(renewBefore, h.life/3)
	}
	return renewBefore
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
	asking := &exchange{done: make(chan struct{}), ahead: h.left(time.Now()) > 0 || ctx.Value(stillSigns{}) != nil}
	h.asking = asking
	if asking.ahead {
		ctx = context.WithValue(ctx, stillSigns{}, true)
	}
	most := askLimit
	if h.program {
		most = programLimit
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), most)
	limit := safego.AfterFunc("eks token: leaving a late exchange behind", most, func() {
		h.answered(asking, aws.Credentials{}, fmt.Errorf("%w: %w", ErrNoAnswer, context.DeadlineExceeded))
	})
	var creds aws.Credentials
	safego.Go("eks token: asking for AWS credentials", func() error {
		from, err := open(ctx)
		if err != nil {
			return err
		}
		provider := from.provider
		if from.over != nil {
			h.runs(from)
			provider = from.over(h.under())
		}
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
	h.silent = err != nil && !errors.Is(err, ErrSignInNeeded) && noAnswer(err)
	now, again := time.Now(), renewAgain
	if h.program {
		again = programAgain
		if err == nil {
			h.refused, h.tries = nil, 0
		} else {
			h.tries++
			if !asking.ahead {
				h.tries = programTries
			}
			err = signInNeeded(err)
			h.refused = &exchange{done: make(chan struct{}), err: err}
			close(h.refused.done)
		}
	}
	switch {
	case err == nil:
		if creds.AccessKeyID != h.creds.AccessKeyID || !creds.Expires.Equal(h.creds.Expires) {
			h.since, h.life = now, 0
			if creds.CanExpire {
				h.life = creds.Expires.Sub(now)
			}
		}
		h.creds = creds
		// Credentials that live less than renewBefore are not asked for at each
		// request either.
		h.again = now.Add(again)
	case h.left(now) > 0:
		// Not renewed yet, and still good.
		creds, err = h.creds, nil
		h.again = now.Add(again)
	default:
		creds = aws.Credentials{}
		h.again = now.Add(again)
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

// due is whether these credentials are to be renewed.
func (h *held) due() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.left(time.Now()) <= h.before()
}

// keeps is whether a person who asks to sign in again gets what is here:
// credentials that have just come, or the exchange under way. Over a program, the
// exchange that counts is the program's: one that only meets its failure again is
// not a sign-in.
func (h *held) keeps() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.asking != nil && h.over == nil ||
		h.refused == nil && h.creds.HasKeys() && time.Since(h.since) < renewAgain
}

// unanswered is whether AWS did not answer the last time.
func (h *held) unanswered() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.silent
}

// good is whether these credentials sign, and nothing failed since.
func (h *held) good() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.refused == nil && h.left(time.Now()) > mintInterval
}

func (h *held) touch() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.used = time.Now()
}

// idle is whether nothing is lost by forgetting this: a failure is kept, or the
// program would be run again for it.
func (h *held) idle() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	return h.asking == nil && h.refused == nil && now.Sub(h.used) > askLimit &&
		(h.left(now) <= 0 || !h.creds.CanExpire && !h.program)
}

// waiting is whether a program is running and there is nothing to sign with.
func (h *held) waiting() bool {
	program := h.under()
	return program != nil && h.spent() && program.running()
}

func (h *held) running() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.asking != nil
}

// replace leaves these credentials to those who sign with them.
func (h *held) replace() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.replaced = true
}

// source is where the credentials held came from, asking nothing.
func (h *held) source() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.creds.Source
}
