// Package perms implements the chat access policy. The bot administrator is
// always allowed; everyone else is subject to the policy of the chat.
package perms

import (
	"strings"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/config"
)

// Mode is an allow/deny rule selector.
type Mode string

const (
	ModeAll   Mode = "all"
	ModeAdmin Mode = "admin"
	ModeUsers Mode = "users"
	ModeNone  Mode = "none"
)

// Policy is the access policy of one scope.
type Policy struct {
	AllowMode  Mode
	AllowUsers []string
	DenyMode   Mode
	DenyUsers  []string
}

// Normalize fills empty modes with safe defaults and lowercases identifiers.
func (p *Policy) Normalize() {
	if p.AllowMode == "" {
		p.AllowMode = ModeNone
	}
	if p.DenyMode == "" {
		p.DenyMode = ModeNone
	}
	p.AllowUsers = normalizeList(p.AllowUsers)
	p.DenyUsers = normalizeList(p.DenyUsers)
}

// Validate checks that every mode is known.
func (p Policy) Validate() error {
	switch p.AllowMode {
	case ModeAll, ModeAdmin, ModeUsers, ModeNone:
	default:
		return errInvalidMode("allow", string(p.AllowMode))
	}
	switch p.DenyMode {
	case ModeAll, ModeUsers, ModeNone:
	default:
		return errInvalidMode("deny", string(p.DenyMode))
	}
	return nil
}

// Decision is the result of an authorization check.
type Decision struct {
	Allowed bool
	Reason  string
	Policy  Policy
	Source  string
}

// UserRef identifies a sender by every JID form available in the event.
type UserRef struct {
	JIDs []string
	JID  string
	Name string
}

// NewUserRef deduplicates and normalizes the provided JIDs.
func NewUserRef(jids ...string) UserRef {
	seen := make(map[string]struct{}, len(jids))
	out := make([]string, 0, len(jids))
	for _, jid := range jids {
		jid = strings.ToLower(strings.TrimSpace(jid))
		if jid == "" {
			continue
		}
		if _, ok := seen[jid]; ok {
			continue
		}
		seen[jid] = struct{}{}
		out = append(out, jid)
	}
	ref := UserRef{JIDs: out}
	if len(out) > 0 {
		ref.JID = out[0]
	}
	return ref
}

// Matches reports whether the user matches an identifier list.
func (u UserRef) Matches(list []string) bool {
	for _, candidate := range u.JIDs {
		for _, item := range list {
			if config.SameIdentity(candidate, item) {
				return true
			}
		}
	}
	return false
}

// ChatRef identifies the chat being authorized.
type ChatRef struct {
	JID     string
	IsGroup bool
}

// Evaluate applies the policy. isGroupAdmin is only called when needed.
func (p Policy) Evaluate(user UserRef, isGroup bool, isGroupAdmin func() (bool, error)) (bool, string, error) {
	p.Normalize()

	if p.DenyMode == ModeAll {
		if user.Matches(p.AllowUsers) {
			return true, "deny_all_exception", nil
		}
		return false, "deny_all", nil
	}
	if user.Matches(p.DenyUsers) {
		return false, "deny_user", nil
	}

	switch p.AllowMode {
	case ModeAll:
		return true, "allow_all", nil
	case ModeUsers:
		if user.Matches(p.AllowUsers) {
			return true, "allow_user", nil
		}
		return false, "not_in_allow_list", nil
	case ModeAdmin:
		if !isGroup {
			return false, "admin_mode_outside_group", nil
		}
		ok, err := isGroupAdmin()
		if err != nil {
			return false, "group_info_unavailable", err
		}
		if ok {
			return true, "group_admin", nil
		}
		return false, "not_group_admin", nil
	default:
		return false, "allow_none", nil
	}
}

func normalizeList(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, item := range in {
		item = strings.ToLower(strings.TrimSpace(item))
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		out = append(out, item)
	}
	return out
}

type invalidModeError struct {
	kind  string
	value string
}

func (e *invalidModeError) Error() string {
	return "invalid " + e.kind + " mode: " + e.value
}

func errInvalidMode(kind, value string) error { return &invalidModeError{kind: kind, value: value} }
