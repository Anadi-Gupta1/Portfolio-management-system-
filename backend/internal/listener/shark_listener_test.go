package listener_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/shopspring/decimal"
	"github.com/trading-platform/backend/internal/exchanges"
	"github.com/trading-platform/backend/internal/listener"
)

func TestSharkMasterListener_AllDocumentedEventFixturesAndPolicies(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	adapter := exchanges.NewSharkAdapter("http://127.0.0.1:1", 0)

	var mu sync.Mutex
	var received []listener.DetectedMasterEvent
	l := listener.NewSharkMasterListener(adapter, "", logger, func(_ context.Context, evt listener.DetectedMasterEvent) {
		mu.Lock()
		received = append(received, evt)
		mu.Unlock()
	})
	l.SetPolicy(listener.PolicyOnFill)

	ctx := context.Background()

	// 1. newOrder (SPOT LIMIT BUY, accepted, 0 filled) -> ON_FILL yields 0 delta
	l.ProcessTypedEventJSON(ctx, listener.EventNewOrder, []byte(`{
		"orderId":"ord-spot-1","symbol":"ETHUSDT","marketType":"SPOT","side":"BUY",
		"type":"LIMIT","price":"3350.50","quantity":"1.0","executedQty":"0","status":"NEW"
	}`), "SOCKET_IO")

	// 2. orderPartiallyFilled (0.4 filled) -> delta = 0.4, MarketType=SPOT, LimitPrice=3350.50
	l.ProcessTypedEventJSON(ctx, listener.EventOrderPartiallyFilled, []byte(`{
		"orderId":"ord-spot-1","symbol":"ETHUSDT","marketType":"SPOT","side":"BUY",
		"type":"LIMIT","price":"3350.50","quantity":"1.0","executedQty":"0.4","avgPrice":"3350.00","status":"PARTIALLY_FILLED"
	}`), "SOCKET_IO")

	// 3. Duplicate frame -> ignored
	l.ProcessTypedEventJSON(ctx, listener.EventOrderPartiallyFilled, []byte(`{
		"orderId":"ord-spot-1","symbol":"ETHUSDT","marketType":"SPOT","side":"BUY",
		"type":"LIMIT","price":"3350.50","quantity":"1.0","executedQty":"0.4","avgPrice":"3350.00","status":"PARTIALLY_FILLED"
	}`), "SOCKET_IO")

	// 4. newTrade incremental fill (cumulative 0.7) -> delta = 0.3, MUST preserve LIMIT + 3350.50 from original newOrder!
	l.ProcessTypedEventJSON(ctx, listener.EventNewTrade, []byte(`{
		"tradeId":"trd-901","orderId":"ord-spot-1","symbol":"ETHUSDT","marketType":"SPOT",
		"side":"BUY","quantity":"0.3","executedQty":"0.7","price":"3350.25"
	}`), listener.SourceChannelSocketIO)

	// 5. orderFilled (final 1.0) -> delta = 0.3 (NOT 1.0!)
	l.ProcessTypedEventJSON(ctx, listener.EventOrderFilled, []byte(`{
		"orderId":"ord-spot-1","symbol":"ETHUSDT","marketType":"SPOT","side":"BUY",
		"type":"LIMIT","price":"3350.50","quantity":"1.0","executedQty":"1.0","avgPrice":"3350.10","status":"FILLED"
	}`), "SOCKET_IO")

	// 6. updateOrder (STOP_LIMIT triggered) & orderCancelled (unfilled) & orderFailed (rejected)
	l.ProcessTypedEventJSON(ctx, listener.EventUpdateOrder, []byte(`{
		"orderId":"ord-upd-2","symbol":"BTCUSDT","marketType":"FUTURES","side":"SELL","type":"LIMIT","price":"95000","quantity":"0.2","executedQty":"0","status":"NEW"
	}`), "SOCKET_IO")
	l.ProcessTypedEventJSON(ctx, listener.EventOrderCancelled, []byte(`{
		"orderId":"ord-upd-2","symbol":"BTCUSDT","marketType":"FUTURES","side":"SELL","type":"LIMIT","price":"95000","quantity":"0.2","executedQty":"0","status":"CANCELLED"
	}`), "SOCKET_IO")
	l.ProcessTypedEventJSON(ctx, listener.EventOrderFailed, []byte(`{
		"orderId":"ord-fail-3","symbol":"SOLUSDT","marketType":"FUTURES","side":"BUY","type":"MARKET","quantity":"5","executedQty":"0","status":"REJECTED"
	}`), "SOCKET_IO")

	// 7. Position events: newPosition, updatePosition, closePosition (SHORT -> BUY reduceOnly)
	l.ProcessTypedEventJSON(ctx, listener.EventNewPosition, []byte(`{"positionId":"pos-1","symbol":"BTCUSDT","positionSide":"SHORT","quantity":"0.1"}`), "SOCKET_IO")
	l.ProcessTypedEventJSON(ctx, listener.EventUpdatePosition, []byte(`{"positionId":"pos-1","symbol":"BTCUSDT","positionSide":"SHORT","quantity":"0.1"}`), "SOCKET_IO")
	l.ProcessTypedEventJSON(ctx, listener.EventClosePosition, []byte(`{"positionId":"pos-1","orderId":"ord-close-1","symbol":"BTCUSDT","positionSide":"SHORT","closedQty":"0.1","markPrice":"93000"}`), "SOCKET_IO")

	// 8. sessionExpired must return false and not emit a trade event
	if l.ProcessTypedEventJSON(ctx, listener.EventSessionExpired, []byte(`{"reason":"expired"}`), "SOCKET_IO") {
		t.Fatal("sessionExpired must not emit a trade event")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(received) != 8 {
		t.Fatalf("expected 8 deduplicated events, got %d", len(received))
	}

	// Verify SPOT + LIMIT price preserved on partial fill
	if received[1].MarketType != "SPOT" || received[1].LimitPrice == nil || !received[1].LimitPrice.Equal(decimal.NewFromFloat(3350.50)) {
		t.Fatalf("expected SPOT LIMIT 3350.50, got %+v", received[1])
	}
	if !received[1].DeltaCopyQty.Equal(decimal.NewFromFloat(0.4)) {
		t.Fatalf("expected 0.4 delta, got %s", received[1].DeltaCopyQty)
	}
	if !received[2].DeltaCopyQty.Equal(decimal.NewFromFloat(0.3)) {
		t.Fatalf("expected 0.3 newTrade delta, got %s", received[2].DeltaCopyQty)
	}
	if received[2].OrderType != "LIMIT" || received[2].LimitPrice == nil || !received[2].LimitPrice.Equal(decimal.NewFromFloat(3350.50)) {
		t.Fatalf("expected newTrade to preserve original LIMIT orderType and 3350.50 price, got %+v", received[2])
	}
	if !received[3].DeltaCopyQty.Equal(decimal.NewFromFloat(0.3)) {
		t.Fatalf("expected 0.3 final fill delta, got %s", received[3].DeltaCopyQty)
	}
	// Verify closePosition on SHORT emits BUY reduceOnly=true
	last := received[len(received)-1]
	if last.Side != "BUY" || !last.ReduceOnly || last.MarketType != "FUTURES" {
		t.Fatalf("expected BUY reduceOnly=true on SHORT closePosition, got %+v", last)
	}
}

func TestSharkMasterListener_OnAcceptAndCancelRemainingPolicy(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	adapter := exchanges.NewSharkAdapter("http://127.0.0.1:1", 0)

	var received []listener.DetectedMasterEvent
	l := listener.NewSharkMasterListener(adapter, "", logger, func(_ context.Context, evt listener.DetectedMasterEvent) {
		received = append(received, evt)
	})
	l.SetPolicy(listener.PolicyOnAccept)

	ctx := context.Background()
	l.ProcessTypedEventJSON(ctx, listener.EventNewOrder, []byte(`{
		"orderId":"ord-acc-1","symbol":"BTCUSDT","marketType":"FUTURES","side":"BUY","type":"LIMIT","price":"91000","quantity":"0.5","executedQty":"0","status":"NEW"
	}`), "SOCKET_IO")
	// Later partial fill 0.2 should NOT re-copy 0.2 since 0.5 was already copied on accept
	l.ProcessTypedEventJSON(ctx, listener.EventOrderPartiallyFilled, []byte(`{
		"orderId":"ord-acc-1","symbol":"BTCUSDT","marketType":"FUTURES","side":"BUY","type":"LIMIT","price":"91000","quantity":"0.5","executedQty":"0.2","status":"PARTIALLY_FILLED"
	}`), "SOCKET_IO")
	// Cancellation after 0.2 filled sets CancelRemaining=true
	l.ProcessTypedEventJSON(ctx, listener.EventOrderCancelled, []byte(`{
		"orderId":"ord-acc-1","symbol":"BTCUSDT","marketType":"FUTURES","side":"BUY","type":"LIMIT","price":"91000","quantity":"0.5","executedQty":"0.2","status":"CANCELLED"
	}`), "SOCKET_IO")

	if len(received) != 3 {
		t.Fatalf("expected 3 events, got %d", len(received))
	}
	if !received[0].DeltaCopyQty.Equal(decimal.NewFromFloat(0.5)) {
		t.Fatalf("expected 0.5 copied on accept, got %s", received[0].DeltaCopyQty)
	}
	if !received[1].DeltaCopyQty.IsZero() {
		t.Fatalf("expected 0 delta on partial fill after full ON_ACCEPT dispatch, got %s", received[1].DeltaCopyQty)
	}
	if !received[2].CancelRemaining {
		t.Fatal("expected CancelRemaining=true when ON_ACCEPT order cancelled before full fill")
	}
}

func TestSharkMasterListener_MockSocketIOStreamIntegration(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}

	var mu sync.Mutex
	var capturedEngineIOPath string
	var capturedConnectPacket string
	var renewCalled bool
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/retail/listen-key", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPut {
			mu.Lock()
			renewCalled = true
			mu.Unlock()
		}
		_, _ = w.Write([]byte(`{"listenKey":"lk_integration_xyz"}`))
	})
	mux.HandleFunc("/v1/order/open-orders", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	})
	mux.HandleFunc("/v1/order/order-history", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	})
	mux.HandleFunc("/socket.io/", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		capturedEngineIOPath = r.URL.Path + "?" + r.URL.RawQuery
		mu.Unlock()
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		// Engine.IO v4 OPEN packet
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`0{"sid":"mock-sid","upgrades":[],"pingInterval":25000,"pingTimeout":20000}`))
		// Expect client Socket.IO namespace CONNECT packet `40/auth-stream/lk_integration_xyz,`
		_, pkt, err := conn.ReadMessage()
		if err != nil {
			return
		}
		pktStr := string(pkt)
		mu.Lock()
		capturedConnectPacket = pktStr
		mu.Unlock()
		if pktStr != "40/auth-stream/lk_integration_xyz," {
			return
		}
		// Send Socket.IO namespace ACK + PING + namespaced orderFilled event
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`40/auth-stream/lk_integration_xyz,{"sid":"ns-sid"}`))
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`2`))
		_, pong, _ := conn.ReadMessage()
		if string(pong) != "3" {
			return
		}
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`42/auth-stream/lk_integration_xyz,["orderFilled",{"orderId":"sio-ord-1","symbol":"BTCUSDT","marketType":"FUTURES","side":"BUY","type":"MARKET","quantity":"0.1","executedQty":"0.1","avgPrice":"94500","status":"FILLED"}]`))
		time.Sleep(350 * time.Millisecond)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/auth-stream"
	adapter := exchanges.NewSharkAdapter(srv.URL, 2*time.Second)

	var got []listener.DetectedMasterEvent
	l := listener.NewSharkMasterListener(adapter, wsURL, logger, func(_ context.Context, evt listener.DetectedMasterEvent) {
		mu.Lock()
		got = append(got, evt)
		mu.Unlock()
	})
	l.SetRenewIntervalForTesting(100 * time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l.Start(ctx, "org-1", "conn-1", exchanges.Credentials{APIKey: "k", APISecret: "s"}, listener.PolicyOnFill)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(got)
		rc := renewCalled
		mu.Unlock()
		if n > 0 && rc {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	st := l.Status()
	l.Stop()

	mu.Lock()
	eioPath := capturedEngineIOPath
	connPkt := capturedConnectPacket
	rc := renewCalled
	mu.Unlock()

	if !strings.HasPrefix(eioPath, "/socket.io/?") || !strings.Contains(eioPath, "EIO=4") || !strings.Contains(eioPath, "transport=websocket") {
		t.Fatalf("expected Engine.IO v4 transport path /socket.io/?EIO=4&transport=websocket, got %q", eioPath)
	}
	if connPkt != "40/auth-stream/lk_integration_xyz," {
		t.Fatalf("expected Socket.IO namespace CONNECT 40/auth-stream/lk_integration_xyz,, got %q", connPkt)
	}
	if !st.TransportConnected || !st.NamespaceConnected || !st.PrivateEventReceived || !st.EventPersisted {
		t.Fatalf("expected all connection lifecycle flags true, got %+v", st)
	}
	if !rc {
		t.Fatal("expected periodic PUT /v1/retail/listen-key renewal to be called")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || got[0].OrganizationID != "org-1" || got[0].ExchangeOrderID != "sio-ord-1" {
		t.Fatalf("expected 1 Socket.IO event for org-1, got %+v", got)
	}
}

func TestSharkMasterListener_UnknownMarketTypeRejected(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	adapter := exchanges.NewSharkAdapter("http://127.0.0.1:1", 0)
	var called bool
	l := listener.NewSharkMasterListener(adapter, "", logger, func(_ context.Context, _ listener.DetectedMasterEvent) {
		called = true
	})
	ok := l.ProcessTypedEventJSON(context.Background(), listener.EventNewOrder, []byte(`{
		"orderId":"ord-unk-1","symbol":"BTCUSDT","side":"BUY","type":"MARKET","quantity":"0.1","status":"NEW"
	}`), listener.SourceChannelSocketIO)
	if ok || called {
		t.Fatal("expected unknown market type event to be rejected and not dispatched")
	}
	if l.Status().ConnectionState != listener.StateListenerError {
		t.Fatalf("expected LISTENER_ERROR state on unknown market type, got %s", l.Status().ConnectionState)
	}
}

func TestSharkMasterListener_MissingPositionSideAndNewTradeRESTRecovery(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/order/open-orders":
			_, _ = w.Write([]byte(`[{"orderId":"ord-lim-99","symbol":"ETHUSDT","marketType":"SPOT","side":"BUY","type":"LIMIT","price":"3200.00","quantity":"2.0","executedQty":"0.5","status":"PARTIALLY_FILLED"}]`))
		case "/v1/order/order-history":
			_, _ = w.Write([]byte(`[]`))
		case "/v1/positions":
			_, _ = w.Write([]byte(`[]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	adapter := exchanges.NewSharkAdapter(srv.URL, 2*time.Second)
	var received []listener.DetectedMasterEvent
	l := listener.NewSharkMasterListener(adapter, "", logger, func(_ context.Context, evt listener.DetectedMasterEvent) {
		received = append(received, evt)
	})
	l.Start(context.Background(), "org-1", "conn-1", exchanges.Credentials{APIKey: "k", APISecret: "s"}, listener.PolicyOnFill)
	defer l.Stop()

	// 1. closePosition without positionSide must NOT invent LONG
	ok := l.ProcessTypedEventJSON(context.Background(), listener.EventClosePosition, []byte(`{
		"positionId":"pos-missing","orderId":"ord-pos-1","symbol":"BTCUSDT","marketType":"FUTURES","closedQty":"0.2","markPrice":"90000"
	}`), listener.SourceChannelSocketIO)
	if ok {
		t.Fatal("expected closePosition with missing positionSide to be rejected")
	}

	// 2. newTrade without in-memory order metadata must recover LIMIT + 3200.00 + SPOT from REST open-orders
	ok = l.ProcessTypedEventJSON(context.Background(), listener.EventNewTrade, []byte(`{
		"tradeId":"trd-rest-1","orderId":"ord-lim-99","symbol":"ETHUSDT","side":"BUY","quantity":"0.5","executedQty":"1.0","price":"3200.00"
	}`), listener.SourceChannelSocketIO)
	if !ok {
		t.Fatal("expected newTrade to succeed after REST metadata recovery")
	}
	var found *listener.DetectedMasterEvent
	for i := range received {
		if received[i].ExchangeTradeID == "trd-rest-1" {
			found = &received[i]
			break
		}
	}
	if found == nil || found.OrderType != "LIMIT" || found.LimitPrice == nil || !found.LimitPrice.Equal(decimal.NewFromFloat(3200)) {
		t.Fatalf("expected recovered LIMIT 3200.00 on newTrade, got %+v", found)
	}
}

func TestSharkMasterListener_RejectsRootNamespaceAck(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/retail/listen-key", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"listenKey":"lk_strict_ns"}`))
	})
	mux.HandleFunc("/v1/order/open-orders", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	})
	mux.HandleFunc("/v1/order/order-history", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[]`))
	})
	mux.HandleFunc("/socket.io/", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`0{"sid":"s","upgrades":[],"pingInterval":25000,"pingTimeout":20000}`))
		_, _, _ = conn.ReadMessage()
		// Send wrong root namespace ACK `40{"sid":"root"}` instead of `40/auth-stream/lk_strict_ns,`
		_ = conn.WriteMessage(websocket.TextMessage, []byte(`40{"sid":"root"}`))
		time.Sleep(150 * time.Millisecond)
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/auth-stream"
	adapter := exchanges.NewSharkAdapter(srv.URL, 2*time.Second)
	l := listener.NewSharkMasterListener(adapter, wsURL, logger, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l.Start(ctx, "org-1", "conn-1", exchanges.Credentials{APIKey: "k", APISecret: "s"}, listener.PolicyOnFill)
	time.Sleep(200 * time.Millisecond)
	st := l.Status()
	l.Stop()

	if st.NamespaceConnected {
		t.Fatalf("expected root namespace ACK 40 to be rejected, got NamespaceConnected=true")
	}
}
