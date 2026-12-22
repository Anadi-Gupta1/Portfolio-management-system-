package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/trading-platform/backend/internal/api"
	"github.com/trading-platform/backend/internal/config"
	"github.com/trading-platform/backend/internal/database"
	"github.com/trading-platform/backend/internal/exchanges"
	"github.com/trading-platform/backend/internal/notifications"
	"github.com/trading-platform/backend/internal/trading"
	"github.com/trading-platform/backend/internal/websocket"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	cfg, err := config.Load()
	if err != nil {
		logger.Error("config_load_failed", "error", err)
		os.Exit(1)
	}

	// Provide a safe local dev JWT secret only in non-production when unset
	if cfg.AppEnv != "production" && cfg.SupabaseJWTSecret == "" {
		cfg.SupabaseJWTSecret = "dev-local-only-jwt-secret-change-in-prod"
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	db, err := database.Connect(ctx, cfg)
	if err != nil {
		logger.Error("db_connect_failed", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	registry := exchanges.NewRegistry()
	if cfg.TradingMode == config.ModeLive && cfg.LiveTradingEnabled {
		registry.Register(exchanges.NewSharkAdapter(cfg.SharkBaseURL, cfg.SharkTimeout))
	} else {
		// DEMO and PAPER modes strictly use isolated mock/paper adapters — never live credentials
		registry.Register(exchanges.NewMockAdapter("shark", "Shark Exchange ("+string(cfg.TradingMode)+")"))
	}

	hub := websocket.NewHub(cfg, logger)
	notifSvc := notifications.NewService(logger)
	tradingSvc := trading.NewService(cfg, logger, registry, hub, notifSvc)
	tradingSvc.StartWorkers(ctx)

	router := api.NewRouter(cfg, logger, db, registry, tradingSvc, notifSvc, hub)

	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		logger.Info("api_server_starting", "port", cfg.Port, "trading_mode", cfg.TradingMode)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.Error("api_server_error", "error", err)
			os.Exit(1)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("api_server_shutting_down")
	cancel()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	_ = srv.Shutdown(shutdownCtx)
	tradingSvc.StopWorkers()
}
