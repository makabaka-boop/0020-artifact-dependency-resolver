// Package audit provides the audit log writing abstraction.
package audit

import (
	"context"

	"artifactrepo/internal/store"
)

// Writer records append-only audit entries through a store transaction.
type Writer struct{}

// New builds a Writer.
func New() *Writer { return &Writer{} }

// Record writes an audit entry within a transaction.
func (w *Writer) Record(ctx context.Context, tx store.Tx, entityType string, entityID int64, action, operator string, payload any) error {
	return tx.InsertAuditTx(ctx, entityType, entityID, action, operator, payload)
}
