package resolve

import (
	"context"
	"errors"
	"testing"
)

func TestPickerSolvesUnifyingVersion(t *testing.T) {
	p := NewPicker()
	available := []string{"1.0.0", "1.2.0", "1.3.0", "2.0.0"}
	demands := []VersionDemand{
		{Dependent: "a@1.0.0", Constraint: "^1.0.0"},
		{Dependent: "b@1.0.0", Constraint: ">=1.2.0 <2.0.0"},
	}
	got, err := p.Solve("lib", demands, available)
	if err != nil {
		t.Fatalf("Solve: %v", err)
	}
	if got != "1.3.0" {
		t.Fatalf("solved version = %s, want 1.3.0", got)
	}
}

func TestPickerReportsConflict(t *testing.T) {
	p := NewPicker()
	available := []string{"1.0.0", "2.0.0"}
	demands := []VersionDemand{
		{Dependent: "a@1.0.0", Constraint: "^1.0.0"},
		{Dependent: "b@1.0.0", Constraint: "^2.0.0"},
	}
	_, err := p.Solve("lib", demands, available)
	var conflict *ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("expected ConflictError, got %v", err)
	}
}

func TestResolvePlan(t *testing.T) {
	f := newFake()
	f.add("lib", "1.2.0")
	f.add("lib", "1.5.0")
	f.add("lib", "2.0.0")
	f.add("app", "1.0.0", "lib@^1.0.0")

	// app depends on lib over a range; the plan should pick the highest
	// satisfying version.
	r := New(f)
	plan, err := r.ResolvePlan(context.Background(), []Target{{Name: "app", Version: "1.0.0"}})
	if err != nil {
		t.Fatalf("ResolvePlan: %v", err)
	}
	got := map[string]string{}
	for _, c := range plan {
		got[c.Name] = c.Version
	}
	if got["lib"] != "1.5.0" {
		t.Fatalf("lib resolution = %s, want 1.5.0", got["lib"])
	}
	if got["app"] != "1.0.0" {
		t.Fatalf("app resolution = %s, want 1.0.0", got["app"])
	}
}
