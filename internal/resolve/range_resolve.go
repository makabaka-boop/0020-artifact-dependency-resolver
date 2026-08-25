package resolve

import (
	"context"
	"fmt"

	"artifactrepo/internal/semver"
	"artifactrepo/internal/store"
)

// resolveDependency resolves a dependency name + version constraint to the
// concrete artifact that satisfies it. An exact semver version is returned
// directly; a version range selects the highest available version satisfying
// the constraint.
func (r *Resolver) resolveDependency(ctx context.Context, name, constraint string) (*store.Artifact, error) {
	// Fast path: exact version.
	if semver.IsValid(constraint) {
		a, err := r.store.GetDependency(ctx, name, constraint)
		if err != nil {
			return nil, fmt.Errorf("dependency %s@%s not found", name, constraint)
		}
		return a, nil
	}

	// Range path: find the highest satisfying version.
	if _, err := semver.ParseRange(constraint); err != nil {
		return nil, fmt.Errorf("dependency %s has invalid version range %q", name, constraint)
	}
	candidates, err := r.loadCandidateVersions(ctx, name)
	if err != nil {
		return nil, err
	}
	best, ok := semver.MaxSatisfying(constraint, candidates)
	if !ok {
		return nil, fmt.Errorf("dependency %s: no version satisfies %q", name, constraint)
	}
	a, err := r.store.GetDependency(ctx, name, best)
	if err != nil {
		return nil, fmt.Errorf("dependency %s@%s not found", name, best)
	}
	return a, nil
}

// loadCandidateVersions returns the list of available versions for a name in a
// fresh slice. It intentionally does not reuse a caller-provided buffer: the
// plan resolver caches one candidate set per name in a map, and reusing a
// shared backing array would let a later name overwrite an earlier name's
// cached candidates (slice aliasing), producing false version conflicts.
func (r *Resolver) loadCandidateVersions(ctx context.Context, name string) ([]string, error) {
	items, err := r.store.ListVersions(ctx, name)
	if err != nil {
		return nil, err
	}
	candidates := make([]string, 0, len(items))
	for _, item := range items {
		candidates = append(candidates, item.Version)
	}
	return candidates, nil
}
