package trading_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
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

func TestAutoCopy_MultiTenantIsolationAndAllClientPermissions(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := &config.Config{
		TradingMode:           config.ModePaper,
		WorkerPoolSize:        8,
		MaxConcurrencyPerExch: 4,
		ExecutionTimeout:      2 * time.Second,
		CORSAllowedOrigins:    []string{"http://localhost:5173"},
	}

	reg := exchanges.NewRegistry()
	mock := exchanges.NewMockAdapter("shark", "Shark Paper")
	reg.Register(mock)

	hub := websocket.NewHub(cfg, logger)
	notif := notifications.NewService(logger)
	svc := trading.NewService(cfg, logger, reg, hub, notif)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.StartWorkers(ctx)
	defer svc.StopWorkers()

	// Create 2 clients in org-A and 1 client in org-B
	acctA1, err := svc.CreateClient(ctx, "org-A", "master-A", "master_trader", trading.AddClientRequest{
		ClientCode: "A1", DisplayName: "OrgA Eligible", Email: "a1@test.com", ExchangeCode: "shark", AccountLabel: "A1",
	})
	if err != nil {
		t.Fatalf("create A1: %v", err)
	}
	if _, err := svc.ConnectClientAPI(ctx, "org-A", "master-A", "master_trader", acctA1.ID, trading.ConnectAPIRequest{
		ExchangeCode: "shark", APIKey: "key-a1-123456", APISecret: "sec-a1",
	}); err != nil {
		t.Fatalf("connect A1: %v", err)
	}
	if _, err := svc.ToggleAutomatedTrading("org-A", "master-A", "master_trader", "", acctA1.ID, true); err != nil {
		t.Fatalf("enable A1: %v", err)
	}

	// Client A2 connected, but automated trading remains disabled -> MUST NOT receive copied orders
	acctA2, _ := svc.CreateClient(ctx, "org-A", "master-A", "master_trader", trading.AddClientRequest{
		ClientCode: "A2", DisplayName: "OrgA AutoDisabled", Email: "a2@test.com", ExchangeCode: "shark", AccountLabel: "A2",
	})
	_, _ = svc.ConnectClientAPI(ctx, "org-A", "master-A", "master_trader", acctA2.ID, trading.ConnectAPIRequest{
		ExchangeCode: "shark", APIKey: "key-a2-123456", APISecret: "sec-a2",
	})

	// Client B1 in org-B enabled -> MUST NOT receive org-A master events
	acctB1, _ := svc.CreateClient(ctx, "org-B", "master-B", "master_trader", trading.AddClientRequest{
		ClientCode: "B1", DisplayName: "OrgB Isolated", Email: "b1@test.com", ExchangeCode: "shark", AccountLabel: "B1",
	})
	_, _ = svc.ConnectClientAPI(ctx, "org-B", "master-B", "master_trader", acctB1.ID, trading.ConnectAPIRequest{
		ExchangeCode: "shark", APIKey: "key-b1-123456", APISecret: "sec-b1",
	})
	_, _ = svc.ToggleAutomatedTrading("org-B", "master-B", "master_trader", "", acctB1.ID, true)

	if _, err := svc.SetMasterAutomation(ctx, "org-A", "master-A", "master_trader", true, listener.PolicyOnFill); err != nil {
		t.Fatal(err)
	}
	// Master event for org-A (SPOT LIMIT BUY)
	limitPx := decimal.NewFromFloat(94000)
	evt := listener.DetectedMasterEvent{
		OrganizationID:     "org-A",
		MasterConnectionID: "mc-A",
		EventID:            "shark:ord-A-1:FILLED:0.05",
		DedupKey:           "shark:ord-A-1:FILLED:0.05",
		EventType:          listener.EventOrderFilled,
		ExchangeCode:       "shark",
		ExchangeOrderID:    "ord-A-1",
		Symbol:             "BTC/USDT",
		MarketType:         "SPOT",
		Side:               "BUY",
		OrderType:          "LIMIT",
		LimitPrice:         &limitPx,
		ReduceOnly:         false,
		OrderStatus:        "FILLED",
		TotalQty:           decimal.NewFromFloat(0.05),
		FilledQty:          decimal.NewFromFloat(0.05),
		DeltaCopyQty:       decimal.NewFromFloat(0.05),
		AvgFillPrice:       decimal.NewFromFloat(94000),
		CopyPolicy:         listener.PolicyOnFill,
		SourceChannel:      "SOCKET_IO",
		DetectedAt:         time.Now().UTC(),
	}

	svc.HandleDetectedMasterEvent(ctx, evt)
	// Duplicate must be idempotent
	svc.HandleDetectedMasterEvent(ctx, evt)

	time.Sleep(150 * time.Millisecond)

	orgAExecs := svc.ListExecutions("org-A", "master_trader", "")
	orgBExecs := svc.ListExecutions("org-B", "master_trader", "")
	if len(orgAExecs) != 1 || orgAExecs[0].AccountID != acctA1.ID {
		t.Fatalf("expected exactly 1 execution for acctA1 in org-A, got %+v", orgAExecs)
	}
	if len(orgBExecs) != 0 {
		t.Fatalf("cross-tenant leakage: expected 0 executions in org-B, got %d", len(orgBExecs))
	}
	if !orgAExecs[0].AvgFillPrice.Equal(limitPx) {
		t.Fatalf("expected LIMIT price 94000 preserved, got %s", orgAExecs[0].AvgFillPrice)
	}

	// Verify SELL (non-reduce-only) is preserved as SELL and not coerced to EXIT
	sellEvt := evt
	sellEvt.DedupKey = "shark:ord-A-2:FILLED:0.02"
	sellEvt.ExchangeOrderID = "ord-A-2"
	sellEvt.Side = "SELL"
	sellEvt.ReduceOnly = false
	sellEvt.DeltaCopyQty = decimal.NewFromFloat(0.02)
	svc.HandleDetectedMasterEvent(ctx, sellEvt)
	time.Sleep(100 * time.Millisecond)

	orgAExecs = svc.ListExecutions("org-A", "master_trader", "")
	if len(orgAExecs) != 2 {
		t.Fatalf("expected 2 executions in org-A after SELL, got %d", len(orgAExecs))
	}
}

func TestAutoCopy_OnAcceptCancellationPropagatesToClientExchange(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	var mu sync.Mutex
	cancelCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/order/open-orders":
			_, _ = w.Write([]byte(`[]`))
		case "/v1/wallet/futures-wallet/details":
			_, _ = w.Write([]byte(`{"marginAsset":"USDT","availableBalance":"50000","lockedBalance":"0"}`))
		case "/v1/market/ticker":
			_, _ = w.Write([]byte(`{"lastPrice":"94000","bidPrice":"93990","askPrice":"94010"}`))
		case "/v1/order/place-order":
			_, _ = w.Write([]byte(`{"orderId":"cli-exch-ord-1","status":"ACCEPTED","executedQty":"0","avgPrice":"0"}`))
		case "/v1/order/delete-order":
			mu.Lock()
			cancelCalls++
			mu.Unlock()
			_, _ = w.Write([]byte(`{"orderId":"cli-exch-ord-1","status":"CANCELLED"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := &config.Config{
		TradingMode:           config.ModePaper,
		WorkerPoolSize:        4,
		MaxConcurrencyPerExch: 2,
		ExecutionTimeout:      2 * time.Second,
		CORSAllowedOrigins:    []string{"http://localhost:5173"},
	}
	reg := exchanges.NewRegistry()
	shark := exchanges.NewSharkAdapter(srv.URL, 2*time.Second)
	reg.Register(shark)

	svc := trading.NewService(cfg, logger, reg, websocket.NewHub(cfg, logger), notifications.NewService(logger))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.StartWorkers(ctx)
	defer svc.StopWorkers()

	acct, err := svc.CreateClient(ctx, "org-C", "master-C", "master_trader", trading.AddClientRequest{
		ClientCode: "C1", DisplayName: "Client C1", Email: "c1@test.com", ExchangeCode: "shark", AccountLabel: "C1", MaxOrderValue: decimal.NewFromInt(20000),
	})
	if err != nil {
		t.Fatalf("create client: %v", err)
	}
	if _, err := svc.ConnectClientAPI(ctx, "org-C", "master-C", "master_trader", acct.ID, trading.ConnectAPIRequest{
		ExchangeCode: "shark", APIKey: "key-c1-123456", APISecret: "sec-c1",
	}); err != nil {
		t.Fatalf("connect client: %v", err)
	}
	if _, err := svc.VerifyClientPermissions(ctx, "org-C", "master-C", "master_trader", acct.ID, "READ_TRADE", true); err != nil {
		t.Fatalf("verify permissions: %v", err)
	}
	if _, err := svc.ToggleAutomatedTrading("org-C", "master-C", "master_trader", "", acct.ID, true); err != nil {
		t.Fatalf("enable auto trading: %v", err)
	}

	if _, err := svc.SetMasterAutomation(ctx, "org-C", "master-C", "master_trader", true, listener.PolicyOnAccept); err != nil {
		t.Fatal(err)
	}
	limitPx := decimal.NewFromFloat(91000)
	svc.HandleDetectedMasterEvent(ctx, listener.DetectedMasterEvent{
		OrganizationID:     "org-C",
		MasterConnectionID: "mc-C",
		EventID:            "shark:ord-C-1:ACCEPTED:0",
		DedupKey:           "shark:ord-C-1:ACCEPTED:0",
		EventType:          listener.EventNewOrder,
		ExchangeCode:       "shark",
		ExchangeOrderID:    "ord-C-1",
		Symbol:             "BTC/USDT",
		MarketType:         "FUTURES",
		Side:               "BUY",
		OrderType:          "LIMIT",
		LimitPrice:         &limitPx,
		OrderStatus:        "ACCEPTED",
		TotalQty:           decimal.NewFromFloat(0.2),
		DeltaCopyQty:       decimal.NewFromFloat(0.2),
		AvgFillPrice:       limitPx,
		CopyPolicy:         listener.PolicyOnAccept,
		SourceChannel:      listener.SourceChannelSocketIO,
		DetectedAt:         time.Now().UTC(),
	})

	time.Sleep(150 * time.Millisecond)

	// Master cancels ON_ACCEPT order -> must actually call /v1/order/delete-order on client order
	svc.HandleDetectedMasterEvent(ctx, listener.DetectedMasterEvent{
		OrganizationID:     "org-C",
		MasterConnectionID: "mc-C",
		EventID:            "shark:ord-C-1:CANCELLED:0",
		DedupKey:           "shark:ord-C-1:CANCELLED:0",
		EventType:          listener.EventOrderCancelled,
		ExchangeCode:       "shark",
		ExchangeOrderID:    "ord-C-1",
		Symbol:             "BTC/USDT",
		MarketType:         "FUTURES",
		Side:               "BUY",
		OrderType:          "LIMIT",
		LimitPrice:         &limitPx,
		OrderStatus:        "CANCELLED",
		CancelRemaining:    true,
		CopyPolicy:         listener.PolicyOnAccept,
		SourceChannel:      listener.SourceChannelSocketIO,
		DetectedAt:         time.Now().UTC(),
	})

	mu.Lock()
	gotCancels := cancelCalls
	mu.Unlock()
	if gotCancels != 1 {
		t.Fatalf("expected 1 real CancelOrder call on client exchange, got %d", gotCancels)
	}
	events := svc.ListMasterEvents("org-C")
	if len(events) == 0 || events[0].CopyStatus != "CANCELLED_PROPAGATED" {
		t.Fatalf("expected CANCELLED_PROPAGATED after confirmed cancel, got %+v", events)
	}
}

func TestAutoCopy_OffAndEmergencyStopStillPropagateCancellations(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	var mu sync.Mutex
	placeCalls := 0
	cancelCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/order/open-orders":
			_, _ = w.Write([]byte(`[]`))
		case "/v1/wallet/futures-wallet/details":
			_, _ = w.Write([]byte(`{"marginAsset":"USDT","availableBalance":"50000","lockedBalance":"0"}`))
		case "/v1/market/ticker":
			_, _ = w.Write([]byte(`{"lastPrice":"94000"}`))
		case "/v1/order/place-order":
			mu.Lock()
			placeCalls++
			mu.Unlock()
			_, _ = w.Write([]byte(`{"orderId":"cli-ord-safe-1","status":"ACCEPTED","executedQty":"0","avgPrice":"0"}`))
		case "/v1/order/delete-order":
			mu.Lock()
			cancelCalls++
			mu.Unlock()
			_, _ = w.Write([]byte(`{"orderId":"cli-ord-safe-1","status":"CANCELLED"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := &config.Config{
		TradingMode:           config.ModePaper,
		WorkerPoolSize:        4,
		MaxConcurrencyPerExch: 2,
		ExecutionTimeout:      2 * time.Second,
		CORSAllowedOrigins:    []string{"http://localhost:5173"},
	}
	reg := exchanges.NewRegistry()
	reg.Register(exchanges.NewSharkAdapter(srv.URL, 2*time.Second))

	svc := trading.NewService(cfg, logger, reg, websocket.NewHub(cfg, logger), notifications.NewService(logger))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.StartWorkers(ctx)
	defer svc.StopWorkers()

	acct, _ := svc.CreateClient(ctx, "org-D", "master-D", "master_trader", trading.AddClientRequest{
		ClientCode: "D1", DisplayName: "Client D1", Email: "d1@test.com", ExchangeCode: "shark", AccountLabel: "D1",
	})
	_, _ = svc.ConnectClientAPI(ctx, "org-D", "master-D", "master_trader", acct.ID, trading.ConnectAPIRequest{
		ExchangeCode: "shark", APIKey: "key-d1-123456", APISecret: "sec-d1",
	})
	_, _ = svc.VerifyClientPermissions(ctx, "org-D", "master-D", "master_trader", acct.ID, "READ_TRADE", true)
	_, _ = svc.ToggleAutomatedTrading("org-D", "master-D", "master_trader", "", acct.ID, true)
	_, _ = svc.SetMasterAutomation(ctx, "org-D", "master-D", "master_trader", true, listener.PolicyOnAccept)

	limitPx := decimal.NewFromFloat(90000)
	svc.HandleDetectedMasterEvent(ctx, listener.DetectedMasterEvent{
		OrganizationID:     "org-D",
		MasterConnectionID: "mc-D",
		EventID:            "shark:ord-D-1:ACCEPTED:0",
		DedupKey:           "shark:ord-D-1:ACCEPTED:0",
		EventType:          listener.EventNewOrder,
		ExchangeCode:       "shark",
		ExchangeOrderID:    "ord-D-1",
		Symbol:             "BTC/USDT",
		MarketType:         "FUTURES",
		Side:               "BUY",
		OrderType:          "LIMIT",
		LimitPrice:         &limitPx,
		OrderStatus:        "ACCEPTED",
		TotalQty:           decimal.NewFromFloat(0.1),
		DeltaCopyQty:       decimal.NewFromFloat(0.1),
		AvgFillPrice:       limitPx,
		CopyPolicy:         listener.PolicyOnAccept,
		SourceChannel:      listener.SourceChannelSocketIO,
		DetectedAt:         time.Now().UTC(),
	})
	time.Sleep(150 * time.Millisecond)

	// Disable Auto-Copy AND activate Emergency Stop
	_, _ = svc.SetMasterAutomation(ctx, "org-D", "master-D", "master_trader", false, listener.PolicyOnAccept)
	svc.SetGlobalEmergencyStop("org-D", "master-D", "master_trader", true, "risk pause")

	// New copy order must be blocked
	svc.HandleDetectedMasterEvent(ctx, listener.DetectedMasterEvent{
		OrganizationID:     "org-D",
		MasterConnectionID: "mc-D",
		EventID:            "shark:ord-D-2:FILLED:0.1",
		DedupKey:           "shark:ord-D-2:FILLED:0.1",
		EventType:          listener.EventOrderFilled,
		ExchangeCode:       "shark",
		ExchangeOrderID:    "ord-D-2",
		Symbol:             "BTC/USDT",
		MarketType:         "FUTURES",
		Side:               "BUY",
		OrderType:          "MARKET",
		OrderStatus:        "FILLED",
		TotalQty:           decimal.NewFromFloat(0.1),
		DeltaCopyQty:       decimal.NewFromFloat(0.1),
		AvgFillPrice:       limitPx,
		CopyPolicy:         listener.PolicyOnFill,
		SourceChannel:      listener.SourceChannelSocketIO,
		DetectedAt:         time.Now().UTC(),
	})

	// Master cancellation of ord-D-1 MUST still propagate!
	svc.HandleDetectedMasterEvent(ctx, listener.DetectedMasterEvent{
		OrganizationID:     "org-D",
		MasterConnectionID: "mc-D",
		EventID:            "shark:ord-D-1:CANCELLED:0",
		DedupKey:           "shark:ord-D-1:CANCELLED:0",
		EventType:          listener.EventOrderCancelled,
		ExchangeCode:       "shark",
		ExchangeOrderID:    "ord-D-1",
		Symbol:             "BTC/USDT",
		MarketType:         "FUTURES",
		Side:               "BUY",
		OrderType:          "LIMIT",
		LimitPrice:         &limitPx,
		OrderStatus:        "CANCELLED",
		CancelRemaining:    true,
		CopyPolicy:         listener.PolicyOnAccept,
		SourceChannel:      listener.SourceChannelSocketIO,
		DetectedAt:         time.Now().UTC(),
	})

	mu.Lock()
	gotPlaces := placeCalls
	gotCancels := cancelCalls
	mu.Unlock()
	if gotPlaces != 1 {
		t.Fatalf("expected only 1 PlaceOrder (second blocked by Auto-Copy OFF / Emergency Stop), got %d", gotPlaces)
	}
	if gotCancels != 1 {
		t.Fatalf("expected 1 CancelOrder even when Auto-Copy OFF and Emergency Stop active, got %d", gotCancels)
	}
}
