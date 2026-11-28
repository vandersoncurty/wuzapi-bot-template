package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// AIMessage is one turn stored for prompt context.
type AIMessage struct {
	ID          int64
	ChatJID     string
	SenderJID   string
	SenderName  string
	WAMessageID string
	Role        string
	Content     string
	CreatedAt   string
}

// AppendAIMessage stores one turn.
func (s *Store) AppendAIMessage(ctx context.Context, m AIMessage) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO ai_messages
			(chat_jid, sender_jid, sender_name, wa_message_id, role, content, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		m.ChatJID, m.SenderJID, m.SenderName, m.WAMessageID, m.Role, m.Content, Now())
	if err != nil {
		return fmt.Errorf("store: append ai message: %w", err)
	}
	return nil
}

// ListAIMessages returns the newest limit turns in chronological order.
func (s *Store) ListAIMessages(ctx context.Context, chatJID string, limit int) ([]AIMessage, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, chat_jid, sender_jid, sender_name, wa_message_id, role, content, created_at FROM (
			SELECT id, chat_jid, sender_jid, sender_name, wa_message_id, role, content, created_at
			FROM ai_messages WHERE chat_jid = ?
			ORDER BY id DESC LIMIT ?
		) ORDER BY id ASC`, chatJID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list ai messages: %w", err)
	}
	defer rows.Close()

	var out []AIMessage
	for rows.Next() {
		var m AIMessage
		if err := rows.Scan(&m.ID, &m.ChatJID, &m.SenderJID, &m.SenderName, &m.WAMessageID, &m.Role, &m.Content, &m.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan ai message: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// GetAIMessageByWAMessageID returns a stored AI message by WhatsApp message ID.
func (s *Store) GetAIMessageByWAMessageID(ctx context.Context, chatJID, waMessageID string) (*AIMessage, error) {
	var m AIMessage
	err := s.db.QueryRowContext(ctx,
		`SELECT id, chat_jid, sender_jid, sender_name, wa_message_id, role, content, created_at
		 FROM ai_messages WHERE chat_jid = ? AND wa_message_id = ?`,
		chatJID, waMessageID).Scan(&m.ID, &m.ChatJID, &m.SenderJID, &m.SenderName, &m.WAMessageID, &m.Role, &m.Content, &m.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get ai message by wa message id: %w", err)
	}
	return &m, nil
}

// GetAIMessageByWAMessageIDAnyChat returns an AI message by wa_message_id
// across all chats (fallback for reply detection).
func (s *Store) GetAIMessageByWAMessageIDAnyChat(ctx context.Context, waMessageID string) (*AIMessage, error) {
	var m AIMessage
	err := s.db.QueryRowContext(ctx,
		`SELECT id, chat_jid, sender_jid, sender_name, wa_message_id, role, content, created_at
		 FROM ai_messages WHERE wa_message_id = ?`,
		waMessageID).Scan(&m.ID, &m.ChatJID, &m.SenderJID, &m.SenderName, &m.WAMessageID, &m.Role, &m.Content, &m.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get ai message by wa message id any chat: %w", err)
	}
	return &m, nil
}

// CountAIMessages returns the number of stored turns for a chat.
func (s *Store) CountAIMessages(ctx context.Context, chatJID string) (int64, error) {
	var n int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM ai_messages WHERE chat_jid = ?`, chatJID).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count ai messages: %w", err)
	}
	return n, nil
}

// ClearAIMessages removes the history of a chat.
func (s *Store) ClearAIMessages(ctx context.Context, chatJID string) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM ai_messages WHERE chat_jid = ?`, chatJID)
	if err != nil {
		return 0, fmt.Errorf("store: clear ai messages: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// PruneAIMessages removes turns older than the given time.
func (s *Store) PruneAIMessages(ctx context.Context, olderThan time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM ai_messages WHERE created_at < ?`, olderThan.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return 0, fmt.Errorf("store: prune ai messages: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}
