// Package echo implements /echo.
package echo

import (
	"strings"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/module"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/settings"
)

// Module is the echo command.
type Module struct{}

// New returns the module.
func New() *Module { return &Module{} }

// ID implements module.Module.
func (m *Module) ID() string { return "echo" }

// Name implements module.Module.
func (m *Module) Name() string { return "Echo" }

// Description implements module.Module.
func (m *Module) Description() string { return "Repeats the provided text." }

// Command implements module.Module.
func (m *Module) Command() string { return "echo" }

// Aliases implements module.Module.
func (m *Module) Aliases() []string { return nil }

// Usage implements module.Module.
func (m *Module) Usage() []string { return []string{"echo <texto>"} }

// Settings implements module.Module.
func (m *Module) Settings() []settings.Def {
	return []settings.Def{{
		Key:         "modules.echo.max_chars",
		Title:       "Echo limit",
		Description: "Maximum number of characters echoed back.",
		Type:        settings.TypeInt,
		Default:     "2000",
		Level:       settings.LevelChat,
		Min:         1,
		Max:         4000,
		Bounded:     true,
	}}
}

// Run implements module.Module.
func (m *Module) Run(c *module.Context) (*module.Response, error) {
	text := c.ArgsText()
	if text == "" {
		return nil, module.Errorf("uso: /echo <texto>")
	}
	limit := c.Services.Settings.GetInt(c.Ctx, "modules.echo.max_chars", c.Chat.JID)
	if limit <= 0 {
		limit = 2000
	}
	if len(text) > limit {
		text = strings.TrimSpace(text[:limit]) + "…"
	}
	return &module.Response{Text: text}, nil
}
