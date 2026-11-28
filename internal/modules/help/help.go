// Package help implements /help.
package help

import (
	"fmt"
	"strings"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/module"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/settings"
)

// Module is the help command.
type Module struct{}

// New returns the module.
func New() *Module { return &Module{} }

// ID implements module.Module.
func (m *Module) ID() string { return "help" }

// Name implements module.Module.
func (m *Module) Name() string { return "Help" }

// Description implements module.Module.
func (m *Module) Description() string { return "Shows this help or details for one command." }

// Command implements module.Module.
func (m *Module) Command() string { return "help" }

// Aliases implements module.Module.
func (m *Module) Aliases() []string { return []string{"ajuda"} }

// Usage implements module.Module.
func (m *Module) Usage() []string { return []string{"help", "help <comando>"} }

// Settings implements module.Module.
func (m *Module) Settings() []settings.Def { return nil }

// Run implements module.Module.
func (m *Module) Run(c *module.Context) (*module.Response, error) {
	prefix := c.Services.Settings.Get(c.Ctx, "bot.command_prefix", c.Chat.JID)
	if prefix == "" {
		prefix = "/"
	}

	if len(c.Args) > 0 {
		name := strings.ToLower(c.Args[0])
		mod, ok := c.Services.Registry.Lookup(name)
		if !ok {
			return nil, module.Errorf("comando %q não encontrado. Use %shelp para ver a lista.", name, prefix)
		}
		var b strings.Builder
		fmt.Fprintf(&b, "*%s* — %s\n\n", mod.Name(), mod.Description())
		b.WriteString("*Usos:*\n")
		for _, usage := range mod.Usage() {
			fmt.Fprintf(&b, "• %s%s\n", prefix, usage)
		}
		if len(mod.Aliases()) > 0 {
			fmt.Fprintf(&b, "\n*Atalhos:* %s\n", strings.Join(prefixed(prefix, mod.Aliases()), ", "))
		}
		return &module.Response{Text: strings.TrimSpace(b.String())}, nil
	}

	var b strings.Builder
	b.WriteString("*Comandos disponíveis*\n\n")
	for _, mod := range c.Services.Registry.Modules() {
		enabled := c.Services.Settings.GetBool(c.Ctx, module.EnabledKey(mod.ID()), "")
		marker := ""
		if !enabled {
			marker = " _(desativado)_"
		}
		fmt.Fprintf(&b, "• %s%s — %s%s\n", prefix, mod.Command(), mod.Description(), marker)
	}
	fmt.Fprintf(&b, "\nUse %shelp <comando> para detalhes.", prefix)
	return &module.Response{Text: strings.TrimSpace(b.String())}, nil
}

func prefixed(prefix string, names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, prefix+n)
	}
	return out
}
