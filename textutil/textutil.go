// Package textutil holds the string trimming this console does on its way to a
// screen, a log line or a JSONL record.
//
// One implementation, so every caller agrees on the cases that matter: a
// `\r`-only line break is a break, a long admission-webhook denial is bounded
// before it reaches a table cell, and a bound counts runes rather than bytes.
// It is its own package because packages that must not import each other need
// it. Nothing here reaches a cluster and nothing here has state.
package textutil

import (
	"net/netip"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Ellipsis is what a truncation leaves behind. One rune, so a caller reasoning
// about width can count it as one.
const Ellipsis = "…"

// FirstLine reduces a multi-line message to its first line, trimmed.
//
// `\r` counts as a break: an error from a Windows-authored controller, or from
// a CRLF log stream, has its break there. Uncapped; see FirstLineN and Clip.
func FirstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\n\r"); i >= 0 {
		s = s[:i]
	}
	return s
}

// FirstLineN is FirstLine with a ceiling of max runes.
//
// The bound is in **runes, not bytes**: cutting bytes splits a CJK character
// or an emoji, which renders as a replacement glyph and would be written into
// the event archive as such. A max of zero or less means no ceiling.
func FirstLineN(s string, max int) string {
	return Clip(FirstLine(s), max)
}

// Clip shortens a string to max runes, marking that it did so.
//
// The ellipsis is *inside* the budget: Clip(s, 10) never returns more than ten
// runes, so a column sized to its bound never overflows by one character.
func Clip(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	if max == 1 {
		return Ellipsis
	}
	keep := max - 1
	for i := range s {
		if keep == 0 {
			return s[:i] + Ellipsis
		}
		keep--
	}
	return s
}

// Bytes is a size as a page prints it: binary units, one decimal above a
// kibibyte (`8.0 GiB`), and a plain byte count below one.
//
// The largest unit is TiB, so 1 PiB reads `1024.0 TiB`. A negative clamps to
// `0 B`: a size is never negative, but the value can be when a walk races a
// delete.
func Bytes(n int64) string { return bytes(n, false) }

// BytesCompact is Bytes without a trailing ".0" (`8 GiB`), for a figure a
// reader compares at a glance rather than adds up.
func BytesCompact(n int64) string { return bytes(n, true) }

// byteUnits is indexed by the exponent the loop in bytes stops at, so its
// length is the ceiling.
var byteUnits = [...]string{"KiB", "MiB", "GiB", "TiB"}

func bytes(n int64, compact bool) string {
	const unit = 1024
	if n < 0 {
		n = 0
	}
	if n < unit {
		return strconv.FormatInt(n, 10) + " B"
	}
	div, exp := int64(unit), 0
	for size := n / unit; size >= unit && exp < len(byteUnits)-1; size /= unit {
		div *= unit
		exp++
	}
	value := strconv.FormatFloat(float64(n)/float64(div), 'f', 1, 64)
	if compact {
		value = strings.TrimSuffix(value, ".0")
	}
	return value + " " + byteUnits[exp]
}

// WithoutUserinfo is s with the user and password of every address in it
// dropped: what stands between a scheme's `://` and the last `@` before the
// address's host ends. A repository URL can carry a token
// (`https://deploy:<token>@git.example/shop.git`), and whoever reads the
// address must not read the token. Text with no `://`, such as an scp-style
// `git@host:org/repo`, is left as it is.
//
// A `/`, `?` or `#` written raw in a password ends what reads as the host
// early (`user:pa/ss@host`), so after `name:` and such a character the
// password runs to the next `@` before the address ends. Digits after the
// colon are a port or a password of digits (`first.last:1234/x@host` and
// `gitea.example.com:3000/u@p/x` are the same text): they are read as a
// password, dropping the host rather than keeping a password, except after
// `localhost` or an IPv4 address, which no user is named.
//
// One pass: where the address ends and where the next `@` is are looked for
// once for the whole text, not once per address.
func WithoutUserinfo(s string) string {
	if !strings.Contains(s, "@") || !strings.Contains(s, "://") {
		return s
	}
	var out strings.Builder
	// Absolute indexes of the next `@` and the next end of an address, len(s)
	// for none; refreshed only once an address's delimiter is past them.
	nextAt, nextStop := -1, -1
	from := 0
	for {
		at := strings.Index(s[from:], "://")
		if at < 0 {
			out.WriteString(s[from:])
			return out.String()
		}
		out.WriteString(s[from : from+at+3])
		from += at + 3
		end := strings.IndexAny(s[from:], "/?#\t\n\r \"'<>")
		if end < 0 {
			end = len(s) - from
		}
		authority := s[from : from+end]
		if host := strings.LastIndex(authority, "@"); host >= 0 {
			from += host + 1
			continue
		}
		delim := from + end
		if delim == len(s) || !strings.ContainsRune("/?#", rune(s[delim])) || !passwordBefore(authority) {
			continue
		}
		if nextAt < delim {
			nextAt = indexFrom(s, delim, "@")
		}
		if nextStop < delim {
			nextStop = indexFrom(s, delim, "\t\n\r \"'<>")
		}
		if nextAt < len(s) && nextAt < nextStop {
			from = nextAt + 1
		}
	}
}

// indexFrom is the index in s of the first of chars at or after i, or len(s).
func indexFrom(s string, i int, chars string) int {
	if j := strings.IndexAny(s[i:], chars); j >= 0 {
		return i + j
	}
	return len(s)
}

// passwordBefore is whether authority, which ended at a raw `/`, `?` or `#`,
// starts a user and password rather than a host: a colon not in brackets,
// unless only digits follow it after `localhost` or an IPv4 address.
func passwordBefore(authority string) bool {
	colon := strings.Index(authority, ":")
	if colon < 0 || strings.HasPrefix(authority, "[") {
		return false
	}
	name, port := authority[:colon], authority[colon+1:]
	if port == "" || strings.Trim(port, "0123456789") != "" {
		return true
	}
	if name == "localhost" {
		return false
	}
	ip, err := netip.ParseAddr(name)
	return err != nil || !ip.Is4()
}
