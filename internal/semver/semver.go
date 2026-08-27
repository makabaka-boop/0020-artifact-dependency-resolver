// Package semver implements semantic version 2.0.0 parsing and comparison.
package semver

import (
	"fmt"
	"strconv"
	"strings"
)

// Version represents a parsed SemVer 2.0.0 version.
type Version struct {
	Major, Minor, Patch int
	PreRelease          []string
	Build               []string
}

// Parse parses a semver string and returns a Version.
func Parse(s string) (Version, error) {
	var v Version
	rest := s

	// Build metadata (lowest precedence, may contain alphanumerics and hyphens).
	if i := strings.IndexByte(rest, '+'); i >= 0 {
		build := rest[i+1:]
		rest = rest[:i]
		if strings.TrimSpace(build) == "" || strings.Contains(build, "  ") {
			return v, fmt.Errorf("invalid build metadata")
		}
		v.Build = strings.Split(build, ".")
		for _, id := range v.Build {
			if !isIdent(id) {
				return v, fmt.Errorf("invalid build identifier %q", id)
			}
		}
	}

	// Pre-release (precedence below release; separate from build).
	if i := strings.IndexByte(rest, '-'); i >= 0 {
		pre := rest[i+1:]
		rest = rest[:i]
		if strings.TrimSpace(pre) == "" {
			return v, fmt.Errorf("empty prerelease")
		}
		v.PreRelease = strings.Split(pre, ".")
		for _, id := range v.PreRelease {
			if !isIdent(id) {
				return v, fmt.Errorf("invalid prerelease identifier %q", id)
			}
			if isNumericWithLeadingZero(id) {
				return v, fmt.Errorf("prerelease numeric identifier %q has leading zero", id)
			}
		}
	}

	parts := strings.Split(rest, ".")
	if len(parts) != 3 {
		return v, fmt.Errorf("expected major.minor.patch, got %q", s)
	}
	var err error
	if v.Major, err = parseNum(parts[0]); err != nil {
		return v, fmt.Errorf("major: %w", err)
	}
	if v.Minor, err = parseNum(parts[1]); err != nil {
		return v, fmt.Errorf("minor: %w", err)
	}
	if v.Patch, err = parseNum(parts[2]); err != nil {
		return v, fmt.Errorf("patch: %w", err)
	}
	return v, nil
}

func parseNum(s string) (int, error) {
	if s == "" || (len(s) > 1 && s[0] == '0') {
		return 0, fmt.Errorf("invalid numeric identifier %q", s)
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, fmt.Errorf("invalid numeric identifier %q", s)
		}
	}
	return strconv.Atoi(s)
}

func isIdent(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		switch {
		case c >= '0' && c <= '9':
		case c >= 'a' && c <= 'z':
		case c >= 'A' && c <= 'Z':
		case c == '-':
		default:
			return false
		}
	}
	return true
}

// isNumericWithLeadingZero reports whether s is all digits and starts with '0'
// but has length > 1 (an invalid numeric identifier).
func isNumericWithLeadingZero(s string) bool {
	if len(s) <= 1 || s[0] != '0' {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// Compare returns -1, 0, or 1 if a is less than, equal to, or greater than b.
// Build metadata is ignored for precedence (per SemVer 2.0.0 spec item 10).
func Compare(a, b Version) int {
	if a.Major != b.Major {
		return cmpInt(a.Major, b.Major)
	}
	if a.Minor != b.Minor {
		return cmpInt(a.Minor, b.Minor)
	}
	if a.Patch != b.Patch {
		return cmpInt(a.Patch, b.Patch)
	}
	// A release (no prerelease) has higher precedence than a prerelease.
	if len(a.PreRelease) == 0 && len(b.PreRelease) == 0 {
		return 0
	}
	if len(a.PreRelease) == 0 {
		return 1
	}
	if len(b.PreRelease) == 0 {
		return -1
	}
	n := len(a.PreRelease)
	if len(b.PreRelease) < n {
		n = len(b.PreRelease)
	}
	for i := 0; i < n; i++ {
		if a.PreRelease[i] == b.PreRelease[i] {
			continue
		}
		ai, aNum := asNum(a.PreRelease[i])
		bi, bNum := asNum(b.PreRelease[i])
		switch {
		case aNum && bNum:
			if ai != bi {
				return cmpInt(ai, bi)
			}
		case aNum:
			return -1 // numeric < alphanumeric
		case bNum:
			return 1
		default:
			if ai := strings.Compare(a.PreRelease[i], b.PreRelease[i]); ai != 0 {
				return sign(ai)
			}
		}
	}
	// All compared identifiers equal; shorter prerelease has lower precedence.
	return sign(len(a.PreRelease) - len(b.PreRelease))
}

func asNum(s string) (int, bool) {
	if s == "" || (len(s) > 1 && s[0] == '0') {
		return 0, false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

func cmpInt(a, b int) int { return sign(a - b) }

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	default:
		return 0
	}
}

// IsValid reports whether s is a valid semver string.
func IsValid(s string) bool {
	_, err := Parse(s)
	return err == nil
}

// CompareStrings parses and compares two semver strings.
// It returns -1, 0, or 1 plus an error if either string is invalid.
func CompareStrings(a, b string) (int, error) {
	av, err := Parse(a)
	if err != nil {
		return 0, err
	}
	bv, err := Parse(b)
	if err != nil {
		return 0, err
	}
	return Compare(av, bv), nil
}

// String renders the version back to canonical "major.minor.patch" form,
// including prerelease and build metadata when present.
func (v Version) String() string {
	s := fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
	if len(v.PreRelease) > 0 {
		s += "-" + strings.Join(v.PreRelease, ".")
	}
	if len(v.Build) > 0 {
		s += "+" + strings.Join(v.Build, ".")
	}
	return s
}
