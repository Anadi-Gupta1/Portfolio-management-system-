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

// TestVirtualEnvironment_MasterNetworkConditions models the real ApexSync architecture:
//   - Only the Master Trader's network / exchange stream health varies (healthy low-ping vs
//     high-ping + WebSocket drop requiring REST reconciliation).
//   - All 20 client orders are dispatched concurrently from the Go backend server over the
//     server's uniform connection to SharkExchange (~25-40ms server-to-exchange RTT).
func TestVirtualEnvironment_MasterNetworkConditions(t *testing.T) {
	t.Run("Healthy_Master_Network_30ms", func(t *testing.T) {
		runMasterNetworkScenario(t, "healthy", 30*time.Millisecond, false)
	})

	t.Run("Degraded_Master_Network_HighPing_350ms_And_WSDrop_RESTFallback", func(t *testing.T) {
		runMasterNetworkScenario(t, "degraded", 350*time.Millisecond, true)
	})
}

func runMasterNetworkScenario(t *testing.T, name string, masterStreamDelay time.Duration, dropWSBeforeEvent bool) {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	upgrader := gws.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}

	var placeReqs atomic.Int64
	var masterTradeCreatedAt time.Time
	var masterReceivedAtNano atomic.Int64
	var restOrderAvailable atomic.Bool
	var wsAttempts atomic.Int32

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/retail/listen-key", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"listenKey":"lk_master_net_01"}`))
	})
	mux.HandleFunc("/v1/order/open-orders", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	})
	mux.HandleFunc("/v1/order/order-history", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if restOrderAvailable.Load() {
			// Simulate Master's high-ping delay on REST fallback too
			time.Sleep(masterStreamDelay)
			_, _ = w.Write([]byte(`[{"orderId":"master-net-1","symbol":"BTCUSDT","marketType":"FUTURES","side":"BUY","type":"MARKET","quantity":"0.05","executedQty":"0.05","avgPrice":"94000","status":"FILLED"}]`))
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
		n := placeReqs.Add(1)
		// Uniform server-to-exchange RTT (25ms - 40ms) for all clients
		time.Sleep(time.Duration(25+(n%4)*5) * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		ordID := fmt.Sprintf("shrk-srv-%s-%d", name, n)
		_, _ = fmt.Fprintf(w, `{"orderId":%q,"status":"FILLED","executedQty":"0.05","avgPrice":"94000","fee":"0.47"}`, ordID)
	})

	var masterEventSent atomic.Bool
	mux.HandleFunc("/socket.io/", func(w http.ResponseWriter, r *http.Request) {
		attempt := wsAttempts.Add(1)
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteMessage(gws.TextMessage, []byte(`0{"sid":"srv-sid","upgrades":[],"pingInterval":25000,"pingTimeout":20000}`))
		_, pkt, err := conn.ReadMessage()
		if err != nil || string(pkt) != "40/auth-stream/lk_master_net_01," {
			return
		}
		_ = conn.WriteMessage(gws.TextMessage, []byte(`40/auth-stream/lk_master_net_01,{"sid":"ns-srv"}`))

		if dropWSBeforeEvent && attempt == 1 {
			// Simulate Master's bad network dropping WebSocket right as trade occurs;
			// trade is visible on REST order-history when listener reconnects & reconciles.
			time.Sleep(masterStreamDelay)
			restOrderAvailable.Store(true)
			_ = conn.Close()
			return
		}

		time.Sleep(masterStreamDelay)
		if masterEventSent.CompareAndSwap(false, true) && !dropWSBeforeEvent {
			_ = conn.WriteMessage(gws.TextMessage, []byte(`42/auth-stream/lk_master_net_01,["orderFilled",{"orderId":"master-net-1","symbol":"BTCUSDT","marketType":"FUTURES","side":"BUY","type":"MARKET","quantity":"0.05","executedQty":"0.05","avgPrice":"94000","status":"FILLED"}]`))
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
		ExecutionTimeout:      2 * time.Second,
		SharkBaseURL:          srv.URL,
		SharkWSURL:            wsURL,
		SharkTimeout:          2 * time.Second,
		CORSAllowedOrigins:    []string{"http://localhost:5173"},
	}

	reg := exchanges.NewRegistry()
	sharkAdapter := exchanges.NewSharkAdapter(srv.URL, 2*time.Second)
	reg.Register(sharkAdapter)

	svc := trading.NewService(cfg, logger, reg, websocket.NewHub(cfg, logger), notifications.NewService(logger))
	svc.SetSharkAdapterForTesting(sharkAdapter)
	mgr := listener.NewListenerManager(sharkAdapter, wsURL, logger, func(ctx context.Context, evt listener.DetectedMasterEvent) {
		masterReceivedAtNano.CompareAndSwap(0, time.Now().UnixNano())
		svc.HandleDetectedMasterEvent(ctx, evt)
	})
	svc.SetListenerManager(mgr)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc.StartWorkers(ctx)
	defer svc.StopWorkers()

	orgID := "org-" + name
	// Create 20 clients (all share backend server's network)
	for i := 0; i < 20; i++ {
		code := fmt.Sprintf("cli-%02d", i)
		acct, err := svc.CreateClient(ctx, orgID, "master-1", "master_trader", trading.AddClientRequest{
			ClientCode: code, DisplayName: "Client " + code, Email: code + "@test.com",
			ExchangeCode: "shark", AccountLabel: code,
		})
		if err != nil {
			t.Fatalf("create %s: %v", code, err)
		}
		if _, err := svc.ConnectClientAPI(ctx, orgID, "master-1", "master_trader", acct.ID, trading.ConnectAPIRequest{
			ExchangeCode: "shark", APIKey: fmt.Sprintf("cli%02d_key_0000", i), APISecret: "sec",
		}); err != nil {
			t.Fatalf("connect %s: %v", code, err)
		}
		if _, err := svc.VerifyClientPermissions(ctx, orgID, "master-1", "master_trader", acct.ID, "READ_TRADE", true); err != nil {
			t.Fatalf("verify %s: %v", code, err)
		}
		if _, err := svc.ToggleAutomatedTrading(orgID, "master-1", "master_trader", "", acct.ID, true); err != nil {
			t.Fatalf("enable %s: %v", code, err)
		}
	}

	masterTradeCreatedAt = time.Now()
	if _, err := svc.ConnectMasterExchange(ctx, orgID, "master-1", "master_trader", trading.ConnectMasterRequest{
		ExchangeCode: "shark", APIKey: "master_key_0001", APISecret: "master_sec", ReplicationPolicy: listener.PolicyOnFill,
	}); err != nil {
		t.Fatalf("connect master: %v", err)
	}
	defer mgr.StopAll()

	deadline := time.Now().Add(6 * time.Second)
	filled := 0
	for time.Now().Before(deadline) {
		execs := svc.ListExecutions(orgID, "master_trader", "")
		filled = 0
		for _, e := range execs {
			if e.Status == "FILLED" {
				filled++
			}
		}
		if filled == 20 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	totalE2E := time.Since(masterTradeCreatedAt)

	if filled != 20 {
		t.Fatalf("[%s] expected all 20 clients FILLED, got %d", name, filled)
	}
	if placeReqs.Load() != 20 {
		t.Fatalf("[%s] expected exactly 20 PlaceOrder calls (no duplicates), got %d", name, placeReqs.Load())
	}

	detectMs := float64(masterReceivedAtNano.Load()-masterTradeCreatedAt.UnixNano()) / 1e6
	stats := svc.ComputeLatencyPercentiles(orgID, trading.LatencyFilter{})
	t.Logf("[%s] MasterDetect=%.2fms (%.4fs) | ServerDispatch: Min=%dms (%.4fs) P50=%dms (%.4fs) Mean=%.2fms (%.4fs) P95=%dms (%.4fs) Max=%dms (%.4fs) Skew=%dms (%.4fs) | TotalE2E=%.2fms (%.4fs)",
		name,
		detectMs, detectMs/1000.0,
		stats.MinMs, float64(stats.MinMs)/1000.0,
		stats.MedianMs, float64(stats.MedianMs)/1000.0,
		stats.MeanMs, stats.MeanMs/1000.0,
		stats.P95Ms, float64(stats.P95Ms)/1000.0,
		stats.MaxMs, float64(stats.MaxMs)/1000.0,
		stats.DistributionSkewMs, float64(stats.DistributionSkewMs)/1000.0,
		float64(totalE2E.Microseconds())/1000.0, totalE2E.Seconds(),
	)
}
