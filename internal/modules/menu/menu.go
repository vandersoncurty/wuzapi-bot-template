// Package menu implements /menu.
package menu

import (
	"fmt"
	"strings"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/module"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/settings"
)

// Module is the menu command.
type Module struct{}

// New returns the module.
func New() *Module { return &Module{} }

// ID implements module.Module.
func (m *Module) ID() string { return "menu" }

// Name implements module.Module.
func (m *Module) Name() string { return "Menu" }

// Description implements module.Module.
func (m *Module) Description() string { return "Lists the installed modules." }

// Command implements module.Module.
func (m *Module) Command() string { return "menu" }

// Aliases implements module.Module.
func (m *Module) Aliases() []string { return []string{"modulos", "módulos"} }

// Usage implements module.Module.
func (m *Module) Usage() []string { return []string{"menu"} }

// Settings implements module.Module.
func (m *Module) Settings() []settings.Def { return nil }

// Run implements module.Module.
func (m *Module) Run(c *module.Context) (*module.Response, error) {
	prefix := c.Services.Settings.Get(c.Ctx, "bot.command_prefix", c.Chat.JID)
	if prefix == "" {
		prefix = "/"
	}
	var b strings.Builder
	b.WriteString("*Módulos instalados*\n\n")
	for i, mod := range c.Services.Registry.Modules() {
		enabled := c.Services.Settings.GetBool(c.Ctx, module.EnabledKey(mod.ID()), "")
		status := "✅"
		if !enabled {
			status = "⛔"
		}
		fmt.Fprintf(&b, "%s *%s* (`%s%s`)\n   %s\n", status, mod.Name(), prefix, mod.Command(), mod.Description())
		if i < len(c.Services.Registry.Modules())-1 {
			b.WriteString("\n")
		}
	}
	b.WriteString("\n_Use /help <comando> para detalhes._")
	return &module.Response{Text: strings.TrimSpace(b.String())}, nil
}
