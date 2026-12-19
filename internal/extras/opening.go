package extras

import (
	"context"
	"regexp"
)

// openingKey carries a view's opening on a context (WithOpening).
type openingKey struct{}

// openingID is what an opening may be: a page's own short id.
var openingID = regexp.MustCompile(`^[a-z0-9]{1,32}$`)

// WithOpening is ctx carrying opening, the id a page gives one opening of a
// custom extra's view, so its audit record is kept once per opening
// (internal/extras/custom, Recent) and a view opened again is recorded
// again. Anything but a short lower-case id is no opening.
func WithOpening(ctx context.Context, opening string) context.Context {
	if !openingID.MatchString(opening) {
		return ctx
	}
	return context.WithValue(ctx, openingKey{}, opening)
}

// OpeningOf is the opening ctx carries, or "".
func OpeningOf(ctx context.Context) string {
	v, _ := ctx.Value(openingKey{}).(string)
	return v
}
