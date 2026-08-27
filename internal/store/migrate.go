package store

import "context"

// migrate applies idempotent schema migrations.
func (s *Store) migrate(ctx context.Context) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS artifacts (
			id BIGSERIAL PRIMARY KEY,
			name TEXT NOT NULL,
			version TEXT NOT NULL,
			sha256 TEXT NOT NULL,
			size BIGINT NOT NULL,
			storage_path TEXT NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			UNIQUE (name, version)
		)`,
		`CREATE TABLE IF NOT EXISTS dependencies (
			id BIGSERIAL PRIMARY KEY,
			artifact_id BIGINT NOT NULL REFERENCES artifacts(id) ON DELETE CASCADE,
			dependency_name TEXT NOT NULL,
			dependency_version TEXT NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_dependencies_artifact ON dependencies(artifact_id)`,
		`CREATE INDEX IF NOT EXISTS idx_dependencies_name ON dependencies(dependency_name)`,
		`CREATE TABLE IF NOT EXISTS audit_logs (
			id BIGSERIAL PRIMARY KEY,
			entity_type TEXT NOT NULL,
			entity_id BIGINT NOT NULL,
			action TEXT NOT NULL,
			operator TEXT NOT NULL,
			payload TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_audit_entity ON audit_logs(entity_type, entity_id)`,
		`CREATE TABLE IF NOT EXISTS upload_sessions (
			id BIGSERIAL PRIMARY KEY,
			name TEXT NOT NULL,
			version TEXT NOT NULL,
			sha256 TEXT NOT NULL,
			total_size BIGINT NOT NULL,
			chunk_count INT NOT NULL,
			received_chunks INT NOT NULL DEFAULT 0,
			storage_path TEXT NOT NULL,
			operator TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT 'active',
			created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_upload_sessions_artifact ON upload_sessions(name, version)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS uq_upload_sessions_active ON upload_sessions(name, version) WHERE status = 'active'`,
	}
	for _, stmt := range statements {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}
