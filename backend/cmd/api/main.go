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
	"github.com/trading-platform/backend/internal/listener"
	"github.com/trading-platform/backend/internal/notifications"
	"github.com/trading-platform/backend/internal/repository"
	"github.com/trading-platform/backend/internal/security"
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

	var encryptor *security.EnvelopeEncryptor
	if cfg.CredentialMasterKeyB64 != "" {
		enc, encErr := security.NewEnvelopeEncryptor(cfg.CredentialMasterKeyB64)
		if encErr != nil {
			logger.Error("encryptor_init_failed", "error", encErr)
			os.Exit(1)
		}
		encryptor = enc
	}

	if cfg.TradingMode == config.ModeLive && (db == nil || encryptor == nil || cfg.AuthURL == "" || cfg.AuthKey == "") {
		logger.Error("live_dependencies_unavailable")
		os.Exit(1)
	}
	registry := exchanges.NewRegistry()
	if cfg.TradingMode == config.ModeLive && cfg.LiveTradingEnabled {
		registry.Register(exchanges.NewSharkAdapter(cfg.SharkBaseURL, cfg.SharkTimeout))
		registry.Register(exchanges.NewBinanceAdapter(cfg.BinanceBaseURL, cfg.BinanceTimeout))
		registry.Register(exchanges.NewBybitAdapter(cfg.BybitBaseURL, cfg.BybitTimeout))
		if cfg.DeltaIndiaLiveEnabled {
			registry.Register(exchanges.NewDeltaLiveAdapter(8*time.Second, cfg.DeltaIndiaApprovalFile))
		} else {
			registry.Register(exchanges.NewDeltaIndiaAdapter(8 * time.Second))
		}
		registry.Register(exchanges.NewOKXAdapter(cfg.OKXBaseURL, cfg.OKXTimeout))
	} else {
		// DEMO and PAPER modes strictly use isolated mock/paper adapters — never live credentials
		registry.Register(exchanges.NewMockAdapter("shark", "Shark Exchange ("+string(cfg.TradingMode)+")"))
		registry.Register(exchanges.NewMockAdapter("binance", "Binance ("+string(cfg.TradingMode)+")"))
		registry.Register(exchanges.NewMockAdapter("bybit", "Bybit ("+string(cfg.TradingMode)+")"))
		registry.Register(exchanges.NewMockAdapter(exchanges.DeltaIndia, "Delta Exchange India (simulated)"))
		registry.Register(exchanges.NewMockAdapter("okx", "OKX ("+string(cfg.TradingMode)+")"))
	}

	hub := websocket.NewHub(cfg, logger)
	notifSvc := notifications.NewService(logger)
	tradingSvc := trading.NewService(cfg, logger, registry, hub, notifSvc)
	sharkDirect := exchanges.NewSharkAdapter(cfg.SharkBaseURL, cfg.SharkTimeout)
	listenerMgr := listener.NewListenerManager(sharkDirect, cfg.SharkWSURL, logger, tradingSvc.HandleDetectedMasterEvent)
	listenerMgr.SetPositionHandler(tradingSvc.HandleMasterPositionUpdate)
	tradingSvc.SetListenerManager(listenerMgr)
	if db != nil {
		repo := repository.NewPostgresRepository(db, encryptor)
		listenerMgr.SetDurableStore(repo)
		tradingSvc.SetPersistence(repo, encryptor)
	} else if encryptor != nil {
		tradingSvc.SetPersistence(nil, encryptor)
	}
	if err := tradingSvc.RestoreFromDatabase(ctx); err != nil {
		logger.Warn("startup_restore_failed", "error", err)
	}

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
