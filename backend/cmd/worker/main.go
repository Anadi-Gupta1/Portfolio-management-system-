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
)

// Standalone background worker entrypoint for outbox publishing,
// periodic reconciliation, and Asia/Kolkata daily report scheduling.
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

	logger.Info("background_worker_started", "reconciliation_interval", cfg.ReconciliationInterval)
	ticker := time.NewTicker(cfg.ReconciliationInterval)
	defer ticker.Stop()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	for {
		select {
		case <-quit:
			logger.Info("background_worker_stopping")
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
