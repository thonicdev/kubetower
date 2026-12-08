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
func WithoutUserinfo(s string) string {
	if !strings.Contains(s, "@") || !strings.Contains(s, "://") {
		return s
	}
	var out strings.Builder
	for {
		at := strings.Index(s, "://")
		if at < 0 {
			out.WriteString(s)
			return out.String()
		}
		out.WriteString(s[:at+3])
		s = s[at+3:]
		end := strings.IndexAny(s, "/?#\t\n\r \"'<>")
		if end < 0 {
			end = len(s)
		}
		authority := s[:end]
		if host := strings.LastIndex(authority, "@"); host >= 0 {
			s = s[host+1:]
			continue
		}
		// A `/`, `?` or `#` written raw in a password ends what reads as the
		// host early (`user:pa/ss@host`): the password runs to the next `@`.
		if end == len(s) || !strings.ContainsRune("/?#", rune(s[end])) {
			continue
		}
		kind := portOrPassword(authority)
		if kind == noColon {
			continue
		}
		past := userinfoEnd(s[end:min(len(s), end+maxUserinfo)])
		if past < 0 {
			continue
		}
		if kind == digits && !passwordAt(authority, s[end:], past) {
			continue
		}
		s = s[end+past+1:]
	}
}

// maxUserinfo bounds how far past what reads as the host an `@` ending a
// password is looked for, so text holding many addresses is read in one pass.
const maxUserinfo = 1024

// userinfoEnd is the index of the first `@` in s before a character that
// ends an address, or -1.
func userinfoEnd(s string) int {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '@':
			return i
		case '\t', '\n', '\r', ' ', '"', '\'', '<', '>':
			return -1
		}
	}
	return -1
}

// passwordAt is whether the `@` at index at of rest, which starts with the
// `/`, `?` or `#` that ended `name:1234`, ends a password of digits rather
// than sitting in the path of a host and its port. It does when more of an
// address follows the host after it (`/`, `?`, `#` or a port): `@` then a
// last path segment (`/org/r@1.git`, `/u@p`) is a path. An `@` right after
// the delimiter (`/@scope/pkg`) is a path after a host name - one with a dot,
// or `localhost` - and a password after any other name (`user:1234/@host/`).
func passwordAt(authority, rest string, at int) bool {
	name := authority[:strings.Index(authority, ":")]
	if at == 1 && (strings.Contains(name, ".") || name == "localhost") {
		return false
	}
	after := rest[at+1:]
	i := strings.IndexAny(after, "/?#:\t\n\r \"'<>")
	return i > 0 && strings.ContainsRune("/?#:", rune(after[i]))
}

// What follows the first colon of an address's text up to its first `/`, `?`
// or `#`, as portOrPassword reads it.
const (
	// noColon is no colon, or an IPv6 host in brackets.
	noColon = iota
	// password is a colon not followed by digits only: `user:` and the start
	// of a password.
	password
	// digits is a colon followed by digits only: a port after a host, or a
	// password of digits after a user (`first.last:1234`). WithoutUserinfo
	// tells them apart by what follows the next `@` (passwordAt).
	digits
)

func portOrPassword(authority string) int {
	colon := strings.Index(authority, ":")
	if colon < 0 || strings.HasPrefix(authority, "[") {
		return noColon
	}
	if port := authority[colon+1:]; port == "" || strings.Trim(port, "0123456789") != "" {
		return password
	}
	return digits
}
