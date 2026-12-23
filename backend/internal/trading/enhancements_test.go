package trading_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/trading-platform/backend/internal/config"
	"github.com/trading-platform/backend/internal/exchanges"
	"github.com/trading-platform/backend/internal/listener"
	"github.com/trading-platform/backend/internal/notifications"
	"github.com/trading-platform/backend/internal/trading"
	"github.com/trading-platform/backend/internal/websocket"
)

func TestClientControlledAuthorizationAndSync(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := &config.Config{
		TradingMode:           config.ModePaper,
		WorkerPoolSize:        4,
		MaxConcurrencyPerExch: 4,
		ExecutionTimeout:      2 * time.Second,
		AccountMaxSyncAge:     5 * time.Minute,
		CORSAllowedOrigins:    []string{"http://localhost:5173"},
	}
	reg := exchanges.NewRegistry()
	reg.Register(exchanges.NewMockAdapter("shark", "Shark Paper"))

	svc := trading.NewService(cfg, logger, reg, websocket.NewHub(cfg, logger), notifications.NewService(logger))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.StartWorkers(ctx)
	defer svc.StopWorkers()

	acct, err := svc.CreateClient(ctx, "org-auth", "master-1", "master_trader", trading.AddClientRequest{
		ClientCode: "CL1", DisplayName: "Client One", Email: "cl1@test.com", ExchangeCode: "shark", AccountLabel: "Main",
	})
	if err != nil {
		t.Fatalf("create client: %v", err)
	}
	if _, err := svc.ConnectClientAPI(ctx, "org-auth", "master-1", "master_trader", acct.ID, trading.ConnectAPIRequest{
		ExchangeCode: "shark", APIKey: "key-cl1-123456", APISecret: "sec-cl1",
	}); err != nil {
		t.Fatalf("connect client: %v", err)
	}
	if _, err := svc.ToggleAutomatedTrading("org-auth", "master-1", "master_trader", "", acct.ID, true); err != nil {
		t.Fatalf("toggle automation: %v", err)
	}

	// Another client cannot revoke this account
	if _, err := svc.RevokeClientAuthorization(ctx, "org-auth", "user-other", "client", "other-client", acct.ID); err == nil {
		t.Fatal("expected cross-client authorization revocation to be rejected")
	}

	// Owning client revokes authorization -> must block subsequent copy execution
	revoked, err := svc.RevokeClientAuthorization(ctx, "org-auth", "user-cl1", "client", acct.ClientID, acct.ID)
	if err != nil {
		t.Fatalf("client revoke authorization: %v", err)
	}
	if revoked.CopyAuthorized || revoked.SyncStatus != trading.SyncStateAuthorizationRevoked {
		t.Fatalf("expected AUTHORIZATION_REVOKED, got authorized=%v sync=%s", revoked.CopyAuthorized, revoked.SyncStatus)
	}

	svc.HandleDetectedMasterEvent(ctx, listener.DetectedMasterEvent{
		OrganizationID:     "org-auth",
		MasterConnectionID: "mc-auth",
		EventID:            "shark:ord-auth-1:FILLED:0.1",
		DedupKey:           "shark:ord-auth-1:FILLED:0.1",
		EventType:          listener.EventOrderFilled,
		ExchangeCode:       "shark",
		ExchangeOrderID:    "ord-auth-1",
		Symbol:             "BTC/USDT",
		MarketType:         "FUTURES",
		Side:               "BUY",
		OrderType:          "MARKET",
		OrderStatus:        "FILLED",
		TotalQty:           decimal.NewFromFloat(0.1),
		DeltaCopyQty:       decimal.NewFromFloat(0.1),
		AvgFillPrice:       decimal.NewFromFloat(90000),
		CopyPolicy:         listener.PolicyOnFill,
		SourceChannel:      listener.SourceChannelSocketIO,
		DetectedAt:         time.Now().UTC(),
	})
	time.Sleep(80 * time.Millisecond)

	if execs := svc.ListExecutions("org-auth", "master_trader", ""); len(execs) != 0 {
		t.Fatalf("expected 0 executions after client authorization revocation, got %d", len(execs))
	}

	// Re-authorize and sync
	if _, err := svc.GrantClientAuthorization(ctx, "org-auth", "user-cl1", "client", acct.ClientID, acct.ID); err != nil {
		t.Fatalf("grant authorization: %v", err)
	}
	synced, err := svc.SyncAccountNow(ctx, "org-auth", "user-cl1", "client", acct.ClientID, acct.ID)
	if err != nil {
		t.Fatalf("sync account: %v", err)
	}
	if synced.LastSyncAt.IsZero() {
		t.Fatal("expected LastSyncAt to be updated on sync")
	}
}

func TestLatencyPercentilesP1ToP100AndPnLReport(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := &config.Config{
		TradingMode:           config.ModeDemo,
		DefaultReportTimezone: "Asia/Kolkata",
		WorkerPoolSize:        4,
		MaxConcurrencyPerExch: 4,
		ExecutionTimeout:      2 * time.Second,
		CORSAllowedOrigins:    []string{"http://localhost:5173"},
	}
	reg := exchanges.NewRegistry()
	reg.Register(exchanges.NewMockAdapter("shark", "Shark Demo"))
	svc := trading.NewService(cfg, logger, reg, websocket.NewHub(cfg, logger), notifications.NewService(logger))

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.StartWorkers(ctx)
	defer svc.StopWorkers()

	svc.HandleDetectedMasterEvent(ctx, listener.DetectedMasterEvent{
		OrganizationID:     "org-default",
		MasterConnectionID: "mc-demo",
		EventID:            "shark:ord-lat-1:FILLED:0.05",
		DedupKey:           "shark:ord-lat-1:FILLED:0.05",
		EventType:          listener.EventOrderFilled,
		ExchangeCode:       "shark",
		ExchangeOrderID:    "ord-lat-1",
		Symbol:             "BTC/USDT",
		MarketType:         "FUTURES",
		Side:               "BUY",
		OrderType:          "MARKET",
		OrderStatus:        "FILLED",
		TotalQty:           decimal.NewFromFloat(0.05),
		DeltaCopyQty:       decimal.NewFromFloat(0.05),
		AvgFillPrice:       decimal.NewFromFloat(92000),
		CopyPolicy:         listener.PolicyOnFill,
		SourceChannel:      listener.SourceChannelSocketIO,
		DetectedAt:         time.Now().UTC(),
	})
	time.Sleep(150 * time.Millisecond)

	stats := svc.ComputeLatencyPercentiles("org-default", trading.LatencyFilter{Symbol: "BTC/USDT"})
	if len(stats.Percentiles) != 100 && stats.SampleCount > 0 {
		t.Fatalf("expected 100 percentiles (P1..P100), got %d", len(stats.Percentiles))
	}

	rep := svc.GeneratePnLReport("org-default", "master_trader", "", trading.PnLReportFilter{Granularity: "day"})
	if rep.Timezone != "Asia/Kolkata" || len(rep.ByClient) == 0 {
		t.Fatalf("expected Asia/Kolkata P&L report with clients, got %+v", rep)
	}
	csvOut := trading.FormatPnLReportCSV(rep)
	if csvOut == "" {
		t.Fatal("expected non-empty CSV output")
	}
}

func BenchmarkDispatchCopyExecution_Clients(b *testing.B) {
	for _, clientCount := range []int{1, 10, 50, 100} {
		b.Run(fmt.Sprintf("clients_%d", clientCount), func(b *testing.B) {
			logger := slog.New(slog.NewTextHandler(io.Discard, nil))
			cfg := &config.Config{
				TradingMode:           config.ModePaper,
				WorkerPoolSize:        16,
				MaxConcurrencyPerExch: 16,
				ExecutionTimeout:      2 * time.Second,
				CORSAllowedOrigins:    []string{"http://localhost:5173"},
			}
			reg := exchanges.NewRegistry()
			reg.Register(exchanges.NewMockAdapter("shark", "Shark Paper"))
			svc := trading.NewService(cfg, logger, reg, websocket.NewHub(cfg, logger), notifications.NewService(logger))
			ctx := context.Background()
			for i := 0; i < clientCount; i++ {
				acct, _ := svc.CreateClient(ctx, "org-bench", "m-1", "master_trader", trading.AddClientRequest{
					ClientCode: fmt.Sprintf("B%03d", i), DisplayName: fmt.Sprintf("Bench %03d", i),
					Email: fmt.Sprintf("b%03d@test.com", i), ExchangeCode: "shark", AccountLabel: "B",
				})
				_, _ = svc.ConnectClientAPI(ctx, "org-bench", "m-1", "master_trader", acct.ID, trading.ConnectAPIRequest{
					ExchangeCode: "shark", APIKey: fmt.Sprintf("key-bench-%04d", i), APISecret: "sec",
				})
				_, _ = svc.ToggleAutomatedTrading("org-bench", "m-1", "master_trader", "", acct.ID, true)
			}

			b.ResetTimer()
			for n := 0; n < b.N; n++ {
				svc.HandleDetectedMasterEvent(ctx, listener.DetectedMasterEvent{
					OrganizationID:     "org-bench",
					MasterConnectionID: "mc-bench",
					EventID:            fmt.Sprintf("shark:ord-%d:FILLED:0.01", n),
					DedupKey:           fmt.Sprintf("shark:ord-%d:FILLED:0.01", n),
					EventType:          listener.EventOrderFilled,
					ExchangeCode:       "shark",
					ExchangeOrderID:    fmt.Sprintf("ord-%d", n),
					Symbol:             "BTC/USDT",
					MarketType:         "FUTURES",
					Side:               "BUY",
					OrderType:          "MARKET",
					OrderStatus:        "FILLED",
					TotalQty:           decimal.NewFromFloat(0.01),
					DeltaCopyQty:       decimal.NewFromFloat(0.01),
					AvgFillPrice:       decimal.NewFromFloat(90000),
					CopyPolicy:         listener.PolicyOnFill,
					SourceChannel:      listener.SourceChannelSocketIO,
					DetectedAt:         time.Now().UTC(),
				})
			}
		})
	}
}
