# Skill: Module Creation

**Use this skill when:** you need to add a new command/module to the WuzAPI WhatsApp bot template.

## What a module is

A module is a Go package that implements the `module.Module` interface. It represents one bot command (e.g. `/ping`, `/ai`, `/config`). The registry automatically:

- Indexes it by command name and aliases.
- Adds a `modules.<id>.enabled` setting (default `true`) so it can be toggled globally.
- Exposes it in `/menu`, `/help`, and the admin panel.

## When to create a module

Create a module when you want a new slash command with its own settings, permissions logic, and AI integration. Do not add product-specific business logic to core packages (`internal/bot`, `internal/app`, `internal/store`, etc.); add a module instead.

## Step-by-step

### 1. Create the package

Create `internal/modules/<id>/<id>.go`:

```go
// Package hello implements /hello.
package hello

import (
	"fmt"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/module"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/settings"
)

type Module struct{}

func New() *Module { return &Module{} }

func (m *Module) ID() string          { return "hello" }
func (m *Module) Name() string        { return "Hello" }
func (m *Module) Description() string { return "Says hello." }
func (m *Module) Command() string     { return "hello" }
func (m *Module) Aliases() []string   { return nil }
func (m *Module) Usage() []string     { return []string{"hello [name]"} }

func (m *Module) Settings() []settings.Def {
	return []settings.Def{
		{
			Key:         "hello.greeting",
			Title:       "Greeting",
			Description: "Text used before the name.",
			Type:        settings.TypeString,
			Default:     "Olá",
			Level:       settings.LevelChat,
		},
	}
}

func (m *Module) Run(c *module.Context) (*module.Response, error) {
	greeting := c.Services.Settings.Get(c.Ctx, "hello.greeting", c.Chat.JID)
	name := c.ArgsText()
	if name == "" {
		name = c.Sender.Name
	}
	msgID, err := c.Bot.Send(c.Ctx, c.Chat.JID, fmt.Sprintf("%s, %s!", greeting, name))
	if err != nil {
		return nil, err
	}
	_ = msgID // message ID can be used for quoting or deduplication
	return &module.Response{Text: fmt.Sprintf("%s, %s!", greeting, name), Quote: true}, nil
}
```

### 2. Register it

In `internal/app/app.go`, import the package (with an alias if the name clashes) and register it before `registry.Register(modules.Settings()...)`:

```go
modules.MustRegister(hello.New())
```

Order matters only for `/menu` and `/help`.

### 3. Verify

```bash
gofmt -w .
go vet ./...
go test ./...
go build ./...
```

Then test the command end-to-end:

```bash
go run ./cmd/bot
# send: /hello
# expect: "Olá, <sender name>!"
```

## Module contract reference

| Method | Purpose |
|---|---|
| `ID()` | Stable identifier used in settings (`modules.<id>.enabled`). No spaces or dots. |
| `Name()` | Human-readable name. |
| `Description()` | One-line summary for the panel. |
| `Command()` | Primary command without prefix (case-insensitive, must be unique). |
| `Aliases()` | Alternative commands without prefix. |
| `Usage()` | Examples without prefix. |
| `Settings()` | Module-specific settings (namespaced, e.g. `hello.greeting`). |
| `Run(*module.Context) (*module.Response, error)` | Execute the command. |

### Context fields

| Field | Meaning |
|---|---|
| `c.Chat.JID` / `c.Chat.IsGroup` / `c.Chat.Title` | Conversation where the command came from. |
| `c.Sender.JID` / `c.Sender.Name` / `c.Sender.IsBotAdmin` / `c.Sender.IsGroupAdmin` | Sender identity. |
| `c.Command` / `c.Args` / `c.ArgsText()` | Parsed command and arguments. |
| `c.MessageID` | WhatsApp message ID (for quoting replies). |
| `c.Services.Settings` | Settings service (Get, GetBool, GetInt, Set, Unset). |
| `c.Services.Store` | Store (facts, memory, audit, chats). |
| `c.Services.Perms` | Permission service. |
| `c.Services.AI` | AI service (Chat, DocumentFor, AddFact, etc.). |
| `c.Services.Registry` | Module registry. |
| `c.Bot.Send / c.Bot.Reply` | Outbound messaging. Returns `(string, error)` — the string is the WuzAPI message ID. |

## Rules

- **Unique ID and command.** IDs cannot contain spaces or dots. Commands and aliases are case-insensitive and must be unique across all modules.
- **Settings keys are namespaced** with the module ID (`hello.greeting`). Use `LevelBot` for global-only settings and `LevelChat` for per-chat overrides.
- **Validate through the registry.** Use `c.Services.Settings.Set` and read with `Get`, `GetBool`, `GetInt`, or `GetFloat`. Never write SQL directly.
- **User-facing errors** must use `module.Errorf(...)` so the dispatcher shows them safely. Internal errors are logged and replaced with a generic message.
- **Admins.** Use `c.IsAdmin()` for chat configuration. Use `c.Sender.IsBotAdmin` when the action must be restricted to the bot owner.
- **Replies.** Return `&module.Response{Text: ..., Quote: true}`. Use `c.Bot.Send` only for multi-part output. Note that `Send` and `Reply` now return `(string, error)` — the string is the WuzAPI message ID, useful for quoting or deduplication.
- **No long blocking work** in `Run`. The context has a 120s deadline and the dispatcher has a bounded worker pool.
- **Do not send messages from `Run` unless necessary.** Returning the response keeps quoting, logging, and error handling consistent.
- **Tests.** Add a focused test in the module package when the logic is not trivial.
- **Module catalog.** The registry exposes `ModuleCatalog()` which lists all modules for the AI prompt. If your module interacts with AI, consider using `c.Services.Registry.ModuleCatalog()` to provide context.

## Checklist

- [ ] `ID`, `Name`, `Description`, `Command`, `Aliases`, `Usage`, `Settings`, `Run` implemented.
- [ ] Settings namespaced and typed; defaults documented.
- [ ] `module.Errorf` for user-visible failures.
- [ ] Registered in `internal/app/app.go`.
- [ ] Mentioned in README command table if part of the template.
- [ ] `gofmt`, `go vet`, `go test ./...` pass.

## Related

- `AGENTS.MD` — full project conventions.
- `internal/module/module.go` — module contract and registry.
- `internal/module/registry.go` — module registration and enable settings.
- `internal/settings/registry.go` — typed settings definitions.
