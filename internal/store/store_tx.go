package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

// Tx is the transactional write surface used by services.
type Tx interface {
	InsertArtifactTx(ctx context.Context, a *Artifact) (int64, error)
	InsertDependencyTx(ctx context.Context, artifactID int64, depName, depVer string) error
	InsertAuditTx(ctx context.Context, entityType string, entityID int64, action, operator string, payload any) error
	Commit() error
	Rollback() error
}

// sqlTx wraps a database transaction and implements Tx.
type sqlTx struct {
	tx *sql.Tx
}

// InsertArtifactTx inserts an artifact record, returning its ID.
func (t *sqlTx) InsertArtifactTx(ctx context.Context, a *Artifact) (int64, error) {
	err := t.tx.QueryRowContext(ctx,
		`INSERT INTO artifacts (name, version, sha256, size, storage_path)
		 VALUES ($1, $2, $3, $4, $5)
		 RETURNING id, created_at, updated_at`,
		a.Name, a.Version, a.SHA256, a.Size, a.StoragePath).
		Scan(&a.ID, &a.CreatedAt, &a.UpdatedAt)
	return a.ID, err
}

// InsertDependencyTx inserts a single dependency edge.
func (t *sqlTx) InsertDependencyTx(ctx context.Context, artifactID int64, depName, depVer string) error {
	_, err := t.tx.ExecContext(ctx,
		`INSERT INTO dependencies (artifact_id, dependency_name, dependency_version)
		 VALUES ($1, $2, $3)`, artifactID, depName, depVer)
	return err
}

// InsertAuditTx inserts an audit record.
func (t *sqlTx) InsertAuditTx(ctx context.Context, entityType string, entityID int64, action, operator string, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = t.tx.ExecContext(ctx,
		`INSERT INTO audit_logs (entity_type, entity_id, action, operator, payload)
		 VALUES ($1, $2, $3, $4, $5)`, entityType, entityID, action, operator, string(b))
	return err
}

// Commit commits the transaction.
func (t *sqlTx) Commit() error { return t.tx.Commit() }

// Rollback rolls back the transaction.
func (t *sqlTx) Rollback() error { return t.tx.Rollback() }
