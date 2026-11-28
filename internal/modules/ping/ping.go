// Package ping implements /ping.
package ping

import (
	"fmt"
	"time"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/module"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/settings"
)

// Module is the ping command.
type Module struct{}

// New returns the module.
func New() *Module { return &Module{} }

// ID implements module.Module.
func (m *Module) ID() string { return "ping" }

// Name implements module.Module.
func (m *Module) Name() string { return "Ping" }

// Description implements module.Module.
func (m *Module) Description() string { return "Checks whether the bot is alive." }

// Command implements module.Module.
func (m *Module) Command() string { return "ping" }

// Aliases implements module.Module.
func (m *Module) Aliases() []string { return nil }

// Usage implements module.Module.
func (m *Module) Usage() []string { return []string{"ping"} }

// Settings implements module.Module.
func (m *Module) Settings() []settings.Def { return nil }

// Run implements module.Module.
func (m *Module) Run(c *module.Context) (*module.Response, error) {
	start := time.Now()
	uptime := time.Since(c.Services.StartedAt).Round(time.Second)
	latency := time.Since(start).Microseconds()
	text := fmt.Sprintf("🏓 Pong!\n\nVersão: %s\nUptime: %s\nLatência: %dµs",
		c.Services.Version, formatDuration(uptime), latency)
	return &module.Response{Text: text, Quote: true}, nil
}

func formatDuration(d time.Duration) string {
	days := int(d.Hours()) / 24
	hours := int(d.Hours()) % 24
	minutes := int(d.Minutes()) % 60
	seconds := int(d.Seconds()) % 60
	if days > 0 {
		return fmt.Sprintf("%dd %dh %dm", days, hours, minutes)
	}
	if hours > 0 {
		return fmt.Sprintf("%dh %dm %ds", hours, minutes, seconds)
	}
	if minutes > 0 {
		return fmt.Sprintf("%dm %ds", minutes, seconds)
	}
	return fmt.Sprintf("%ds", seconds)
}
