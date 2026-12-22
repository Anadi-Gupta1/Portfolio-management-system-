package health

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/trading-platform/backend/internal/config"
	"github.com/trading-platform/backend/internal/database"
	"github.com/trading-platform/backend/internal/response"
)

type Handler struct {
	cfg *config.Config
	db  *database.DB
}

func NewHandler(cfg *config.Config, db *database.DB) *Handler {
	return &Handler{cfg: cfg, db: db}
}

func (h *Handler) Live(c *gin.Context) {
	response.OK(c, "Service is live", gin.H{
		"status":       "LIVE",
		"trading_mode": h.cfg.TradingMode,
		"timestamp":    time.Now().UTC(),
	})
}

func (h *Handler) Ready(c *gin.Context) {
	dbStatus := "CONNECTED"
	if err := h.db.Ready(c.Request.Context()); err != nil {
		if h.cfg.TradingMode == config.ModeDemo {
			dbStatus = "DEMO_IN_MEMORY"
		} else {
			response.Error(c, http.StatusServiceUnavailable, "NOT_READY", "Database dependency is unavailable")
			return
		}
	}

	response.OK(c, "Service is ready", gin.H{
		"status":               "READY",
		"database":             dbStatus,
		"trading_mode":         h.cfg.TradingMode,
		"live_trading_enabled": h.cfg.LiveTradingEnabled,
		"timestamp":            time.Now().UTC(),
	})
}
