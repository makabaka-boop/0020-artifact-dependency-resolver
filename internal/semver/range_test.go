package semver

import "testing"

func TestParseConstraintExact(t *testing.T) {
	c, err := ParseConstraint("1.2.3")
	if err != nil {
		t.Fatalf("ParseConstraint: %v", err)
	}
	v, _ := Parse("1.2.3")
	if !c.Matches(v) {
		t.Fatalf("exact constraint should match 1.2.3")
	}
	other, _ := Parse("1.2.4")
	if c.Matches(other) {
		t.Fatalf("exact constraint should not match 1.2.4")
	}
}

func TestParseConstraintCaret(t *testing.T) {
	c, err := ParseConstraint("^1.2.3")
	if err != nil {
		t.Fatalf("ParseConstraint: %v", err)
	}
	for _, s := range []string{"1.2.3", "1.2.9", "1.9.0", "1.99.99"} {
		v, _ := Parse(s)
		if !c.Matches(v) {
			t.Errorf("caret ^1.2.3 should match %s", s)
		}
	}
	for _, s := range []string{"2.0.0", "1.2.2", "0.9.0"} {
		v, _ := Parse(s)
		if c.Matches(v) {
			t.Errorf("caret ^1.2.3 should not match %s", s)
		}
	}
}

func TestParseConstraintTilde(t *testing.T) {
	c, err := ParseConstraint("~1.2.3")
	if err != nil {
		t.Fatalf("ParseConstraint: %v", err)
	}
	for _, s := range []string{"1.2.3", "1.2.9"} {
		v, _ := Parse(s)
		if !c.Matches(v) {
			t.Errorf("tilde ~1.2.3 should match %s", s)
		}
	}
	for _, s := range []string{"1.3.0", "2.0.0", "1.2.2"} {
		v, _ := Parse(s)
		if c.Matches(v) {
			t.Errorf("tilde ~1.2.3 should not match %s", s)
		}
	}
}

func TestParseConstraintCompound(t *testing.T) {
	c, err := ParseConstraint(">=1.0.0")
	if err != nil {
		t.Fatalf("ParseConstraint: %v", err)
	}
	vLo, _ := Parse("1.0.0")
	vHi, _ := Parse("2.0.0")
	vBad, _ := Parse("0.9.0")
	if !c.Matches(vLo) || !c.Matches(vHi) {
		t.Errorf(">=1.0.0 should include 1.0.0 and 2.0.0")
	}
	if c.Matches(vBad) {
		t.Errorf(">=1.0.0 should exclude 0.9.0")
	}
}

func TestParseRange(t *testing.T) {
	r, err := ParseRange(">=1.0.0 <2.0.0")
	if err != nil {
		t.Fatalf("ParseRange: %v", err)
	}
	v, _ := Parse("1.5.0")
	if !r.Matches(v) {
		t.Errorf("1.5.0 should satisfy >=1.0.0 <2.0.0")
	}
	v2, _ := Parse("2.0.0")
	if r.Matches(v2) {
		t.Errorf("2.0.0 should not satisfy >=1.0.0 <2.0.0")
	}
}

func TestParseConstraintWildcard(t *testing.T) {
	c, err := ParseConstraint("1.x")
	if err != nil {
		t.Fatalf("ParseConstraint: %v", err)
	}
	v, _ := Parse("1.9.9")
	if !c.Matches(v) {
		t.Errorf("1.x should match 1.9.9")
	}
	v2, _ := Parse("2.0.0")
	if c.Matches(v2) {
		t.Errorf("1.x should not match 2.0.0")
	}
}

func TestMaxSatisfying(t *testing.T) {
	candidates := []string{"1.0.0", "1.2.0", "1.2.3", "2.0.0", "1.2.9"}
	best, ok := MaxSatisfying("^1.2.0", candidates)
	if !ok || best != "1.2.9" {
		t.Fatalf("MaxSatisfying = %q, %v; want 1.2.9, true", best, ok)
	}
	best, ok = MaxSatisfying(">=3.0.0", candidates)
	if ok {
		t.Fatalf("MaxSatisfying should report no match for >=3.0.0, got %q", best)
	}
}

func TestParseConstraintErrors(t *testing.T) {
	for _, s := range []string{"", "^^1.0.0", ">=abc", "1.0.0 || 2.0.0"} {
		if _, err := ParseConstraint(s); err == nil && s != "1.0.0 || 2.0.0" {
			t.Errorf("ParseConstraint(%q) expected error", s)
		}
	}
	if _, err := ParseRange("1.0.0 || 2.0.0"); err == nil {
		t.Errorf("ParseRange should reject disjunctive ranges")
	}
}
