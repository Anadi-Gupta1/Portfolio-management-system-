package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/trading-platform/backend/internal/config"
	"github.com/trading-platform/backend/internal/exchanges"
	"github.com/trading-platform/backend/internal/notifications"
	"github.com/trading-platform/backend/internal/trading"
	"github.com/trading-platform/backend/internal/websocket"
)

func fixture(mode config.TradingMode) *gin.Engine {
	gin.SetMode(gin.TestMode)
	cfg := &config.Config{AppEnv: "test", TradingMode: mode, RateLimitRPS: 1000, RateLimitBurst: 1000, RequestTimeout: time.Second, WorkerPoolSize: 1, MaxConcurrencyPerExch: 1, SupabaseJWTSecret: "local-fixture-only", SupabaseJWTAudience: "authenticated"}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	hub := websocket.NewHub(cfg, logger)
	reg := exchanges.NewRegistry()
	n := notifications.NewService(logger)
	return NewRouter(cfg, logger, nil, reg, trading.NewService(cfg, logger, reg, hub, n), n, hub)
}

func request(t *testing.T, r http.Handler, method, path, token, body string, code int) []byte {
	t.Helper()
	w := httptest.NewRecorder()
	req := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	r.ServeHTTP(w, req)
	if w.Code != code {
		t.Fatalf("%s %s got %d want %d", method, path, w.Code, code)
	}
	var env struct {
		Success bool
		Data    json.RawMessage
	}
	if json.Unmarshal(w.Body.Bytes(), &env) != nil || env.Success != (code < 300) {
		t.Fatal("wrong envelope", path)
	}
	return env.Data
}

func TestUnauthenticatedRoutes(t *testing.T) {
	r := fixture(config.ModeDemo)
	for _, route := range r.Routes() {
		if !strings.HasPrefix(route.Path, "/api/v1/") || strings.Contains(route.Path, "/health/") || route.Path == "/api/v1/auth/login" {
			continue
		}
		path := strings.TrimPrefix(route.Path, "/api/v1")
		path = strings.NewReplacer(":id", "fixture", ":code", "shark").Replace(path)
		t.Run(route.Method+" "+path, func(t *testing.T) {
			for _, token := range []string{"", "invalid"} {
				request(t, r, route.Method, path, token, "{}", 401)
			}
		})
	}
}

func TestSessionRoutes(t *testing.T) {
	r := fixture(config.ModeDemo)
	const body = `{"email":"test@example.invalid","password":"fixture","role":"client"}`
	request(t, r, "GET", "/health/ready", "", "", 200)
	request(t, r, "POST", "/auth/login", "", "{}", 400)
	var session struct {
		Token string `json:"access_token"`
	}
	if json.Unmarshal(request(t, r, "POST", "/auth/login", "", body, 200), &session) != nil || session.Token == "" {
		t.Fatal("demo session")
	}
	token := session.Token
	var accounts []trading.ClientAccount
	if json.Unmarshal(request(t, r, "GET", "/accounts", token, "", 200), &accounts) != nil || len(accounts) != 1 || accounts[0].ClientID != "client-01" {
		t.Fatal("client account scope")
	}
	for _, path := range []string{"/master/events", "/master/connection", "/master/positions", "/audit"} {
		t.Run(path, func(t *testing.T) { request(t, r, "GET", path, token, "", 403) })
	}
	for _, path := range []string{"/master/automation", "/master/reconcile", "/trading/emergency-stop", "/clients", "/exchanges/shark/pause"} {
		t.Run(path, func(t *testing.T) { request(t, r, "POST", path, token, "{}", 403) })
	}
	for _, query := range []string{"metric=fee", "from=yesterday", "to=later", "action=unknown", "from=2025-01-01T00:00:00Z&to=2025-01-01T00:00:00Z"} {
		t.Run(query, func(t *testing.T) { request(t, r, "GET", "/latency/percentiles?"+query, token, "", 400) })
	}
	request(t, r, "GET", "/latency/percentiles?metric=api_submission_ms&action=exit", token, "", 200)
	request(t, r, "GET", "/reports/confirmations", token, "", 503)
	request(t, r, "POST", "/accounts/acct-01/test-delta", token, "{}", 403)
	request(t, r, "POST", "/accounts/acct-01/sync", token, "{}", 409)
	request(t, r, "POST", "/accounts/acct-01/rotate-credentials", token, "{}", 400)
	for _, mode := range []config.TradingMode{config.ModePaper, config.ModeLive} {
		t.Run(string(mode), func(t *testing.T) {
			locked := fixture(mode)
			request(t, locked, "GET", "/health/ready", "", "", 503)
			request(t, locked, "POST", "/auth/login", "", body, 403)
			request(t, locked, "GET", "/auth/me", token, "", 401)
		})
	}
}
