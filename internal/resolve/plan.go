package resolve

import (
	"context"
	"fmt"
	"sort"

	"artifactrepo/internal/semver"
	"artifactrepo/internal/store"
)

// ResolvedComponent is one selected component in a resolution plan.
type ResolvedComponent struct {
	Name       string `json:"name"`
	Version    string `json:"version"`
	Constraint string `json:"constraint,omitempty"`
}

// PlanRequest is the body for a full dependency plan request.
type PlanRequest struct {
	Artifacts []Target `json:"artifacts"`
}

// PlanResponse is the consolidated resolution plan.
type PlanResponse struct {
	Resolution []ResolvedComponent `json:"resolution"`
}

// ResolvePlan walks the full transitive dependency graph from the requested
// targets, groups every demand by dependency name, and uses the Picker to
// select a single version for each name that satisfies all its constraints.
// The result is a deterministically sorted solution set, or a ConflictError
// when no single version can satisfy all demands for some name.
func (r *Resolver) ResolvePlan(ctx context.Context, targets []Target) ([]ResolvedComponent, error) {
	if len(targets) == 0 {
		return nil, fmt.Errorf("no artifacts requested")
	}

	demands := map[string][]VersionDemand{}
	seen := map[string]bool{}
	var collect func(name, version string) error
	collect = func(name, version string) error {
		key := name + "@" + version
		if seen[key] {
			return nil
		}
		seen[key] = true
		demands[name] = append(demands[name], VersionDemand{Dependent: key, Constraint: version})

		art, err := r.store.GetByNameVersion(ctx, name, version)
		if err != nil {
			return fmt.Errorf("dependency %s@%s not found", name, version)
		}
		deps, err := r.store.ListDependencies(ctx, art.ID)
		if err != nil {
			return err
		}
		for _, d := range deps {
			depArt, err := r.resolveDependency(ctx, d.DependencyName, d.DependencyVer)
			if err != nil {
				return err
			}
			demands[d.DependencyName] = append(demands[d.DependencyName], VersionDemand{
				Dependent:  key,
				Constraint: d.DependencyVer,
			})
			if err := collect(depArt.Name, depArt.Version); err != nil {
				return err
			}
		}
		return nil
	}

	for _, t := range targets {
		if t.Name == "" || t.Version == "" {
			return nil, fmt.Errorf("artifact name and version are required")
		}
		if err := collect(t.Name, t.Version); err != nil {
			return nil, err
		}
	}

	// Solve a single version per name.
	picker := NewPicker()
	solved := map[string]string{}
	names := make([]string, 0, len(demands))
	for n := range demands {
		names = append(names, n)
	}
	sort.Strings(names)

	// Load range candidates up front so the solving loop uses the same
	// normalized path for every ranged dependency. Each name gets its own
	// independent candidate slice (no shared backing array) so that one
	// name's candidates cannot overwrite another's cached in prefetched.
	prefetched := make(map[string][]string)
	for _, name := range names {
		if !hasRangeDemand(demands[name]) {
			continue
		}
		candidates, err := r.loadCandidateVersions(ctx, name)
		if err != nil {
			return nil, err
		}
		prefetched[name] = candidates
	}

	for _, name := range names {
		ds := demands[name]
		available, ok := prefetched[name]
		if !ok {
			var err error
			available, err = r.availableVersions(ctx, name)
			if err != nil {
				return nil, err
			}
		}
		version, err := picker.solveCandidateSet(name, ds, available)
		if err != nil {
			return nil, err
		}
		solved[name] = version
	}

	out := make([]ResolvedComponent, 0, len(solved))
	for _, name := range names {
		out = append(out, ResolvedComponent{Name: name, Version: solved[name]})
	}
	return out, nil
}

// hasRangeDemand reports whether at least one demand needs candidate
// selection rather than an exact artifact lookup.
func hasRangeDemand(demands []VersionDemand) bool {
	for _, demand := range demands {
		if !semver.IsValid(demand.Constraint) {
			return true
		}
	}
	return false
}

// availableVersions lists all versions registered for a name.
func (r *Resolver) availableVersions(ctx context.Context, name string) ([]string, error) {
	items, err := r.store.ListVersions(ctx, name)
	if err != nil {
		if err == store.ErrNotFound {
			return nil, nil
		}
		return nil, err
	}
	out := make([]string, 0, len(items))
	for _, a := range items {
		out = append(out, a.Version)
	}
	return out, nil
}
