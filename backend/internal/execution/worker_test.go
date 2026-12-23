package execution_test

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
	"github.com/trading-platform/backend/internal/exchanges"
	"github.com/trading-platform/backend/internal/execution"
)

func TestWorkerPool_ReconciliationRequiredNeverCallsPlaceOrder(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	var mu sync.Mutex
	placeCalls := 0
	statusCalls := 0

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/order/place-order":
			mu.Lock()
			placeCalls++
			mu.Unlock()
			_, _ = w.Write([]byte(`{"orderId":"should-not-happen","status":"FILLED"}`))
		case "/v1/order/ord-rec-1":
			mu.Lock()
			statusCalls++
			mu.Unlock()
			_, _ = w.Write([]byte(`{"orderId":"ord-rec-1","status":"FILLED","executedQty":"0.1","avgPrice":"94000"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	reg := exchanges.NewRegistry()
	reg.Register(exchanges.NewSharkAdapter(srv.URL, 2*time.Second))

	doneCh := make(chan execution.JobResult, 1)
	pool := execution.NewWorkerPool(reg, logger, 2, 2, 2*time.Second, func(res execution.JobResult) {
		doneCh <- res
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pool.Start(ctx)
	defer pool.Stop()

	pool.Enqueue(execution.Job{
		ID: "job-rec-1", ExchangeOrderID: "ord-rec-1",
		AccountID:     "acct-1",
		ExchangeCode:  "shark",
		Symbol:        "BTC/USDT",
		MarketType:    "FUTURES",
		Side:          "BUY",
		OrderType:     "MARKET",
		Quantity:      decimal.NewFromFloat(0.1),
		ClientOrderID: "mc-jobrec1",
		Credentials:   exchanges.Credentials{APIKey: "k", APISecret: "s"},
		Status:        execution.StatusRECONCILIATION_REQUIRED,
	})

	res := <-doneCh
	mu.Lock()
	gotPlace := placeCalls
	gotStatus := statusCalls
	mu.Unlock()

	if gotPlace != 0 {
		t.Fatalf("RECONCILIATION_REQUIRED must NEVER call PlaceOrder, got %d calls", gotPlace)
	}
	if gotStatus != 1 {
		t.Fatalf("expected 1 GetOrderStatus reconciliation call, got %d", gotStatus)
	}
	if res.Status != execution.StatusFILLED || res.ExchangeOrderID != "ord-rec-1" {
		t.Fatalf("expected reconciled FILLED order ord-rec-1, got %+v", res)
	}
}

func TestWorkerPool_ExpiredLeaseBlocksSubmissionAndRecordsAttempt(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	placeCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		placeCalls++
		http.NotFound(w, r)
	}))
	defer srv.Close()

	reg := exchanges.NewRegistry()
	reg.Register(exchanges.NewSharkAdapter(srv.URL, 2*time.Second))

	doneCh := make(chan execution.JobResult, 1)
	pool := execution.NewWorkerPool(reg, logger, 1, 1, 2*time.Second, func(res execution.JobResult) {
		doneCh <- res
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pool.Start(ctx)
	defer pool.Stop()

	expired := time.Now().UTC().Add(-5 * time.Second)
	pool.Enqueue(execution.Job{
		ID:             "job-exp-1",
		AccountID:      "acct-1",
		ExchangeCode:   "shark",
		Symbol:         "BTC/USDT",
		MarketType:     "SPOT",
		Side:           "BUY",
		OrderType:      "MARKET",
		Quantity:       decimal.NewFromFloat(0.1),
		ClientOrderID:  "mc-exp1",
		LeaseExpiresAt: &expired,
		Credentials:    exchanges.Credentials{APIKey: "k", APISecret: "s"},
		Status:         execution.StatusSUBMITTING,
	})

	res := <-doneCh
	if placeCalls != 0 {
		t.Fatalf("expired lease must prevent PlaceOrder, got %d calls", placeCalls)
	}
	if res.Status != execution.StatusRECONCILIATION_REQUIRED || res.ErrorCode != "LEASE_EXPIRED" {
		t.Fatalf("expected RECONCILIATION_REQUIRED/LEASE_EXPIRED, got %+v", res)
	}
}
