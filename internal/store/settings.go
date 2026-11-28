package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Setting is one stored override.
type Setting struct {
	Scope     string
	ScopeID   string
	Key       string
	Value     string
	UpdatedAt string
}

// GetSetting returns a single override.
func (s *Store) GetSetting(ctx context.Context, scope, scopeID, key string) (string, bool, error) {
	var value string
	err := s.db.QueryRowContext(ctx,
		`SELECT value FROM settings WHERE scope = ? AND scope_id = ? AND key = ?`,
		scope, scopeID, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("store: get setting %s/%s/%s: %w", scope, scopeID, key, err)
	}
	return value, true, nil
}

// SetSetting inserts or replaces an override.
func (s *Store) SetSetting(ctx context.Context, scope, scopeID, key, value string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO settings (scope, scope_id, key, value, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(scope, scope_id, key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		scope, scopeID, key, value, Now())
	if err != nil {
		return fmt.Errorf("store: set setting %s/%s/%s: %w", scope, scopeID, key, err)
	}
	return nil
}

// DeleteSetting removes an override. It is not an error when absent.
func (s *Store) DeleteSetting(ctx context.Context, scope, scopeID, key string) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM settings WHERE scope = ? AND scope_id = ? AND key = ?`,
		scope, scopeID, key)
	if err != nil {
		return fmt.Errorf("store: delete setting %s/%s/%s: %w", scope, scopeID, key, err)
	}
	return nil
}

// ListSettings returns every override for a scope.
func (s *Store) ListSettings(ctx context.Context, scope, scopeID string) ([]Setting, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT scope, scope_id, key, value, updated_at
		FROM settings WHERE scope = ? AND scope_id = ? ORDER BY key`,
		scope, scopeID)
	if err != nil {
		return nil, fmt.Errorf("store: list settings: %w", err)
	}
	defer rows.Close()

	var out []Setting
	for rows.Next() {
		var v Setting
		if err := rows.Scan(&v.Scope, &v.ScopeID, &v.Key, &v.Value, &v.UpdatedAt); err != nil {
			return nil, fmt.Errorf("store: scan setting: %w", err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// DeleteSettingsForChat removes all overrides of a chat (used when a chat is
// forgotten from the panel).
func (s *Store) DeleteSettingsForChat(ctx context.Context, chatJID string) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM settings WHERE scope = 'chat' AND scope_id = ?`, chatJID)
	if err != nil {
		return fmt.Errorf("store: delete chat settings: %w", err)
	}
	return nil
}
