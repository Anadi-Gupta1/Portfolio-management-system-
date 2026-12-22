package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"northstar/internal/httpapi"
	"northstar/internal/identity"
	"northstar/internal/notify"
	"northstar/internal/shark"
	"northstar/internal/trade"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	mode := env("APP_MODE", "demo")
	if mode != "demo" && mode != "paper" {
		return errors.New("APP_MODE must be demo or paper; live execution is unavailable")
	}
	addr := env("APP_ADDR", "127.0.0.1:8080")
	host, _, err := net.SplitHostPort(addr)
	if err != nil || mode == "demo" && !net.ParseIP(host).IsLoopback() {
		return errors.New("demo requires a loopback bind address")
	}
	origin := env("APP_ORIGIN", "http://127.0.0.1:5173")
	if os.Getenv("DATABASE_URL") == "" {
		return errors.New("DATABASE_URL is required")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	startup, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	verifier, err := identity.New(mode, os.Getenv("SUPABASE_URL"), os.Getenv("SUPABASE_PUBLISHABLE_KEY"))
	if err != nil {
		return err
	}
	store, err := trade.Open(startup, os.Getenv("DATABASE_URL"), mode)
	if err != nil {
		return errors.New("database startup failed")
	}
	defer store.Close()
	cfg := notify.Config{}
	if mode == "paper" && os.Getenv("OUTBOUND_REPORTS") == "enabled" {
		cfg = notify.Config{Organization: os.Getenv("REPORT_DELIVERY_ORG_ID"),
			EmailKey: os.Getenv("RESEND_API_KEY"), EmailFrom: os.Getenv("REPORT_EMAIL_FROM"), EmailTo: os.Getenv("REPORT_EMAIL_TO"),
			WhatsAppToken: os.Getenv("WHATSAPP_API_TOKEN"), WhatsAppPhoneID: os.Getenv("WHATSAPP_PHONE_ID"), WhatsAppTo: os.Getenv("REPORT_WHATSAPP_TO"),
			WhatsAppTemplate: os.Getenv("WHATSAPP_REPORT_TEMPLATE"), WhatsAppLanguage: os.Getenv("WHATSAPP_REPORT_LANGUAGE"),
			GraphVersion: os.Getenv("WHATSAPP_GRAPH_VERSION")}
		if cfg.Organization == "" {
			return errors.New("outbound reports require an explicitly configured workspace")
		}
	}
	delivery, err := notify.New(cfg)
	if err != nil {
		return err
	}
	endDelivery := delivery.Start(ctx, store, log)
	defer endDelivery()

	endWork := store.Workers(ctx, 10, log)
	defer endWork()
	var sharkConnections *trade.SharkConnections
	if mode == "paper" {
		sharkConnections, err = trade.NewSharkConnections(store, os.Getenv("SHARK_CONNECTION_KEY"), shark.ReadProductionWallet)
		if err != nil {
			return err
		}
	}
	live := trade.NewSharkLive(sharkConnections, func(key, secret string) (trade.LiveVenue, error) {
		return shark.NewPrivate(shark.ProductionOrigin, key, secret)
	})
	handler := httpapi.New(store, verifier, mode, origin, log, sharkConnections, live, os.Getenv("SHARK_LIVE_ENABLED") == "true")
	if err = httpapi.Static(handler, os.Getenv("WEB_ROOT"), os.Getenv("SUPABASE_URL")); err != nil {
		return errors.New("frontend build is missing")
	}
	srv := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 12 * time.Second, WriteTimeout: 15 * time.Second, IdleTimeout: 45 * time.Second, MaxHeaderBytes: 24 << 10}
	returned := make(chan error, 1)
	go func() { returned <- srv.ListenAndServe() }()
	log.Info("API started", "mode", mode, "address", addr)
	select {
	case err := <-returned:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown)
	}
	return nil
}

func env(k, defaultValue string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return defaultValue
}
