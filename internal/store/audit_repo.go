package store

import (
	"context"
	"time"
)

// AuditEntry mirrors one row of the audit_logs table.
type AuditEntry struct {
	ID         int64
	EntityType string
	EntityID   int64
	Action     string
	Operator   string
	Payload    string
	CreatedAt  time.Time
}

// ListAuditQuery narrows an audit listing.
type ListAuditQuery struct {
	EntityType string
	EntityID   int64
	Action     string
	Operator   string
	Limit      int
	Offset     int
}

// ListAudit returns audit entries filtered by the query, newest first.
func (s *Store) ListAudit(ctx context.Context, q ListAuditQuery) ([]*AuditEntry, error) {
	if q.Limit <= 0 || q.Limit > 1000 {
		q.Limit = 100
	}
	where := " WHERE 1=1"
	args := make([]any, 0, 4)
	if q.EntityType != "" {
		args = append(args, q.EntityType)
		where += " AND entity_type = $" + itoa(len(args))
	}
	if q.EntityID > 0 {
		args = append(args, q.EntityID)
		where += " AND entity_id = $" + itoa(len(args))
	}
	if q.Action != "" {
		args = append(args, q.Action)
		where += " AND action = $" + itoa(len(args))
	}
	if q.Operator != "" {
		args = append(args, q.Operator)
		where += " AND operator = $" + itoa(len(args))
	}
	args = append(args, q.Limit, q.Offset)
	limitIdx := len(args) - 1
	offsetIdx := len(args)
	query := `SELECT id, entity_type, entity_id, action, operator, payload, created_at
		FROM audit_logs` + where +
		` ORDER BY created_at DESC, id DESC LIMIT $` + itoa(limitIdx) +
		` OFFSET $` + itoa(offsetIdx)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*AuditEntry
	for rows.Next() {
		e := &AuditEntry{}
		if err := rows.Scan(&e.ID, &e.EntityType, &e.EntityID, &e.Action, &e.Operator, &e.Payload, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// CountAudit returns the number of audit entries matching the query (ignoring
// limit/offset), used for pagination metadata.
func (s *Store) CountAudit(ctx context.Context, q ListAuditQuery) (int64, error) {
	where := " WHERE 1=1"
	args := make([]any, 0, 4)
	if q.EntityType != "" {
		args = append(args, q.EntityType)
		where += " AND entity_type = $" + itoa(len(args))
	}
	if q.EntityID > 0 {
		args = append(args, q.EntityID)
		where += " AND entity_id = $" + itoa(len(args))
	}
	if q.Action != "" {
		args = append(args, q.Action)
		where += " AND action = $" + itoa(len(args))
	}
	if q.Operator != "" {
		args = append(args, q.Operator)
		where += " AND operator = $" + itoa(len(args))
	}
	var n int64
	err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM audit_logs`+where, args...).Scan(&n)
	return n, err
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
