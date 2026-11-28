// Package store

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// Role is a permission role (Discord-style).
type Role struct {
	ID          string
	Name        string
	Description string
	CreatedAt   string
}

// RoleMember is a user membership in a role.
type RoleMember struct {
	RoleID  string
	UserJID string
}

// RoleRule is a permission rule for a role/action pair.
type RoleRule struct {
	RoleID  string
	Action  string
	Allowed bool
}

// CreateRole inserts a new permission role.
func (s *Store) CreateRole(ctx context.Context, role Role) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO permission_roles (id, name, description, created_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name = excluded.name,
			description = excluded.description`,
		role.ID, role.Name, role.Description, role.CreatedAt)
	if err != nil {
		return fmt.Errorf("store: create role %s: %w", role.ID, err)
	}
	return nil
}

// GetRole returns a role by id.
func (s *Store) GetRole(ctx context.Context, id string) (*Role, error) {
	var r Role
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, description, created_at FROM permission_roles WHERE id = ?`, id).
		Scan(&r.ID, &r.Name, &r.Description, &r.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: get role %s: %w", id, err)
	}
	return &r, nil
}

// ListRoles returns all permission roles.
func (s *Store) ListRoles(ctx context.Context) ([]Role, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, description, created_at FROM permission_roles ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("store: list roles: %w", err)
	}
	defer rows.Close()

	var out []Role
	for rows.Next() {
		var r Role
		if err := rows.Scan(&r.ID, &r.Name, &r.Description, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan role: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// DeleteRole removes a role and its members/rules.
func (s *Store) DeleteRole(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM permission_roles WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: delete role %s: %w", id, err)
	}
	return nil
}

// AddRoleMember adds a user to a role.
func (s *Store) AddRoleMember(ctx context.Context, roleID, userJID string) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO permission_role_members (role_id, user_jid)
		VALUES (?, ?)
		ON CONFLICT(role_id, user_jid) DO NOTHING`, roleID, userJID)
	if err != nil {
		return fmt.Errorf("store: add role member %s/%s: %w", roleID, userJID, err)
	}
	return nil
}

// RemoveRoleMember removes a user from a role.
func (s *Store) RemoveRoleMember(ctx context.Context, roleID, userJID string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM permission_role_members WHERE role_id = ? AND user_jid = ?`, roleID, userJID)
	if err != nil {
		return fmt.Errorf("store: remove role member %s/%s: %w", roleID, userJID, err)
	}
	return nil
}

// ListRoleMembers returns all users in a role.
func (s *Store) ListRoleMembers(ctx context.Context, roleID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT user_jid FROM permission_role_members WHERE role_id = ? ORDER BY user_jid`, roleID)
	if err != nil {
		return nil, fmt.Errorf("store: list role members %s: %w", roleID, err)
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var jid string
		if err := rows.Scan(&jid); err != nil {
			return nil, fmt.Errorf("store: scan role member: %w", err)
		}
		out = append(out, jid)
	}
	return out, rows.Err()
}

// ListUserRoles returns all roles a user belongs to.
func (s *Store) ListUserRoles(ctx context.Context, userJID string) ([]Role, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT r.id, r.name, r.description, r.created_at
		FROM permission_roles r
		JOIN permission_role_members m ON m.role_id = r.id
		WHERE m.user_jid = ?
		ORDER BY r.id`, userJID)
	if err != nil {
		return nil, fmt.Errorf("store: list user roles %s: %w", userJID, err)
	}
	defer rows.Close()

	var out []Role
	for rows.Next() {
		var r Role
		if err := rows.Scan(&r.ID, &r.Name, &r.Description, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan role: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SetRoleRule sets a permission rule for a role/action pair.
func (s *Store) SetRoleRule(ctx context.Context, roleID, action string, allowed bool) error {
	val := 0
	if allowed {
		val = 1
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO permission_role_rules (role_id, action, allowed)
		VALUES (?, ?, ?)
		ON CONFLICT(role_id, action) DO UPDATE SET allowed = excluded.allowed`,
		roleID, action, val)
	if err != nil {
		return fmt.Errorf("store: set role rule %s/%s: %w", roleID, action, err)
	}
	return nil
}

// GetRoleRule returns the permission rule for a role/action pair.
func (s *Store) GetRoleRule(ctx context.Context, roleID, action string) (bool, error) {
	var allowed int
	err := s.db.QueryRowContext(ctx,
		`SELECT allowed FROM permission_role_rules WHERE role_id = ? AND action = ?`, roleID, action).
		Scan(&allowed)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: get role rule %s/%s: %w", roleID, action, err)
	}
	return allowed == 1, nil
}

// ListRoleRules returns all permission rules for a role.
func (s *Store) ListRoleRules(ctx context.Context, roleID string) ([]RoleRule, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT action, allowed FROM permission_role_rules WHERE role_id = ? ORDER BY action`, roleID)
	if err != nil {
		return nil, fmt.Errorf("store: list role rules %s: %w", roleID, err)
	}
	defer rows.Close()

	var out []RoleRule
	for rows.Next() {
		var r RoleRule
		var allowed int
		r.RoleID = roleID
		if err := rows.Scan(&r.Action, &allowed); err != nil {
			return nil, fmt.Errorf("store: scan role rule: %w", err)
		}
		r.Allowed = allowed == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListAllRoleRules returns every role with its rules (for the panel matrix).
func (s *Store) ListAllRoleRules(ctx context.Context) (map[string][]RoleRule, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT role_id, action, allowed FROM permission_role_rules ORDER BY role_id, action`)
	if err != nil {
		return nil, fmt.Errorf("store: list all role rules: %w", err)
	}
	defer rows.Close()

	out := make(map[string][]RoleRule)
	for rows.Next() {
		var roleID, action string
		var allowed int
		if err := rows.Scan(&roleID, &action, &allowed); err != nil {
			return nil, fmt.Errorf("store: scan role rule: %w", err)
		}
		out[roleID] = append(out[roleID], RoleRule{RoleID: roleID, Action: action, Allowed: allowed == 1})
	}
	return out, rows.Err()
}
