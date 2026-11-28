// Package config loads and validates the bot configuration from environment
// variables. Every option has a documented default; only the WuzAPI
// credentials and the bot administrator are mandatory.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is the fully resolved runtime configuration.
type Config struct {
	Addr            string
	PublicURL       string
	DBPath          string
	LogLevel        string
	LogFormat       string
	AdminIDs        []string
	ShutdownTimeout time.Duration
	WebhookMaxBody  int64
	BotJID          string
	WuzAPI          WuzAPIConfig
	AI              AIConfig
	Web             WebConfig
	Memory          MemoryConfig
}

// WuzAPIConfig holds the credentials and tuning for the WuzAPI client.
type WuzAPIConfig struct {
	URL     string
	Token   string
	HMACKey string
	Timeout time.Duration
}

// AIConfig holds the OpenAI-compatible endpoint configuration.
type AIConfig struct {
	BaseURL   string
	APIKey    string
	Model     string
	SoulPath  string
	Timeout   time.Duration
	RateLimit int
}

// WebConfig controls the optional administration panel.
type WebConfig struct {
	Enabled      bool
	Addr         string
	Password     string
	CookieSecure bool
	SessionTTL   time.Duration
}

// MemoryConfig controls the optional Markdown mirror of AI memory.
type MemoryConfig struct {
	Mirror    bool
	MirrorDir string
}

// Load reads the environment and validates the result.
func Load() (*Config, error) {
	cfg := &Config{
		Addr:            env("BOT_ADDR", ":8080"),
		PublicURL:       strings.TrimRight(env("BOT_PUBLIC_URL", ""), "/"),
		DBPath:          env("BOT_DB_PATH", "./data/bot.db"),
		LogLevel:        strings.ToLower(env("BOT_LOG_LEVEL", "info")),
		LogFormat:       strings.ToLower(env("BOT_LOG_FORMAT", "text")),
		ShutdownTimeout: envDuration("BOT_SHUTDOWN_TIMEOUT", 15*time.Second),
		WebhookMaxBody:  int64(envInt("BOT_WEBHOOK_MAX_BODY_MB", 8)) << 20,
		AdminIDs:        splitList(env("BOT_ADMIN_ID", "")),
		BotJID:          env("BOT_JID", ""),
		WuzAPI: WuzAPIConfig{
			URL:     strings.TrimRight(env("WUZAPI_URL", ""), "/"),
			Token:   env("WUZAPI_TOKEN", ""),
			HMACKey: env("WUZAPI_HMAC_KEY", ""),
			Timeout: envDuration("WUZAPI_TIMEOUT", 20*time.Second),
		},
		AI: AIConfig{
			BaseURL:   strings.TrimRight(env("AI_BASE_URL", "https://api.openai.com/v1"), "/"),
			APIKey:    env("AI_API_KEY", ""),
			Model:     env("AI_MODEL", "gpt-4o-mini"),
			SoulPath:  env("AI_SOUL_PATH", "/data/SOUL.md"),
			Timeout:   envDuration("AI_TIMEOUT", 60*time.Second),
			RateLimit: envInt("AI_RATE_LIMIT", 40),
		},
		Web: WebConfig{
			Enabled:      envBool("WEB_PANEL_ENABLED", true),
			Addr:         env("WEB_PANEL_ADDR", ":8081"),
			Password:     env("WEB_PANEL_PASSWORD", ""),
			CookieSecure: envBool("WEB_PANEL_COOKIE_SECURE", false),
			SessionTTL:   envDuration("WEB_PANEL_SESSION_TTL", 12*time.Hour),
		},
		Memory: MemoryConfig{
			Mirror:    envBool("AI_MEMORY_MIRROR", false),
			MirrorDir: env("AI_MEMORY_MIRROR_DIR", "/data/memory"),
		},
	}

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Validate checks mandatory fields and normalizes values.
func (c *Config) Validate() error {
	var problems []string

	if c.WuzAPI.URL == "" {
		problems = append(problems, "WUZAPI_URL is required (example: http://wuzapi:8080)")
	} else if u, err := url.Parse(c.WuzAPI.URL); err != nil || u.Scheme == "" || u.Host == "" {
		problems = append(problems, "WUZAPI_URL must be a valid absolute URL")
	}
	if c.WuzAPI.Token == "" {
		problems = append(problems, "WUZAPI_TOKEN is required")
	}
	if len(c.AdminIDs) == 0 {
		problems = append(problems, "BOT_ADMIN_ID is required (phone number or full JID)")
	}

	seen := make(map[string]struct{}, len(c.AdminIDs))
	normalized := make([]string, 0, len(c.AdminIDs))
	for _, raw := range c.AdminIDs {
		id, err := NormalizeJID(raw)
		if err != nil {
			problems = append(problems, fmt.Sprintf("BOT_ADMIN_ID %q: %v", raw, err))
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		normalized = append(normalized, id)
	}
	c.AdminIDs = normalized

	if c.Web.Enabled && len(c.Web.Password) < 8 {
		problems = append(problems, "WEB_PANEL_PASSWORD must have at least 8 characters when the panel is enabled")
	}
	if c.Web.Enabled && c.Web.Addr == c.Addr {
		problems = append(problems, "WEB_PANEL_ADDR must differ from BOT_ADDR")
	}
	if c.WebhookMaxBody < 64<<10 {
		c.WebhookMaxBody = 2 << 20
	}
	if c.AI.Model == "" {
		c.AI.Model = "gpt-4o-mini"
	}
	if c.AI.BaseURL == "" {
		c.AI.BaseURL = "https://api.openai.com/v1"
	}
	if c.LogFormat != "json" {
		c.LogFormat = "text"
	}

	if len(problems) > 0 {
		return errors.New(strings.Join(problems, "; "))
	}
	return nil
}

// NormalizeJID converts a phone number or JID into a comparable JID. Phone
// numbers are stripped of punctuation and suffixed with @s.whatsapp.net.
func NormalizeJID(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("empty identifier")
	}
	if strings.Contains(raw, "@") {
		parts := strings.SplitN(raw, "@", 2)
		if strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
			return "", errors.New("invalid JID")
		}
		return strings.ToLower(strings.TrimSpace(raw)), nil
	}
	digits := digitsOnly(raw)
	if len(digits) < 8 {
		return "", errors.New("phone number is too short")
	}
	return digits + "@s.whatsapp.net", nil
}

// JIDUser returns the local part of a JID (everything before @).
func JIDUser(jid string) string {
	if i := strings.IndexByte(jid, '@'); i >= 0 {
		return jid[:i]
	}
	return jid
}

// SameIdentity reports whether two JIDs refer to the same person, comparing
// the full JID and the numeric local part (which covers phone vs LID forms
// when the alternate JID is available). Device suffixes such as ":88" on LID
// JIDs are stripped before comparison.
func SameIdentity(a, b string) bool {
	a, b = strings.ToLower(strings.TrimSpace(a)), strings.ToLower(strings.TrimSpace(b))
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	ua, ub := stripDeviceSuffix(JIDUser(a)), stripDeviceSuffix(JIDUser(b))
	return ua != "" && ua == ub
}

// stripDeviceSuffix removes a ":<device>" suffix from a LID local part, e.g.
// "5511999999999:88" becomes "5511999999999".
func stripDeviceSuffix(local string) string {
	for i := len(local) - 1; i >= 0; i-- {
		if local[i] == ':' {
			return local[:i]
		}
	}
	return local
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

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return strings.TrimSpace(v)
	}
	return def
}

func envBool(key string, def bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok {
		return def
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return def
	}
}

func envInt(key string, def int) int {
	v, ok := os.LookupEnv(key)
	if !ok {
		return def
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return def
	}
	return n
}

func envDuration(key string, def time.Duration) time.Duration {
	v, ok := os.LookupEnv(key)
	if !ok {
		return def
	}
	d, err := time.ParseDuration(strings.TrimSpace(v))
	if err != nil {
		return def
	}
	return d
}

func splitList(v string) []string {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	parts := strings.FieldsFunc(v, func(r rune) bool {
		return r == ',' || r == ';' || r == ' ' || r == '\n'
	})
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
