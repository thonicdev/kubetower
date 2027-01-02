package ekstoken

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/retry"
	"github.com/aws/aws-sdk-go-v2/credentials/processcreds"
	"github.com/aws/smithy-go"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

var (
	errProcess        = errors.New("the profile's credential_process gave no usable credentials")
	errProcessFailed  = errors.New("the profile's credential_process failed")
	errProcessTimeout = errors.New("the profile's credential_process did not answer in time")
)

// ErrSignInNeeded is a profile's program that gave no credentials and is not
// started again on its own (held). What it wraps says why.
var ErrSignInNeeded = errors.New("an AWS sign-in is needed")

// ErrNoAnswer is AWS that could not be reached, or that failed on its side.
var ErrNoAnswer = errors.New("AWS did not answer")

// noAnswer is whether err passes by itself: nothing refused anybody.
func noAnswer(err error) bool {
	var answer *smithyhttp.ResponseError
	var unsent *smithyhttp.RequestSendError
	// The machine's own metadata address, asked when nothing else gives
	// credentials: there is none outside AWS, and no AWS that is down.
	for at, call := err, (*smithy.OperationError)(nil); errors.As(at, &call); at = call.Err {
		if call.ServiceID == "ec2imds" {
			return false
		}
	}
	switch {
	case errors.Is(err, ErrNoAnswer), errors.As(err, &unsent):
		return true
	case errors.As(err, &answer) && answer.HTTPStatusCode() >= http.StatusInternalServerError:
		return true
	}
	return retry.IsErrorThrottles(retry.DefaultThrottles).IsErrorThrottle(err) == aws.TrueTernary
}

// signInNeeded is what the failure of a profile's program becomes.
func signInNeeded(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		err = errProcessTimeout
	}
	if err = asNeeded(err); !errors.Is(err, ErrSignInNeeded) {
		err = asNeeded(errProcess)
	}
	return err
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
