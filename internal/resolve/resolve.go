// Package resolve implements dependency resolution, topological sort,
// cycle detection and version-conflict detection.
package resolve

import (
	"context"
	"fmt"
	"sort"

	"artifactrepo/internal/semver"
	"artifactrepo/internal/store"
)

// Store is the subset of store.Store used during resolution.
type Store interface {
	GetByNameVersion(ctx context.Context, name, version string) (*store.Artifact, error)
	ListDependencies(ctx context.Context, artifactID int64) ([]store.Dependency, error)
	GetDependency(ctx context.Context, name, verConstraint string) (*store.Artifact, error)
	ListVersions(ctx context.Context, name string) ([]*store.Artifact, error)
}

// Target is a requested component name + version.
type Target struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// Request is the POST /resolve body.
type Request struct {
	Artifacts []Target `json:"artifacts"`
}

// Order is the POST /resolve success response.
type Order struct {
	Order []Target `json:"order"`
}

// Resolver resolves dependencies using the store as the source of truth.
type Resolver struct {
	store Store
}

type traversalStateContextKey struct{}

// New builds a Resolver.
func New(s Store) *Resolver { return &Resolver{store: s} }

// WithTraversalState associates reusable traversal state with a resolve call.
func WithTraversalState(ctx context.Context, state map[string]int) context.Context {
	return context.WithValue(ctx, traversalStateContextKey{}, state)
}

// Resolve validates targets, walks transitive dependencies, detects cycles
// and version conflicts, and returns a valid topological order.
func (r *Resolver) Resolve(ctx context.Context, targets []Target) ([]Target, error) {
	if len(targets) == 0 {
		return nil, fmt.Errorf("no artifacts requested")
	}
	// Detect duplicate name with conflicting versions in the request itself.
	selected := make(map[string]string, len(targets))
	for _, t := range targets {
		if t.Name == "" || t.Version == "" {
			return nil, fmt.Errorf("artifact name and version are required")
		}
		if v, ok := selected[t.Name]; ok && v != t.Version {
			return nil, &ConflictError{Name: t.Name, A: v, B: t.Version}
		}
		selected[t.Name] = t.Version
	}

	state, _ := ctx.Value(traversalStateContextKey{}).(map[string]int)
	if state == nil {
		state = make(map[string]int) // 0 unvisited, 1 visiting, 2 done
	}
	order := make([]Target, 0, len(targets))
	versionFor := make(map[string]string, len(targets))
	for _, t := range targets {
		versionFor[t.Name] = t.Version
	}

	var visit func(name, version string, stack []string) error
	visit = func(name, version string, stack []string) error {
		key := name + "@" + version
		switch state[key] {
		case 1:
			return &CycleError{Path: append(append([]string{}, stack...), name)}
		case 2:
			return nil
		}
		state[key] = 1
		next := append(stack, name)

		art, err := r.store.GetByNameVersion(ctx, name, version)
		if err != nil {
			state[key] = 0
			return fmt.Errorf("dependency %s@%s not found", name, version)
		}
		deps, err := r.store.ListDependencies(ctx, art.ID)
		if err != nil {
			state[key] = 0
			return err
		}
		for _, d := range deps {
			depArt, derr := r.resolveDependency(ctx, d.DependencyName, d.DependencyVer)
			if derr != nil {
				state[key] = 0
				return derr
			}
			// Version conflict: the same dependency name is pinned differently.
			if prev, ok := versionFor[d.DependencyName]; ok && prev != depArt.Version {
				state[key] = 0
				return &ConflictError{Name: d.DependencyName, A: prev, B: depArt.Version}
			}
			versionFor[d.DependencyName] = depArt.Version
			if err := visit(depArt.Name, depArt.Version, next); err != nil {
				state[key] = 0
				return err
			}
		}
		state[key] = 2
		order = append(order, Target{Name: name, Version: version})
		return nil
	}

	for _, t := range targets {
		if err := visit(t.Name, t.Version, nil); err != nil {
			return nil, err
		}
	}
	return order, nil
}

// CycleError carries the cyclic path.
type CycleError struct {
	Path []string
}

func (e *CycleError) Error() string { return fmt.Sprintf("dependency cycle detected: %v", e.Path) }

// ConflictError reports two conflicting versions for one name.
type ConflictError struct {
	Name string
	A    string
	B    string
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("version conflict for %s: %s vs %s", e.Name, e.A, e.B)
}

// SortVersions sorts artifacts by semver, ascending.
func SortVersions(items []*store.Artifact) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i].Version, items[j].Version
		av, aerr := semver.Parse(a)
		bv, berr := semver.Parse(b)
		switch {
		case aerr != nil && berr != nil:
			return a < b
		case aerr != nil:
			return true
		case berr != nil:
			return false
		default:
			return semver.Compare(av, bv) < 0
		}
	})
}
