package resolve

import (
	"context"
	"errors"
	"reflect"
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

func TestResolvePlanMultipleRangeDependencies(t *testing.T) {
	ctx := context.Background()
	f := newFake()
	f.add("alpha", "1.0.0")
	f.add("alpha", "1.9.0")
	f.add("beta", "2.0.0")
	f.add("beta", "2.9.0")
	f.add("app", "1.0.0", "alpha@^1.0.0", "beta@^2.0.0")

	versions := func(name string) map[string]bool {
		t.Helper()
		items, err := f.ListVersions(ctx, name)
		if err != nil {
			t.Fatalf("ListVersions(%q): %v", name, err)
		}
		got := make(map[string]bool, len(items))
		for _, item := range items {
			got[item.Version] = true
		}
		return got
	}
	dependencies := func() map[string]string {
		t.Helper()
		app, err := f.GetByNameVersion(ctx, "app", "1.0.0")
		if err != nil {
			t.Fatalf("GetByNameVersion(app@1.0.0): %v", err)
		}
		items, err := f.ListDependencies(ctx, app.ID)
		if err != nil {
			t.Fatalf("ListDependencies(app@1.0.0): %v", err)
		}
		got := make(map[string]string, len(items))
		for _, item := range items {
			got[item.DependencyName] = item.DependencyVer
		}
		return got
	}

	wantAlpha := map[string]bool{"1.0.0": true, "1.9.0": true}
	wantBeta := map[string]bool{"2.0.0": true, "2.9.0": true}
	wantDependencies := map[string]string{"alpha": "^1.0.0", "beta": "^2.0.0"}
	if got := versions("alpha"); !reflect.DeepEqual(got, wantAlpha) {
		t.Fatalf("alpha versions = %v, want %v", got, wantAlpha)
	}
	if got := versions("beta"); !reflect.DeepEqual(got, wantBeta) {
		t.Fatalf("beta versions = %v, want %v", got, wantBeta)
	}
	if got := dependencies(); !reflect.DeepEqual(got, wantDependencies) {
		t.Fatalf("app@1.0.0 dependencies = %v, want %v", got, wantDependencies)
	}

	r := New(f)
	plan, err := r.ResolvePlan(ctx, []Target{{Name: "app", Version: "1.0.0"}})
	if err != nil {
		var conflict *ConflictError
		if errors.As(err, &conflict) {
			t.Errorf("ResolvePlan returned version_conflict (%v), want a successful resolution", conflict)
		} else {
			t.Errorf("ResolvePlan returned unexpected error %T: %v", err, err)
		}
	}

	gotPlan := make(map[string]string, len(plan))
	for _, component := range plan {
		gotPlan[component.Name] = component.Version
	}
	wantPlan := map[string]string{
		"app":   "1.0.0",
		"alpha": "1.9.0",
		"beta":  "2.9.0",
	}
	if !reflect.DeepEqual(gotPlan, wantPlan) {
		t.Errorf("resolution = %v, want %v", gotPlan, wantPlan)
	}

	if got := versions("alpha"); !reflect.DeepEqual(got, wantAlpha) {
		t.Errorf("alpha versions after resolution = %v, want unchanged %v", got, wantAlpha)
	}
	if got := versions("beta"); !reflect.DeepEqual(got, wantBeta) {
		t.Errorf("beta versions after resolution = %v, want unchanged %v", got, wantBeta)
	}
	if got := dependencies(); !reflect.DeepEqual(got, wantDependencies) {
		t.Errorf("app@1.0.0 dependencies after resolution = %v, want unchanged %v", got, wantDependencies)
	}
}
