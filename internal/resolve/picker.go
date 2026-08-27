package resolve

import (
	"fmt"
	"sort"

	"artifactrepo/internal/semver"
)

// VersionDemand records one dependant's version constraint on a dependency.
type VersionDemand struct {
	Dependent  string // name@version of the requiring artifact
	Constraint string // raw range string
}

// Picker solves version conflicts: given a set of demands (constraints) on a
// single dependency name plus the available versions, it returns the highest
// version satisfying every constraint, or a ConflictError describing the
// smallest conflicting subset.
//
// Picker is stateless on purpose: Solve recomputes the answer from the
// available versions supplied to each call so that artifacts registered after
// a previous plan (e.g. a freshly published lib@1.9.0) are picked up by the
// next plan instead of returning a stale, previously cached version.
type Picker struct{}

// NewPicker builds a Picker.
func NewPicker() *Picker { return &Picker{} }

// Solve returns the highest available version satisfying all demands. If no
// single version satisfies all constraints at once, it returns a ConflictError
// naming the demanding artifacts whose constraints are jointly unsatisfiable.
func (p *Picker) Solve(name string, demands []VersionDemand, available []string) (string, error) {
	if len(demands) == 0 {
		return "", fmt.Errorf("no version demands for %s", name)
	}
	sorted := make([]string, len(available))
	copy(sorted, available)
	// Prefer highest versions first for a canonical result.
	sort.SliceStable(sorted, func(i, j int) bool { return compareSemver(sorted[i], sorted[j]) > 0 })

	var constraints []semver.Constraints
	for _, d := range demands {
		c, err := semver.ParseRange(d.Constraint)
		if err != nil {
			return "", fmt.Errorf("invalid constraint %q from %s", d.Constraint, d.Dependent)
		}
		constraints = append(constraints, c)
	}

	for _, cand := range sorted {
		v, err := semver.Parse(cand)
		if err != nil {
			continue
		}
		okAll := true
		for _, c := range constraints {
			if !c.Matches(v) {
				okAll = false
				break
			}
		}
		if okAll {
			return cand, nil
		}
	}

	// No single version works; report the first pair of constraints that
	// cannot be jointly satisfied by any available version.
	for i := 0; i < len(demands); i++ {
		for j := i + 1; j < len(demands); j++ {
			if !jointlySatisfiable(demands[i].Constraint, demands[j].Constraint, available) {
				return "", &ConflictError{
					Name: name,
					A:    fmt.Sprintf("%s %s", demands[i].Dependent, demands[i].Constraint),
					B:    fmt.Sprintf("%s %s", demands[j].Dependent, demands[j].Constraint),
				}
			}
		}
	}
	return "", &ConflictError{Name: name, A: "no available version", B: "satisfies all constraints"}
}

// jointlySatisfiable reports whether any available version satisfies both
// constraints simultaneously.
func jointlySatisfiable(a, b string, available []string) bool {
	ca, errA := semver.ParseRange(a)
	cb, errB := semver.ParseRange(b)
	if errA != nil || errB != nil {
		return false
	}
	for _, cand := range available {
		v, err := semver.Parse(cand)
		if err != nil {
			continue
		}
		if ca.Matches(v) && cb.Matches(v) {
			return true
		}
	}
	return false
}

// compareSemver compares two version strings with a lexicographic fallback.
func compareSemver(a, b string) int {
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
