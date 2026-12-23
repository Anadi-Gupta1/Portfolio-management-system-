package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/trading-platform/backend/internal/config"
	"github.com/trading-platform/backend/internal/database"
	"github.com/trading-platform/backend/internal/exchanges"
	"github.com/trading-platform/backend/internal/notifications"
	"github.com/trading-platform/backend/internal/repository"
	"github.com/trading-platform/backend/internal/security"
	"github.com/trading-platform/backend/internal/trading"
	"github.com/trading-platform/backend/internal/websocket"
)

// Standalone background worker entrypoint for durable job execution,
// expired-lease reconciliation, and startup master event recovery.
func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg, err := config.Load()
	if err != nil {
		logger.Error("worker_config_failed", "error", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	db, err := database.Connect(ctx, cfg)
	if err != nil {
		logger.Error("worker_db_connect_failed", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	var encryptor *security.EnvelopeEncryptor
	if cfg.CredentialMasterKeyB64 != "" {
		enc, encErr := security.NewEnvelopeEncryptor(cfg.CredentialMasterKeyB64)
		if encErr != nil {
			logger.Error("worker_encryptor_init_failed", "error", encErr)
			os.Exit(1)
		}
		encryptor = enc
	}

	registry := exchanges.NewRegistry()
	if cfg.TradingMode == config.ModeLive && cfg.LiveTradingEnabled {
		registry.Register(exchanges.NewSharkAdapter(cfg.SharkBaseURL, cfg.SharkTimeout))
		registry.Register(exchanges.NewBinanceAdapter(cfg.BinanceBaseURL, cfg.BinanceTimeout))
		registry.Register(exchanges.NewBybitAdapter(cfg.BybitBaseURL, cfg.BybitTimeout))
		registry.Register(exchanges.NewOKXAdapter(cfg.OKXBaseURL, cfg.OKXTimeout))
	} else {
		registry.Register(exchanges.NewMockAdapter("shark", "Shark Exchange ("+string(cfg.TradingMode)+")"))
	}

	hub := websocket.NewHub(cfg, logger)
	notifSvc := notifications.NewService(logger)
	svc := trading.NewService(cfg, logger, registry, hub, notifSvc)
	if db != nil {
		svc.SetPersistence(repository.NewPostgresRepository(db, encryptor), encryptor)
	}
	svc.StartWorkers(ctx)
	if err := svc.RestoreFromDatabase(ctx); err != nil {
		logger.Warn("worker_restore_failed", "error", err)
	}

	logger.Info("background_worker_started", "reconciliation_interval", cfg.ReconciliationInterval, "trading_mode", cfg.TradingMode)
	ticker := time.NewTicker(cfg.ReconciliationInterval)
	defer ticker.Stop()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	for {
		select {
		case <-quit:
			logger.Info("background_worker_stopping")
			cancel()
			svc.StopWorkers()
			return
		case <-ticker.C:
			if db != nil {
				if err := db.Ready(ctx); err != nil {
					logger.Warn("reconciliation_db_unavailable", "error", err)
				}
			}
		}
	}
}
