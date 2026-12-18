package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/pinn/takesort/internal/appdata"
	"github.com/pinn/takesort/internal/config"
	"github.com/pinn/takesort/internal/logger"
	"github.com/pinn/takesort/internal/web"
)

var version = "dev"

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
func main() {
	cfg, e := config.Load()
	if e != nil {
		slog.Error("config", "error", e)
		os.Exit(1)
	}
	slog.SetDefault(logger.Setup(cfg.LogLevel))
	if cfg.StateDir == appdata.State(cfg.WatchDir) {
		if err := appdata.MigrateLegacy(cfg.WatchDir, "/state"); err != nil {
			slog.Error("state migration", "error", err)
			os.Exit(1)
		}
	}
	s, e := web.Open(cfg.WatchDir, cfg.MediaDir, cfg.StateDir, cfg.DebounceInterval, cfg.DebounceChecks)
	if e != nil {
		slog.Error("queue", "error", e)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	done := make(chan struct{})
	go func() { defer close(done); s.Run(ctx) }()
	server := &http.Server{Addr: env("TAKESORT_HTTP_ADDR", ":8080"), Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	slog.Info("TakeSort web", "version", version, "address", server.Addr)
	if e = server.ListenAndServe(); e != nil && e != http.ErrServerClosed {
		slog.Error("http", "error", e)
		stop()
	}
	<-done
}
