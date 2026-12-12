package custom

import (
	"strconv"
	"strings"
)

// semver is a version as Semantic Versioning 2.0.0 writes it, without build
// metadata: a version names a directory, and two versions differing only by
// their build would be one version in two directories.
type semver struct {
	core [3]uint64
	pre  []string
}

func parseSemver(text string) (semver, bool) {
	if !versionPattern.MatchString(text) {
		return semver{}, false
	}
	var v semver
	core, pre, hasPre := strings.Cut(text, "-")
	for i, part := range strings.Split(core, ".") {
		n, err := strconv.ParseUint(part, 10, 64)
		if err != nil {
			return semver{}, false
		}
		v.core[i] = n
	}
	if hasPre {
		v.pre = strings.Split(pre, ".")
		for _, id := range v.pre {
			// A numeric identifier has no leading zero (2.0.0 §9).
			if numeric(id) && len(id) > 1 && id[0] == '0' {
				return semver{}, false
			}
		}
	}
	return v, true
}

func numeric(id string) bool {
	if id == "" {
		return false
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// compareSemver orders two valid versions (2.0.0 §11): -1, 0 or 1.
func compareSemver(a, b semver) int {
	for i := range a.core {
		if c := cmpUint(a.core[i], b.core[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(a.pre) == 0 && len(b.pre) == 0:
		return 0
	case len(a.pre) == 0:
		return 1
	case len(b.pre) == 0:
		return -1
	}
	for i := 0; i < len(a.pre) && i < len(b.pre); i++ {
		x, y := a.pre[i], b.pre[i]
		nx, ny := numeric(x), numeric(y)
		switch {
		case nx && ny:
			// Same length first: no leading zeros, so longer is larger and
			// no number overflows.
			if c := cmpInt(len(x), len(y)); c != 0 {
				return c
			}
			if c := strings.Compare(x, y); c != 0 {
				return c
			}
		case nx:
			return -1
		case ny:
			return 1
		default:
			if c := strings.Compare(x, y); c != 0 {
				return c
			}
		}
	}
	return cmpInt(len(a.pre), len(b.pre))
}

func cmpUint(a, b uint64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func cmpInt(a, b int) int { return cmpUint(uint64(a), uint64(b)) }

// Newer says whether version a is greater than version b; false when either
// is not a semantic version.
func Newer(a, b string) bool {
	x, ok := parseSemver(a)
	if !ok {
		return false
	}
	y, ok := parseSemver(b)
	if !ok {
		return false
	}
	return compareSemver(x, y) > 0
}
