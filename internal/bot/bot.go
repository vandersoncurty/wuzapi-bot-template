// Package bot wires the webhook, authorization, modules and outbound client.
package bot

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/ai"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/config"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/module"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/perms"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/settings"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/store"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/wuzapi"
)

// Options are the bot dependencies.
type Options struct {
	Config    *config.Config
	Logger    *slog.Logger
	Store     *store.Store
	Settings  *settings.Service
	Perms     *perms.Service
	AI        *ai.Service
	Client    *wuzapi.Client
	Registry  *module.Registry
	Version   string
	StartedAt time.Time
	BotJID    string
}

// Bot processes webhook events and runs commands.
type Bot struct {
	cfg      *config.Config
	log      *slog.Logger
	store    *store.Store
	settings *settings.Service
	perms    *perms.Service
	ai       *ai.Service
	client   *wuzapi.Client
	registry *module.Registry
	services *module.Services
	version  string
	botJID   string

	jobs      chan job
	wg        sync.WaitGroup
	ctx       context.Context
	cancel    context.CancelFunc
	limiter   *rateLimiter
	cooldown  *cooldown
	startedAt time.Time

	queueMu sync.RWMutex
	closed  bool
}

// New builds the bot.
func New(opts Options) *Bot {
	started := opts.StartedAt
	if started.IsZero() {
		started = time.Now()
	}
	b := &Bot{
		cfg:       opts.Config,
		log:       opts.Logger,
		store:     opts.Store,
		settings:  opts.Settings,
		perms:     opts.Perms,
		ai:        opts.AI,
		client:    opts.Client,
		registry:  opts.Registry,
		version:   opts.Version,
		botJID:    opts.BotJID,
		jobs:      make(chan job, 256),
		limiter:   newRateLimiter(),
		cooldown:  newCooldown(10 * time.Minute),
		startedAt: started,
	}
	b.services = &module.Services{
		Settings:  opts.Settings,
		Store:     opts.Store,
		Perms:     opts.Perms,
		AI:        opts.AI,
		Registry:  opts.Registry,
		Version:   opts.Version,
		StartedAt: started,
		AdminIDs:  opts.Config.AdminIDs,
	}
	return b
}

// Start launches workers and the retention janitor. Call Stop after the HTTP
// server has stopped accepting requests.
func (b *Bot) Start(ctx context.Context) {
	b.ctx, b.cancel = context.WithCancel(ctx)
	for i := 0; i < 8; i++ {
		b.wg.Add(1)
		go b.worker()
	}
	b.wg.Add(1)
	go b.janitor()
	b.log.Info("bot started", "workers", 8, "queue", cap(b.jobs))
}

// Stop drains the queue and waits for workers.
func (b *Bot) Stop() {
	if b.cancel != nil {
		b.cancel()
	}
	b.queueMu.Lock()
	if !b.closed {
		b.closed = true
		close(b.jobs)
	}
	b.queueMu.Unlock()
	b.wg.Wait()
}

// enqueue accepts a job unless the bot is shutting down. It never blocks.
func (b *Bot) enqueue(j job) bool {
	b.queueMu.RLock()
	defer b.queueMu.RUnlock()
	if b.closed {
		return false
	}
	select {
	case b.jobs <- j:
		return true
	default:
		return false
	}
}

func (b *Bot) worker() {
	defer b.wg.Done()
	for j := range b.jobs {
		b.handle(j)
	}
}

func (b *Bot) janitor() {
	defer b.wg.Done()
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()

	b.prune()
	for {
		select {
		case <-b.ctx.Done():
			return
		case <-ticker.C:
			b.prune()
		}
	}
}

func (b *Bot) prune() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if n, err := b.store.PruneProcessed(ctx, time.Now().Add(-7*24*time.Hour)); err != nil {
		b.log.Warn("failed to prune processed events", "error", err)
	} else if n > 0 {
		b.log.Debug("pruned processed events", "count", n)
	}

	days := b.settings.GetInt(ctx, "ai.history.retention_days", "")
	if days < 1 {
		days = 30
	}
	if n, err := b.store.PruneAIMessages(ctx, time.Now().AddDate(0, 0, -days)); err != nil {
		b.log.Warn("failed to prune ai history", "error", err)
	} else if n > 0 {
		b.log.Info("pruned ai history", "count", n, "retention_days", days)
	}
}

// Send delivers a plain text message and returns the WuzAPI message ID.
func (b *Bot) Send(ctx context.Context, chatJID, text string) (string, error) {
	res, err := b.client.SendText(ctx, chatJID, text, nil)
	if err != nil {
		return "", err
	}
	return res.ID, nil
}

// Reply quotes a message and returns the WuzAPI message ID.
func (b *Bot) Reply(ctx context.Context, chatJID, messageID, participant, text string) (string, error) {
	ctxInfo := &wuzapi.ContextInfo{StanzaID: messageID, Participant: participant}
	res, err := b.client.SendText(ctx, chatJID, text, ctxInfo)
	if err != nil {
		b.log.Warn("reply failed, falling back to plain send", "chat", chatJID, "error", err)
		res, err = b.client.SendText(ctx, chatJID, text, nil)
	}
	if err != nil {
		return "", err
	}
	return res.ID, nil
}

// GroupTitle returns the cached group subject.
func (b *Bot) GroupTitle(ctx context.Context, groupJID string) (string, error) {
	return b.perms.GroupTitle(ctx, groupJID)
}

// IsGroupAdmin checks whether any JID is an administrator of the group.
func (b *Bot) IsGroupAdmin(ctx context.Context, groupJID string, userJIDs []string) (bool, error) {
	return b.perms.IsGroupAdmin(ctx, groupJID, perms.NewUserRef(userJIDs...))
}
