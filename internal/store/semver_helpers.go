package store

import "artifactrepo/internal/semver"

// compareStrings compares two semver strings, returning -1/0/1 and nil when
// both parse, or an error when either is invalid.
func compareStrings(a, b string) (int, error) {
	return semver.CompareStrings(a, b)
}
