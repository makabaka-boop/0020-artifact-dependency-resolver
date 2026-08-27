package resolve

import (
	"context"
	"errors"
	"strings"
	"testing"

	"artifactrepo/internal/store"
)

// fakeStore implements the resolve.Store interface in-memory.
type fakeStore struct {
	artifacts map[string]*store.Artifact
	deps      map[string][]store.Dependency // key name@version
	nextID    int64
}

func newFake() *fakeStore {
	return &fakeStore{
		artifacts: map[string]*store.Artifact{},
		deps:      map[string][]store.Dependency{},
		nextID:    1,
	}
}

func (f *fakeStore) add(name, version string, depNames ...string) {
	key := name + "@" + version
	f.artifacts[key] = &store.Artifact{ID: f.nextID, Name: name, Version: version}
	f.nextID++
	for _, dn := range depNames {
		if i := strings.IndexByte(dn, '@'); i >= 0 {
			f.deps[key] = append(f.deps[key], store.Dependency{
				ArtifactID:     f.artifacts[key].ID,
				DependencyName: dn[:i],
				DependencyVer:  dn[i+1:],
			})
		}
	}
}

func (f *fakeStore) GetByNameVersion(_ context.Context, name, version string) (*store.Artifact, error) {
	if a, ok := f.artifacts[name+"@"+version]; ok {
		return a, nil
	}
	return nil, store.ErrNotFound
}

func (f *fakeStore) GetDependency(_ context.Context, name, ver string) (*store.Artifact, error) {
	return f.GetByNameVersion(context.Background(), name, ver)
}

func (f *fakeStore) ListDependencies(_ context.Context, id int64) ([]store.Dependency, error) {
	for _, v := range f.artifacts {
		if v.ID == id {
			return f.deps[v.Name+"@"+v.Version], nil
		}
	}
	return nil, nil
}

func (f *fakeStore) ListVersions(_ context.Context, name string) ([]*store.Artifact, error) {
	var out []*store.Artifact
	for _, a := range f.artifacts {
		if a.Name == name {
			out = append(out, a)
		}
	}
	return out, nil
}

func TestTopologicalOrder(t *testing.T) {
	f := newFake()
	f.add("a", "1.0.0", "b@1.0.0")
	f.add("b", "1.0.0", "c@1.0.0")
	f.add("c", "1.0.0")

	r := New(f)
	order, err := r.Resolve(context.Background(), []Target{{Name: "a", Version: "1.0.0"}})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	want := []string{"c", "b", "a"}
	if len(order) != len(want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
	for i, w := range want {
		if order[i].Name != w {
			t.Errorf("order[%d] = %s, want %s", i, order[i].Name, w)
		}
	}
}

func TestCycleRejected(t *testing.T) {
	f := newFake()
	f.add("a", "1.0.0", "b@1.0.0")
	f.add("b", "1.0.0", "c@1.0.0")
	f.add("c", "1.0.0", "a@1.0.0")

	r := New(f)
	_, err := r.Resolve(context.Background(), []Target{{Name: "a", Version: "1.0.0"}})
	var cycle *CycleError
	if !errors.As(err, &cycle) {
		t.Fatalf("expected cycle error, got %v", err)
	}
	if !strings.Contains(cycle.Error(), "cycle") {
		t.Errorf("cycle error should mention cycle: %v", cycle)
	}
}

func TestVersionConflict(t *testing.T) {
	f := newFake()
	f.add("a", "1.0.0", "shared@1.0.0")
	f.add("b", "1.0.0", "shared@2.0.0")
	f.add("shared", "1.0.0")
	f.add("shared", "2.0.0")

	r := New(f)
	_, err := r.Resolve(context.Background(), []Target{{Name: "a", Version: "1.0.0"}, {Name: "b", Version: "1.0.0"}})
	var conflict *ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("expected conflict error, got %v", err)
	}
}

func TestMissingDependency(t *testing.T) {
	f := newFake()
	f.add("a", "1.0.0", "ghost@1.0.0")

	r := New(f)
	_, err := r.Resolve(context.Background(), []Target{{Name: "a", Version: "1.0.0"}})
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected missing dependency error, got %v", err)
	}
}

func TestEmptyRequest(t *testing.T) {
	r := New(newFake())
	if _, err := r.Resolve(context.Background(), nil); err == nil {
		t.Fatalf("expected error for empty request")
	}
}
