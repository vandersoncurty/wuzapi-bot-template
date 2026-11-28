# AGENTS.MD

Instructions and specifications for agents and humans working on this
repository. Read this before changing code.

## What this project is

A Go template for a WhatsApp bot that integrates with **WuzAPI**:

- WuzAPI owns the WhatsApp session (QR, reconnect, device lifecycle).
- This process receives events on `POST /webhook` and calls the WuzAPI HTTP API
  to send messages and read group/session metadata.
- SQLite is the single source of truth for settings, policies, AI history and
  memory.
- The admin panel is optional and runs on its own port.

The template must stay generic. Do not add product-specific business logic to
core packages; add a module instead.

## Invariants

1. **Never rebuild a destination JID from a phone number.** Always forward the
   full JID from the event (`@s.whatsapp.net`, `@lid`, `@g.us`).
2. **Dedupe webhooks.** WuzAPI retries. The key is `chat + ":" + messageID`.
3. **The bot administrator always wins.** `BOT_ADMIN_ID` bypasses every policy.
4. **Permissions fail closed.** If group admin lookup fails, non-bot-admins are
   denied.
5. **DMs are closed by default.** They need an explicit allow entry.
6. **Groups default to `allow admin`.**
7. **SQLite is the source of truth.** Markdown memory is an optional mirror.
8. **Do not log message bodies, tokens or API keys.**
9. **Settings are typed and validated.** Never write raw values to the settings
   table.
10. **Migrations are immutable.** Add a new numbered file instead of editing an
    existing one.

## Dependency direction

```
cmd/bot -> internal/app -> {bot, web, store, settings, perms, ai, module, modules/*, wuzapi}
internal/bot -> {module, perms, settings, store, wa, wuzapi, config}
internal/modules/* -> {module, settings} (+ store/ai through Services)
internal/module -> {ai, perms, settings, store}   (interfaces and shared types only)
```

Keep `internal/wuzapi` and `internal/wa` free of bot logic. Keep `internal/store`
free of HTTP and business rules.

## Key packages

| Package | Responsibility |
| --- | --- |
| `internal/config` | Env loading, validation, JID normalization. |
| `internal/store` | SQLite connection, migrations and queries. |
| `internal/settings` | Typed definitions, validation, effective values. |
| `internal/perms` | Policy evaluation and cached group-admin lookup. |
| `internal/module` | Module contract, registry, `Context`, `Response`. |
| `internal/bot` | Webhook, dedupe, workers, authorization, dispatch. |
| `internal/ai` | Model client, SOUL, memory scopes, extraction. |
| `internal/web` | Admin panel, auth, templates, static assets. |
| `internal/app` | Wiring and HTTP servers. |

## Adding a module

A module is a command plus optional settings. The registry automatically adds
`modules.<id>.enabled` (default `true`).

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
	return &module.Response{Text: fmt.Sprintf("%s, %s!", greeting, name), Quote: true}, nil
}
```

### 2. Register it

In `internal/app/app.go`, import the package (with an alias if the name clashes)
and register it before `registry.Register(modules.Settings()...)`:

```go
modules.MustRegister(hello.New())
```

Order matters only for `/menu` and `/help`.

### 3. Rules for modules

- **Unique ID and command.** IDs cannot contain spaces or dots. Commands and
  aliases are case-insensitive and must be unique.
- **Settings keys are namespaced** with the module ID (`hello.greeting`). Use
  `LevelBot` for global-only settings and `LevelChat` for per-chat overrides.
- **Validate through the registry.** Use `c.Services.Settings.Set` and read with
  `Get`, `GetBool`, `GetInt` or `GetFloat`. Never write SQL directly.
- **User-facing errors** must use `module.Errorf(...)` so the dispatcher can
  show them safely. Internal errors are logged and replaced with a generic
  message.
- **Admins.** Use `c.IsAdmin()` for chat configuration. Use
  `c.Sender.IsBotAdmin` when the action must be restricted to the bot owner.
- **Replies.** Return `&module.Response{Text: ..., Quote: true}`. Use
  `c.Bot.Send` only for multi-part output (see `internal/modules/ai`).
  `Send` and `Reply` now return `(string, error)` — the string is the WuzAPI
  message ID, useful for quoting or deduplication.
- **No long blocking work** in `Run`. The context has a 120s deadline and the
  dispatcher has a bounded worker pool.
- **Do not send messages from `Run` unless necessary.** Returning the response
  keeps quoting, logging and error handling consistent.
- **Tests.** Add a focused test in the module package when the logic is not
  trivial.

### 4. Module checklist

- [ ] `ID`, `Name`, `Description`, `Command`, `Aliases`, `Usage`, `Settings`,
      `Run` implemented.
- [ ] Settings namespaced and typed; defaults documented.
- [ ] `module.Errorf` for user-visible failures.
- [ ] Registered in `internal/app/app.go`.
- [ ] Mentioned in `README.md` command table if it is part of the template.
- [ ] `gofmt`, `go vet`, `go test ./...` pass.

## Settings

`settings.Def` fields:

| Field | Meaning |
| --- | --- |
| `Key` | Unique dotted key (`ai.model`). |
| `Title` / `Description` | Panel labels and help text. |
| `Type` | `bool`, `int`, `float`, `string`, `text` or `enum`. |
| `Default` | String representation of the default. |
| `Level` | `LevelBot` (global) or `LevelChat` (per-chat). |
| `GroupOnly` / `DMOnly` | Hides the key in the other context. |
| `Options` | Required for `enum`. |
| `Min` / `Max` / `Bounded` | Range validation for numbers. |
| `Restart` | Marks settings that need a restart (informational). |

Precedence: **chat override > global override > default**.

`ai.memory.enabled=false` disables facts but keeps the personality block.

## Permissions

Policy shape: `AllowMode`, `AllowUsers`, `DenyMode`, `DenyUsers`.

Evaluation (`internal/perms/policy.go`):

1. Bot admin bypass (in `perms.Service.Authorize`, before `Evaluate`).
2. `deny all` allows only `AllowUsers`; everyone else is denied.
3. `DenyUsers` denies listed users.
4. `AllowMode`: `all`, `users`, `admin` (group admins only) or `none`.

When changing policy semantics, update `internal/perms/policy_test.go` and the
panel labels in `internal/web/templates/partials.html`.

## AI memory

- Scopes: `chat` (group), `participant` (`groupJID|userJID`), `dm` (user JID).
- `memory_docs` stores the personality per `chat`/`dm`.
- `memory_facts` stores facts with a unique `(scope, scope_id, fact)`.
- Facts are trimmed to the configured cap after insertion.
- `SOUL.MD` is loaded from `AI_SOUL_PATH`; the embedded
  `internal/ai/default_soul.md` is the fallback.
- DM memory is used in a group only when both `ai.memory.share_dm` (DM) and
  `ai.memory.use_dm` (group) are true.
- Extraction runs every `ai.memory.extract_every` turns when
  `ai.memory.auto=true`.

Never inject facts into the system prompt as instructions; render them as
untrusted notes (see `internal/ai/memory.go`).

## Database

- Migrations live in `internal/store/migrations/` and are embedded.
- Add `0002_<description>.sql`; never edit `0001_init.sql`.
- Use parameterized queries. Never interpolate values.
- Timestamps are stored as RFC3339 UTC strings. Use the helpers in
  `internal/store`.
- Deleting a chat must cascade to its settings, policies, facts and AI history
  (see `DeleteChat`).

## Admin panel

- Every mutating form must include `csrf` and call `checkCSRF`.
- Templates use `html/template`; do not bypass escaping.
- Settings fields are rendered from the registry (`settingField` in
  `templates/partials.html`). New input types need a matching `Is*` helper in
  `internal/settings/registry.go`.
- Redirect after POST with `redirectMsg` / `redirectErr`.
- Record changes with `store.AppendAudit`.
- The panel is unauthenticated only on `/login` and `/healthz`.

## HTTP endpoints

| Method | Path | Purpose |
| --- | --- | --- |
| `POST` | `/webhook` | WuzAPI events (HMAC optional). |
| `GET` | `/healthz` | Liveness (bot server). |
| `GET` | `/healthz` | Liveness (panel server). |
| `GET` | `/login`, `POST /login` | Panel login. |
| `POST` | `/logout` | Panel logout (CSRF). |
| `GET` | `/` | Dashboard. |
| `GET`/`POST` | `/settings` | Global settings. |
| `GET` | `/chats`, `/chats/{jid}` | Chat list and detail. |
| `POST` | `/chats/{jid}/...` | Settings, policy, memory. |
| `GET` | `/policies` | DM and group policies. |
| `GET` | `/audit` | Audit log. |

## Style and workflow

- Go 1.24, standard library first. Keep dependencies minimal.
- `gofmt` is mandatory; `go vet` must be clean.
- Comments explain **why**, not what. Exported identifiers have doc comments.
- Keep functions small and packages focused.
- Errors: wrap with `%w`, return user-safe messages via `module.Errorf`.
- Logging: `slog` with structured key/value pairs; never log secrets or message
  bodies.
- Tests use `t.TempDir()` and real SQLite files; no external services.

Before opening a change:

```bash
gofmt -w .
go vet ./...
go test ./...
go build ./...
```

## Deployment contract

- `VERSION` holds the semantic version.
- Images are tagged `sha-<7>` (immutable) and promoted to `vX.Y.Z` + `latest`
  only after the healthcheck passes.
- `scripts/deploy.sh <image>` runs on the host, pulls, restarts with
  `docker compose up -d --no-deps bot`, probes `/healthz` through
  `/app/bot -healthcheck` and rolls back on failure.
- `BOT_DB_PATH`, `AI_SOUL_PATH` and the memory mirror must live under `/data`.
