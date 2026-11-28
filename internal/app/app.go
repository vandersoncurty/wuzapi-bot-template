// Package app wires configuration, storage, modules and HTTP servers.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	aisvc "github.com/vandersoncurty/wuzapi-bot-template/internal/ai"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/bot"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/config"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/module"
	aimod "github.com/vandersoncurty/wuzapi-bot-template/internal/modules/ai"
	configmod "github.com/vandersoncurty/wuzapi-bot-template/internal/modules/config"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/modules/echo"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/modules/help"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/modules/menu"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/modules/ping"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/perms"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/settings"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/store"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/web"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/wuzapi"
)

// App owns the long-lived resources.
type App struct {
	cfg       *config.Config
	log       *slog.Logger
	store     *store.Store
	bot       *bot.Bot
	panel     *web.Server
	client    *wuzapi.Client
	version   string
	startedAt time.Time
}

// New builds every dependency. It does not start listeners.
func New(ctx context.Context, cfg *config.Config, log *slog.Logger, version string) (*App, error) {
	started := time.Now()

	st, err := store.Open(ctx, cfg.DBPath)
	if err != nil {
		return nil, err
	}

	registry := settings.NewRegistry()
	registry.MustRegister(coreSettings()...)

	modules := module.NewRegistry()
	modules.MustRegister(ping.New())
	modules.MustRegister(help.New())
	modules.MustRegister(echo.New())
	modules.MustRegister(configmod.New())
	modules.MustRegister(menu.New())
	modules.MustRegister(aimod.New())

	if err := registry.Register(modules.Settings()...); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("app: register module settings: %w", err)
	}

	set := settings.NewService(st, registry)
	client := wuzapi.New(cfg.WuzAPI.URL, cfg.WuzAPI.Token, cfg.WuzAPI.Timeout)

	aiSvc, err := aisvc.New(cfg.AI, st, set, log, cfg.Memory.Mirror, cfg.Memory.MirrorDir)
	if err != nil {
		_ = st.Close()
		return nil, err
	}

	permissions := perms.NewService(st, set, client, cfg.AdminIDs, log)

	if err := permissions.EnsureDefaultRoles(ctx, "system"); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("app: ensure default roles: %w", err)
	}

	b := bot.New(bot.Options{
		Config:    cfg,
		Logger:    log,
		Store:     st,
		Settings:  set,
		Perms:     permissions,
		AI:        aiSvc,
		Client:    client,
		Registry:  modules,
		Version:   version,
		StartedAt: started,
	})

	a := &App{
		cfg:       cfg,
		log:       log,
		store:     st,
		bot:       b,
		client:    client,
		version:   version,
		startedAt: started,
	}

	if cfg.Web.Enabled {
		panel, err := web.New(web.Options{
			Config:    cfg,
			Logger:    log,
			Store:     st,
			Settings:  set,
			Perms:     permissions,
			AI:        aiSvc,
			Client:    client,
			Registry:  modules,
			Version:   version,
			StartedAt: started,
		})
		if err != nil {
			_ = st.Close()
			return nil, err
		}
		a.panel = panel
	}

	return a, nil
}

// Run starts the servers and blocks until the context is canceled.
func (a *App) Run(ctx context.Context) error {
	a.bot.Start(ctx)

	botMux := http.NewServeMux()
	botMux.Handle("POST /webhook", a.bot.WebhookHandler())
	botMux.Handle("GET /healthz", a.bot.HealthHandler())

	botSrv := &http.Server{
		Addr:              a.cfg.Addr,
		Handler:           botMux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       20 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	var panelSrv *http.Server
	if a.panel != nil {
		panelSrv = &http.Server{
			Addr:              a.cfg.Web.Addr,
			Handler:           a.panel.Handler(),
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       20 * time.Second,
			WriteTimeout:      20 * time.Second,
			IdleTimeout:       60 * time.Second,
		}
	}

	errCh := make(chan error, 2)
	go func() {
		a.log.Info("webhook server listening", "addr", a.cfg.Addr, "webhook", "/webhook")
		if err := botSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- fmt.Errorf("app: webhook server: %w", err)
		}
	}()
	if a.cfg.PublicURL != "" {
		go a.registerWebhook()
	}
	if panelSrv != nil {
		go func() {
			a.log.Info("panel listening", "addr", a.cfg.Web.Addr)
			if err := panelSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- fmt.Errorf("app: panel server: %w", err)
			}
		}()
	}

	var runErr error
	select {
	case <-ctx.Done():
		a.log.Info("shutdown requested")
	case runErr = <-errCh:
		a.log.Error("server failed", "error", runErr)
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), a.cfg.ShutdownTimeout)
	defer cancel()
	if err := botSrv.Shutdown(shutdownCtx); err != nil {
		a.log.Warn("webhook server shutdown", "error", err)
	}
	if panelSrv != nil {
		if err := panelSrv.Shutdown(shutdownCtx); err != nil {
			a.log.Warn("panel server shutdown", "error", err)
		}
	}

	a.bot.Stop()
	if err := a.store.Close(); err != nil {
		a.log.Warn("store close", "error", err)
	}
	a.log.Info("stopped")
	return runErr
}

// registerWebhook points WuzAPI at this deployment. It is best-effort: an
// unreachable WuzAPI at startup must not prevent the bot from booting.
func (a *App) registerWebhook() {
	url := a.cfg.PublicURL + "/webhook"
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := a.client.SetWebhook(ctx, url, []string{"Message"}); err != nil {
		a.log.Warn("could not register webhook automatically; configure it in WuzAPI",
			"url", url, "error", err)
		return
	}
	a.log.Info("webhook registered", "url", url)
}

// Version returns the build version.
func (a *App) Version() string { return a.version }

func coreSettings() []settings.Def {
	return []settings.Def{
		{
			Key: "bot.name", Title: "Bot name", Description: "Display name used in messages.",
			Type: settings.TypeString, Default: "WhatsApp Bot", Level: settings.LevelBot,
		},
		{
			Key: "bot.command_prefix", Title: "Command prefix", Description: "Character that starts a command.",
			Type: settings.TypeString, Default: "/", Level: settings.LevelBot,
		},
		{
			Key: "bot.timezone", Title: "Timezone", Description: "IANA timezone used for display.",
			Type: settings.TypeString, Default: "America/Sao_Paulo", Level: settings.LevelBot,
		},
		{
			Key: "bot.rate_limit_per_minute", Title: "Rate limit", Description: "Commands accepted per user per minute (0 disables).",
			Type: settings.TypeInt, Default: "20", Level: settings.LevelBot, Min: 0, Max: 600, Bounded: true,
		},
		{
			Key: "bot.denied_notice", Title: "Denied notice", Description: "Send a short notice when access is denied (at most once every 10 minutes).",
			Type: settings.TypeBool, Default: "true", Level: settings.LevelBot,
		},
		{
			Key: "access.group.default", Title: "Default group policy", Description: "Policy used by groups without an override. The bot admin is always allowed.",
			Type: settings.TypeEnum, Default: "allow_admin", Level: settings.LevelBot,
			Options: []string{"allow_admin", "allow_all", "deny_all"},
		},
		{
			Key: "access.dm.default", Title: "Default DM policy", Description: "Policy used by DMs without an override. The bot admin is always allowed.",
			Type: settings.TypeEnum, Default: "deny_all", Level: settings.LevelBot,
			Options: []string{"deny_all", "allow_all"},
		},
	}
}
