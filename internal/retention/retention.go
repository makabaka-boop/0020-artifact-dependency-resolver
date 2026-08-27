// Package retention implements artifact retention policies and the background
// cleanup task that enforces them.
package retention

import (
	"context"
	"fmt"
	"log"
	"sort"
	"time"

	"artifactrepo/internal/semver"
	"artifactrepo/internal/store"
)

// Policy describes how many recent versions of each artifact name to keep.
type Policy struct {
	// KeepReleases is the number of most-recent stable (non-prerelease)
	// versions to retain per name.
	KeepReleases int
	// KeepPrereleases is the number of most-recent prerelease versions to
	// retain per name.
	KeepPrereleases int
}

// Default returns the built-in default policy.
func Default() Policy {
	return Policy{KeepReleases: 5, KeepPrereleases: 3}
}

// Validate reports semantic problems in the policy.
func (p Policy) Validate() error {
	if p.KeepReleases < 0 || p.KeepPrereleases < 0 {
		return fmt.Errorf("retention keep counts must be non-negative")
	}
	return nil
}

// Store is the subset of store.Store the retention task needs.
type Store interface {
	ListVersions(ctx context.Context, name string) ([]*store.Artifact, error)
	ListAllNames(ctx context.Context) ([]string, error)
	DeleteArtifact(ctx context.Context, id int64) error
	ListDependents(ctx context.Context, name, version string) ([]*store.Artifact, error)
}

// BlobRemover deletes a stored blob by its storage path.
type BlobRemover interface {
	Remove(path string)
}

// Task runs retention sweeps on demand.
type Task struct {
	store  Store
	blobs  BlobRemover
	policy Policy
}

// New builds a Task.
func New(s Store, b BlobRemover, p Policy) *Task {
	return &Task{store: s, blobs: b, policy: p}
}

// SweepResult summarizes a single sweep.
type SweepResult struct {
	NamesVisited  int
	Deleted       int
	DeletedBytes  int64
	Errors        int
	SkippedActive int
}

// Sweep enforces the retention policy over all artifact names. Versions still
// referenced as a declared dependency by another retained artifact are skipped
// so resolution never breaks.
func (t *Task) Sweep(ctx context.Context) SweepResult {
	res := SweepResult{}
	names, err := t.store.ListAllNames(ctx)
	if err != nil {
		res.Errors++
		log.Printf("retention: list names: %v", err)
		return res
	}
	sort.Strings(names)
	res.NamesVisited = len(names)

	for _, name := range names {
		items, err := t.store.ListVersions(ctx, name)
		if err != nil {
			res.Errors++
			log.Printf("retention: list %q: %v", name, err)
			continue
		}
		toDelete := t.selectDeletions(items)
		for _, a := range toDelete {
			if t.referencedByOthers(ctx, a) {
				res.SkippedActive++
				continue
			}
			if err := t.store.DeleteArtifact(ctx, a.ID); err != nil {
				res.Errors++
				log.Printf("retention: delete %s@%s: %v", a.Name, a.Version, err)
				continue
			}
			t.blobs.Remove(a.StoragePath)
			res.Deleted++
			res.DeletedBytes += a.Size
		}
	}
	return res
}

// selectDeletions returns artifacts beyond the keep windows, ordered oldest
// first. Both stable and prerelease versions share a name; each class keeps its
// own most-recent window.
func (t *Task) selectDeletions(items []*store.Artifact) []*store.Artifact {
	var stable, pre []*store.Artifact
	for _, a := range items {
		v, err := semver.Parse(a.Version)
		if err == nil && len(v.PreRelease) > 0 {
			pre = append(pre, a)
		} else {
			stable = append(stable, a)
		}
	}
	sortArtifactsDesc(stable)
	sortArtifactsDesc(pre)

	var out []*store.Artifact
	for i := t.policy.KeepReleases; i < len(stable); i++ {
		out = append(out, stable[i])
	}
	for i := t.policy.KeepPrereleases; i < len(pre); i++ {
		out = append(out, pre[i])
	}
	return out
}

// referencedByOthers reports whether any artifact (retained or otherwise)
// declares this artifact by name+version as a dependency. Referenced artifacts
// are never deleted, preserving resolvability.
func (t *Task) referencedByOthers(ctx context.Context, a *store.Artifact) bool {
	refs, err := t.store.ListDependents(ctx, a.Name, a.Version)
	if err != nil {
		log.Printf("retention: inspect dependents %s@%s: %v", a.Name, a.Version, err)
		return true // conservatively keep on error
	}
	return len(refs) > 0
}

func sortArtifactsDesc(items []*store.Artifact) {
	sort.SliceStable(items, func(i, j int) bool {
		av, aerr := semver.Parse(items[i].Version)
		bv, berr := semver.Parse(items[j].Version)
		switch {
		case aerr != nil && berr != nil:
			return items[i].Version > items[j].Version
		case aerr != nil:
			return false
		case berr != nil:
			return true
		default:
			return semver.Compare(av, bv) > 0
		}
	})
}

// RunInterval starts a goroutine that sweeps every interval until ctx is
// cancelled. It returns immediately.
func (t *Task) RunInterval(ctx context.Context, interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				res := t.Sweep(ctx)
				log.Printf("retention: sweep deleted=%d bytes=%d errors=%d skipped=%d",
					res.Deleted, res.DeletedBytes, res.Errors, res.SkippedActive)
			}
		}
	}()
}
