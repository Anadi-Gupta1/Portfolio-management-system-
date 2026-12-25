package api

import (
	"github.com/gin-gonic/gin"
	"github.com/trading-platform/backend/internal/config"
	"github.com/trading-platform/backend/internal/exchanges"
	"github.com/trading-platform/backend/internal/middleware"
	"github.com/trading-platform/backend/internal/response"
	"github.com/trading-platform/backend/internal/trading"
	"net/http"
	"time"
)

func registerAccountConnections(protected *gin.RouterGroup, cfg *config.Config, tradingSvc *trading.Service) {
	protected.POST("/accounts/:id/test-delta", middleware.RequireRole("client", "master_trader"), func(c *gin.Context) {
		role := c.GetString(middleware.ContextRoleKey)
		if cfg.GetTradingMode() == config.ModeDemo || (role == "client" && c.GetString(middleware.ContextClientIDKey) == "") {
			response.Error(c, 403, "OWNER_REQUIRED", "Sign in as the account owner or master admin")
			return
		}
		for _, a := range tradingSvc.ListAccounts(c.GetString(middleware.ContextOrgIDKey), role, c.GetString(middleware.ContextClientIDKey)) {
			if a.ID != c.Param("id") || a.ExchangeCode != exchanges.DeltaIndia {
				continue
			}
			var req trading.ConnectAPIRequest
			if c.ShouldBindJSON(&req) != nil || req.ExchangeCode != a.ExchangeCode {
				response.Error(c, 400, "INVALID_KEY", "Delta India key and secret required")
				return
			}
			rows, err := exchanges.NewDeltaIndiaAdapter(8*time.Second).GetBalances(c.Request.Context(), exchanges.Credentials{APIKey: req.APIKey, APISecret: req.APISecret})
			if err != nil {
				response.Error(c, 400, "READ_FAILED", "Could not verify Delta India USD wallet access")
				return
			}
			c.Header("Cache-Control", "no-store")
			response.OK(c, "Wallet read succeeded", gin.H{"available_usd": rows[0].Available.String(), "permission_status": "UNVERIFIED"})
			return
		}
		response.Error(c, 403, "OWNER_REQUIRED", "Delta India account owner required")
	})
	connect := func(rotate bool) gin.HandlerFunc {
		return func(c *gin.Context) {
			if !middleware.LocalDemo(cfg) {
				role := c.GetString(middleware.ContextRoleKey)
				owned := false
				if role == "client" || role == "master_trader" {
					for _, a := range tradingSvc.ListAccounts(c.GetString(middleware.ContextOrgIDKey), role, c.GetString(middleware.ContextClientIDKey)) {
						if a.ID == c.Param("id") {
							owned = true
						}
					}
				}
				if !owned {
					response.Error(c, 403, "OWNER_REQUIRED", "Master admin or client owner required")
					return
				}
			}
			req := trading.ConnectAPIRequest{Rotate: rotate}
			if req.Rotate && middleware.LocalDemo(cfg) {
				response.Error(c, 400, "DEMO", "Rotation requires a connected account")
				return
			}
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
		}
	}
	protected.POST("/accounts/:id/connect", connect(false))
	protected.POST("/accounts/:id/rotate-credentials", middleware.RequireRole("client", "master_trader"), connect(true))
	protected.POST("/accounts/:id/approve-permissions", middleware.RequireRole("master_trader"), func(c *gin.Context) {
		acct, err := tradingSvc.ApproveClientPermissions(
			c.Request.Context(),
			c.GetString(middleware.ContextOrgIDKey),
			c.GetString(middleware.ContextUserIDKey),
			c.GetString(middleware.ContextRoleKey),
			c.Param("id"),
		)
		if err != nil {
			response.Error(c, http.StatusBadRequest, "APPROVE_FAILED", err.Error())
			return
		}
		response.OK(c, "Client API permissions approved by Master Admin", acct)
	})
	protected.POST("/accounts/:id/sync", func(c *gin.Context) {
		if !tradingSvc.SyncAccountNow(c.Request.Context(), c.GetString(middleware.ContextOrgIDKey), c.GetString(middleware.ContextUserIDKey), c.GetString(middleware.ContextRoleKey), c.GetString(middleware.ContextClientIDKey), c.Param("id")) {
			response.Error(c, 409, "SYNC_UNAVAILABLE", "Refresh unavailable. Check account access, connection and sync status.")
			return
		}
		response.OK(c, "Account refreshed", gin.H{"updated": true})
	})
}
