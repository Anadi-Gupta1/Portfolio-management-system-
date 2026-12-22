package httpapi

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"northstar/internal/trade"
)

func (h *Server) sharkLiveAvailable() bool {
	return h.sharkEnabled() && h.allowLive && h.sharkLive != nil
}

func (h *Server) sharkLiveRoutes(api *gin.RouterGroup) {
	group := api.Group("/exchanges/shark/live", func(c *gin.Context) {
		a := scope(c)
		if a.Mode != "paper" || a.Role != "master" {
			respond(c, nil, trade.ErrDenied)
			c.Abort()
			return
		}
		c.Next()
	})
	group.GET("", func(c *gin.Context) {
		if !h.sharkEnabled() || h.sharkLive == nil {
			ok(c, gin.H{"available": false, "status": nil})
			return
		}
		status, err := h.sharkLive.Status(c.Request.Context(), scope(c))
		if !h.sharkLiveAvailable() {
			status.Ready = false
		}
		liveRespond(c, gin.H{"available": h.sharkLiveAvailable(), "status": status}, err)
	})
	group.GET("/orders", func(c *gin.Context) {
		if !h.sharkEnabled() || h.sharkLive == nil {
			ok(c, []trade.LiveOrder{})
			return
		}
		orders, err := h.sharkLive.Orders(c.Request.Context(), scope(c))
		liveRespond(c, orders, err)
	})
	writes := group.Group("", h.stepUp, func(c *gin.Context) {
		if !h.sharkEnabled() || h.sharkLive == nil {
			liveRespond(c, nil, trade.ErrLiveDisabled)
			c.Abort()
			return
		}
		c.Next()
	})
	writes.POST("/enable", h.requireLiveDeployment, h.limitSharkChecks, func(c *gin.Context) {
		var body trade.EnableLiveInput
		if !decode(c, &body) {
			return
		}
		liveRespond(c, struct{}{}, h.sharkLive.Enable(c.Request.Context(), scope(c), body))
	})
	writes.POST("/disable", func(c *gin.Context) {
		liveRespond(c, struct{}{}, h.sharkLive.Disable(c.Request.Context(), scope(c)))
	})
	writes.POST("/orders", h.requireLiveDeployment, func(c *gin.Context) {
		var body trade.LiveOrderInput
		if !decode(c, &body) {
			return
		}
		order, err := h.sharkLive.Submit(c.Request.Context(), scope(c), body)
		liveRespond(c, order, err)
	})
	writes.POST("/orders/:id/refresh", h.limitSharkChecks, func(c *gin.Context) {
		order, err := h.sharkLive.Refresh(c.Request.Context(), scope(c), c.Param("id"))
		liveRespond(c, order, err)
	})
	writes.POST("/orders/:id/review", func(c *gin.Context) {
		var body struct {
			Confirm bool `json:"confirm"`
		}
		if !decode(c, &body) {
			return
		}
		liveRespond(c, struct{}{}, h.sharkLive.Reviewed(c.Request.Context(), scope(c), c.Param("id"), body.Confirm))
	})
}

func (h *Server) requireLiveDeployment(c *gin.Context) {
	if !h.sharkLiveAvailable() {
		liveRespond(c, nil, trade.ErrLiveDisabled)
		c.Abort()
		return
	}
	c.Next()
}

func liveRespond(c *gin.Context, value any, err error) {
	switch {
	case errors.Is(err, trade.ErrLiveDisabled):
		fail(c, http.StatusConflict, "SHARK_LIVE_DISABLED", "Live orders are disabled. Check the deployment, account and workspace settings.")
	case errors.Is(err, trade.ErrLiveUnresolved):
		fail(c, http.StatusConflict, "SHARK_ORDER_UNRESOLVED", "Check the previous attempt in Shark before proceeding.")
	case errors.Is(err, trade.ErrLiveBounds):
		fail(c, http.StatusUnprocessableEntity, "SHARK_ORDER_LIMIT", "Use the enabled contract and a quantity within the workspace limit.")
	case errors.Is(err, trade.ErrLiveNotReady):
		fail(c, http.StatusConflict, "SHARK_WALLET_REQUIRED", "Verify the connected Shark futures wallet first.")
	default:
		sharkRespond(c, value, err)
	}
}
