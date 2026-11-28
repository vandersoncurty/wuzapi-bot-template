# WuzAPI Bot Template

A production-ready Go template for building WhatsApp bots on top of
[WuzAPI](https://github.com/asternic/wuzapi). The bot receives events through a
webhook, sends replies through the WuzAPI HTTP API, stores everything in SQLite
and ships with a small admin panel.

WuzAPI owns the WhatsApp session (QR code, reconnects, device management). This
project only consumes events and calls the API, so you can restart, upgrade or
redeploy the bot without touching the session.

## Features

- **Webhook receiver** for JSON and form (`jsonData`) payloads, optional
  HMAC-SHA256 verification, deduplication and a bounded worker pool.
- **Modular commands** with a small contract: `ping`, `help`, `echo`, `menu`,
  `config` and `ai` are included as references.
- **Granular permissions** per group and for DMs, with a bot administrator that
  always bypasses every rule. Groups default to `allow admin`; DMs default to
  `deny all`.
- **Typed settings registry** with precedence `chat override > global override >
  default`, validated values and automatic module toggles.
- **AI integration** with any OpenAI-compatible API, a global `SOUL.MD` and a
  per-chat `MEMORY.MD` (personality + facts), automatic fact extraction and
  consent-based DM-to-group memory sharing.
- **Admin panel** on a separate port with password login, CSRF protection,
  signed sessions, chat/global settings, policy editor, memory editor and audit
  log.
- **SQLite** (pure Go, no CGO), embedded migrations, retention jobs and
  container-friendly defaults.
- **Docker + GitHub Actions**: CI, GHCR image publishing, SSH deploy with
  healthcheck and rollback, and digest promotion.

## Requirements

- Go 1.24+ (only for local development)
- Docker and Docker Compose (recommended deployment)
- A running WuzAPI instance and a user token
- The bot must be reachable by WuzAPI (public URL or shared Docker network)

## Quick start

### 1. Configure

```bash
cp .env.example .env
$EDITOR .env
```

The only mandatory values are `WUZAPI_URL`, `WUZAPI_TOKEN` and `BOT_ADMIN_ID`.
Set `BOT_PUBLIC_URL` to the URL WuzAPI can reach so the bot registers its own
webhook at startup. If the panel is enabled, choose a password with at least 8
characters.

### 2. Run with Docker

```bash
docker compose up -d
docker compose logs -f bot
```

This starts only the bot. To run the bundled WuzAPI as well:

```bash
docker compose --profile bundled up -d
```

The webhook listens on `:8080` (`POST /webhook`, `GET /healthz`) and the panel on
`:8081`.

### 3. Run locally

```bash
make run
# or
go run ./cmd/bot
```

The database is created at `BOT_DB_PATH` (default `./data/bot.db`).

### 4. Connect WhatsApp

Create a user in WuzAPI, scan the QR code in the WuzAPI admin UI and copy the
user token into `WUZAPI_TOKEN`. The bot never handles the QR code itself.

If `BOT_PUBLIC_URL` is empty, register the webhook manually:

```
POST {WUZAPI_URL}/webhook
Token: {WUZAPI_TOKEN}
{"webhookURL": "https://your-bot.example.com/webhook", "subscribe": ["Message"]}
```

Send `/ping` from an allowed chat. The bot administrator is allowed everywhere
by default.

## Commands

| Command | Description |
| --- | --- |
| `/ping` | Uptime, version and latency. |
| `/help [command]` | Lists commands, optionally with details for one. |
| `/echo <text>` | Echoes the text (handy to test the round trip). |
| `/menu` | Lists installed modules and whether they are enabled. |
| `/config` | Shows the effective bot settings. |
| `/config -p` | Shows the permission policy of the current chat. |
| `/config -p allow all\|admin\|@user` | Changes the allow rule (admin only). |
| `/config -p deny all\|@user` | Changes the deny rule (admin only). |
| `/ai <question>` | Talks to the configured model. |
| `/ai status` | Model, memory and history status. |
| `/ai on\|off` | Enables or disables the AI in this chat (admin). |
| `/ai memory` | Prints the current `MEMORY.MD`. |
| `/ai memory add [me] <fact>` | Adds a fact to the chat or to yourself. |
| `/ai memory clear [me\|all]` | Clears memory. |
| `/ai memory share on\|off` | DM consent to be used in groups. |
| `/ai personality [text\|clear]` | Edits the first memory block. |
| `/ai reset` | Clears the AI history of the chat. |

The prefix is configurable with the `bot.command_prefix` setting (default `/`).

## Permissions

A policy has two independent parts:

- **allow mode**: `all`, `admin`, `users` or `none`.
- **deny mode**: `none`, `users` or `all`.

Evaluation order:

1. The bot administrator (`BOT_ADMIN_ID`) is always allowed.
2. `deny all` allows only users in the allow list; everyone else is denied.
3. Users in the deny list are denied.
4. The allow mode decides the rest (`admin` checks the group's admin list).

Defaults:

- Groups: `allow admin` (group admins and the bot admin).
- DMs: `deny all` (only the bot admin, or users explicitly added to the allow
  list while keeping `deny all`).

Group admin lookup uses `GET /group/info` with a 5-minute cache. If the API
fails, non-bot-admins are denied (fail closed).

## AI memory

The model receives a prompt built from:

1. `SOUL.MD` — global personality and safety rules.
2. `MEMORY.MD` — per-chat document:
   - `# Personality` (always present, editable via `/ai personality`).
   - `# Chat` — shared facts (groups) or DM facts.
   - `# Participants` — smaller per-participant notes (groups only).

Facts are stored in SQLite (the source of truth). Enable `AI_MEMORY_MIRROR=true`
to also write Markdown files under `AI_MEMORY_MIRROR_DIR`.

Scopes and caps:

- Group facts: `ai.memory.chat.max_facts` (default 100).
- Participant facts: `ai.memory.participant.max_facts` (default 20).
- DM facts: `ai.memory.dm.max_facts` (default 100).

DM memory is only used in a group when **both** sides opt in:
`ai.memory.share_dm` in the DM and `ai.memory.use_dm` in the group.

`ai.memory.enabled=false` disables facts but keeps the personality block.

To customize the global soul, copy the repository's `SOUL.md` into the data
volume and restart:

```bash
docker compose cp SOUL.md bot:/data/SOUL.md
docker compose restart bot
```

Without that file the bot uses the embedded default in
`internal/ai/default_soul.md`.

## Admin panel

The panel runs on `WEB_PANEL_ADDR` (default `:8081`) when
`WEB_PANEL_ENABLED=true`.

- Password login with rate limiting and signed, HttpOnly cookies.
- Dashboard with session status, AI status, module list and recent audit.
- Global settings and per-chat overrides with validation and reset.
- Policy editor for DMs and groups.
- Personality and fact editor, participant memory and recent AI history.
- Audit log of settings, policies and memory changes.

Set `WEB_PANEL_COOKIE_SECURE=true` when serving the panel over HTTPS.

## Configuration

All configuration is read from environment variables.

| Variable | Default | Description |
| --- | --- | --- |
| `WUZAPI_URL` | — (required) | Base URL of the WuzAPI instance. |
| `WUZAPI_TOKEN` | — (required) | User token used for API calls. |
| `WUZAPI_HMAC_KEY` | empty | Verifies `x-hmac-signature` when set. |
| `WUZAPI_TIMEOUT` | `20s` | Outbound HTTP timeout. |
| `BOT_ADMIN_ID` | — (required) | Admin phone/JID list, comma-separated. |
| `BOT_PUBLIC_URL` | empty | Public bot URL; enables webhook auto-registration. |
| `BOT_ADDR` | `:8080` | Webhook listen address. |
| `BOT_DB_PATH` | `./data/bot.db` | SQLite file. |
| `BOT_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. |
| `BOT_LOG_FORMAT` | `text` | `text` or `json`. |
| `BOT_SHUTDOWN_TIMEOUT` | `15s` | Graceful shutdown budget. |
| `BOT_WEBHOOK_MAX_BODY_MB` | `2` | Maximum webhook body size. |
| `AI_BASE_URL` | `https://api.openai.com/v1` | OpenAI-compatible endpoint. |
| `AI_API_KEY` | empty | Enables the AI command when set. |
| `AI_MODEL` | `gpt-4o-mini` | Default model. |
| `AI_SOUL_PATH` | `/data/SOUL.md` | Custom soul file. |
| `AI_TIMEOUT` | `60s` | Model request timeout. |
| `AI_MEMORY_MIRROR` | `false` | Also write Markdown memory files. |
| `AI_MEMORY_MIRROR_DIR` | `/data/memory` | Mirror directory. |
| `WEB_PANEL_ENABLED` | `true` | Enables the admin panel. |
| `WEB_PANEL_ADDR` | `:8081` | Panel listen address. |
| `WEB_PANEL_PASSWORD` | empty | Required when the panel is enabled (8+ chars). |
| `WEB_PANEL_COOKIE_SECURE` | `false` | Secure cookie flag (HTTPS). |
| `WEB_PANEL_SESSION_TTL` | `12h` | Session lifetime. |

Runtime settings (editable in the panel or with `/config`) live in SQLite and
are validated against the registry in `internal/settings`.

## Project layout

```
cmd/bot/            entry point, flags and healthcheck probe
internal/app/       dependency wiring and HTTP servers
internal/bot/       webhook, dispatch, rate limiting, health
internal/wa/        webhook parsing and command splitting
internal/module/    module contract and registry
internal/modules/   ping, help, echo, menu, config, ai
internal/settings/  typed registry and precedence
internal/perms/     policy evaluation and group-admin cache
internal/ai/        model client, soul, memory and extraction
internal/store/     SQLite access and migrations
internal/web/       admin panel (templates and static assets)
internal/wuzapi/    outbound WuzAPI client
```

## Development

```bash
make test      # go test ./...
make vet       # go vet ./...
make fmt       # gofmt -w .
make lint      # format check + vet + test
make build     # bin/bot with the version injected
make version-show   # show current version
make version-bump-patch   # 0.1.0 -> 0.1.1
make version-bump-minor   # 0.1.0 -> 0.2.0
make version-bump-major   # 0.1.0 -> 1.0.0
```

Add a module by following the checklist in [AGENTS.MD](AGENTS.MD).

## CI/CD

- `.github/workflows/ci.yml` — formatting, vet, tests with race detector and a
  build on every push and pull request.
- `.github/workflows/image.yml` — builds and pushes to GHCR on every push to
  `main` and on `v*` tags. Every published image carries the semantic version
  from `VERSION` (`vX.Y.Z`), the immutable `sha-<7>` tag, and `latest` (only on
  `main`).
- `.github/workflows/deploy.yml` — automated SSH deploy (kept for future use;
  not required for manual deploy on Tailscale).

### Manual release flow (semantic versioning)

1. Bump the version (creates a commit and a `vX.Y.Z` tag):

   ```bash
   make version-bump-patch   # or minor / major
   ```

2. Push to GitHub (this triggers the Image workflow):

   ```bash
   git push origin main --tags
   ```

3. Wait for the Image workflow to finish on GitHub Actions.

4. On your Tailscale server, deploy the new version:

   ```bash
   cd /caminho/do/projeto
   docker compose pull bot
   docker compose up -d --no-deps bot
   ```

   Or pin to a specific immutable image:

   ```bash
   export BOT_IMAGE=ghcr.io/vandersoncurty/wuzapi-bot-template:sha-abc1234
   docker compose up -d --no-deps bot
   ```

## Security notes

- Keep `WUZAPI_TOKEN`, `AI_API_KEY` and `WEB_PANEL_PASSWORD` out of version
  control.
- Set `WUZAPI_HMAC_KEY` so only WuzAPI can deliver webhooks.
- Serve the panel over HTTPS and set `WEB_PANEL_COOKIE_SECURE=true`.
- The panel binds to a separate port; do not expose it publicly without a
  reverse proxy and TLS.
- The bot never logs message bodies; AI history is stored only when the AI
  module is used.
