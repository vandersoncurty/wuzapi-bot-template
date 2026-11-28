package perms

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/config"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/settings"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/store"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/wuzapi"
)

// GroupInfoProvider is satisfied by the WuzAPI client.
type GroupInfoProvider interface {
	GroupInfo(ctx context.Context, groupJID string) (*wuzapi.GroupInfo, error)
}

// PolicyView is a policy plus its origin.
type PolicyView struct {
	Policy    Policy
	IsDefault bool
	UpdatedBy string
	UpdatedAt string
}

// Service authorizes senders and manages stored policies.
type Service struct {
	store    *store.Store
	settings *settings.Service
	groups   GroupInfoProvider
	admins   []string
	log      *slog.Logger
	cache    *groupCache
}

// NewService wires the permission service.
func NewService(st *store.Store, set *settings.Service, groups GroupInfoProvider, adminIDs []string, log *slog.Logger) *Service {
	return &Service{
		store:    st,
		settings: set,
		groups:   groups,
		admins:   adminIDs,
		log:      log,
		cache:    newGroupCache(5*time.Minute, 30*time.Second),
	}
}

// IsBotAdmin reports whether any JID belongs to a configured administrator.
func (s *Service) IsBotAdmin(user UserRef) bool {
	for _, admin := range s.admins {
		for _, jid := range user.JIDs {
			if config.SameIdentity(admin, jid) {
				return true
			}
		}
	}
	return false
}

// Authorize decides whether the user may use the bot in the chat.
func (s *Service) Authorize(ctx context.Context, chat ChatRef, user UserRef) (Decision, error) {
	if s.IsBotAdmin(user) {
		return Decision{Allowed: true, Reason: "bot_admin", Source: "admin"}, nil
	}

	view, err := s.PolicyFor(ctx, chat)
	if err != nil {
		return Decision{Allowed: false, Reason: "policy_error"}, err
	}
	p := view.Policy

	allowed, reason, err := p.Evaluate(user, chat.IsGroup, func() (bool, error) {
		return s.IsGroupAdmin(ctx, chat.JID, user)
	})
	decision := Decision{Allowed: allowed, Reason: reason, Policy: p, Source: view.Source()}
	if err != nil {
		// Fail closed but do not surface infrastructure errors as user errors.
		s.log.Warn("group admin lookup failed; denying access",
			"chat", chat.JID, "user", strings.Join(user.JIDs, ","), "error", err)
	}
	return decision, nil
}

// PolicyFor returns the stored policy or the configured default.
func (s *Service) PolicyFor(ctx context.Context, chat ChatRef) (PolicyView, error) {
	scope := "dm"
	if chat.IsGroup {
		scope = "chat"
	}
	scopeID := ""
	if chat.IsGroup {
		scopeID = chat.JID
	}

	stored, ok, err := s.store.GetPolicy(ctx, scope, scopeID)
	if err != nil {
		return PolicyView{}, err
	}
	if ok {
		p := Policy{
			AllowMode:  Mode(stored.AllowMode),
			AllowUsers: stored.AllowUsers,
			DenyMode:   Mode(stored.DenyMode),
			DenyUsers:  stored.DenyUsers,
		}
		p.Normalize()
		return PolicyView{Policy: p, IsDefault: false, UpdatedBy: stored.UpdatedBy, UpdatedAt: stored.UpdatedAt}, nil
	}

	p := s.defaultPolicy(ctx, chat.IsGroup)
	return PolicyView{Policy: p, IsDefault: true}, nil
}

func (s *Service) defaultPolicy(ctx context.Context, isGroup bool) Policy {
	if isGroup {
		switch s.settings.Get(ctx, "access.group.default", "") {
		case "allow_all":
			return Policy{AllowMode: ModeAll, DenyMode: ModeNone}
		case "deny_all":
			return Policy{AllowMode: ModeNone, DenyMode: ModeAll}
		default:
			return Policy{AllowMode: ModeAdmin, DenyMode: ModeNone}
		}
	}
	switch s.settings.Get(ctx, "access.dm.default", "") {
	case "allow_all":
		return Policy{AllowMode: ModeAll, DenyMode: ModeNone}
	default:
		return Policy{AllowMode: ModeNone, DenyMode: ModeAll}
	}
}

// SetPolicy stores a policy after validation.
func (s *Service) SetPolicy(ctx context.Context, chat ChatRef, p Policy, actor string) error {
	p.Normalize()
	if err := p.Validate(); err != nil {
		return err
	}
	scope := "dm"
	scopeID := ""
	if chat.IsGroup {
		scope = "chat"
		scopeID = chat.JID
	}
	stored := store.Policy{
		Scope:      scope,
		ScopeID:    scopeID,
		AllowMode:  string(p.AllowMode),
		AllowUsers: p.AllowUsers,
		DenyMode:   string(p.DenyMode),
		DenyUsers:  p.DenyUsers,
	}
	if err := s.store.SetPolicy(ctx, stored, actor); err != nil {
		return err
	}
	_ = s.store.AppendAudit(ctx, actor, "policy.set", scope+":"+scopeID, fmt.Sprintf("allow=%s users=%v deny=%s users=%v",
		p.AllowMode, p.AllowUsers, p.DenyMode, p.DenyUsers))
	return nil
}

// ResetPolicy removes the override so the default applies again.
func (s *Service) ResetPolicy(ctx context.Context, chat ChatRef, actor string) error {
	scope, scopeID := "dm", ""
	if chat.IsGroup {
		scope, scopeID = "chat", chat.JID
	}
	if err := s.store.DeletePolicy(ctx, scope, scopeID); err != nil {
		return err
	}
	_ = s.store.AppendAudit(ctx, actor, "policy.reset", scope+":"+scopeID, "")
	return nil
}

// IsGroupAdmin checks the cached participant list.
func (s *Service) IsGroupAdmin(ctx context.Context, groupJID string, user UserRef) (bool, error) {
	entry, err := s.groupEntry(ctx, groupJID)
	if err != nil {
		return false, err
	}
	for _, jid := range user.JIDs {
		jid = strings.ToLower(jid)
		if _, ok := entry.admins[jid]; ok {
			return true, nil
		}
		if _, ok := entry.admins[config.JIDUser(jid)]; ok {
			return true, nil
		}
	}
	return false, nil
}

// GroupTitle returns the group subject, if known.
func (s *Service) GroupTitle(ctx context.Context, groupJID string) (string, error) {
	entry, err := s.groupEntry(ctx, groupJID)
	if err != nil {
		return "", err
	}
	return entry.title, nil
}

func (s *Service) groupEntry(ctx context.Context, groupJID string) (*cacheEntry, error) {
	if entry := s.cache.get(groupJID); entry != nil {
		return entry, entry.err
	}
	info, err := s.groups.GroupInfo(ctx, groupJID)
	entry := &cacheEntry{admins: map[string]struct{}{}, err: err}
	if err != nil {
		s.cache.put(groupJID, entry, false)
		return entry, err
	}
	entry.title = info.Name
	for _, p := range info.Participants {
		if !p.IsAdmin && !p.IsSuperAdmin {
			continue
		}
		jid := strings.ToLower(p.JID)
		entry.admins[jid] = struct{}{}
		entry.admins[config.JIDUser(jid)] = struct{}{}
	}
	s.cache.put(groupJID, entry, true)
	return entry, nil
}

// ListUserRoles returns all roles the user belongs to.
func (s *Service) ListUserRoles(ctx context.Context, userJID string) ([]store.Role, error) {
	return s.store.ListUserRoles(ctx, userJID)
}

// AuthorizeAction checks whether the user may perform a specific action
// (e.g. "use_module:ping", "use_config"). Permissions are role-based and sum
// up across all roles the user belongs to (Discord-style). The bot
// administrator always bypasses every check.
func (s *Service) AuthorizeAction(ctx context.Context, user UserRef, action string) (bool, string, error) {
	if s.IsBotAdmin(user) {
		return true, "bot_admin", nil
	}

	roles, err := s.store.ListUserRoles(ctx, user.JID)
	if err != nil {
		return false, "role_lookup_error", err
	}
	if len(roles) == 0 {
		return false, "no_roles", nil
	}

	for _, role := range roles {
		allowed, err := s.store.GetRoleRule(ctx, role.ID, action)
		if err != nil {
			return false, "role_rule_error", err
		}
		if allowed {
			return true, "role:" + role.ID, nil
		}
	}

	return false, "no_permission", nil
}

// CreateRole creates or updates a permission role.
func (s *Service) CreateRole(ctx context.Context, role store.Role, actor string) error {
	if err := s.store.CreateRole(ctx, role); err != nil {
		return err
	}
	_ = s.store.AppendAudit(ctx, actor, "role.create", role.ID, role.Name)
	return nil
}

// DeleteRole removes a role.
func (s *Service) DeleteRole(ctx context.Context, id, actor string) error {
	if err := s.store.DeleteRole(ctx, id); err != nil {
		return err
	}
	_ = s.store.AppendAudit(ctx, actor, "role.delete", id, "")
	return nil
}

// AddRoleMember adds a user to a role.
func (s *Service) AddRoleMember(ctx context.Context, roleID, userJID, actor string) error {
	if err := s.store.AddRoleMember(ctx, roleID, userJID); err != nil {
		return err
	}
	_ = s.store.AppendAudit(ctx, actor, "role.member.add", roleID, userJID)
	return nil
}

// RemoveRoleMember removes a user from a role.
func (s *Service) RemoveRoleMember(ctx context.Context, roleID, userJID, actor string) error {
	if err := s.store.RemoveRoleMember(ctx, roleID, userJID); err != nil {
		return err
	}
	_ = s.store.AppendAudit(ctx, actor, "role.member.remove", roleID, userJID)
	return nil
}

// SetRoleRule sets a permission rule for a role/action pair.
func (s *Service) SetRoleRule(ctx context.Context, roleID, action string, allowed bool, actor string) error {
	if err := s.store.SetRoleRule(ctx, roleID, action, allowed); err != nil {
		return err
	}
	_ = s.store.AppendAudit(ctx, actor, "role.rule.set", roleID+":"+action, fmt.Sprintf("allowed=%v", allowed))
	return nil
}

// EnsureDefaultRoles creates the default roles (owner, admin, all) if they
// don't exist yet. Called at startup.
func (s *Service) EnsureDefaultRoles(ctx context.Context, actor string) error {
	defaults := []struct {
		id          string
		name        string
		description string
	}{
		{id: "owner", name: "Dono", description: "Todas as permissões. O admin do bot é membro por padrão."},
		{id: "admin", name: "Administradores", description: "Administradores do grupo WhatsApp (resolvido automaticamente)."},
		{id: "all", name: "@everyone", description: "Todos os membros do grupo."},
	}

	for _, d := range defaults {
		exists, err := s.store.GetRole(ctx, d.id)
		if err != nil {
			return err
		}
		if exists != nil {
			continue
		}
		if err := s.store.CreateRole(ctx, store.Role{
			ID:          d.id,
			Name:        d.name,
			Description: d.description,
			CreatedAt:   store.Now(),
		}); err != nil {
			return err
		}
	}

	// Ensure the bot admin is a member of the owner role.
	for _, adminID := range s.admins {
		if err := s.store.AddRoleMember(ctx, "owner", adminID); err != nil {
			return err
		}
	}

	_ = s.store.AppendAudit(ctx, actor, "role.defaults.create", "", "")
	return nil
}

// Source labels the policy origin.
func (v PolicyView) Source() string {
	if v.IsDefault {
		return "default"
	}
	return "stored"
}

// Summary renders a compact policy description.
func (p Policy) Summary() string {
	var b strings.Builder
	b.WriteString("allow=")
	b.WriteString(string(p.AllowMode))
	if len(p.AllowUsers) > 0 {
		b.WriteString(" [")
		b.WriteString(strings.Join(p.AllowUsers, ", "))
		b.WriteString("]")
	}
	b.WriteString(" deny=")
	b.WriteString(string(p.DenyMode))
	if len(p.DenyUsers) > 0 {
		b.WriteString(" [")
		b.WriteString(strings.Join(p.DenyUsers, ", "))
		b.WriteString("]")
	}
	return b.String()
}

type cacheEntry struct {
	admins map[string]struct{}
	title  string
	err    error
	at     time.Time
}

type groupCache struct {
	mu      sync.Mutex
	entries map[string]*cacheEntry
	ttl     time.Duration
	errTTL  time.Duration
}

func newGroupCache(ttl, errTTL time.Duration) *groupCache {
	return &groupCache{entries: map[string]*cacheEntry{}, ttl: ttl, errTTL: errTTL}
}

func (c *groupCache) get(key string) *cacheEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		return nil
	}
	ttl := c.ttl
	if entry.err != nil {
		ttl = c.errTTL
	}
	if time.Since(entry.at) > ttl {
		delete(c.entries, key)
		return nil
	}
	return entry
}

func (c *groupCache) put(key string, entry *cacheEntry, success bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry.at = time.Now()
	if !success {
		entry.err = errors.New("group info unavailable")
	}
	c.entries[key] = entry
}
