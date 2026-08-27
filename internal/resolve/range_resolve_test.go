package resolve

import (
	"context"
	"testing"
)

func TestDependencyRangeResolution(t *testing.T) {
	f := newFake()
	f.add("lib", "1.2.3")
	f.add("lib", "1.2.9")
	f.add("lib", "2.0.0")

	// Directly exercise resolveDependency via the resolver.
	r := New(f)
	art, err := r.resolveDependency(context.Background(), "lib", "^1.2.0")
	if err != nil {
		t.Fatalf("resolveDependency: %v", err)
	}
	if art.Version != "1.2.9" {
		t.Fatalf("resolved version = %s, want 1.2.9", art.Version)
	}
}

func TestDependencyRangeNoMatch(t *testing.T) {
	f := newFake()
	f.add("lib", "1.0.0")
	r := New(f)
	if _, err := r.resolveDependency(context.Background(), "lib", "^2.0.0"); err == nil {
		t.Fatalf("expected error for unsatisfiable range")
	}
}

func TestDependencyExactStillWorks(t *testing.T) {
	f := newFake()
	f.add("lib", "1.5.0")
	r := New(f)
	art, err := r.resolveDependency(context.Background(), "lib", "1.5.0")
	if err != nil {
		t.Fatalf("exact resolution failed: %v", err)
	}
	if art.Version != "1.5.0" {
		t.Fatalf("version = %s, want 1.5.0", art.Version)
	}
}
