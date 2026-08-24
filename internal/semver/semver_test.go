package semver

import "testing"

func TestParseAndCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0", "1.0.0", 0},
		{"1.0.1", "1.0.0", 1},
		{"1.0.0", "1.0.1", -1},
		{"2.0.0", "1.9.9", 1},
		{"1.2.0", "1.1.0", 1},
		{"1.0.0", "1.0.0-rc.1", 1},
		{"1.0.0-rc.1", "1.0.0", -1},
		{"1.0.0-rc.1", "1.0.0-rc.2", -1},
		{"1.0.0-rc.2", "1.0.0-rc.10", -1},
		{"1.0.0-rc.10", "1.0.0-rc.2", 1},
		{"1.0.0-alpha", "1.0.0-beta", -1},
		{"1.0.0-alpha.1", "1.0.0-alpha.2", -1},
		{"1.0.0-alpha.1", "1.0.0-alpha.beta", -1},
		{"1.0.0-alpha", "1.0.0-alpha.1", -1},
		// build metadata ignored for precedence
		{"1.0.0+build1", "1.0.0+build2", 0},
		{"1.0.0", "1.0.0-rc.1+build.5", 1},
		// unequal length numeric segments
		{"1.0.0", "1.0", 1}, // invalid but deterministic ordering not expected
	}
	for _, c := range cases {
		av, errA := Parse(c.a)
		bv, errB := Parse(c.b)
		if errA != nil || errB != nil {
			t.Logf("skip invalid: %q vs %q", c.a, c.b)
			continue
		}
		got := Compare(av, bv)
		if got != c.want {
			t.Errorf("Compare(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestIsValid(t *testing.T) {
	valid := []string{"0.0.0", "1.2.3", "10.20.30", "1.0.0-alpha", "1.0.0+build", "1.0.0-alpha.1+build.1"}
	invalid := []string{"", "1", "1.0", "1.0.0.0", "v1.0.0", "01.0.0", "1.0.0-", "1.0.0-01", "1.0.0+", "1.0.0- "}
	for _, s := range valid {
		if !IsValid(s) {
			t.Errorf("IsValid(%q) = false, want true", s)
		}
	}
	for _, s := range invalid {
		if IsValid(s) {
			t.Errorf("IsValid(%q) = true, want false", s)
		}
	}
}

func TestBuildMetadataIgnored(t *testing.T) {
	a, _ := Parse("1.2.3+exp.sha.5114f85")
	b, _ := Parse("1.2.3+other")
	if Compare(a, b) != 0 {
		t.Errorf("build metadata should not affect precedence")
	}
}
