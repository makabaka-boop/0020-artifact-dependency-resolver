package store

import (
	"context"
	"database/sql"
	"errors"
)

// ErrNotFound is returned when a query yields no rows.
var ErrNotFound = errors.New("not found")

// GetByNameVersion fetches an artifact by name+version.
func (s *Store) GetByNameVersion(ctx context.Context, name, version string) (*Artifact, error) {
	a := &Artifact{}
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, version, sha256, size, storage_path, created_at, updated_at
		 FROM artifacts WHERE name = $1 AND version = $2`, name, version).
		Scan(&a.ID, &a.Name, &a.Version, &a.SHA256, &a.Size, &a.StoragePath, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return a, err
}

// ListByRegexName returns artifacts whose name matches the JaccardSuffix regex
// (case-sensitive LIKE). Used for resolve time lookups by exact name.
func (s *Store) ListByName(ctx context.Context, name string) ([]*Artifact, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, version, sha256, size, storage_path, created_at, updated_at
		 FROM artifacts WHERE name = $1`, name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Artifact
	for rows.Next() {
		a := &Artifact{}
		if err := rows.Scan(&a.ID, &a.Name, &a.Version, &a.SHA256, &a.Size, &a.StoragePath, &a.CreatedAt, &a.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ListVersions returns all artifacts for a name.
func (s *Store) ListVersions(ctx context.Context, name string) ([]*Artifact, error) {
	return s.ListByName(ctx, name)
}

// ListDependencies returns all dependencies for an artifact ID.
func (s *Store) ListDependencies(ctx context.Context, artifactID int64) ([]Dependency, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT artifact_id, dependency_name, dependency_version
		 FROM dependencies WHERE artifact_id = $1`, artifactID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Dependency
	for rows.Next() {
		d := Dependency{}
		if err := rows.Scan(&d.ArtifactID, &d.DependencyName, &d.DependencyVer); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// GetDependency resolves the target artifact for a dependency name+version constraint.
// For the initial core version, dependency_version stores an exact semver requirement.
func (s *Store) GetDependency(ctx context.Context, name, verConstraint string) (*Artifact, error) {
	a := &Artifact{}
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, version, sha256, size, storage_path, created_at, updated_at
		 FROM artifacts WHERE name = $1 AND version = $2`, name, verConstraint).
		Scan(&a.ID, &a.Name, &a.Version, &a.SHA256, &a.Size, &a.StoragePath, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return a, err
}
