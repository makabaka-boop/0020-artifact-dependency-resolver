package store

import (
	"context"
	"database/sql"
	"errors"
)

// ListAllNames returns the distinct artifact names, sorted ascending.
func (s *Store) ListAllNames(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT name FROM artifacts ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// DeleteArtifact removes an artifact row by ID. Dependency edges are removed
// via ON DELETE CASCADE.
func (s *Store) DeleteArtifact(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM artifacts WHERE id = $1`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// GetByID fetches an artifact by primary key.
func (s *Store) GetByID(ctx context.Context, id int64) (*Artifact, error) {
	a := &Artifact{}
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, version, sha256, size, storage_path, created_at, updated_at
		 FROM artifacts WHERE id = $1`, id).
		Scan(&a.ID, &a.Name, &a.Version, &a.SHA256, &a.Size, &a.StoragePath, &a.CreatedAt, &a.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return a, err
}

// LatestVersion returns the highest semver version of name. It returns
// ErrNotFound if the name has no artifacts.
func (s *Store) LatestVersion(ctx context.Context, name string) (*Artifact, error) {
	items, err := s.ListVersions(ctx, name)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, ErrNotFound
	}
	var best *Artifact
	for _, a := range items {
		if best == nil {
			best = a
			continue
		}
		c, err := compareStrings(a.Version, best.Version)
		if err == nil && c > 0 {
			best = a
		}
	}
	return best, nil
}

// ListDependents returns the names+versions of artifacts that declare a
// dependency on exactly name@version. Used by retention to protect referenced
// artifacts from deletion.
func (s *Store) ListDependents(ctx context.Context, name, version string) ([]*Artifact, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT a.id, a.name, a.version, a.sha256, a.size, a.storage_path, a.created_at, a.updated_at
		 FROM artifacts a
		 JOIN dependencies d ON d.artifact_id = a.id
		 WHERE d.dependency_name = $1 AND d.dependency_version = $2`, name, version)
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
