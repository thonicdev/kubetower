package custom

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// selectorDuration is a duration as PromQL writes one inside brackets: units
// from milliseconds to years, compounded (1h30m), or a bare count of seconds.
var (
	selectorDuration = regexp.MustCompile(`^(?:[0-9]+(?:ms|[smhdwy]))+$`)
	selectorPart     = regexp.MustCompile(`([0-9]+)(ms|[smhdwy])`)
	selectorSeconds  = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)?$`)
)

var selectorUnits = map[string]time.Duration{
	"ms": time.Millisecond, "s": time.Second, "m": time.Minute, "h": time.Hour,
	"d": 24 * time.Hour, "w": 7 * 24 * time.Hour, "y": 365 * 24 * time.Hour,
}

// checkSelectors holds every range selector and subquery inside a PromQL
// expression (`rate(x[5m])`, `max_over_time(x[1d:5m])`) to MaxRange, the
// cap on a source's own range. It holds the length of each window alone: an
// `offset` or an `@` may still place one in the past, nested subqueries add up,
// and a subquery's step is left to Prometheus's own limit on samples. A bracket
// whose duration this build cannot read, such as Prometheus 3's `[5m*2]`, is
// refused rather than let through. It returns what is wrong, empty when nothing
// is.
func checkSelectors(query string) []string {
	var problems []string
	for i := 0; i < len(query); i++ {
		switch c := query[i]; c {
		case '"', '\'', '`':
			// A string, where a bracket is a regular expression's.
			for i++; i < len(query) && query[i] != c; i++ {
				if query[i] == '\\' && c != '`' {
					i++
				}
			}
		case '#':
			for i < len(query) && query[i] != '\n' {
				i++
			}
		case '[':
			end := strings.IndexByte(query[i+1:], ']')
			if end < 0 {
				return append(problems, fmt.Sprintf("a %q is never closed", "["))
			}
			inner := query[i+1 : i+1+end]
			i += end + 1
			span, _, _ := strings.Cut(inner, ":")
			d, ok := selectorSpan(strings.TrimSpace(span))
			switch {
			case !ok:
				problems = append(problems, fmt.Sprintf("[%s] is not a duration this build reads (5m, 1h30m)", inner))
			case d > MaxRange:
				problems = append(problems, fmt.Sprintf("[%s] reads further back than the %s a query may read",
					inner, promDuration(MaxRange)))
			}
		}
	}
	return problems
}

// selectorSpan reads a bracket's range, at most math.MaxInt64 past an overflow.
func selectorSpan(text string) (time.Duration, bool) {
	if selectorSeconds.MatchString(text) {
		s, err := strconv.ParseFloat(text, 64)
		// >=: as a float64 the bound is 2^63, which a Duration cannot hold.
		if err != nil || s*float64(time.Second) >= math.MaxInt64 {
			return math.MaxInt64, true
		}
		return time.Duration(s * float64(time.Second)), true
	}
	if !selectorDuration.MatchString(text) {
		return 0, false
	}
	var total time.Duration
	for _, part := range selectorPart.FindAllStringSubmatch(text, -1) {
		unit := selectorUnits[part[2]]
		n, err := strconv.ParseInt(part[1], 10, 64)
		if err != nil || n > int64(math.MaxInt64/unit) || time.Duration(n)*unit > math.MaxInt64-total {
			return math.MaxInt64, true
		}
		total += time.Duration(n) * unit
	}
	return total, true
}
