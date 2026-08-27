package artifact

import "artifactrepo/internal/semver"

// compareStrings compares two semver strings, returning -1/0/1 when both parse
// or falling back to lexicographic comparison when either is invalid.
func compareStrings(a, b string) int {
	if c, err := semver.CompareStrings(a, b); err == nil {
		return c
	}
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}
