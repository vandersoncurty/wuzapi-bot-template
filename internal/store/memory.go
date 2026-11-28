package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Fact is one durable memory item.
type Fact struct {
	ID        int64
	Scope     string
	ScopeID   string
	Fact      string
	CreatedAt string
}

// GetMemoryPersonality returns the personality block for a scope.
func (s *Store) GetMemoryPersonality(ctx context.Context, scope, scopeID string) (string, bool, error) {
	var personality string
	err := s.db.QueryRowContext(ctx,
		`SELECT personality FROM memory_docs WHERE scope = ? AND scope_id = ?`, scope, scopeID).
		Scan(&personality)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("store: get personality %s/%s: %w", scope, scopeID, err)
	}
	return personality, true, nil
}

// SetMemoryPersonality inserts or replaces the personality block.
func (s *Store) SetMemoryPersonality(ctx context.Context, scope, scopeID, personality string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO memory_docs (scope, scope_id, personality, updated_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(scope, scope_id) DO UPDATE SET
			personality = excluded.personality,
			updated_at = excluded.updated_at`,
		scope, scopeID, personality, Now())
	if err != nil {
		return fmt.Errorf("store: set personality %s/%s: %w", scope, scopeID, err)
	}
	return nil
}

// AddFact inserts a fact, ignoring duplicates. It reports whether a row was
// actually inserted.
func (s *Store) AddFact(ctx context.Context, scope, scopeID, fact string) (bool, error) {
	res, err := s.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO memory_facts (scope, scope_id, fact, created_at)
		VALUES (?, ?, ?, ?)`, scope, scopeID, fact, Now())
	if err != nil {
		return false, fmt.Errorf("store: add fact %s/%s: %w", scope, scopeID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, nil
	}
	return n > 0, nil
}

// ListFacts returns up to limit facts in chronological order (oldest first).
func (s *Store) ListFacts(ctx context.Context, scope, scopeID string, limit int) ([]Fact, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, scope, scope_id, fact, created_at FROM (
			SELECT id, scope, scope_id, fact, created_at
			FROM memory_facts WHERE scope = ? AND scope_id = ?
			ORDER BY id DESC LIMIT ?
		) ORDER BY id ASC`, scope, scopeID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list facts %s/%s: %w", scope, scopeID, err)
	}
	defer rows.Close()

	var out []Fact
	for rows.Next() {
		var f Fact
		if err := rows.Scan(&f.ID, &f.Scope, &f.ScopeID, &f.Fact, &f.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan fact: %w", err)
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// GetFact returns one fact by id.
func (s *Store) GetFact(ctx context.Context, id int64) (*Fact, error) {
	var f Fact
	err := s.db.QueryRowContext(ctx, `
		SELECT id, scope, scope_id, fact, created_at FROM memory_facts WHERE id = ?`, id).
		Scan(&f.ID, &f.Scope, &f.ScopeID, &f.Fact, &f.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get fact %d: %w", id, err)
	}
	return &f, nil
}

// DeleteFact removes one fact by id.
func (s *Store) DeleteFact(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM memory_facts WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete fact %d: %w", id, err)
	}
	return nil
}

// ClearFacts removes all facts of a scope.
func (s *Store) ClearFacts(ctx context.Context, scope, scopeID string) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM memory_facts WHERE scope = ? AND scope_id = ?`, scope, scopeID)
	if err != nil {
		return 0, fmt.Errorf("store: clear facts %s/%s: %w", scope, scopeID, err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// TrimFacts keeps only the newest max facts of a scope.
func (s *Store) TrimFacts(ctx context.Context, scope, scopeID string, max int) error {
	if max < 0 {
		max = 0
	}
	_, err := s.db.ExecContext(ctx, `
		DELETE FROM memory_facts
		WHERE scope = ? AND scope_id = ? AND id NOT IN (
			SELECT id FROM memory_facts
			WHERE scope = ? AND scope_id = ?
			ORDER BY id DESC LIMIT ?
		)`, scope, scopeID, scope, scopeID, max)
	if err != nil {
		return fmt.Errorf("store: trim facts %s/%s: %w", scope, scopeID, err)
	}
	return nil
}

// CountFacts returns the number of facts in a scope.
func (s *Store) CountFacts(ctx context.Context, scope, scopeID string) (int64, error) {
	var n int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM memory_facts WHERE scope = ? AND scope_id = ?`, scope, scopeID).
		Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count facts: %w", err)
	}
	return n, nil
}

// ListParticipantIDs returns the user JIDs with memory in a group.
func (s *Store) ListParticipantIDs(ctx context.Context, groupJID string) ([]string, error) {
	prefix := groupJID + "|"
	rows, err := s.db.QueryContext(ctx, `
		SELECT DISTINCT scope_id FROM memory_facts
		WHERE scope = 'participant' AND substr(scope_id, 1, length(?)) = ?
		ORDER BY scope_id`, prefix, prefix)
	if err != nil {
		return nil, fmt.Errorf("store: list participant ids: %w", err)
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var scopeID string
		if err := rows.Scan(&scopeID); err != nil {
			return nil, fmt.Errorf("store: scan participant id: %w", err)
		}
		out = append(out, scopeID[len(prefix):])
	}
	return out, rows.Err()
}

// DeleteParticipantMemory removes all memory of a participant in a group.
func (s *Store) DeleteParticipantMemory(ctx context.Context, groupJID, userJID string) error {
	scopeID := groupJID + "|" + userJID
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM memory_facts WHERE scope = 'participant' AND scope_id = ?`, scopeID)
	if err != nil {
		return fmt.Errorf("store: delete participant memory: %w", err)
	}
	return nil
}
