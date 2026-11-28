package store

import (
	"context"
	"fmt"
)

// AuditEntry records a privileged change made via chat or panel.
type AuditEntry struct {
	ID        int64
	Actor     string
	Action    string
	Target    string
	Details   string
	CreatedAt string
}

// AppendAudit records an administrative action. Failures are the caller's to
// log; auditing must never block the action itself.
func (s *Store) AppendAudit(ctx context.Context, actor, action, target, details string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO audit_log (actor, action, target, details, created_at)
		VALUES (?, ?, ?, ?, ?)`, actor, action, target, details, Now())
	if err != nil {
		return fmt.Errorf("store: append audit: %w", err)
	}
	return nil
}

// ListAudit returns the newest entries first.
func (s *Store) ListAudit(ctx context.Context, limit int) ([]AuditEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, actor, action, target, details, created_at
		FROM audit_log ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list audit: %w", err)
	}
	defer rows.Close()

	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.ID, &e.Actor, &e.Action, &e.Target, &e.Details, &e.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan audit: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
