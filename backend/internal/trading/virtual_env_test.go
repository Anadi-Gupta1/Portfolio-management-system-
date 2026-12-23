package trading_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	gws "github.com/gorilla/websocket"
	"github.com/trading-platform/backend/internal/config"
	"github.com/trading-platform/backend/internal/exchanges"
	"github.com/trading-platform/backend/internal/listener"
	"github.com/trading-platform/backend/internal/notifications"
	"github.com/trading-platform/backend/internal/trading"
	"github.com/trading-platform/backend/internal/websocket"
)

// TestVirtualEnvironment_HighPingAndBadNetwork simulates a realistic virtual environment:
// - Real Engine.IO v4 / Socket.IO /auth-stream/{listenKey} Master stream
// - Real HTTP SharkExchange REST server with per-client network profiles:
//   - 12 normal-ping clients (20-45ms)
//   - 4 high-ping clients (250-550ms)
//   - 2 rate-limited/bad-network clients (HTTP 429)
//   - 2 timeout/packet-drop clients (>700ms timeout -> reconciliation)
func TestVirtualEnvironment_HighPingAndBadNetwork(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	upgrader := gws.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}

	var placeReqs atomic.Int64
	var reconcileReqs atomic.Int64

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/retail/listen-key", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"listenKey":"lk_virtual_env_01"}`))
	})
	mux.HandleFunc("/v1/order/open-orders", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	})
	mux.HandleFunc("/v1/order/order-history", func(w http.ResponseWriter, r *http.Request) {
		apiKey := r.Header.Get("api-key")
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(apiKey, "tout") {
			reconcileReqs.Add(1)
			// Simulate ambiguous/unconfirmed order on timeout client -> 504 so it enters RECONCILIATION_REQUIRED
			w.WriteHeader(http.StatusGatewayTimeout)
			_, _ = w.Write([]byte(`{"error":"upstream timeout"}`))
			return
		}
		_, _ = w.Write([]byte(`[]`))
	})
	mux.HandleFunc("/v1/wallet/balances", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"asset":"USDT","available":"50000","locked":"0"}]}`))
	})
	mux.HandleFunc("/v1/market/ticker", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"lastPrice":"94000","bidPrice":"93995","askPrice":"94005"}`))
	})
	mux.HandleFunc("/v1/order/place-order", func(w http.ResponseWriter, r *http.Request) {
		placeReqs.Add(1)
		apiKey := r.Header.Get("api-key")
		w.Header().Set("Content-Type", "application/json")

		switch {
		case strings.HasPrefix(apiKey, "badx"):
			time.Sleep(120 * time.Millisecond)
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"rate_limited"}`))
			return
		case strings.HasPrefix(apiKey, "tout"):
			// Exceeds client ExecutionTimeout (700ms) -> triggers ErrTimeoutUnknown / reconciliation
			select {
			case <-time.After(1100 * time.Millisecond):
			case <-r.Context().Done():
				return
			}
			return
		case strings.HasPrefix(apiKey, "high"):
			// Simulate 250ms - 490ms high ping
			var idx int
			_, _ = fmt.Sscanf(apiKey[len(apiKey)-4:], "%d", &idx)
			time.Sleep(time.Duration(250+idx*80) * time.Millisecond)
		default:
			// Simulate normal 20ms - 45ms ping
			var idx int
			_, _ = fmt.Sscanf(apiKey[len(apiKey)-4:], "%d", &idx)
			time.Sleep(time.Duration(20+(idx%6)*5) * time.Millisecond)
		}

		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		ordID := fmt.Sprintf("shrk-ord-%d", placeReqs.Load())
		_, _ = fmt.Fprintf(w, `{"orderId":%q,"status":"FILLED","executedQty":"0.05","avgPrice":"94000","fee":"0.47"}`, ordID)
	})

	var masterEventSent atomic.Bool
	mux.HandleFunc("/socket.io/", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteMessage(gws.TextMessage, []byte(`0{"sid":"venv-sid","upgrades":[],"pingInterval":25000,"pingTimeout":20000}`))
		_, pkt, err := conn.ReadMessage()
		if err != nil || string(pkt) != "40/auth-stream/lk_virtual_env_01," {
			return
		}
		_ = conn.WriteMessage(gws.TextMessage, []byte(`40/auth-stream/lk_virtual_env_01,{"sid":"ns-venv"}`))
		time.Sleep(50 * time.Millisecond)
		if masterEventSent.CompareAndSwap(false, true) {
			_ = conn.WriteMessage(gws.TextMessage, []byte(`42/auth-stream/lk_virtual_env_01,["orderFilled",{"orderId":"master-venv-1","symbol":"BTCUSDT","marketType":"FUTURES","side":"BUY","type":"MARKET","quantity":"0.05","executedQty":"0.05","avgPrice":"94000","status":"FILLED"}]`))
		}
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/auth-stream"
	cfg := &config.Config{
		TradingMode:           config.ModePaper,
		WorkerPoolSize:        20,
		MaxConcurrencyPerExch: 20,
		ExecutionTimeout:      700 * time.Millisecond,
		SharkBaseURL:          srv.URL,
		SharkWSURL:            wsURL,
		SharkTimeout:          700 * time.Millisecond,
		CORSAllowedOrigins:    []string{"http://localhost:5173"},
	}

	reg := exchanges.NewRegistry()
	sharkAdapter := exchanges.NewSharkAdapter(srv.URL, 700*time.Millisecond)
	reg.Register(sharkAdapter)

	svc := trading.NewService(cfg, logger, reg, websocket.NewHub(cfg, logger), notifications.NewService(logger))
	svc.SetSharkAdapterForTesting(sharkAdapter)
	mgr := listener.NewListenerManager(sharkAdapter, wsURL, logger, svc.HandleDetectedMasterEvent)
	svc.SetListenerManager(mgr)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.StartWorkers(ctx)
	defer svc.StopWorkers()

	// Create 20 virtual clients with realistic network profiles
	type clientSpec struct {
		prefix string
		count  int
	}
	specs := []clientSpec{
		{prefix: "fast", count: 12},
		{prefix: "high", count: 4},
		{prefix: "badx", count: 2},
		{prefix: "tout", count: 2},
	}

	for _, sp := range specs {
		for i := 0; i < sp.count; i++ {
			code := fmt.Sprintf("%s-%02d", sp.prefix, i)
			acct, err := svc.CreateClient(ctx, "org-venv", "master-venv", "master_trader", trading.AddClientRequest{
				ClientCode: code, DisplayName: "Client " + code, Email: code + "@venv.test",
				ExchangeCode: "shark", AccountLabel: code,
			})
			if err != nil {
				t.Fatalf("create %s: %v", code, err)
			}
			apiKey := fmt.Sprintf("%s_secretkey_%04d", sp.prefix, i)
			if _, err := svc.ConnectClientAPI(ctx, "org-venv", "master-venv", "master_trader", acct.ID, trading.ConnectAPIRequest{
				ExchangeCode: "shark", APIKey: apiKey, APISecret: "sec-" + code,
			}); err != nil {
				t.Fatalf("connect %s: %v", code, err)
			}
			if _, err := svc.VerifyClientPermissions(ctx, "org-venv", "master-venv", "master_trader", acct.ID, "READ_TRADE", true); err != nil {
				t.Fatalf("verify %s: %v", code, err)
			}
			if _, err := svc.ToggleAutomatedTrading("org-venv", "master-venv", "master_trader", "", acct.ID, true); err != nil {
				t.Fatalf("enable %s: %v", code, err)
			}
		}
	}

	// Connect Master SharkExchange Socket.IO listener
	if _, err := svc.ConnectMasterExchange(ctx, "org-venv", "master-venv", "master_trader", trading.ConnectMasterRequest{
		ExchangeCode: "shark", APIKey: "master-venv-key", APISecret: "master-venv-sec", ReplicationPolicy: listener.PolicyOnFill,
	}); err != nil {
		t.Fatalf("connect master: %v", err)
	}
	defer mgr.StopAll()

	// Wait until all 20 client execution jobs reach a terminal or reconciliation state
	deadline := time.Now().Add(5 * time.Second)
	var execsLen int
	for time.Now().Before(deadline) {
		execs := svc.ListExecutions("org-venv", "master_trader", "")
		done := 0
		for _, e := range execs {
			if e.Status != "QUEUED" && e.Status != "SUBMITTING" {
				done++
			}
		}
		execsLen = done
		if done == 20 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if execsLen != 20 {
		t.Fatalf("expected 20 completed/settled client jobs, got %d", execsLen)
	}

	execs := svc.ListExecutions("org-venv", "master_trader", "")
	statusCounts := make(map[string]int)
	var mu sync.Mutex
	mu.Lock()
	for _, e := range execs {
		statusCounts[string(e.Status)]++
	}
	mu.Unlock()

	stats := svc.ComputeLatencyPercentiles("org-venv", trading.LatencyFilter{})
	t.Logf("=== VIRTUAL ENVIRONMENT RESULTS (20 Clients: 12 Fast, 4 High-Ping, 2 Rate-Limited, 2 Timeout) ===")
	t.Logf("Statuses: FILLED=%d, FAILED=%d, RECONCILIATION_REQUIRED=%d, PlaceCalls=%d, ReconcileLookups=%d",
		statusCounts["FILLED"], statusCounts["FAILED"], statusCounts["RECONCILIATION_REQUIRED"], placeReqs.Load(), reconcileReqs.Load())
	t.Logf("Samples=%d | Min=%dms (%.4fs) | Median/P50=%dms (%.4fs) | Mean=%.2fms (%.4fs) | P90=%dms (%.4fs) | P95=%dms (%.4fs) | P99=%dms (%.4fs) | Max/P100=%dms (%.4fs) | Skew=%dms (%.4fs)",
		stats.SampleCount,
		stats.MinMs, float64(stats.MinMs)/1000.0,
		stats.MedianMs, float64(stats.MedianMs)/1000.0,
		stats.MeanMs, stats.MeanMs/1000.0,
		stats.P90Ms, float64(stats.P90Ms)/1000.0,
		stats.P95Ms, float64(stats.P95Ms)/1000.0,
		stats.P99Ms, float64(stats.P99Ms)/1000.0,
		stats.MaxMs, float64(stats.MaxMs)/1000.0,
		stats.DistributionSkewMs, float64(stats.DistributionSkewMs)/1000.0,
	)

	if statusCounts["FILLED"] != 16 {
		t.Fatalf("expected 16 FILLED (12 fast + 4 high-ping), got %d", statusCounts["FILLED"])
	}
	if statusCounts["FAILED"] != 2 {
		t.Fatalf("expected 2 FAILED (rate-limited bad network), got %d", statusCounts["FAILED"])
	}
	if statusCounts["RECONCILIATION_REQUIRED"] != 2 {
		t.Fatalf("expected 2 RECONCILIATION_REQUIRED (timeout clients), got %d", statusCounts["RECONCILIATION_REQUIRED"])
	}
}
