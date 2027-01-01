package ekstoken

import "context"

// New is a cluster alone with its profile.
func New(ctx context.Context, spec Spec) (*Provider, error) { return new(Shared).New(ctx, spec) }
