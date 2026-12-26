package ekstoken

import (
	"context"
	"errors"
	"os/exec"

	"github.com/aws/aws-sdk-go-v2/credentials/processcreds"
)

var (
	errProcess        = errors.New("the profile's credential_process gave no usable credentials")
	errProcessFailed  = errors.New("the profile's credential_process failed")
	errProcessTimeout = errors.New("the profile's credential_process did not answer in time")
)

// profileError is err, or one short sentence of this package's own when it
// comes from a profile's `credential_process`.
func profileError(err error) error {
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
	case errors.Is(err, context.DeadlineExceeded):
		return errProcessTimeout
	case errors.As(err, &exit):
		return errProcessFailed
	}
	return errProcess
}
