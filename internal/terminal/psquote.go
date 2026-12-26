package terminal

import "strings"

// psQuote renders a Go string as a PowerShell single-quoted literal. Single
// quotes because PowerShell expands `$` and backticks inside double quotes, and
// `$` is legal in a temp path.
func psQuote(s string) string { return "'" + psEscapeSingle(s) + "'" }

// psEscapeSingle doubles single quotes, PowerShell's escape inside a
// single-quoted literal; there is no backslash escaping.
//
// Every quote PowerShell ends a literal on: its tokenizer treats U+2018,
// U+2019, U+201A and U+201B as single quotes too (IsSingleQuote), so a
// typographic apostrophe pasted into a name would otherwise end the literal.
// Each is doubled as itself, so the name reads back exactly.
func psEscapeSingle(s string) string { return psQuoteDoubler.Replace(s) }

var psQuoteDoubler = strings.NewReplacer(
	"'", "''",
	"\u2018", "\u2018\u2018",
	"\u2019", "\u2019\u2019",
	"\u201a", "\u201a\u201a",
	"\u201b", "\u201b\u201b",
)
