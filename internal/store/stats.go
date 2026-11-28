package store

import (
	"context"
	"fmt"
)

// Stats summarizes the database for the dashboard.
type Stats struct {
	Chats    int64
	Groups   int64
	DMs      int64
	Facts    int64
	Messages int64
	Policies int64
}

// Stats returns aggregate counters.
func (s *Store) Stats(ctx context.Context) (Stats, error) {
	var st Stats
	queries := []struct {
		dst *int64
		sql string
	}{
		{&st.Chats, `SELECT COUNT(1) FROM chats`},
		{&st.Groups, `SELECT COUNT(1) FROM chats WHERE is_group = 1`},
		{&st.DMs, `SELECT COUNT(1) FROM chats WHERE is_group = 0`},
		{&st.Facts, `SELECT COUNT(1) FROM memory_facts`},
		{&st.Messages, `SELECT COUNT(1) FROM ai_messages`},
		{&st.Policies, `SELECT COUNT(1) FROM access_policies`},
	}
	for _, q := range queries {
		if err := s.db.QueryRowContext(ctx, q.sql).Scan(q.dst); err != nil {
			return Stats{}, fmt.Errorf("store: stats: %w", err)
		}
	}
	return st, nil
}
