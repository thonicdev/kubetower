package ekstoken

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/aws/aws-sdk-go-v2/credentials/processcreds"
)

var (
	errProcess        = errors.New("the profile's credential_process gave no usable credentials")
	errProcessFailed  = errors.New("the profile's credential_process failed")
	errProcessTimeout = errors.New("the profile's credential_process did not answer in time")
)

// ErrSignInNeeded is a profile's program that gave no credentials and is not
// started again on its own (held). What it wraps says why.
var ErrSignInNeeded = errors.New("an AWS sign-in is needed")

// signInNeeded is what the failure of a profile that runs a program becomes. A
// failure that is not the program's, such as a role that AWS refuses, keeps its
// own words.
func signInNeeded(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		err = errProcessTimeout
	}
	return asNeeded(err)
}

// asNeeded marks one of this package's own sentences.
func asNeeded(err error) error {
	for _, own := range []error{errProcess, errProcessFailed, errProcessTimeout, errExpired} {
		if errors.Is(err, own) {
			return fmt.Errorf("%w: %w", ErrSignInNeeded, own)
		}
	}
	return err
}

// profileError is err, or one short sentence of this package's own when it
// comes from a profile's `credential_process`.
func profileError(err error) error {
	if errors.Is(err, ErrSignInNeeded) {
		return asNeeded(err)
	}
	// One already cleaned comes back under what assumed a role with it.
	for _, own := range []error{errProcess, errProcessFailed, errProcessTimeout} {
		if errors.Is(err, own) {
			return own
		}
	}
	var process *processcreds.ProviderError
	if !errors.As(err, &process) {
		return err
	}
	var exit *exec.ExitError
	switch {
	case strings.HasPrefix(process.Err.Error(), "credential process timed out"):
		// The SDK kills it, so what it wraps is an exit like another.
		return errProcessTimeout
	case errors.As(err, &exit):
		return errProcessFailed
	}
	return errProcess
}
