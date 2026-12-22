package trading_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/trading-platform/backend/internal/config"
	"github.com/trading-platform/backend/internal/exchanges"
	"github.com/trading-platform/backend/internal/notifications"
	"github.com/trading-platform/backend/internal/trading"
	"github.com/trading-platform/backend/internal/websocket"
)

func TestMultiClientParallelExecutionAndIsolation(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := &config.Config{
		TradingMode:           config.ModeDemo,
		WorkerPoolSize:        8,
		MaxConcurrencyPerExch: 4,
		ExecutionTimeout:      2 * time.Second,
		CORSAllowedOrigins:    []string{"http://localhost:5173"},
	}

	reg := exchanges.NewRegistry()
	mock := exchanges.NewMockAdapter("shark", "Shark Demo")
	// Inject partial fill on account 2 and timeout+reconcile on account 3
	mock.SetFailureMode("shrk_****_1001", exchanges.MockPartialFill)
	mock.SetFailureMode("shrk_****_1002", exchanges.MockTimeout)
	reg.Register(mock)

	hub := websocket.NewHub(cfg, logger)
	notif := notifications.NewService(logger)
	svc := trading.NewService(cfg, logger, reg, hub, notif)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.StartWorkers(ctx)
	defer svc.StopWorkers()

	// Verify client isolation: client-01 sees only 1 account
	clientAccts := svc.ListAccounts("org-default", "client", "client-01")
	if len(clientAccts) != 1 || clientAccts[0].ClientID != "client-01" {
		t.Fatalf("expected strict client isolation, got %d accounts", len(clientAccts))
	}

	// Master BUY across 10 seeded accounts (8 eligible, 2 ineligible: 1 paused, 1 disconnected)
	resp, err := svc.ExecuteMasterOrder(ctx, "org-default", "master-1", "master_trader", trading.MasterCommandRequest{
		IdempotencyKey: "idem-001",
		ExchangeCode:   "shark",
		MarketType:     "FUTURES",
		Symbol:         "BTC/USDT",
		Side:           "BUY",
		OrderType:      "MARKET",
		Quantity:       decimal.NewFromFloat(0.05),
	})
	if err != nil {
		t.Fatalf("execute master order: %v", err)
	}
	if resp.EligibleCount != 8 || resp.IneligibleCount != 2 {
		t.Fatalf("expected 8 eligible and 2 ineligible, got %d / %d", resp.EligibleCount, resp.IneligibleCount)
	}

	// Duplicate idempotency key must return the exact same command without duplicate orders
	dupResp, err := svc.ExecuteMasterOrder(ctx, "org-default", "master-1", "master_trader", trading.MasterCommandRequest{
		IdempotencyKey: "idem-001",
		ExchangeCode:   "shark",
		MarketType:     "FUTURES",
		Symbol:         "BTC/USDT",
		Side:           "BUY",
		OrderType:      "MARKET",
		Quantity:       decimal.NewFromFloat(0.05),
	})
	if err != nil || dupResp.MasterTradeID != resp.MasterTradeID {
		t.Fatal("idempotency check failed")
	}

	time.Sleep(150 * time.Millisecond)
	execs := svc.ListExecutions("org-default", "master_trader", "")
	if len(execs) != 8 {
		t.Fatalf("expected 8 execution records, got %d", len(execs))
	}
}
