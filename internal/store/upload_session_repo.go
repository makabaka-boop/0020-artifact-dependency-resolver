package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// UploadSession mirrors a row of the upload_sessions table, tracking a
// chunked (resumable) upload in progress.
type UploadSession struct {
	ID             int64
	Name           string
	Version        string
	SHA256         string
	TotalSize      int64
	ChunkCount     int
	ReceivedChunks int
	StoragePath    string
	Operator       string
	Status         string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// SessionStatus values.
const (
	SessionActive    = "active"
	SessionCompleted = "completed"
	SessionExpired   = "expired"
)

// CreateUploadSession inserts a new active upload session, returning its ID.
// It returns the existing active session (and a flag) if one is already in
// flight for the same name+version, so callers can resume rather than split.
func (s *Store) CreateUploadSession(ctx context.Context, us *UploadSession) (int64, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback()

	var id int64
	err = tx.QueryRowContext(ctx,
		`INSERT INTO upload_sessions (name, version, sha256, total_size, chunk_count, storage_path, operator)
		 VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id, created_at, updated_at`,
		us.Name, us.Version, us.SHA256, us.TotalSize, us.ChunkCount, us.StoragePath, us.Operator).
		Scan(&id, &us.CreatedAt, &us.UpdatedAt)
	if err == nil {
		us.ID = id
		us.Status = SessionActive
		if err := tx.Commit(); err != nil {
			return 0, false, err
		}
		return id, true, nil
	}
	// Unique conflict implies an active session already exists.
	var existing UploadSession
	row := tx.QueryRowContext(ctx,
		`SELECT id, name, version, sha256, total_size, chunk_count, received_chunks, storage_path, operator, status
		 FROM upload_sessions WHERE name = $1 AND version = $2 AND status = 'active'
		 FOR UPDATE`, us.Name, us.Version)
	if err := row.Scan(&existing.ID, &existing.Name, &existing.Version, &existing.SHA256, &existing.TotalSize,
		&existing.ChunkCount, &existing.ReceivedChunks, &existing.StoragePath, &existing.Operator, &existing.Status); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, false, err // insert failed but no active row — surface original
		}
		return 0, false, err
	}
	if err := tx.Commit(); err != nil {
		return 0, false, err
	}
	return existing.ID, false, nil
}

// GetUploadSession fetches an active upload session by name+version.
func (s *Store) GetUploadSession(ctx context.Context, name, version string) (*UploadSession, error) {
	us := &UploadSession{}
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, version, sha256, total_size, chunk_count, received_chunks, storage_path, operator, status, created_at, updated_at
		 FROM upload_sessions WHERE name = $1 AND version = $2 AND status = 'active'`, name, version).
		Scan(&us.ID, &us.Name, &us.Version, &us.SHA256, &us.TotalSize, &us.ChunkCount, &us.ReceivedChunks,
			&us.StoragePath, &us.Operator, &us.Status, &us.CreatedAt, &us.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return us, err
}

// MarkChunkReceived atomically increments the received-chunk count for a
// session within a transaction that also re-reads the row FOR UPDATE.
func (s *Store) MarkChunkReceived(ctx context.Context, sessionID int64) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	var received int
	err = tx.QueryRowContext(ctx,
		`SELECT received_chunks FROM upload_sessions WHERE id = $1 FOR UPDATE`, sessionID).Scan(&received)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	if err != nil {
		return 0, err
	}
	received++
	if _, err := tx.ExecContext(ctx,
		`UPDATE upload_sessions SET received_chunks = $1, updated_at = now() WHERE id = $2`, received, sessionID); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return received, nil
}

// CompleteUploadSession marks a session completed.
func (s *Store) CompleteUploadSession(ctx context.Context, sessionID int64) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE upload_sessions SET status = 'completed', updated_at = now() WHERE id = $1`, sessionID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ExpireUploadSession marks a session expired (used by cleanup).
func (s *Store) ExpireUploadSession(ctx context.Context, sessionID int64) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE upload_sessions SET status = 'expired', updated_at = now() WHERE id = $1`, sessionID)
	return err
}
