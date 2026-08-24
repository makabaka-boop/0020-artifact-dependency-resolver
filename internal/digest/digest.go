// Package digest provides sha256 computation and validation helpers.
package digest

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// Valid reports whether s is a 64-char hex string.
func Valid(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		switch {
		case c >= '0' && c <= '9':
		case c >= 'a' && c <= 'f':
		case c >= 'A' && c <= 'F':
		default:
			return false
		}
	}
	return true
}

// Equal compares two hex digests case-insensitively.
func Equal(a, b string) bool {
	return strings.EqualFold(a, b)
}

// Hex sums the bytes and returns the lowercase hex digest.
func Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
