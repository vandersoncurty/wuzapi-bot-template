// Package config implements /config, including the /config -p access policy.
package config

import (
	"fmt"
	"strings"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/config"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/module"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/perms"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/settings"
)

const maxMessage = 3500

// Module is the configuration command.
type Module struct{}

// New returns the module.
func New() *Module { return &Module{} }

// ID implements module.Module.
func (m *Module) ID() string { return "config" }

// Name implements module.Module.
func (m *Module) Name() string { return "Config" }

// Description implements module.Module.
func (m *Module) Description() string {
	return "Lists and edits bot and chat settings, including access policies."
}

// Command implements module.Module.
func (m *Module) Command() string { return "config" }

// Aliases implements module.Module.
func (m *Module) Aliases() []string { return []string{"configurar", "settings"} }

// Usage implements module.Module.
func (m *Module) Usage() []string {
	return []string{
		"config",
		"config get <chave>",
		"config set <chave> <valor>",
		"config unset <chave>",
		"config -p",
		"config -p allow all|admin|@usuario",
		"config -p deny all|@usuario",
		"config -p reset",
	}
}

// Settings implements module.Module.
func (m *Module) Settings() []settings.Def { return nil }

// Run implements module.Module.
func (m *Module) Run(c *module.Context) (*module.Response, error) {
	if len(c.Args) == 0 {
		return showSettings(c)
	}

	switch strings.ToLower(c.Args[0]) {
	case "-p", "--policy", "policy", "politica", "política":
		return handlePolicy(c, c.Args[1:])
	case "get", "ver":
		return getSetting(c, c.Args[1:])
	case "set", "definir":
		return setSetting(c, c.Args[1:])
	case "unset", "reset", "remover":
		return unsetSetting(c, c.Args[1:])
	case "roles", "cargos":
		return showRoles(c)
	case "help", "ajuda":
		return &module.Response{Text: usageText()}, nil
	default:
		return nil, module.Errorf("uso: /config [get|set|unset|-p|roles] — veja /help config")
	}
}

func showSettings(c *module.Context) (*module.Response, error) {
	items, err := c.Services.Settings.EffectiveChat(c.Ctx, c.Chat.JID, c.Chat.IsGroup)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "*Configuração — %s*\n\n", chatLabel(c))
	for _, item := range items {
		value := oneLine(item.Value)
		if value == "" {
			value = "_(vazio)_"
		}
		marker := ""
		if item.Source == settings.SourceChat {
			marker = " ✏️"
		}
		fmt.Fprintf(&b, "• `%s` = %s _(%s)_%s\n", item.Def.Key, value, sourceLabel(item.Source), marker)
	}
	b.WriteString("\nUse `/config get <chave>` para detalhes e `/config -p` para permissões.")
	return &module.Response{Text: truncate(strings.TrimSpace(b.String()), maxMessage)}, nil
}

func getSetting(c *module.Context, args []string) (*module.Response, error) {
	if len(args) == 0 {
		return nil, module.Errorf("uso: /config get <chave>")
	}
	key := strings.ToLower(args[0])
	def, ok := c.Services.Settings.Registry().Get(key)
	if !ok {
		return nil, module.Errorf("chave desconhecida: %s", key)
	}
	value, source, err := c.Services.Settings.Lookup(c.Ctx, key, c.Chat.JID)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "*%s*\n%s\n\n", def.Key, def.Title)
	if def.Description != "" {
		fmt.Fprintf(&b, "%s\n\n", def.Description)
	}
	fmt.Fprintf(&b, "Valor: `%s`\nOrigem: %s\n", value, sourceLabel(source))
	if def.Type == settings.TypeEnum {
		fmt.Fprintf(&b, "Opções: %s\n", strings.Join(def.Options, ", "))
	}
	if def.Bounded {
		fmt.Fprintf(&b, "Faixa: %g a %g\n", def.Min, def.Max)
	}
	if def.Level == settings.LevelBot {
		b.WriteString("\n_Chave global: somente o admin do bot altera._")
	} else {
		b.WriteString("\n_Chave por chat: admin do grupo (ou admin do bot) altera._")
	}
	return &module.Response{Text: strings.TrimSpace(b.String())}, nil
}

func setSetting(c *module.Context, args []string) (*module.Response, error) {
	if len(args) < 2 {
		return nil, module.Errorf("uso: /config set <chave> <valor>")
	}
	key := strings.ToLower(args[0])
	def, ok := c.Services.Settings.Registry().Get(key)
	if !ok {
		return nil, module.Errorf("chave desconhecida: %s", key)
	}
	if err := requireWrite(c, def); err != nil {
		return nil, err
	}
	value := strings.Join(args[1:], " ")
	if err := c.Services.Settings.Set(c.Ctx, key, c.Chat.JID, value); err != nil {
		return nil, module.Errorf("%v", err)
	}
	_ = c.Services.Store.AppendAudit(c.Ctx, c.Sender.JID, "setting.set", key, value)
	effective, source, _ := c.Services.Settings.Lookup(c.Ctx, key, c.Chat.JID)
	return &module.Response{Text: fmt.Sprintf("✅ `%s` = `%s` _(%s)_", key, effective, sourceLabel(source))}, nil
}

func unsetSetting(c *module.Context, args []string) (*module.Response, error) {
	if len(args) == 0 {
		return nil, module.Errorf("uso: /config unset <chave>")
	}
	key := strings.ToLower(args[0])
	def, ok := c.Services.Settings.Registry().Get(key)
	if !ok {
		return nil, module.Errorf("chave desconhecida: %s", key)
	}
	if err := requireWrite(c, def); err != nil {
		return nil, err
	}
	if err := c.Services.Settings.Unset(c.Ctx, key, c.Chat.JID); err != nil {
		return nil, err
	}
	_ = c.Services.Store.AppendAudit(c.Ctx, c.Sender.JID, "setting.unset", key, "")
	effective, source, _ := c.Services.Settings.Lookup(c.Ctx, key, c.Chat.JID)
	return &module.Response{Text: fmt.Sprintf("✅ `%s` voltou para `%s` _(%s)_", key, effective, sourceLabel(source))}, nil
}

func requireWrite(c *module.Context, def settings.Def) error {
	if def.Level == settings.LevelBot && !c.Sender.IsBotAdmin {
		return module.Errorf("somente o admin do bot pode alterar `%s`.", def.Key)
	}
	if c.Chat.IsGroup && !c.IsAdmin() {
		return module.Errorf("somente administradores do grupo podem alterar configurações.")
	}
	if !c.Chat.IsGroup && !c.Sender.IsBotAdmin {
		return module.Errorf("somente o admin do bot pode alterar configurações na DM.")
	}
	return nil
}

func handlePolicy(c *module.Context, args []string) (*module.Response, error) {
	chat := perms.ChatRef{JID: c.Chat.JID, IsGroup: c.Chat.IsGroup}
	view, err := c.Services.Perms.PolicyFor(c.Ctx, chat)
	if err != nil {
		return nil, err
	}

	if len(args) == 0 {
		return &module.Response{Text: policyText(c, view)}, nil
	}

	if !canWritePolicy(c) {
		return nil, module.Errorf("somente o admin do bot ou administradores do grupo podem alterar permissões.")
	}

	action := strings.ToLower(args[0])
	if action == "reset" || action == "limpar" {
		if err := c.Services.Perms.ResetPolicy(c.Ctx, chat, c.Sender.JID); err != nil {
			return nil, err
		}
		fresh, _ := c.Services.Perms.PolicyFor(c.Ctx, chat)
		return &module.Response{Text: "✅ Política restaurada para o padrão.\n\n" + policyText(c, fresh)}, nil
	}

	if action != "allow" && action != "deny" && action != "permitir" && action != "negar" {
		return nil, module.Errorf("uso: /config -p allow all|admin|@usuario | deny all|@usuario | reset")
	}
	if len(args) < 2 {
		return nil, module.Errorf("informe o alvo: all, admin ou @usuario.")
	}
	allow := action == "allow" || action == "permitir"
	target := strings.ToLower(strings.TrimSpace(args[1]))

	p := view.Policy
	p.Normalize()

	switch {
	case target == "all" || target == "todos":
		if allow {
			p.AllowMode = perms.ModeAll
			p.AllowUsers = nil
		} else {
			p.DenyMode = perms.ModeAll
		}
	case target == "none" || target == "nenhum" || target == "ninguem" || target == "ninguém":
		if allow {
			p.AllowMode = perms.ModeNone
			p.AllowUsers = nil
		} else {
			p.DenyMode = perms.ModeNone
			p.DenyUsers = nil
		}
	case target == "admin" || target == "admins" || target == "administradores":
		if !allow {
			return nil, module.Errorf("`deny admin` não é suportado; use `allow admin` ou `deny @usuario`.")
		}
		if !c.Chat.IsGroup {
			return nil, module.Errorf("`allow admin` só faz sentido em grupos.")
		}
		p.AllowMode = perms.ModeAdmin
		p.AllowUsers = nil
	default:
		jid, err := resolveTarget(target, c.Mentions)
		if err != nil {
			return nil, err
		}
		if allow {
			p.AllowUsers = addUnique(p.AllowUsers, jid)
			if p.AllowMode != perms.ModeAll {
				p.AllowMode = perms.ModeUsers
			}
		} else {
			p.DenyUsers = addUnique(p.DenyUsers, jid)
			if p.DenyMode == perms.ModeNone {
				p.DenyMode = perms.ModeUsers
			}
		}
	}

	if err := c.Services.Perms.SetPolicy(c.Ctx, chat, p, c.Sender.JID); err != nil {
		return nil, err
	}
	fresh, _ := c.Services.Perms.PolicyFor(c.Ctx, chat)
	return &module.Response{Text: "✅ Política atualizada.\n\n" + policyText(c, fresh)}, nil
}

func policyText(c *module.Context, view perms.PolicyView) string {
	var b strings.Builder
	fmt.Fprintf(&b, "*Política de acesso — %s*\n\n", chatLabel(c))
	fmt.Fprintf(&b, "• allow: `%s`\n", view.Policy.AllowMode)
	if len(view.Policy.AllowUsers) > 0 {
		fmt.Fprintf(&b, "• usuários liberados: %s\n", strings.Join(view.Policy.AllowUsers, ", "))
	}
	fmt.Fprintf(&b, "• deny: `%s`\n", view.Policy.DenyMode)
	if len(view.Policy.DenyUsers) > 0 {
		fmt.Fprintf(&b, "• usuários negados: %s\n", strings.Join(view.Policy.DenyUsers, ", "))
	}
	if view.IsDefault {
		b.WriteString("\nOrigem: padrão do sistema\n")
	} else {
		fmt.Fprintf(&b, "\nOrigem: definida por %s\n", view.UpdatedBy)
	}
	b.WriteString("\nO admin do bot sempre tem acesso.\n\n")
	b.WriteString("*Exemplos:*\n")
	if c.Chat.IsGroup {
		b.WriteString("• `/config -p allow all` — todos\n")
		b.WriteString("• `/config -p allow admin` — só administradores do grupo\n")
		b.WriteString("• `/config -p allow @usuario` — só os citados\n")
		b.WriteString("• `/config -p deny @usuario` — bloqueia o citado\n")
		b.WriteString("• `/config -p deny all` — bloqueia todos, exceto os liberados\n")
	} else {
		b.WriteString("• `/config -p allow 5511999999999` — libera a DM desse usuário\n")
		b.WriteString("• `/config -p deny 5511999999999` — revoga\n")
		b.WriteString("• `/config -p allow all` — libera a DM para todos\n")
		b.WriteString("• `/config -p deny all` — fecha a DM\n")
	}
	b.WriteString("• `/config -p reset` — volta ao padrão")
	return truncate(b.String(), maxMessage)
}

func canWritePolicy(c *module.Context) bool {
	if c.Sender.IsBotAdmin {
		return true
	}
	return c.Chat.IsGroup && c.Sender.IsGroupAdmin
}

func resolveTarget(raw string, mentions []string) (string, error) {
	raw = strings.TrimSpace(raw)
	raw = strings.TrimPrefix(raw, "@")
	if raw == "" {
		return "", module.Errorf("usuário inválido.")
	}

	digits := digitsOnly(raw)
	for _, mention := range mentions {
		if strings.EqualFold(mention, raw) {
			return strings.ToLower(mention), nil
		}
		if digits != "" && digits == digitsOnly(config.JIDUser(mention)) {
			return strings.ToLower(mention), nil
		}
	}
	if strings.Contains(raw, "@") {
		jid, err := config.NormalizeJID(raw)
		if err != nil {
			return "", module.Errorf("usuário inválido: %v", err)
		}
		if strings.HasSuffix(jid, "@g.us") {
			return "", module.Errorf("use um usuário, não um grupo.")
		}
		return jid, nil
	}
	if len(digits) < 8 {
		return "", module.Errorf("usuário inválido. Cite o usuário com @ ou informe o número completo.")
	}
	jid, err := config.NormalizeJID(digits)
	if err != nil {
		return "", module.Errorf("usuário inválido: %v", err)
	}
	return jid, nil
}

func addUnique(list []string, value string) []string {
	for _, item := range list {
		if strings.EqualFold(item, value) {
			return list
		}
	}
	return append(list, value)
}

func digitsOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func chatLabel(c *module.Context) string {
	if c.Chat.Title != "" {
		if c.Chat.IsGroup {
			return "grupo " + c.Chat.Title
		}
		return c.Chat.Title
	}
	if c.Chat.IsGroup {
		return "grupo " + c.Chat.JID
	}
	return "DM " + c.Chat.JID
}

func sourceLabel(s settings.Source) string {
	switch s {
	case settings.SourceChat:
		return "chat"
	case settings.SourceGlobal:
		return "global"
	default:
		return "padrão"
	}
}

func oneLine(v string) string {
	v = strings.ReplaceAll(v, "\r", "")
	v = strings.ReplaceAll(v, "\n", " ⏎ ")
	if len(v) > 160 {
		v = v[:160] + "…"
	}
	return v
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "\n…"
}

func showRoles(c *module.Context) (*module.Response, error) {
	roles, err := c.Services.Perms.ListUserRoles(c.Ctx, c.Sender.JID)
	if err != nil {
		return nil, err
	}
	if len(roles) == 0 {
		return &module.Response{Text: "Você não possui nenhum cargo. Fale com o administrador."}, nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "*Seus cargos — %s*\n\n", chatLabel(c))
	for _, role := range roles {
		fmt.Fprintf(&b, "• `%s` — %s\n", role.ID, role.Name)
		if role.Description != "" {
			fmt.Fprintf(&b, "  %s\n", role.Description)
		}
	}
	b.WriteString("\nUse o painel web para gerenciar cargos e permissões.")
	return &module.Response{Text: strings.TrimSpace(b.String())}, nil
}

func usageText() string {
	return strings.Join([]string{
		"*Config*",
		"",
		"• `/config` — configuração efetiva deste chat",
		"• `/config get <chave>` — detalhes de uma chave",
		"• `/config set <chave> <valor>` — altera (admin)",
		"• `/config unset <chave>` — remove override (admin)",
		"• `/config roles` — seus cargos e permissões",
		"• `/config -p` — política de acesso",
		"• `/config -p allow all|admin|@usuario`",
		"• `/config -p deny all|@usuario`",
		"• `/config -p reset`",
	}, "\n")
}
