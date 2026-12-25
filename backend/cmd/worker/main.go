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
	"github.com/trading-platform/backend/internal/notifications"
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

	var scheduled string
	for {
		select {
		case <-quit:
			logger.Info("background_worker_stopping")
			return
		case <-ticker.C:
			if db != nil {
				if err := db.Ready(ctx); err != nil {
					logger.Warn("reconciliation_db_unavailable")
					continue
				}
				activeMode := string(cfg.GetTradingMode())
				var dbMode string
				if qErr := db.Pool.QueryRow(ctx, `SELECT trading_mode FROM public.organizations WHERE slug = 'apexsync' LIMIT 1`).Scan(&dbMode); qErr == nil && (dbMode == "PAPER" || dbMode == "LIVE" || dbMode == "DEMO") {
					activeMode = dbMode
				}
				now := time.Now().UTC()
				if day := now.Format("2006-01-02"); day != scheduled {
					if err := notifications.Schedule(ctx, db, activeMode, now); err != nil {
						logger.Warn("report_schedule_failed")
					} else {
						scheduled = day
					}
				}
				if err := notifications.DeliverOne(ctx, db, activeMode); err != nil {
					logger.Warn("report_delivery_state_error")
				}
			}
		}
	}
}
