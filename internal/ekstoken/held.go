package ekstoken

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"time"

	"github.com/thonicdev/kubetower/safego"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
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
	// failed waits longer for the next one: no more than three fit in
	// renewBefore, and then the program is left alone.
	programLimit = 75 * time.Second
	programAgain = 2 * time.Minute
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
// What a program of the profile gives (`credential_process`) is held apart, in
// a held of its own under the one of the profile, with no role assumed yet. So
// a role that AWS refuses, or does not answer about, is asked for again without
// running the program. And the program is not run again after a failure, as it
// may be asking a person for a passphrase: that failure stays until
// Shared.SignInAgain.
type held struct {
	open opener
	// program is whether this is what a program gives, and nothing over it, and
	// made the settings that name it.
	program bool
	made    *config.SharedConfig

	mu    sync.Mutex
	creds aws.Credentials
	// since is when creds came, and read the settings they came from.
	since time.Time
	read  *config.SharedConfig
	// under is what the profile's program gives, nil when it runs none.
	under *held
	// replaced is whether another held took this one's place: it signs to its
	// end and asks for nothing more.
	replaced bool
	// refused is the program's failure, nil when nothing failed.
	refused *exchange
	// again is when a renewal may next be tried ahead of time.
	again time.Time
	// asking is the exchange under way, nil when there is none.
	asking *exchange
}

// opener makes the provider of one exchange.
type opener func(context.Context) (opened, error)

// opened is where one exchange gets its credentials.
type opened struct {
	provider aws.CredentialsProvider
	// settings are those the provider was made from, nil when there are none.
	settings *config.SharedConfig
	// over is the profile's roles over what its program gives, nil when it runs
	// none; provider is then the program alone.
	over func(aws.CredentialsProvider) aws.CredentialsProvider
}

// exchange is one attempt. creds and err are written before done is closed.
type exchange struct {
	done  chan struct{}
	creds aws.Credentials
	err   error
	// read is closed once settings are known, and settings is under the mutex
	// of held.
	read     chan struct{}
	settings *config.SharedConfig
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
	if left > renewBefore || left > 0 && (h.replaced || now.Before(h.again)) {
		return h.creds, nil
	}
	if h.refused != nil && left <= 0 {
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
	asking := &exchange{done: make(chan struct{}), read: make(chan struct{})}
	h.asking = asking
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
		provider := h.reads(asking, from)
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

// reads notes the settings of this exchange, and is what to ask: the provider,
// or the profile's roles over what its program gave. Another program, or the
// same one under other settings, starts from nothing.
func (h *held) reads(asking *exchange, from opened) aws.CredentialsProvider {
	h.mu.Lock()
	defer h.mu.Unlock()
	asking.settings = from.settings
	close(asking.read)
	if from.over == nil {
		if h.asking == asking {
			h.under = nil
		}
		return from.provider
	}
	under := h.under
	if under == nil || !reflect.DeepEqual(under.made, from.settings) {
		under = &held{program: true, made: from.settings, open: func(context.Context) (opened, error) {
			return opened{provider: from.provider, settings: from.settings}, nil
		}}
		if h.asking == asking {
			h.under = under
		}
	}
	return from.over(under)
}

// answered ends an exchange with its first answer; a later one is dropped.
func (h *held) answered(asking *exchange, creds aws.Credentials, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.asking != asking {
		return
	}
	h.asking = nil
	now, again := time.Now(), renewAgain
	if h.program {
		again = programAgain
		if err == nil {
			h.refused = nil
		} else {
			err = signInNeeded(err)
			h.refused = &exchange{done: make(chan struct{}), err: err}
			close(h.refused.done)
		}
	}
	switch {
	case err == nil:
		if creds.AccessKeyID != h.creds.AccessKeyID || !creds.Expires.Equal(h.creds.Expires) {
			h.since = now
		}
		h.creds, h.read = creds, asking.settings
		// Credentials that live less than renewBefore are not asked for at each
		// request either.
		h.again = now.Add(again)
	case h.left(now) > 0:
		// Not renewed yet, and still good.
		creds, err = h.creds, nil
		h.again = now.Add(again)
	default:
		creds = aws.Credentials{}
	}
	asking.creds, asking.err = creds, err
	close(asking.done)
}

// settled waits until the exchange under way has read its settings.
func (h *held) settled(ctx context.Context) {
	h.mu.Lock()
	asking := h.asking
	h.mu.Unlock()
	if asking == nil {
		return
	}
	select {
	case <-asking.read:
	case <-asking.done:
	case <-ctx.Done():
	}
}

// fits is whether what is here was read from these settings: the credentials,
// and the exchange under way. One that has read nothing yet reads them from here
// on.
func (h *held) fits(settings *config.SharedConfig) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	all := []*config.SharedConfig{h.read}
	if h.asking != nil {
		all = append(all, h.asking.settings)
	}
	for _, read := range all {
		if read != nil && !reflect.DeepEqual(read, settings) {
			return false
		}
	}
	return true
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
	return h.left(time.Now()) <= renewBefore
}

// keeps is whether a person who asks to sign in again gets what is here: the
// exchange under way, or credentials that have just come. Over a program, the
// exchange that counts is the program's: one that only meets its failure again
// is not a sign-in.
func (h *held) keeps() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.refused == nil && h.creds.HasKeys() && time.Since(h.since) < renewAgain {
		return true
	}
	if h.under != nil {
		return h.under.keeps()
	}
	return h.asking != nil
}

// waiting is whether a program is running and there is nothing to sign with.
func (h *held) waiting() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.under != nil && h.left(time.Now()) <= mintInterval && h.under.running()
}

func (h *held) running() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.asking != nil
}

// overAProgram is whether these credentials start from a program's.
func (h *held) overAProgram() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.under != nil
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
