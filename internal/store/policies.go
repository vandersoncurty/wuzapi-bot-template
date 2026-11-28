package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// Policy is the access policy of a DM scope (ScopeID empty) or a group.
type Policy struct {
	Scope      string
	ScopeID    string
	AllowMode  string
	AllowUsers []string
	DenyMode   string
	DenyUsers  []string
	UpdatedBy  string
	UpdatedAt  string
}

// GetPolicy returns a stored policy.
func (s *Store) GetPolicy(ctx context.Context, scope, scopeID string) (*Policy, bool, error) {
	var p Policy
	var allowJSON, denyJSON string
	err := s.db.QueryRowContext(ctx, `
		SELECT scope, scope_id, allow_mode, allow_users, deny_mode, deny_users, updated_by, updated_at
		FROM access_policies WHERE scope = ? AND scope_id = ?`, scope, scopeID).
		Scan(&p.Scope, &p.ScopeID, &p.AllowMode, &allowJSON, &p.DenyMode, &denyJSON, &p.UpdatedBy, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("store: get policy %s/%s: %w", scope, scopeID, err)
	}
	if err := json.Unmarshal([]byte(allowJSON), &p.AllowUsers); err != nil {
		return nil, false, fmt.Errorf("store: decode allow users: %w", err)
	}
	if err := json.Unmarshal([]byte(denyJSON), &p.DenyUsers); err != nil {
		return nil, false, fmt.Errorf("store: decode deny users: %w", err)
	}
	return &p, true, nil
}

// SetPolicy inserts or replaces a policy.
func (s *Store) SetPolicy(ctx context.Context, p Policy, actor string) error {
	allow, err := json.Marshal(nonNil(p.AllowUsers))
	if err != nil {
		return fmt.Errorf("store: encode allow users: %w", err)
	}
	deny, err := json.Marshal(nonNil(p.DenyUsers))
	if err != nil {
		return fmt.Errorf("store: encode deny users: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO access_policies
			(scope, scope_id, allow_mode, allow_users, deny_mode, deny_users, updated_by, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(scope, scope_id) DO UPDATE SET
			allow_mode = excluded.allow_mode,
			allow_users = excluded.allow_users,
			deny_mode = excluded.deny_mode,
			deny_users = excluded.deny_users,
			updated_by = excluded.updated_by,
			updated_at = excluded.updated_at`,
		p.Scope, p.ScopeID, p.AllowMode, string(allow), p.DenyMode, string(deny), actor, Now())
	if err != nil {
		return fmt.Errorf("store: set policy %s/%s: %w", p.Scope, p.ScopeID, err)
	}
	return nil
}

// DeletePolicy removes an override so the default applies again.
func (s *Store) DeletePolicy(ctx context.Context, scope, scopeID string) error {
	_, err := s.db.ExecContext(ctx,
		`DELETE FROM access_policies WHERE scope = ? AND scope_id = ?`, scope, scopeID)
	if err != nil {
		return fmt.Errorf("store: delete policy %s/%s: %w", scope, scopeID, err)
	}
	return nil
}

// ListPolicies returns every stored policy.
func (s *Store) ListPolicies(ctx context.Context) ([]Policy, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT scope, scope_id, allow_mode, allow_users, deny_mode, deny_users, updated_by, updated_at
		FROM access_policies ORDER BY scope, scope_id`)
	if err != nil {
		return nil, fmt.Errorf("store: list policies: %w", err)
	}
	defer rows.Close()

	var out []Policy
	for rows.Next() {
		var p Policy
		var allowJSON, denyJSON string
		if err := rows.Scan(&p.Scope, &p.ScopeID, &p.AllowMode, &allowJSON, &p.DenyMode, &denyJSON, &p.UpdatedBy, &p.UpdatedAt); err != nil {
			return nil, fmt.Errorf("store: scan policy: %w", err)
		}
		_ = json.Unmarshal([]byte(allowJSON), &p.AllowUsers)
		_ = json.Unmarshal([]byte(denyJSON), &p.DenyUsers)
		out = append(out, p)
	}
	return out, rows.Err()
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}
