package web

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	aisvc "github.com/vandersoncurty/wuzapi-bot-template/internal/ai"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/config"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/module"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/perms"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/settings"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/store"
)

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	data := s.baseData(r, "Dashboard", "dashboard")
	ctx := r.Context()

	if stats, err := s.store.Stats(ctx); err == nil {
		data.Stats = stats
	} else {
		data.Error = "Falha ao ler estatísticas: " + err.Error()
	}

	for _, mod := range s.registry.Modules() {
		data.Modules = append(data.Modules, moduleView{
			ID:          mod.ID(),
			Name:        mod.Name(),
			Command:     mod.Command(),
			Description: mod.Description(),
			Enabled:     s.settings.GetBool(ctx, module.EnabledKey(mod.ID()), ""),
		})
	}
	data.AIConfigured = s.ai.Configured()
	data.AIModel = s.settings.Get(ctx, "ai.model", "")
	data.SoulSource = s.ai.SoulSource()

	statusCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if status, err := s.client.SessionStatus(statusCtx); err != nil {
		data.SessionErr = err.Error()
	} else {
		data.Session = status
	}

	if audit, err := s.store.ListAudit(ctx, 10); err == nil {
		data.Audit = audit
	}
	if dm, err := s.perms.PolicyFor(ctx, perms.ChatRef{IsGroup: false}); err == nil {
		data.DM = dm
	}
	s.render(w, "dashboard.html", data)
}

func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request) {
	data := s.baseData(r, "Configurações globais", "settings")
	items, err := s.settings.EffectiveBot(r.Context())
	if err != nil {
		data.Error = err.Error()
	}
	data.Settings = items
	s.render(w, "settings.html", data)
}

func (s *Server) settingsSave(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		http.Error(w, "invalid csrf", http.StatusForbidden)
		return
	}
	if key := strings.ToLower(strings.TrimSpace(r.FormValue("reset"))); key != "" {
		if def, ok := s.settings.Registry().Get(key); !ok || def.Level != settings.LevelBot {
			redirectErr(w, r, "/settings", "Chave inválida.")
			return
		}
		if err := s.settings.Unset(r.Context(), key, ""); err != nil {
			redirectErr(w, r, "/settings", err.Error())
			return
		}
		_ = s.store.AppendAudit(r.Context(), "panel", "setting.reset", key, "")
		redirectMsg(w, r, "/settings", "Chave restaurada para o padrão.")
		return
	}
	if err := s.saveSettings(r, "", false); err != nil {
		redirectErr(w, r, "/settings", err.Error())
		return
	}
	redirectMsg(w, r, "/settings", "Configurações globais salvas.")
}

func (s *Server) settingsReset(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		http.Error(w, "invalid csrf", http.StatusForbidden)
		return
	}
	key := strings.ToLower(strings.TrimSpace(r.FormValue("key")))
	def, ok := s.settings.Registry().Get(key)
	if !ok || def.Level != settings.LevelBot {
		redirectErr(w, r, "/settings", "Chave inválida.")
		return
	}
	if err := s.settings.Unset(r.Context(), key, ""); err != nil {
		redirectErr(w, r, "/settings", err.Error())
		return
	}
	_ = s.store.AppendAudit(r.Context(), "panel", "setting.reset", key, "")
	redirectMsg(w, r, "/settings", "Chave restaurada para o padrão.")
}

func (s *Server) saveSettings(r *http.Request, chatID string, isGroup bool) error {
	var items []settings.Effective
	var err error
	if chatID == "" {
		items, err = s.settings.EffectiveBot(r.Context())
	} else {
		items, err = s.settings.EffectiveChat(r.Context(), chatID, isGroup)
	}
	if err != nil {
		return err
	}
	for _, item := range items {
		if !item.Editable {
			continue
		}
		field := "f_" + item.Def.Key
		values, exists := r.Form[field]
		if !exists || len(values) == 0 {
			continue
		}
		raw := values[0]
		if raw == item.Value {
			continue
		}
		if err := s.settings.Set(r.Context(), item.Def.Key, chatID, raw); err != nil {
			return fmt.Errorf("%s: %w", item.Def.Key, err)
		}
		_ = s.store.AppendAudit(r.Context(), "panel", "setting.set", item.Def.Key, raw)
	}
	return nil
}

func (s *Server) chatsPage(w http.ResponseWriter, r *http.Request) {
	data := s.baseData(r, "Chats", "chats")
	ctx := r.Context()
	chats, err := s.store.ListChats(ctx, 300, 0)
	if err != nil {
		data.Error = err.Error()
	}
	for _, chat := range chats {
		row := chatRow{Chat: chat}
		if view, err := s.perms.PolicyFor(ctx, perms.ChatRef{JID: chat.JID, IsGroup: chat.IsGroup}); err == nil {
			row.Policy = view.Policy.Summary()
		}
		data.Chats = append(data.Chats, row)
	}
	s.render(w, "chats.html", data)
}

func (s *Server) chatPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	jid := r.PathValue("jid")
	chat, err := s.store.GetChat(ctx, jid)
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return
	}
	if chat == nil {
		http.NotFound(w, r)
		return
	}
	data := s.baseData(r, "Chat", "chats")
	data.Chat = chat
	data.IsGroup = chat.IsGroup

	items, err := s.settings.EffectiveChat(ctx, chat.JID, chat.IsGroup)
	if err != nil {
		data.Error = err.Error()
	}
	data.Settings = items

	if view, err := s.perms.PolicyFor(ctx, perms.ChatRef{JID: chat.JID, IsGroup: chat.IsGroup}); err == nil {
		data.Policy = view
	}

	if personality, err := s.ai.Personality(ctx, chat.JID, chat.IsGroup); err == nil {
		data.Personality = personality
	}

	if chat.IsGroup {
		if facts, err := s.store.ListFacts(ctx, string(aisvc.ScopeChat), chat.JID, 500); err == nil {
			data.Facts = facts
		}
		ids, err := s.store.ListParticipantIDs(ctx, chat.JID)
		if err != nil {
			data.Error = err.Error()
		}
		for _, id := range ids {
			facts, err := s.store.ListFacts(ctx, string(aisvc.ScopeParticipant), chat.JID+"|"+id, 200)
			if err != nil {
				continue
			}
			data.Participants = append(data.Participants, participantFacts{JID: id, Facts: facts})
		}
	} else {
		if facts, err := s.store.ListFacts(ctx, string(aisvc.ScopeDM), chat.JID, 500); err == nil {
			data.Facts = facts
		}
	}

	if history, err := s.store.ListAIMessages(ctx, chat.JID, 20); err == nil {
		data.History = history
	}
	s.render(w, "chat.html", data)
}

func (s *Server) chatSettingsSave(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		http.Error(w, "invalid csrf", http.StatusForbidden)
		return
	}
	chat := s.chatFromPath(w, r)
	if chat == nil {
		return
	}
	if key := strings.ToLower(strings.TrimSpace(r.FormValue("reset"))); key != "" {
		if def, ok := s.settings.Registry().Get(key); !ok || def.Level != settings.LevelChat {
			redirectErr(w, r, "/chats/"+url.PathEscape(chat.JID), "Chave inválida.")
			return
		}
		if err := s.settings.Unset(r.Context(), key, chat.JID); err != nil {
			redirectErr(w, r, "/chats/"+url.PathEscape(chat.JID), err.Error())
			return
		}
		_ = s.store.AppendAudit(r.Context(), "panel", "setting.reset", key, chat.JID)
		redirectMsg(w, r, "/chats/"+url.PathEscape(chat.JID), "Chave restaurada.")
		return
	}
	if err := s.saveSettings(r, chat.JID, chat.IsGroup); err != nil {
		redirectErr(w, r, "/chats/"+url.PathEscape(chat.JID), err.Error())
		return
	}
	redirectMsg(w, r, "/chats/"+url.PathEscape(chat.JID), "Configurações do chat salvas.")
}

func (s *Server) chatSettingsReset(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		http.Error(w, "invalid csrf", http.StatusForbidden)
		return
	}
	chat := s.chatFromPath(w, r)
	if chat == nil {
		return
	}
	key := strings.ToLower(strings.TrimSpace(r.FormValue("key")))
	def, ok := s.settings.Registry().Get(key)
	if !ok || def.Level != settings.LevelChat {
		redirectErr(w, r, "/chats/"+url.PathEscape(chat.JID), "Chave inválida.")
		return
	}
	if err := s.settings.Unset(r.Context(), key, chat.JID); err != nil {
		redirectErr(w, r, "/chats/"+url.PathEscape(chat.JID), err.Error())
		return
	}
	_ = s.store.AppendAudit(r.Context(), "panel", "setting.reset", key, chat.JID)
	redirectMsg(w, r, "/chats/"+url.PathEscape(chat.JID), "Chave restaurada.")
}

func (s *Server) chatPolicySave(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		http.Error(w, "invalid csrf", http.StatusForbidden)
		return
	}
	chat := s.chatFromPath(w, r)
	if chat == nil {
		return
	}
	if err := s.savePolicy(r, perms.ChatRef{JID: chat.JID, IsGroup: chat.IsGroup}); err != nil {
		redirectErr(w, r, "/chats/"+url.PathEscape(chat.JID), err.Error())
		return
	}
	redirectMsg(w, r, "/chats/"+url.PathEscape(chat.JID), "Política atualizada.")
}

func (s *Server) chatPersonalitySave(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		http.Error(w, "invalid csrf", http.StatusForbidden)
		return
	}
	chat := s.chatFromPath(w, r)
	if chat == nil {
		return
	}
	text := r.FormValue("personality")
	if err := s.ai.SetPersonality(r.Context(), chat.JID, chat.IsGroup, text); err != nil {
		redirectErr(w, r, "/chats/"+url.PathEscape(chat.JID), err.Error())
		return
	}
	_ = s.store.AppendAudit(r.Context(), "panel", "memory.personality", chat.JID, "")
	redirectMsg(w, r, "/chats/"+url.PathEscape(chat.JID), "Personalidade atualizada.")
}

func (s *Server) chatFactAdd(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		http.Error(w, "invalid csrf", http.StatusForbidden)
		return
	}
	chat := s.chatFromPath(w, r)
	if chat == nil {
		return
	}
	scope := aisvc.MemoryScope(strings.ToLower(strings.TrimSpace(r.FormValue("scope"))))
	user := strings.TrimSpace(r.FormValue("user"))
	fact := strings.TrimSpace(r.FormValue("fact"))
	if fact == "" {
		redirectErr(w, r, "/chats/"+url.PathEscape(chat.JID), "O fato está vazio.")
		return
	}

	if !chat.IsGroup {
		scope = aisvc.ScopeDM
	}
	switch scope {
	case aisvc.ScopeChat, aisvc.ScopeParticipant:
		if !chat.IsGroup {
			redirectErr(w, r, "/chats/"+url.PathEscape(chat.JID), "Escopo inválido para DM.")
			return
		}
	case aisvc.ScopeDM:
		if chat.IsGroup {
			redirectErr(w, r, "/chats/"+url.PathEscape(chat.JID), "Escopo DM não se aplica a grupo.")
			return
		}
	default:
		redirectErr(w, r, "/chats/"+url.PathEscape(chat.JID), "Escopo inválido.")
		return
	}
	if scope == aisvc.ScopeParticipant {
		jid, err := config.NormalizeJID(user)
		if err != nil {
			redirectErr(w, r, "/chats/"+url.PathEscape(chat.JID), "Usuário inválido: "+err.Error())
			return
		}
		user = jid
	}

	inserted, err := s.ai.AddFact(r.Context(), chat.JID, chat.IsGroup, scope, user, fact)
	if err != nil {
		redirectErr(w, r, "/chats/"+url.PathEscape(chat.JID), err.Error())
		return
	}
	if !inserted {
		redirectMsg(w, r, "/chats/"+url.PathEscape(chat.JID), "O fato já existia.")
		return
	}
	_ = s.store.AppendAudit(r.Context(), "panel", "memory.fact.add", chat.JID, fact)
	redirectMsg(w, r, "/chats/"+url.PathEscape(chat.JID), "Fato adicionado.")
}

func (s *Server) chatFactDelete(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		http.Error(w, "invalid csrf", http.StatusForbidden)
		return
	}
	chat := s.chatFromPath(w, r)
	if chat == nil {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		redirectErr(w, r, "/chats/"+url.PathEscape(chat.JID), "Fato inválido.")
		return
	}
	if err := s.ai.DeleteFact(r.Context(), id); err != nil {
		redirectErr(w, r, "/chats/"+url.PathEscape(chat.JID), err.Error())
		return
	}
	_ = s.store.AppendAudit(r.Context(), "panel", "memory.fact.delete", chat.JID, strconv.FormatInt(id, 10))
	redirectMsg(w, r, "/chats/"+url.PathEscape(chat.JID), "Fato removido.")
}

func (s *Server) policiesPage(w http.ResponseWriter, r *http.Request) {
	data := s.baseData(r, "Permissões", "policies")
	ctx := r.Context()

	if dm, err := s.perms.PolicyFor(ctx, perms.ChatRef{IsGroup: false}); err == nil {
		data.DM = dm
	}
	data.GroupDefault = s.settings.Get(ctx, "access.group.default", "")

	seen := map[string]struct{}{}
	chats, _ := s.store.ListChats(ctx, 500, 0)
	for _, chat := range chats {
		if !chat.IsGroup {
			continue
		}
		view, err := s.perms.PolicyFor(ctx, perms.ChatRef{JID: chat.JID, IsGroup: true})
		if err != nil {
			continue
		}
		seen[chat.JID] = struct{}{}
		data.GroupPolicies = append(data.GroupPolicies, policyRow{JID: chat.JID, Title: chat.Title, Policy: view})
	}

	policies, _ := s.store.ListPolicies(ctx)
	for _, p := range policies {
		if p.Scope != "chat" {
			continue
		}
		if _, ok := seen[p.ScopeID]; ok {
			continue
		}
		data.GroupPolicies = append(data.GroupPolicies, policyRow{
			JID:   p.ScopeID,
			Title: "(não visto)",
			Policy: perms.PolicyView{
				Policy: perms.Policy{
					AllowMode: perms.Mode(p.AllowMode), AllowUsers: p.AllowUsers,
					DenyMode: perms.Mode(p.DenyMode), DenyUsers: p.DenyUsers,
				},
				UpdatedBy: p.UpdatedBy,
				UpdatedAt: p.UpdatedAt,
			},
		})
	}
	s.render(w, "policies.html", data)
}

func (s *Server) dmPolicySave(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		http.Error(w, "invalid csrf", http.StatusForbidden)
		return
	}
	if err := s.savePolicy(r, perms.ChatRef{IsGroup: false}); err != nil {
		redirectErr(w, r, "/policies", err.Error())
		return
	}
	redirectMsg(w, r, "/policies", "Política de DM atualizada.")
}

func (s *Server) savePolicy(r *http.Request, chat perms.ChatRef) error {
	allowUsers, err := parseUsers(r.FormValue("allow_users"))
	if err != nil {
		return err
	}
	denyUsers, err := parseUsers(r.FormValue("deny_users"))
	if err != nil {
		return err
	}
	p := perms.Policy{
		AllowMode:  perms.Mode(strings.ToLower(r.FormValue("allow_mode"))),
		AllowUsers: allowUsers,
		DenyMode:   perms.Mode(strings.ToLower(r.FormValue("deny_mode"))),
		DenyUsers:  denyUsers,
	}
	if err := s.perms.SetPolicy(r.Context(), chat, p, "panel"); err != nil {
		return err
	}
	return nil
}

func parseUsers(raw string) ([]string, error) {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == ';' || r == ' '
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		jid, err := config.NormalizeJID(f)
		if err != nil {
			return nil, fmt.Errorf("usuário inválido %q: %w", f, err)
		}
		if strings.HasSuffix(jid, "@g.us") {
			return nil, fmt.Errorf("%q é um grupo; informe um usuário", f)
		}
		out = append(out, jid)
	}
	return out, nil
}

func (s *Server) rolesPage(w http.ResponseWriter, r *http.Request) {
	data := s.baseData(r, "Cargos", "roles")
	ctx := r.Context()

	roles, err := s.store.ListRoles(ctx)
	if err != nil {
		data.Error = err.Error()
		s.render(w, "roles.html", data)
		return
	}

	moduleActions := s.registry.ModuleActions()

	var roleViews []roleView
	for _, role := range roles {
		members, err := s.store.ListRoleMembers(ctx, role.ID)
		if err != nil {
			members = nil
		}
		rules, err := s.store.ListRoleRules(ctx, role.ID)
		ruleMap := make(map[string]bool)
		if err == nil {
			for _, rule := range rules {
				ruleMap[rule.Action] = rule.Allowed
			}
		}
		roleViews = append(roleViews, roleView{Role: role, Members: members, Rules: ruleMap})
	}

	data.Roles = roleViews
	data.ModuleActions = moduleActions
	s.render(w, "roles.html", data)
}

func (s *Server) rolePage(w http.ResponseWriter, r *http.Request) {
	data := s.baseData(r, "Cargo", "roles")
	ctx := r.Context()

	id := r.PathValue("id")

	if id != "novo" {
		role, err := s.store.GetRole(ctx, id)
		if err != nil {
			data.Error = err.Error()
			s.render(w, "role.html", data)
			return
		}
		if role == nil {
			http.NotFound(w, r)
			return
		}
		data.Role = *role

		members, err := s.store.ListRoleMembers(ctx, id)
		if err != nil {
			members = nil
		}
		data.Members = members

		rules, err := s.store.ListRoleRules(ctx, id)
		ruleMap := make(map[string]bool)
		if err == nil {
			for _, rule := range rules {
				ruleMap[rule.Action] = rule.Allowed
			}
		}
		data.Rules = ruleMap
	}

	data.ModuleActions = s.registry.ModuleActions()
	s.render(w, "role.html", data)
}

func (s *Server) rolesSave(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		http.Error(w, "invalid csrf", http.StatusForbidden)
		return
	}

	id := strings.ToLower(strings.TrimSpace(r.FormValue("id")))
	name := strings.TrimSpace(r.FormValue("name"))
	description := strings.TrimSpace(r.FormValue("description"))

	if id == "" || name == "" {
		redirectErr(w, r, "/roles", "ID e nome são obrigatórios.")
		return
	}

	if err := s.perms.CreateRole(r.Context(), store.Role{
		ID:          id,
		Name:        name,
		Description: description,
	}, "panel"); err != nil {
		redirectErr(w, r, "/roles", err.Error())
		return
	}
	redirectMsg(w, r, "/roles", "Cargo salvo.")
}

func (s *Server) roleMemberAdd(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		http.Error(w, "invalid csrf", http.StatusForbidden)
		return
	}

	roleID := r.PathValue("id")
	userJID, err := config.NormalizeJID(r.FormValue("user_jid"))
	if err != nil {
		redirectErr(w, r, "/roles", "Usuário inválido: "+err.Error())
		return
	}

	if err := s.perms.AddRoleMember(r.Context(), roleID, userJID, "panel"); err != nil {
		redirectErr(w, r, "/roles", err.Error())
		return
	}
	redirectMsg(w, r, "/roles", "Membro adicionado ao cargo.")
}

func (s *Server) roleMemberDelete(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		http.Error(w, "invalid csrf", http.StatusForbidden)
		return
	}

	roleID := r.PathValue("id")
	userJID := r.PathValue("jid")

	if err := s.perms.RemoveRoleMember(r.Context(), roleID, userJID, "panel"); err != nil {
		redirectErr(w, r, "/roles", err.Error())
		return
	}
	redirectMsg(w, r, "/roles", "Membro removido do cargo.")
}

func (s *Server) roleRuleSave(w http.ResponseWriter, r *http.Request) {
	if !s.checkCSRF(r) {
		http.Error(w, "invalid csrf", http.StatusForbidden)
		return
	}

	roleID := r.PathValue("id")
	action := r.FormValue("action")
	allowed := r.FormValue("allowed") == "true"

	if roleID == "" || action == "" {
		redirectErr(w, r, "/roles", "Cargo e ação são obrigatórios.")
		return
	}

	if err := s.perms.SetRoleRule(r.Context(), roleID, action, allowed, "panel"); err != nil {
		redirectErr(w, r, "/roles", err.Error())
		return
	}
	redirectMsg(w, r, "/roles", "Regra de permissão atualizada.")
}

func (s *Server) auditPage(w http.ResponseWriter, r *http.Request) {
	data := s.baseData(r, "Auditoria", "audit")
	if entries, err := s.store.ListAudit(r.Context(), 200); err == nil {
		data.Audit = entries
	} else {
		data.Error = err.Error()
	}
	s.render(w, "audit.html", data)
}

func (s *Server) chatFromPath(w http.ResponseWriter, r *http.Request) *store.Chat {
	jid := r.PathValue("jid")
	chat, err := s.store.GetChat(r.Context(), jid)
	if err != nil {
		http.Error(w, "database error", http.StatusInternalServerError)
		return nil
	}
	if chat == nil {
		http.NotFound(w, r)
		return nil
	}
	return chat
}

func redirectMsg(w http.ResponseWriter, r *http.Request, path, msg string) {
	http.Redirect(w, r, path+"?msg="+url.QueryEscape(msg), http.StatusSeeOther)
}

func redirectErr(w http.ResponseWriter, r *http.Request, path, msg string) {
	http.Redirect(w, r, path+"?err="+url.QueryEscape(msg), http.StatusSeeOther)
}
