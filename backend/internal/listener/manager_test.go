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
	"github.com/trading-platform/backend/internal/exchanges"
	"github.com/trading-platform/backend/internal/listener"
)

func TestListenerManager_ThreeOrganizationsConcurrent(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}

	var srvMu sync.Mutex
	connectedNamespaces := make(map[string]bool)

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/retail/listen-key", func(w http.ResponseWriter, r *http.Request) {
		key := r.Header.Get("api-key")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"listenKey":"lk_` + key + `"}`))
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
		_, pkt, err := conn.ReadMessage()
		if err != nil {
			return
		}
		pktStr := string(pkt)
		ns := strings.TrimSuffix(strings.TrimPrefix(pktStr, "40"), ",")
		srvMu.Lock()
		connectedNamespaces[ns] = true
		srvMu.Unlock()
		_ = conn.WriteMessage(websocket.TextMessage, []byte("40"+ns+`,{"sid":"ns"}`))
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/auth-stream"
	adapter := exchanges.NewSharkAdapter(srv.URL, 2*time.Second)
	mgr := listener.NewListenerManager(adapter, wsURL, logger, nil)
	defer mgr.StopAll()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	mgr.StartListener(ctx, "org-A", "conn-A1", exchanges.Credentials{APIKey: "orgA", APISecret: "secA"}, listener.PolicyOnFill)
	mgr.StartListener(ctx, "org-B", "conn-B1", exchanges.Credentials{APIKey: "orgB", APISecret: "secB"}, listener.PolicyOnAccept)
	mgr.StartListener(ctx, "org-C", "conn-C1", exchanges.Credentials{APIKey: "orgC", APISecret: "secC"}, listener.PolicyOnFill)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		srvMu.Lock()
		n := len(connectedNamespaces)
		srvMu.Unlock()
		if n == 3 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	if mgr.ActiveCount() != 3 {
		t.Fatalf("expected 3 concurrent active listeners, got %d", mgr.ActiveCount())
	}

	for _, org := range []string{"org-A", "org-B", "org-C"} {
		st, ok := mgr.GetOrgStatus(org)
		if !ok || !st.NamespaceConnected {
			t.Fatalf("expected %s listener to remain namespace-connected simultaneously, got ok=%v st=%+v", org, ok, st)
		}
	}

	// Stopping org-B must not affect org-A or org-C
	mgr.StopOrgListeners("org-B")
	if mgr.ActiveCount() != 2 {
		t.Fatalf("expected 2 active listeners after stopping org-B, got %d", mgr.ActiveCount())
	}
	if stA, ok := mgr.GetOrgStatus("org-A"); !ok || !stA.NamespaceConnected {
		t.Fatalf("expected org-A to remain connected after stopping org-B, got %+v", stA)
	}
	if stC, ok := mgr.GetOrgStatus("org-C"); !ok || !stC.NamespaceConnected {
		t.Fatalf("expected org-C to remain connected after stopping org-B, got %+v", stC)
	}
}
