// Package timefor implements /timefor for creating and checking event countdowns.
package timefor

import (
	"fmt"
	"time"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/module"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/settings"
)

const dateFormat = "02/01/06"
const settingsPrefix = "timefor."

// Module is the timefor command.
type Module struct{}

// New returns the module.
func New() *Module { return &Module{} }

// ID implements module.Module.
func (m *Module) ID() string { return "timefor" }

// Name implements module.Module.
func (m *Module) Name() string { return "TimeFor" }

// Description implements module.Module.
func (m *Module) Description() string { return "Cria e consulta eventos com contagem regressiva." }

// Command implements module.Module.
func (m *Module) Command() string { return "timefor" }

// Aliases implements module.Module.
func (m *Module) Aliases() []string { return []string{"tf", "contagem"} }

// Usage implements module.Module.
func (m *Module) Usage() []string {
	return []string{
		"timefor -n <Nome> DD/MM/AA",
		"timefor <Nome>",
	}
}

// Settings implements module.Module.
func (m *Module) Settings() []settings.Def { return nil }

// Run implements module.Module.
func (m *Module) Run(c *module.Context) (*module.Response, error) {
	args := c.Args
	if len(args) == 0 {
		return &module.Response{Text: m.usageText()}, nil
	}

	// /timefor -n <Nome> DD/MM/AA
	if args[0] == "-n" || args[0] == "--nome" {
		return m.createEvent(c, args[1:])
	}

	// /timefor <Nome>
	return m.checkEvent(c, args[0])
}

// createEvent creates a new event with name and date.
func (m *Module) createEvent(c *module.Context, args []string) (*module.Response, error) {
	if len(args) < 2 {
		return &module.Response{Text: "Uso: /timefor -n <Nome> DD/MM/AA\nExemplo: /timefor -n Aniversario 25/12/25"}, nil
	}

	name := args[0]
	dateStr := args[1]

	eventDate, err := time.Parse(dateFormat, dateStr)
	if err != nil {
		return &module.Response{Text: "Data inválida. Use o formato DD/MM/AA.\nExemplo: /timefor -n Aniversario 25/12/25"}, nil
	}

	now := time.Now()
	if eventDate.Before(now) {
		return &module.Response{Text: "A data deve ser no futuro."}, nil
	}

	if err := c.Services.Settings.Set(c.Ctx, settingsPrefix+name, c.Chat.JID, eventDate.Format(time.RFC3339)); err != nil {
		return nil, err
	}

	return &module.Response{Text: fmt.Sprintf("✅ Evento \"%s\" criado para %s.", name, dateStr), Quote: true}, nil
}

// checkEvent checks an existing event and returns countdown.
func (m *Module) checkEvent(c *module.Context, name string) (*module.Response, error) {
	val, source, err := c.Services.Settings.Lookup(c.Ctx, settingsPrefix+name, c.Chat.JID)
	if err != nil {
		return nil, err
	}
	if source == settings.SourceDefault {
		return &module.Response{Text: fmt.Sprintf("Evento \"%s\" não encontrado. Use /timefor -n <Nome> DD/MM/AA para criar.", name)}, nil
	}

	eventDate, err := time.Parse(time.RFC3339, val)
	if err != nil {
		return nil, fmt.Errorf("erro ao ler data do evento: %w", err)
	}

	now := time.Now()
	if now.After(eventDate) {
		return &module.Response{Text: fmt.Sprintf("O evento \"%s\" já aconteceu em %s.", name, eventDate.Format(dateFormat))}, nil
	}

	diff := eventDate.Sub(now)
	days := int(diff.Hours()) / 24
	hours := int(diff.Hours()) % 24
	minutes := int(diff.Minutes()) % 60
	seconds := int(diff.Seconds()) % 60

	text := fmt.Sprintf("Faltam %d dias, %d horas, %d minutos e %d segundos para %s.",
		days, hours, minutes, seconds, name)

	return &module.Response{Text: text}, nil
}

func (m *Module) usageText() string {
	return fmt.Sprintf("*TimeFor*\n\n%s\n%s", m.Usage()[0], m.Usage()[1])
}
