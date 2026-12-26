package ekstoken

import (
	"context"
	"errors"

	"github.com/aws/aws-sdk-go-v2/service/sso"
	"github.com/aws/smithy-go/middleware"
)

var errNoRoleCredentials = errors.New("the AWS SSO portal answered without credentials")

// refuseEmptyRoleCredentials makes a portal's answer that holds no credentials
// an error like the others.
func refuseEmptyRoleCredentials(stack *middleware.Stack) error {
	return stack.Initialize.Add(middleware.InitializeMiddlewareFunc("refuseEmptyRoleCredentials",
		func(ctx context.Context, in middleware.InitializeInput, next middleware.InitializeHandler) (
			middleware.InitializeOutput, middleware.Metadata, error,
		) {
			out, metadata, err := next.HandleInitialize(ctx, in)
			if answer, ok := out.Result.(*sso.GetRoleCredentialsOutput); err == nil && ok &&
				(answer == nil || answer.RoleCredentials == nil) {
				err = errNoRoleCredentials
			}
			return out, metadata, err
		}), middleware.Before)
}
