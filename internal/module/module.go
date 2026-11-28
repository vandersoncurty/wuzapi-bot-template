// Package module defines the contract every bot module implements.
package module

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/ai"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/perms"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/settings"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/store"
)

// Services is the dependency bag shared by modules.
type Services struct {
	Settings  *settings.Service
	Store     *store.Store
	Perms     *perms.Service
	AI        *ai.Service
	Registry  *Registry
	Version   string
	StartedAt time.Time
	AdminIDs  []string
}

// Bot is the outbound capability exposed to modules.
type Bot interface {
	// Send delivers a plain text message and returns the WuzAPI message ID.
	Send(ctx context.Context, chatJID, text string) (string, error)
	// Reply quotes a message and returns the WuzAPI message ID.
	Reply(ctx context.Context, chatJID, messageID, participant, text string) (string, error)
	GroupTitle(ctx context.Context, groupJID string) (string, error)
	IsGroupAdmin(ctx context.Context, groupJID string, userJIDs []string) (bool, error)
}

// Chat is the conversation a command came from.
type Chat struct {
	JID     string
	IsGroup bool
	Title   string
}

// Sender identifies the user who triggered the command.
type Sender struct {
	JIDs         []string
	JID          string
	Name         string
	IsBotAdmin   bool
	IsGroupAdmin bool
}

// Context is passed to every module invocation.
type Context struct {
	Ctx       context.Context
	Bot       Bot
	Chat      Chat
	Sender    Sender
	Command   string
	Args      []string
	Text      string
	Mentions  []string
	MessageID string
	Services  *Services
	Log       *slog.Logger
}

// ArgsText returns the arguments joined by spaces.
func (c *Context) ArgsText() string { return strings.TrimSpace(strings.Join(c.Args, " ")) }

// IsAdmin reports whether the sender may change chat configuration.
func (c *Context) IsAdmin() bool {
	return c.Sender.IsBotAdmin || c.Sender.IsGroupAdmin
}

// Response is what a module returns to be sent back.
type Response struct {
	Text  string
	Quote bool
}

// Module is implemented by every command.
type Module interface {
	// ID is the stable identifier used in settings (modules.<id>.enabled).
	ID() string
	// Name is the human-readable name.
	Name() string
	// Description is a one-line summary.
	Description() string
	// Command is the primary command without the prefix.
	Command() string
	// Aliases are alternative commands without the prefix.
	Aliases() []string
	// Usage lists examples, without the prefix.
	Usage() []string
	// Settings declares module settings. The registry adds modules.<id>.enabled.
	Settings() []settings.Def
	// Run executes the command.
	Run(*Context) (*Response, error)
}

// UserError is an error whose message is safe to show to the user.
type UserError struct{ Message string }

func (e *UserError) Error() string { return e.Message }

// Errorf builds a UserError.
func Errorf(format string, args ...any) error {
	return &UserError{Message: fmt.Sprintf(format, args...)}
}

// AsUserError extracts a user-safe message.
func AsUserError(err error) (string, bool) {
	var ue *UserError
	if errors.As(err, &ue) {
		return ue.Message, true
	}
	return "", false
}

// EnabledKey returns the settings key that toggles a module.
func EnabledKey(id string) string { return "modules." + id + ".enabled" }
