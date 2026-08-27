package retention

import (
	"context"
	"testing"

	"artifactrepo/internal/store"
)

// fakeStore implements the retention.Store interface in-memory.
type fakeStore struct {
	items  map[string][]*store.Artifact
	names  map[string]bool
	nextID int64
}

func newFake() *fakeStore {
	return &fakeStore{items: map[string][]*store.Artifact{}, names: map[string]bool{}, nextID: 1}
}

func (f *fakeStore) add(name, version string) {
	f.items[name] = append(f.items[name], &store.Artifact{ID: f.nextID, Name: name, Version: version, Size: 10})
	f.nextID++
	f.names[name] = true
}

func (f *fakeStore) ListVersions(_ context.Context, name string) ([]*store.Artifact, error) {
	items := f.items[name]
	if len(items) == 0 {
		return nil, store.ErrNotFound
	}
	out := make([]*store.Artifact, len(items))
	copy(out, items)
	return out, nil
}

func (f *fakeStore) ListAllNames(_ context.Context) ([]string, error) {
	var out []string
	for n := range f.names {
		out = append(out, n)
	}
	return out, nil
}

func (f *fakeStore) DeleteArtifact(_ context.Context, id int64) error {
	for name, items := range f.items {
		for i, a := range items {
			if a.ID == id {
				f.items[name] = append(items[:i], items[i+1:]...)
				return nil
			}
		}
	}
	return store.ErrNotFound
}

func (f *fakeStore) ListDependents(_ context.Context, _, _ string) ([]*store.Artifact, error) {
	return nil, nil
}

type fakeBlobs struct{ removed []string }

func (b *fakeBlobs) Remove(path string) { b.removed = append(b.removed, path) }

func TestSweepKeepsRecent(t *testing.T) {
	f := newFake()
	for _, v := range []string{"1.0.0", "1.1.0", "1.2.0", "1.3.0", "1.4.0", "1.5.0"} {
		f.add("app", v)
	}
	blobs := &fakeBlobs{}
	task := New(f, blobs, Policy{KeepReleases: 3, KeepPrereleases: 0})
	res := task.Sweep(context.Background())
	if res.Deleted != 3 {
		t.Fatalf("deleted = %d, want 3", res.Deleted)
	}
	remaining, _ := f.ListVersions(context.Background(), "app")
	if len(remaining) != 3 {
		t.Fatalf("remaining = %d, want 3", len(remaining))
	}
	// The three most recent must survive.
	survivors := map[string]bool{}
	for _, a := range remaining {
		survivors[a.Version] = true
	}
	for _, want := range []string{"1.5.0", "1.4.0", "1.3.0"} {
		if !survivors[want] {
			t.Errorf("expected %s to survive, survivors=%v", want, survivors)
		}
	}
}

func TestSweepKeepsPrereleasesSeparate(t *testing.T) {
	f := newFake()
	for _, v := range []string{"1.0.0", "1.0.0-rc.1", "1.0.0-rc.2", "1.0.0-b1"} {
		f.add("app", v)
	}
	blobs := &fakeBlobs{}
	task := New(f, blobs, Policy{KeepReleases: 1, KeepPrereleases: 1})
	res := task.Sweep(context.Background())
	if res.Deleted != 2 {
		t.Fatalf("deleted = %d, want 2", res.Deleted)
	}
}

func TestPolicyValidate(t *testing.T) {
	if err := (Policy{KeepReleases: -1}).Validate(); err == nil {
		t.Errorf("negative keep count should fail validation")
	}
	if err := (Policy{KeepReleases: 1, KeepPrereleases: 2}).Validate(); err != nil {
		t.Errorf("valid policy rejected: %v", err)
	}
}
