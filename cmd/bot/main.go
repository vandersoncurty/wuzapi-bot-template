// Command bot runs the WhatsApp bot and the optional admin panel.
package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/vandersoncurty/wuzapi-bot-template/internal/app"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/config"
	"github.com/vandersoncurty/wuzapi-bot-template/internal/logx"
)

// version is injected with -ldflags "-X main.version=...".
var version = "dev"

func main() {
	var showVersion bool
	var healthcheck bool
	flag.BoolVar(&showVersion, "version", false, "print the build version and exit")
	flag.BoolVar(&healthcheck, "healthcheck", false, "probe the local /healthz endpoint and exit")
	flag.Parse()

	if showVersion {
		fmt.Println(version)
		return
	}
	if healthcheck {
		if err := checkHealth(); err != nil {
			fmt.Fprintln(os.Stderr, "healthcheck failed:", err)
			os.Exit(1)
		}
		return
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "configuration error:", err)
		os.Exit(1)
	}

	log := logx.New(cfg.LogLevel, cfg.LogFormat)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	application, err := app.New(ctx, cfg, log, version)
	if err != nil {
		log.Error("startup failed", "error", err)
		os.Exit(1)
	}
	if err := application.Run(ctx); err != nil {
		log.Error("runtime failed", "error", err)
		os.Exit(1)
	}
}

func checkHealth() error {
	url := strings.TrimSpace(os.Getenv("HEALTHCHECK_URL"))
	if url == "" {
		addr := strings.TrimSpace(os.Getenv("BOT_ADDR"))
		if addr == "" {
			addr = ":8080"
		}
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return fmt.Errorf("invalid BOT_ADDR %q: %w", addr, err)
		}
		if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
			host = "127.0.0.1"
		}
		url = "http://" + net.JoinHostPort(host, port) + "/healthz"
	}

	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %d from %s", resp.StatusCode, url)
	}
	return nil
}
