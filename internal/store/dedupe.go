package store

import (
	"context"
	"fmt"
	"time"
)

// MarkProcessed records a webhook event key. It returns true when the key is
// new (the event must be processed) and false for a duplicate delivery.
func (s *Store) MarkProcessed(ctx context.Context, key string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO processed_events (key, received_at) VALUES (?, ?)`,
		key, Now())
	if err != nil {
		return false, fmt.Errorf("store: mark processed: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, nil
	}
	return n > 0, nil
}

// PruneProcessed removes dedupe keys older than the given time.
func (s *Store) PruneProcessed(ctx context.Context, olderThan time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM processed_events WHERE received_at < ?`,
		olderThan.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return 0, fmt.Errorf("store: prune processed events: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}
