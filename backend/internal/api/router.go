package api

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/trading-platform/backend/internal/config"
	"github.com/trading-platform/backend/internal/database"
	"github.com/trading-platform/backend/internal/exchanges"
	"github.com/trading-platform/backend/internal/health"
	"github.com/trading-platform/backend/internal/listener"
	"github.com/trading-platform/backend/internal/middleware"
	"github.com/trading-platform/backend/internal/notifications"
	"github.com/trading-platform/backend/internal/response"
	"github.com/trading-platform/backend/internal/trading"
	"github.com/trading-platform/backend/internal/websocket"
)

func NewRouter(
	cfg *config.Config,
	logger *slog.Logger,
	db *database.DB,
	registry *exchanges.Registry,
	tradingSvc *trading.Service,
	notifSvc *notifications.Service,
	hub *websocket.Hub,
) *gin.Engine {
	if cfg.AppEnv == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	r := gin.New()
	r.Use(
		middleware.RequestID(),
		middleware.SecurityHeaders(),
		middleware.Recovery(logger),
		middleware.StructuredLogger(logger),
		middleware.CORS(cfg.CORSAllowedOrigins),
		middleware.RateLimiter(cfg.RateLimitRPS, cfg.RateLimitBurst),
		middleware.RequestSizeLimit(1<<20),
		middleware.Timeout(cfg.RequestTimeout),
	)

	healthH := health.NewHandler(cfg, db)
	r.GET("/health/live", healthH.Live)
	r.GET("/health/ready", healthH.Ready)
	r.GET("/ws", hub.HandleWS)

	v1 := r.Group("/api/v1")
	{
		v1.GET("/health/live", healthH.Live)
		v1.GET("/health/ready", healthH.Ready)

		// Auth endpoint: strictly disabled in production and LIVE mode (Supabase Auth issues/verifies JWTs).
		// Only available in local DEMO mode for non-privileged demo sessions; never accepts platform_admin.
		v1.POST("/auth/login", func(c *gin.Context) {
			if cfg.AppEnv == "production" || cfg.TradingMode == config.ModeLive {
				response.Error(c, http.StatusForbidden, "AUTH_DISABLED", "Local login is disabled in production/LIVE; authenticate via Supabase Auth")
				return
			}
			var req struct {
				Email    string `json:"email" binding:"required,email"`
				Password string `json:"password" binding:"required"`
				Role     string `json:"role"`
			}
			if err := c.ShouldBindJSON(&req); err != nil {
				response.Error(c, http.StatusBadRequest, "VALIDATION_ERROR", "Valid email and password are required")
				return
			}
			if cfg.SupabaseJWTSecret == "" {
				response.Error(c, http.StatusServiceUnavailable, "AUTH_UNCONFIGURED", "Authentication service unavailable")
				return
			}
			// Never accept platform_admin or arbitrary privileged roles from client input
			role := "master_trader"
			clientID := ""
			if req.Role == "client" {
				role = "client"
				clientID = "client-01"
			}
			now := time.Now().UTC()
			claims := middleware.AuthClaims{
				UserID:   "demo-" + role,
				OrgID:    "org-default",
				Role:     role,
				ClientID: clientID,
				Email:    req.Email,
				RegisteredClaims: jwt.RegisteredClaims{
					Issuer:    cfg.SupabaseJWTIssuer,
					Audience:  jwt.ClaimStrings{cfg.SupabaseJWTAudience},
					ExpiresAt: jwt.NewNumericDate(now.Add(12 * time.Hour)),
					IssuedAt:  jwt.NewNumericDate(now),
				},
			}
			tok := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
			signed, err := tok.SignedString([]byte(cfg.SupabaseJWTSecret))
			if err != nil {
				response.Error(c, http.StatusInternalServerError, "TOKEN_ERROR", "Unable to issue session token")
				return
			}
			response.OK(c, "Authenticated", gin.H{
				"access_token": signed,
				"user": gin.H{
					"id":           claims.UserID,
					"email":        claims.Email,
					"role":         claims.Role,
					"org_id":       claims.OrgID,
					"client_id":    claims.ClientID,
					"trading_mode": cfg.TradingMode,
				},
			})
		})

		protected := v1.Group("")
		protected.Use(middleware.Auth(cfg))
		{
			protected.GET("/auth/me", func(c *gin.Context) {
				response.OK(c, "Session active", gin.H{
					"user_id":      c.GetString(middleware.ContextUserIDKey),
					"org_id":       c.GetString(middleware.ContextOrgIDKey),
					"role":         c.GetString(middleware.ContextRoleKey),
					"client_id":    c.GetString(middleware.ContextClientIDKey),
					"email":        c.GetString(middleware.ContextEmailKey),
					"aal":          c.GetString(middleware.ContextAALKey),
					"trading_mode": cfg.TradingMode,
				})
			})

			protected.GET("/dashboard", func(c *gin.Context) {
				orgID := c.GetString(middleware.ContextOrgIDKey)
				role := c.GetString(middleware.ContextRoleKey)
				clientID := c.GetString(middleware.ContextClientIDKey)
				accts := tradingSvc.ListAccounts(orgID, role, clientID)
				execs := tradingSvc.ListExecutions(orgID, role, clientID)
				positions := tradingSvc.ListPositions(orgID, role, clientID)

				activeCount, disconnectedCount, successExecs, failedExecs := 0, 0, 0, 0
				for _, a := range accts {
					if a.ConnectionStatus == "CONNECTED" && a.AutomatedTrading {
						activeCount++
					}
					if a.ConnectionStatus != "CONNECTED" {
						disconnectedCount++
					}
				}
				for _, e := range execs {
					if e.Status == "FILLED" || e.Status == "PARTIALLY_FILLED" {
						successExecs++
					} else if e.Status == "REJECTED" || e.Status == "FAILED" {
						failedExecs++
					}
				}

				response.OK(c, "Dashboard metrics", gin.H{
					"trading_mode":          cfg.TradingMode,
					"global_emergency_stop": tradingSvc.IsGlobalEmergencyStop(),
					"total_accounts":        len(accts),
					"active_accounts":       activeCount,
					"disconnected_accounts": disconnectedCount,
					"total_trades_today":    len(execs),
					"successful_executions": successExecs,
					"failed_executions":     failedExecs,
					"open_positions_count":  len(positions),
				})
			})

			protected.GET("/accounts", func(c *gin.Context) {
				accts := tradingSvc.ListAccounts(
					c.GetString(middleware.ContextOrgIDKey),
					c.GetString(middleware.ContextRoleKey),
					c.GetString(middleware.ContextClientIDKey),
				)
				response.OK(c, "Client accounts retrieved", accts)
			})

			protected.POST("/clients", middleware.RequireRole("master_trader", "platform_admin"), func(c *gin.Context) {
				var req trading.AddClientRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					response.Error(c, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid client onboarding payload")
					return
				}
				acct, err := tradingSvc.CreateClient(
					c.Request.Context(),
					c.GetString(middleware.ContextOrgIDKey),
					c.GetString(middleware.ContextUserIDKey),
					c.GetString(middleware.ContextRoleKey),
					req,
				)
				if err != nil {
					response.Error(c, http.StatusBadRequest, "CLIENT_CREATE_FAILED", err.Error())
					return
				}
				response.Created(c, "Client account created — awaiting API credential validation", acct)
			})

			protected.POST("/accounts/:id/connect", middleware.RequireRole("master_trader", "platform_admin"), middleware.RequireAAL2(cfg), func(c *gin.Context) {
				var req trading.ConnectAPIRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					response.Error(c, http.StatusBadRequest, "VALIDATION_ERROR", "Exchange code, API key, and API secret are required")
					return
				}
				acct, err := tradingSvc.ConnectClientAPI(
					c.Request.Context(),
					c.GetString(middleware.ContextOrgIDKey),
					c.GetString(middleware.ContextUserIDKey),
					c.GetString(middleware.ContextRoleKey),
					c.Param("id"),
					req,
				)
				if err != nil {
					response.Error(c, http.StatusBadRequest, "API_VALIDATION_FAILED", err.Error())
					return
				}
				response.OK(c, "Exchange credentials validated, encrypted, and connected", acct)
			})

			protected.POST("/accounts/:id/revoke", middleware.RequireAAL2(cfg), func(c *gin.Context) {
				if err := tradingSvc.RevokeClientAPI(
					c.Request.Context(),
					c.GetString(middleware.ContextOrgIDKey),
					c.GetString(middleware.ContextUserIDKey),
					c.GetString(middleware.ContextRoleKey),
					c.GetString(middleware.ContextClientIDKey),
					c.Param("id"),
				); err != nil {
					response.Error(c, http.StatusForbidden, "REVOKE_FAILED", err.Error())
					return
				}
				response.OK(c, "API credentials revoked and automated trading disabled", gin.H{"account_id": c.Param("id")})
			})

			protected.POST("/accounts/:id/toggle-automation", middleware.RequireAAL2(cfg), func(c *gin.Context) {
				var req struct {
					Enabled bool `json:"enabled"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					response.Error(c, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid toggle payload")
					return
				}
				acct, err := tradingSvc.ToggleAutomatedTrading(
					c.GetString(middleware.ContextOrgIDKey),
					c.GetString(middleware.ContextUserIDKey),
					c.GetString(middleware.ContextRoleKey),
					c.GetString(middleware.ContextClientIDKey),
					c.Param("id"),
					req.Enabled,
				)
				if err != nil {
					response.Error(c, http.StatusForbidden, "OPERATION_DENIED", err.Error())
					return
				}
				response.OK(c, "Automated trading updated", acct)
			})

			protected.GET("/exchanges", func(c *gin.Context) {
				response.OK(c, "Exchange registry", []gin.H{
					{
						"code":           "shark",
						"name":           "Shark Exchange",
						"adapter_status": "IMPLEMENTED",
						"is_enabled":     true,
						"is_paused":      registry.IsPaused("shark"),
						"docs_url":       "https://docs.sharkexchange.in/",
					},
					{
						"code":           "binance",
						"name":           "Binance",
						"adapter_status": "IMPLEMENTED_SPOT",
						"is_enabled":     true,
						"is_paused":      registry.IsPaused("binance"),
						"docs_url":       "https://developers.binance.com/docs/binance-spot-api-docs/rest-api",
					},
					{
						"code":           "bybit",
						"name":           "Bybit",
						"adapter_status": "IMPLEMENTED_V5",
						"is_enabled":     true,
						"is_paused":      registry.IsPaused("bybit"),
						"docs_url":       "https://bybit-exchange.github.io/docs/v5/intro",
					},
					{
						"code":           "okx",
						"name":           "OKX",
						"adapter_status": "IMPLEMENTED_V5",
						"is_enabled":     true,
						"is_paused":      registry.IsPaused("okx"),
						"docs_url":       "https://www.okx.com/docs-v5/en/",
					},
				})
			})

			protected.POST("/exchanges/:code/pause", middleware.RequireRole("master_trader", "platform_admin"), func(c *gin.Context) {
				var req struct {
					Paused bool `json:"paused"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					response.Error(c, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid pause payload")
					return
				}
				registry.SetPaused(c.Param("code"), req.Paused)
				response.OK(c, "Exchange pause state updated", gin.H{"code": c.Param("code"), "paused": req.Paused})
			})

			// Master SharkExchange Connection & Automatic Copy Listener Endpoints
			protected.GET("/master/connection", middleware.RequireRole("master_trader", "platform_admin"), func(c *gin.Context) {
				response.OK(c, "Master exchange connection status", tradingSvc.GetMasterStatus(c.GetString(middleware.ContextOrgIDKey)))
			})

			protected.POST("/master/connection", middleware.RequireRole("master_trader", "platform_admin"), middleware.RequireAAL2(cfg), func(c *gin.Context) {
				var req trading.ConnectMasterRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					response.Error(c, http.StatusBadRequest, "VALIDATION_ERROR", "SharkExchange API key and secret are required")
					return
				}
				st, err := tradingSvc.ConnectMasterExchange(
					c.Request.Context(),
					c.GetString(middleware.ContextOrgIDKey),
					c.GetString(middleware.ContextUserIDKey),
					c.GetString(middleware.ContextRoleKey),
					req,
				)
				if err != nil {
					response.Error(c, http.StatusBadRequest, "MASTER_AUTH_FAILED", err.Error())
					return
				}
				response.OK(c, "Master SharkExchange API authenticated, encrypted, and listener started", st)
			})

			protected.POST("/master/connection/test", middleware.RequireRole("master_trader", "platform_admin"), func(c *gin.Context) {
				st, err := tradingSvc.TestMasterConnection(
					c.Request.Context(),
					c.GetString(middleware.ContextOrgIDKey),
					c.GetString(middleware.ContextUserIDKey),
					c.GetString(middleware.ContextRoleKey),
				)
				if err != nil {
					response.Error(c, http.StatusBadRequest, "MASTER_TEST_FAILED", err.Error())
					return
				}
				response.OK(c, "Master SharkExchange API connection verified", st)
			})

			protected.POST("/master/connection/revoke", middleware.RequireRole("master_trader", "platform_admin"), middleware.RequireAAL2(cfg), func(c *gin.Context) {
				st, err := tradingSvc.RevokeMasterExchange(
					c.Request.Context(),
					c.GetString(middleware.ContextOrgIDKey),
					c.GetString(middleware.ContextUserIDKey),
					c.GetString(middleware.ContextRoleKey),
				)
				if err != nil {
					response.Error(c, http.StatusInternalServerError, "REVOKE_FAILED", err.Error())
					return
				}
				response.OK(c, "Master SharkExchange API revoked and listener stopped", st)
			})

			protected.POST("/master/automation", middleware.RequireRole("master_trader", "platform_admin"), middleware.RequireAAL2(cfg), func(c *gin.Context) {
				var req struct {
					AutoCopyEnabled   bool                       `json:"auto_copy_enabled"`
					ReplicationPolicy listener.ReplicationPolicy `json:"replication_policy"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					response.Error(c, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid automation payload")
					return
				}
				st, err := tradingSvc.SetMasterAutomation(
					c.Request.Context(),
					c.GetString(middleware.ContextOrgIDKey),
					c.GetString(middleware.ContextUserIDKey),
					c.GetString(middleware.ContextRoleKey),
					req.AutoCopyEnabled,
					req.ReplicationPolicy,
				)
				if err != nil {
					response.Error(c, http.StatusBadRequest, "MASTER_AUTOMATION_FAILED", err.Error())
					return
				}
				response.OK(c, "Master copy automation updated", st)
			})

			protected.POST("/master/reconcile", middleware.RequireRole("master_trader", "platform_admin"), func(c *gin.Context) {
				count, err := tradingSvc.TriggerMasterReconcile(c.Request.Context(), c.GetString(middleware.ContextOrgIDKey))
				if err != nil {
					response.Error(c, http.StatusBadRequest, "RECONCILE_FAILED", err.Error())
					return
				}
				response.OK(c, "Master REST reconciliation completed", gin.H{"new_events_detected": count})
			})

			protected.GET("/master/events", middleware.RequireRole("master_trader", "platform_admin"), func(c *gin.Context) {
				response.OK(c, "Detected Master SharkExchange events", tradingSvc.ListMasterEvents(c.GetString(middleware.ContextOrgIDKey)))
			})

			protected.GET("/master/positions", middleware.RequireRole("master_trader", "platform_admin"), func(c *gin.Context) {
				response.OK(c, "Master SharkExchange positions", tradingSvc.ListMasterPositions(c.GetString(middleware.ContextOrgIDKey)))
			})

			protected.POST("/accounts/:id/verify-permissions", middleware.RequireRole("master_trader", "platform_admin"), middleware.RequireAAL2(cfg), func(c *gin.Context) {
				var req struct {
					PermissionStatus   string `json:"permission_status" binding:"required"`
					WithdrawalDisabled bool   `json:"withdrawal_disabled"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					response.Error(c, http.StatusBadRequest, "VALIDATION_ERROR", "permission_status is required")
					return
				}
				acct, err := tradingSvc.VerifyClientPermissions(
					c.Request.Context(),
					c.GetString(middleware.ContextOrgIDKey),
					c.GetString(middleware.ContextUserIDKey),
					c.GetString(middleware.ContextRoleKey),
					c.Param("id"),
					req.PermissionStatus,
					req.WithdrawalDisabled,
				)
				if err != nil {
					response.Error(c, http.StatusBadRequest, "PERMISSION_VERIFY_FAILED", err.Error())
					return
				}
				response.OK(c, "Client permissions verified", acct)
			})

			// Client-controlled authorization, credential rotation, and account sync
			protected.POST("/accounts/:id/authorize", middleware.RequireAAL2(cfg), func(c *gin.Context) {
				acct, err := tradingSvc.GrantClientAuthorization(
					c.Request.Context(),
					c.GetString(middleware.ContextOrgIDKey),
					c.GetString(middleware.ContextUserIDKey),
					c.GetString(middleware.ContextRoleKey),
					c.GetString(middleware.ContextClientIDKey),
					c.Param("id"),
				)
				if err != nil {
					response.Error(c, http.StatusForbidden, "AUTHORIZE_FAILED", err.Error())
					return
				}
				response.OK(c, "Copy-trading authorization granted", acct)
			})

			protected.POST("/accounts/:id/revoke-authorization", middleware.RequireAAL2(cfg), func(c *gin.Context) {
				acct, err := tradingSvc.RevokeClientAuthorization(
					c.Request.Context(),
					c.GetString(middleware.ContextOrgIDKey),
					c.GetString(middleware.ContextUserIDKey),
					c.GetString(middleware.ContextRoleKey),
					c.GetString(middleware.ContextClientIDKey),
					c.Param("id"),
				)
				if err != nil {
					response.Error(c, http.StatusForbidden, "REVOKE_AUTH_FAILED", err.Error())
					return
				}
				response.OK(c, "Copy-trading authorization revoked", acct)
			})

			protected.POST("/accounts/:id/rotate-credentials", middleware.RequireAAL2(cfg), func(c *gin.Context) {
				var req trading.ConnectAPIRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					response.Error(c, http.StatusBadRequest, "VALIDATION_ERROR", "Exchange code, API key, and API secret are required")
					return
				}
				acct, err := tradingSvc.RotateClientCredentials(
					c.Request.Context(),
					c.GetString(middleware.ContextOrgIDKey),
					c.GetString(middleware.ContextUserIDKey),
					c.GetString(middleware.ContextRoleKey),
					c.GetString(middleware.ContextClientIDKey),
					c.Param("id"),
					req,
				)
				if err != nil {
					response.Error(c, http.StatusBadRequest, "ROTATE_FAILED", err.Error())
					return
				}
				response.OK(c, "Exchange credentials rotated", acct)
			})

			protected.POST("/accounts/:id/sync", func(c *gin.Context) {
				acct, err := tradingSvc.SyncAccountNow(
					c.Request.Context(),
					c.GetString(middleware.ContextOrgIDKey),
					c.GetString(middleware.ContextUserIDKey),
					c.GetString(middleware.ContextRoleKey),
					c.GetString(middleware.ContextClientIDKey),
					c.Param("id"),
				)
				if err != nil {
					response.Error(c, http.StatusBadRequest, "SYNC_FAILED", err.Error())
					return
				}
				response.OK(c, "Account synchronized", acct)
			})

			protected.PUT("/accounts/:id/risk", middleware.RequireRole("master_trader", "platform_admin"), middleware.RequireAAL2(cfg), func(c *gin.Context) {
				var req trading.UpdateRiskLimitsRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					response.Error(c, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid risk limits payload")
					return
				}
				acct, err := tradingSvc.UpdateAccountRiskLimits(
					c.Request.Context(),
					c.GetString(middleware.ContextOrgIDKey),
					c.GetString(middleware.ContextUserIDKey),
					c.GetString(middleware.ContextRoleKey),
					c.Param("id"),
					req,
				)
				if err != nil {
					response.Error(c, http.StatusBadRequest, "RISK_UPDATE_FAILED", err.Error())
					return
				}
				response.OK(c, "Account risk limits updated", acct)
			})

			protected.POST("/trading/emergency-stop", middleware.RequireRole("master_trader", "platform_admin"), func(c *gin.Context) {
				var req struct {
					Active bool   `json:"active"`
					Reason string `json:"reason" binding:"required"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					response.Error(c, http.StatusBadRequest, "VALIDATION_ERROR", "Reason is required")
					return
				}
				tradingSvc.SetGlobalEmergencyStop(
					c.GetString(middleware.ContextOrgIDKey),
					c.GetString(middleware.ContextUserIDKey),
					c.GetString(middleware.ContextRoleKey),
					req.Active,
					req.Reason,
				)
				response.OK(c, "Emergency stop state updated", gin.H{"active": req.Active})
			})

			protected.GET("/executions", func(c *gin.Context) {
				execs := tradingSvc.ListExecutions(
					c.GetString(middleware.ContextOrgIDKey),
					c.GetString(middleware.ContextRoleKey),
					c.GetString(middleware.ContextClientIDKey),
				)
				response.OK(c, "Executions retrieved", execs)
			})

			protected.GET("/positions", func(c *gin.Context) {
				pos := tradingSvc.ListPositions(
					c.GetString(middleware.ContextOrgIDKey),
					c.GetString(middleware.ContextRoleKey),
					c.GetString(middleware.ContextClientIDKey),
				)
				response.OK(c, "Open positions retrieved", pos)
			})

			protected.GET("/analytics/latency", func(c *gin.Context) {
				recs := tradingSvc.ListLatency(c.GetString(middleware.ContextOrgIDKey))
				response.OK(c, "Latency metrics retrieved", recs)
			})

			protected.GET("/latency/percentiles", func(c *gin.Context) {
				f := trading.LatencyFilter{
					ClientName:    c.Query("client"),
					ExchangeCode:  c.Query("exchange"),
					Symbol:        c.Query("symbol"),
					MasterTradeID: c.Query("master_trade_id"),
					OrderType:     c.Query("order_type"),
					Status:        c.Query("status"),
				}
				if fromStr := c.Query("from"); fromStr != "" {
					if t, err := time.Parse(time.RFC3339, fromStr); err == nil {
						f.From = &t
					}
				}
				if toStr := c.Query("to"); toStr != "" {
					if t, err := time.Parse(time.RFC3339, toStr); err == nil {
						f.To = &t
					}
				}
				stats := tradingSvc.ComputeLatencyPercentiles(c.GetString(middleware.ContextOrgIDKey), f)
				response.OK(c, "Latency percentiles P1-P100 computed", stats)
			})

			protected.GET("/reports/pnl", func(c *gin.Context) {
				f := trading.PnLReportFilter{
					ClientID:      c.Query("client_id"),
					ExchangeCode:  c.Query("exchange"),
					Symbol:        c.Query("symbol"),
					MasterTradeID: c.Query("master_trade_id"),
					Granularity:   c.Query("granularity"),
					Timezone:      c.Query("timezone"),
				}
				if fromStr := c.Query("from"); fromStr != "" {
					if t, err := time.Parse(time.RFC3339, fromStr); err == nil {
						f.From = &t
					}
				}
				if toStr := c.Query("to"); toStr != "" {
					if t, err := time.Parse(time.RFC3339, toStr); err == nil {
						f.To = &t
					}
				}
				rep := tradingSvc.GeneratePnLReport(
					c.GetString(middleware.ContextOrgIDKey),
					c.GetString(middleware.ContextRoleKey),
					c.GetString(middleware.ContextClientIDKey),
					f,
				)
				response.OK(c, "P&L report generated", rep)
			})

			protected.GET("/reports/pnl/csv", func(c *gin.Context) {
				rep := tradingSvc.GeneratePnLReport(
					c.GetString(middleware.ContextOrgIDKey),
					c.GetString(middleware.ContextRoleKey),
					c.GetString(middleware.ContextClientIDKey),
					trading.PnLReportFilter{
						Granularity: c.Query("granularity"),
						Timezone:    c.Query("timezone"),
					},
				)
				c.Header("Content-Type", "text/csv; charset=utf-8")
				c.Header("Content-Disposition", "attachment; filename=apexsync_pnl_report.csv")
				c.String(http.StatusOK, trading.FormatPnLReportCSV(rep))
			})

			protected.POST("/notifications/preferences", func(c *gin.Context) {
				var req struct {
					Channel   notifications.Channel `json:"channel" binding:"required"`
					Recipient string                `json:"recipient"`
				}
				if err := c.ShouldBindJSON(&req); err != nil {
					response.Error(c, http.StatusBadRequest, "VALIDATION_ERROR", "channel is required")
					return
				}
				notifSvc.SetRecipientOptIn(
					c.GetString(middleware.ContextOrgIDKey),
					c.GetString(middleware.ContextUserIDKey),
					req.Channel,
					req.Recipient,
				)
				response.OK(c, "Notification preference saved", gin.H{"channel": req.Channel})
			})

			protected.GET("/notifications", func(c *gin.Context) {
				items := notifSvc.List(c.GetString(middleware.ContextOrgIDKey))
				response.OK(c, "Notifications retrieved", items)
			})

			protected.GET("/audit", middleware.RequireRole("master_trader", "platform_admin"), func(c *gin.Context) {
				logs := tradingSvc.ListAuditLogs(c.GetString(middleware.ContextOrgIDKey))
				response.OK(c, "Audit logs retrieved", logs)
			})
		}
	}

	return r
}
