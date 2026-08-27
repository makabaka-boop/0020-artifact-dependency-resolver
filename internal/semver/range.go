// Package semver provides semantic version 2.0.0 parsing, comparison and
// version-range constraint matching used for dependency declaration.
package semver

import (
	"fmt"
	"strings"
)

// Constraint is a single parsed version constraint that can match versions.
// It is the normalized form produced by ParseConstraint.
type Constraint struct {
	raw string
	// min / max delimit the accepted version range. A nil bound means
	// unbounded on that side. includeMin/includeMax record whether the
	// boundary value itself is accepted (inclusive vs exclusive).
	min         *Version
	max         *Version
	includeMin  bool
	includeMax  bool
	exact       *Version
	patchLevel  *Version // ^x.y.z: >= x.y.z, < x+1.0.0
	minorLevel  *Version // ~x.y.z: >= x.y.z, < x.y+1.0
	prefixLevel *Version // wildcard x.y.*: >= x.y.0, < x.y+1.0
	any         bool
}

// Matches reports whether version v satisfies this constraint.
func (c *Constraint) Matches(v Version) bool {
	if c.any {
		return true
	}
	if c.exact != nil {
		return Compare(v, *c.exact) == 0
	}
	if c.patchLevel != nil {
		if Compare(v, *c.patchLevel) < 0 {
			return false
		}
		upper := Version{Major: c.patchLevel.Major + 1, Minor: 0, Patch: 0}
		return Compare(v, upper) < 0
	}
	if c.minorLevel != nil {
		if Compare(v, *c.minorLevel) < 0 {
			return false
		}
		upper := Version{Major: c.minorLevel.Major, Minor: c.minorLevel.Minor + 1, Patch: 0}
		return Compare(v, upper) < 0
	}
	if c.prefixLevel != nil {
		if Compare(v, *c.prefixLevel) < 0 {
			return false
		}
		upper := Version{Major: c.prefixLevel.Major, Minor: c.prefixLevel.Minor + 1, Patch: 0}
		return Compare(v, upper) < 0
	}
	if c.min != nil {
		cmp := Compare(v, *c.min)
		if cmp < 0 || (cmp == 0 && !c.includeMin) {
			return false
		}
	}
	if c.max != nil {
		cmp := Compare(v, *c.max)
		if cmp > 0 || (cmp == 0 && !c.includeMax) {
			return false
		}
	}
	return true
}

// String renders a human-readable description of the constraint.
func (c *Constraint) String() string { return c.raw }

// Constraints is a list of range constraints. All of them must match for a
// version to satisfy the overall requirement (implicit AND semantics).
type Constraints []*Constraint

// Matches reports whether v satisfies every constraint in the list.
func (c Constraints) Matches(v Version) bool {
	for _, cc := range c {
		if !cc.Matches(v) {
			return false
		}
	}
	return true
}

// ParseConstraint parses a single Node-style version range string such as
// "1.2.3", "^1.2.3", "~1.2.3", ">=1.0.0 <2.0.0", "1.x", "*".
// Compound ranges separated by spaces are split before this call; use
// ParseRange for full "a b c" input.
func ParseConstraint(raw string) (*Constraint, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, fmt.Errorf("empty version constraint")
	}
	c := &Constraint{raw: raw}

	if s == "*" || s == "x" || s == "X" {
		c.any = true
		return c, nil
	}

	// Wildcard forms: "1", "1.2", "1.x", "1.2.x", "1.*".
	if strings.ContainsAny(s, "xX*") {
		base := strings.NewReplacer("x", "", "X", "", "*", "", ".", " ").Replace(s)
		base = strings.TrimRight(strings.TrimSpace(base), ".")
		parts := strings.Split(base, ".")
		if len(parts) == 0 || parts[0] == "" {
			return nil, fmt.Errorf("invalid wildcard constraint %q", s)
		}
		maj, err := parseNum(parts[0])
		if err != nil {
			return nil, fmt.Errorf("invalid wildcard constraint %q", s)
		}
		minr := 0
		if len(parts) > 1 {
			if minr, err = parseNum(parts[1]); err != nil {
				return nil, fmt.Errorf("invalid wildcard constraint %q", s)
			}
		}
		v := Version{Major: maj, Minor: minr, Patch: 0}
		if len(parts) <= 1 {
			c.patchLevel = &v
		} else {
			c.prefixLevel = &v
		}
		return c, nil
	}

	switch s[0] {
	case '>', '<', '=':
		cmp := s[0]
		rest := s[1:]
		inclusive := false
		if len(rest) > 0 && rest[0] == '=' {
			cmp = s[0]
			inclusive = true
			rest = rest[1:]
		}
		v, err := Parse(rest)
		if err != nil {
			return nil, fmt.Errorf("invalid range bound %q: %w", rest, err)
		}
		switch cmp {
		case '>':
			c.min = &v
			c.includeMin = inclusive
		case '=':
			c.exact = &v
		default: // '<'
			c.max = &v
			c.includeMax = inclusive
		}
		return c, nil

	case '^':
		v, err := Parse(s[1:])
		if err != nil {
			return nil, fmt.Errorf("invalid caret range %q: %w", s[1:], err)
		}
		c.patchLevel = &v
		return c, nil

	case '~':
		v, err := Parse(s[1:])
		if err != nil {
			return nil, fmt.Errorf("invalid tilde range %q: %w", s[1:], err)
		}
		c.minorLevel = &v
		return c, nil
	}

	// Bare version (exact) or bare prefix "1.2".
	if strings.Count(s, ".") == 2 {
		v, err := Parse(s)
		if err != nil {
			return nil, err
		}
		c.exact = &v
		return c, nil
	}
	// Bare prefix "1" or "1.2" behaves as a wildcard.
	parts := strings.Split(s, ".")
	maj, err := parseNum(parts[0])
	if err != nil {
		return nil, err
	}
	minr := 0
	if len(parts) > 1 {
		if minr, err = parseNum(parts[1]); err != nil {
			return nil, err
		}
	}
	v := Version{Major: maj, Minor: minr, Patch: 0}
	if len(parts) <= 1 {
		c.patchLevel = &v
	} else {
		c.prefixLevel = &v
	}
	return c, nil
}

// ParseRange parses a whitespace-separated list of constraints. Every
// constraint must match for the range to be satisfied.
func ParseRange(raw string) (Constraints, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, fmt.Errorf("empty version range")
	}
	fields := strings.Fields(raw)
	out := make(Constraints, 0, len(fields))
	for _, f := range fields {
		if f == "||" {
			return nil, fmt.Errorf("disjunctive ranges (||) are not supported")
		}
		c, err := ParseConstraint(f)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// MaxSatisfying returns the highest version from candidates that satisfies the
// range, or ok=false if none match. Candidates may be unsorted.
func MaxSatisfying(rangeStr string, candidates []string) (string, bool) {
	c, err := ParseRange(rangeStr)
	if err != nil {
		return "", false
	}
	var best string
	var bestV Version
	found := false
	for _, cand := range candidates {
		v, err := Parse(cand)
		if err != nil {
			continue
		}
		if !c.Matches(v) {
			continue
		}
		if !found || Compare(v, bestV) > 0 {
			best = cand
			bestV = v
			found = true
		}
	}
	return best, found
}
