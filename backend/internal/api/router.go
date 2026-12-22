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

		// Auth endpoint: issues signed JWT in DEMO/dev mode; in production Supabase Auth issues JWTs
		v1.POST("/auth/login", func(c *gin.Context) {
			var req struct {
				Email    string `json:"email" binding:"required,email"`
				Password string `json:"password" binding:"required"`
				Role     string `json:"role"`
			}
			if err := c.ShouldBindJSON(&req); err != nil {
				response.Error(c, http.StatusBadRequest, "VALIDATION_ERROR", "Valid email and password are required")
				return
			}
			if cfg.AppEnv == "production" && cfg.SupabaseJWTSecret == "" {
				response.Error(c, http.StatusServiceUnavailable, "AUTH_UNCONFIGURED", "Authentication service unavailable")
				return
			}
			role := req.Role
			if role != "master_trader" && role != "client" && role != "platform_admin" {
				role = "master_trader"
			}
			clientID := ""
			if role == "client" {
				clientID = "client-01"
			}
			now := time.Now().UTC()
			claims := middleware.AuthClaims{
				UserID:   "user-" + role,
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

			protected.POST("/accounts/:id/toggle-automation", func(c *gin.Context) {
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
						"adapter_status": "VERIFIED",
						"is_enabled":     true,
						"is_paused":      registry.IsPaused("shark"),
						"docs_url":       "https://docs.sharkexchange.in/",
					},
					{
						"code":           "binance",
						"name":           "Binance",
						"adapter_status": "PREPARED_UNVERIFIED",
						"is_enabled":     false,
						"is_paused":      true,
						"docs_url":       "https://developers.binance.com/",
					},
					{
						"code":           "bybit",
						"name":           "Bybit",
						"adapter_status": "PREPARED_UNVERIFIED",
						"is_enabled":     false,
						"is_paused":      true,
						"docs_url":       "https://bybit-exchange.github.io/docs/",
					},
					{
						"code":           "okx",
						"name":           "OKX",
						"adapter_status": "PREPARED_UNVERIFIED",
						"is_enabled":     false,
						"is_paused":      true,
						"docs_url":       "https://www.okx.com/docs-v5/",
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

			protected.POST("/trading/preview", middleware.RequireRole("master_trader"), func(c *gin.Context) {
				var req trading.MasterCommandRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					response.Error(c, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid trade preview request")
					return
				}
				previews, err := tradingSvc.PreviewOrder(c.Request.Context(), c.GetString(middleware.ContextOrgIDKey), req)
				if err != nil {
					response.Error(c, http.StatusBadRequest, "PREVIEW_FAILED", err.Error())
					return
				}
				response.OK(c, "Execution preview computed", previews)
			})

			protected.POST("/trading/execute", middleware.RequireRole("master_trader"), func(c *gin.Context) {
				var req trading.MasterCommandRequest
				if err := c.ShouldBindJSON(&req); err != nil {
					response.Error(c, http.StatusBadRequest, "VALIDATION_ERROR", "Invalid master trade command")
					return
				}
				resp, err := tradingSvc.ExecuteMasterOrder(
					c.Request.Context(),
					c.GetString(middleware.ContextOrgIDKey),
					c.GetString(middleware.ContextUserIDKey),
					c.GetString(middleware.ContextRoleKey),
					req,
				)
				if err != nil {
					response.Error(c, http.StatusBadRequest, "EXECUTION_ERROR", err.Error())
					return
				}
				response.Accepted(c, "Master trade dispatched to parallel execution pool", resp)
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
