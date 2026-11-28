package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Chat is a conversation the bot has seen.
type Chat struct {
	JID         string
	IsGroup     bool
	PushName    string
	Title       string
	FirstSeenAt string
	LastSeenAt  string
}

// UpsertChat records activity for a chat.
func (s *Store) UpsertChat(ctx context.Context, jid string, isGroup bool, pushName, title string) error {
	flag := 0
	if isGroup {
		flag = 1
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO chats (jid, is_group, push_name, title, first_seen_at, last_seen_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(jid) DO UPDATE SET
			is_group = excluded.is_group,
			push_name = CASE WHEN excluded.push_name <> '' THEN excluded.push_name ELSE chats.push_name END,
			title = CASE WHEN excluded.title <> '' THEN excluded.title ELSE chats.title END,
			last_seen_at = excluded.last_seen_at`,
		jid, flag, pushName, title, Now(), Now())
	if err != nil {
		return fmt.Errorf("store: upsert chat %s: %w", jid, err)
	}
	return nil
}

// GetChat returns a chat by JID.
func (s *Store) GetChat(ctx context.Context, jid string) (*Chat, error) {
	var c Chat
	var flag int
	err := s.db.QueryRowContext(ctx, `
		SELECT jid, is_group, push_name, title, first_seen_at, last_seen_at
		FROM chats WHERE jid = ?`, jid).
		Scan(&c.JID, &flag, &c.PushName, &c.Title, &c.FirstSeenAt, &c.LastSeenAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get chat %s: %w", jid, err)
	}
	c.IsGroup = flag == 1
	return &c, nil
}

// ListChats returns chats ordered by most recent activity.
func (s *Store) ListChats(ctx context.Context, limit, offset int) ([]Chat, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT jid, is_group, push_name, title, first_seen_at, last_seen_at
		FROM chats ORDER BY last_seen_at DESC LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("store: list chats: %w", err)
	}
	defer rows.Close()

	var out []Chat
	for rows.Next() {
		var c Chat
		var flag int
		if err := rows.Scan(&c.JID, &flag, &c.PushName, &c.Title, &c.FirstSeenAt, &c.LastSeenAt); err != nil {
			return nil, fmt.Errorf("store: scan chat: %w", err)
		}
		c.IsGroup = flag == 1
		out = append(out, c)
	}
	return out, rows.Err()
}

// CountChats returns the total number of known chats.
func (s *Store) CountChats(ctx context.Context) (int64, error) {
	var n int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(1) FROM chats`).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count chats: %w", err)
	}
	return n, nil
}

// SetChatTitle stores a resolved group subject.
func (s *Store) SetChatTitle(ctx context.Context, jid, title string) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE chats SET title = ? WHERE jid = ?`, title, jid)
	if err != nil {
		return fmt.Errorf("store: set chat title: %w", err)
	}
	return nil
}

// DeleteChat removes a chat and its dependent rows. Used by the panel.
func (s *Store) DeleteChat(ctx context.Context, jid string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin delete chat: %w", err)
	}
	statements := []string{
		`DELETE FROM ai_messages WHERE chat_jid = ?`,
		`DELETE FROM memory_docs WHERE scope = 'chat' AND scope_id = ?`,
		`DELETE FROM memory_facts WHERE scope = 'chat' AND scope_id = ?`,
		`DELETE FROM memory_facts WHERE scope = 'participant' AND substr(scope_id, 1, length(?)) = ?`,
		`DELETE FROM access_policies WHERE scope = 'chat' AND scope_id = ?`,
		`DELETE FROM settings WHERE scope = 'chat' AND scope_id = ?`,
		`DELETE FROM chats WHERE jid = ?`,
	}
	for i, stmt := range statements {
		var args []any
		if i == 3 {
			prefix := jid + "|"
			args = []any{prefix, prefix}
		} else {
			args = []any{jid}
		}
		if _, err := tx.ExecContext(ctx, stmt, args...); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("store: delete chat %s: %w", jid, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit delete chat: %w", err)
	}
	return nil
}
