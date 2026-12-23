package websocket

import (
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	ws "github.com/gorilla/websocket"
	"github.com/trading-platform/backend/internal/config"
	"github.com/trading-platform/backend/internal/middleware"
)

func TestAuthenticatedSocketLifecycle(t *testing.T) {
	cfg := &config.Config{AppEnv: "test", TradingMode: config.ModeDemo, SupabaseJWTSecret: "fixture"}
	hub := NewHub(cfg, slog.Default())
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/ws", hub.HandleWS)
	server := httptest.NewServer(router)
	defer server.Close()
	dial := func(token string) *ws.Conn {
		c, _, err := ws.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/ws", nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { c.Close() })
		c.SetReadDeadline(time.Now().Add(3 * time.Second))
		if err := c.WriteJSON(map[string]string{"token": token, "organization": "org"}); err != nil {
			t.Fatal(err)
		}
		return c
	}
	bad := dial("invalid")
	if _, _, err := bad.ReadMessage(); err == nil || strings.Contains(err.Error(), "timeout") {
		t.Fatal("invalid session not promptly closed")
	}
	claims := middleware.AuthClaims{UserID: "fixture", OrgID: "org", Role: "client", ClientID: "client", RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute))}}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(cfg.SupabaseJWTSecret))
	if err != nil {
		t.Fatal(err)
	}
	good := dial(token)
	wait := func(want int) {
		t.Helper()
		for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); {
			hub.mu.RLock()
			n := len(hub.clients)
			hub.mu.RUnlock()
			if n == want {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("unexpected subscriber count")
	}
	wait(1)
	hub.Broadcast("other", "client", "foreign", nil)
	hub.Broadcast("org", "another", "unrelated", nil)
	hub.Broadcast("org", "client", "own", nil)
	var got Event
	if err := good.ReadJSON(&got); err != nil || got.Type != "own" {
		t.Fatal(got, err)
	}
	good.Close()
	wait(0)
}
