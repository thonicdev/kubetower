package ekstoken

import (
	"context"
	"errors"
	"sync"

	"github.com/aws/aws-sdk-go-v2/aws"
)

// renewed is the credentials a profile gives, read from the AWS configuration
// again once they cannot be had.
//
// The SDK's own caches keep a failure: a lapsed SSO session's for a few
// seconds, and after a renewal that did not go through, the expired
// credentials for a minute or more, returned with no error. Some of those
// caches cannot be reached from here (a profile's `source_profile` gets its
// own). So expired credentials are none, and what failed is not asked again
// but read again, by the next request: a login, or the network coming back, is
// seen at once. Credentials that are still good are never read again, whatever
// else fails above them (a role that is refused).
type renewed struct {
	// read reads the configuration and reaches nothing.
	read func(context.Context) (aws.CredentialsProvider, error)

	mu sync.Mutex
	// held is what was last read, nil once it failed.
	held aws.CredentialsProvider
	// reading counts the reads: what was signed at one may not be who signs at
	// the next, since the profile may have been edited between them.
	reading uint64
}

var errExpired = errors.New("the AWS credentials have expired and could not be renewed")

// Retrieve never answers expired credentials.
func (r *renewed) Retrieve(ctx context.Context) (aws.Credentials, error) {
	held, at, err := r.ready(ctx)
	if err != nil {
		return aws.Credentials{}, err
	}
	creds, err := held.Retrieve(ctx)
	if err == nil && creds.Expired() {
		err = errExpired
	}
	if err != nil {
		// Not on a canceled request: the SDK goes on fetching the credentials
		// for the next one, which must find them.
		if ctx.Err() == nil {
			r.drop(at)
		}
		return aws.Credentials{}, err
	}
	return creds, nil
}

// ready is what is held and its reading, read again when nothing is.
func (r *renewed) ready(ctx context.Context) (aws.CredentialsProvider, uint64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.held == nil {
		held, err := r.read(ctx)
		if err != nil {
			return nil, 0, err
		}
		r.held = held
		r.reading++
	}
	return r.held, r.reading, nil
}

// drop lets go of what was read at, unless another request already replaced it.
func (r *renewed) drop(at uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.reading == at {
		r.held = nil
	}
}

// current is the last reading.
func (r *renewed) current() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reading
}

// during runs do with one reading's credentials, and says which: again when
// another request read the configuration meanwhile.
func (r *renewed) during(ctx context.Context, do func() error) (uint64, error) {
	for {
		_, at, err := r.ready(ctx)
		if err != nil {
			return 0, err
		}
		if err := do(); err != nil {
			return 0, err
		}
		if r.current() == at {
			return at, nil
		}
	}
}

// plain hides what else a provider can do from aws.NewCredentialsCache, which
// keeps a role's expired credentials and failures too when it is told more.
type plain struct{ of aws.CredentialsProvider }

func (p plain) Retrieve(ctx context.Context) (aws.Credentials, error) { return p.of.Retrieve(ctx) }
