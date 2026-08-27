// Package store provides the PostgreSQL persistence layer and domain models.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

// Artifact mirrors the artifacts table.
type Artifact struct {
	ID          int64
	Name        string
	Version     string
	SHA256      string
	Size        int64
	StoragePath string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Dependency mirrors a single dependency edge.
type Dependency struct {
	ArtifactID     int64
	DependencyName string
	DependencyVer  string
}

// Store wraps the database handle and provides repository methods.
type Store struct {
	db *sql.DB
}

// New validates the connection and applies migrations.
func New(ctx context.Context, url string) (*Store, error) {
	db, err := sql.Open("postgres", url)
	if err != nil {
		return nil, err
	}
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, err
	}
	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the database handle.
func (s *Store) Close() error { return s.db.Close() }

// Ping checks DB reachability.
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// InsertAudit writes a standalone audit entry (outside a transaction).
func (s *Store) InsertAudit(ctx context.Context, entityType string, entityID int64, action, operator string, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO audit_logs (entity_type, entity_id, action, operator, payload)
		 VALUES ($1, $2, $3, $4, $5)`, entityType, entityID, action, operator, string(b))
	return err
}

// Begin starts a transaction wrapped in a Tx.
func (s *Store) Begin(ctx context.Context) (Tx, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return &sqlTx{tx: tx}, nil
}
