package httpapi

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/gin-gonic/gin"
	"northstar/internal/trade"
)

const sharkConnectionRoute = "/exchanges/shark/connection"

func (h *Server) sharkRoutes(api *gin.RouterGroup) {
	master := api.Group(sharkConnectionRoute, func(c *gin.Context) {
		if scope(c).Role != "master" {
			respond(c, nil, trade.ErrDenied)
			c.Abort()
			return
		}
		c.Next()
	})
	h.sharkWalletRoutes(master, false)
	h.sharkWalletRoutes(api.Group("/accounts/:account/shark"), true)
}

func (h *Server) sharkWalletRoutes(routes *gin.RouterGroup, clientAccount bool) {
	routes.GET("", func(c *gin.Context) {
		if !h.sharkEnabled() {
			ok(c, gin.H{"enabled": false, "connection": nil})
			return
		}
		ctx, a := c.Request.Context(), scope(c)
		var result any
		var err error
		if clientAccount {
			result, err = h.shark.ClientStatus(ctx, a, c.Param("account"))
		} else {
			result, err = h.shark.Status(ctx, a)
		}
		sharkRespond(c, gin.H{"enabled": true, "connection": result}, err)
	})
	writes := routes.Group("", h.stepUp, func(c *gin.Context) {
		if !h.sharkEnabled() {
			fail(c, http.StatusServiceUnavailable, "SHARK_CONNECTION_DISABLED", "Shark connections require a configured paper workspace.")
			c.Abort()
			return
		}
		c.Next()
	})
	writes.PUT("", h.limitSharkChecks, func(c *gin.Context) {
		var input trade.SharkConnectInput
		if !decode(c, &input) {
			return
		}
		ctx, a := c.Request.Context(), scope(c)
		if clientAccount {
			result, err := h.shark.ConnectClient(ctx, a, c.Param("account"), input)
			sharkRespond(c, result, err)
			return
		}
		result, err := h.shark.Connect(ctx, a, input)
		sharkRespond(c, result, err)
	})
	writes.POST("/recheck", h.limitSharkChecks, func(c *gin.Context) {
		var body struct {
			Revision string `json:"revision"`
		}
		if !decode(c, &body) {
			return
		}
		ctx, a := c.Request.Context(), scope(c)
		if clientAccount {
			result, err := h.shark.RecheckClient(ctx, a, c.Param("account"), body.Revision)
			sharkRespond(c, result, err)
			return
		}
		result, err := h.shark.Recheck(ctx, a, body.Revision)
		sharkRespond(c, result, err)
	})
	writes.DELETE("", func(c *gin.Context) {
		var body struct {
			Revision string `json:"revision"`
		}
		if !decode(c, &body) {
			return
		}
		ctx, a := c.Request.Context(), scope(c)
		var err error
		if clientAccount {
			err = h.shark.DisconnectClient(ctx, a, c.Param("account"), body.Revision)
		} else {
			err = h.shark.Disconnect(ctx, a, body.Revision)
		}
		sharkRespond(c, struct{}{}, err)
	})
}

func (h *Server) sharkEnabled() bool {
	if h.mode != "paper" || h.shark == nil {
		return false
	}
	u, err := url.Parse(h.origin)
	if err != nil || u.User != nil || u.Hostname() == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return u.Scheme == "https" || u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost" || u.Hostname() == "::1")
}

func (h *Server) limitSharkChecks(c *gin.Context) {
	if !h.sharkBudget.Allow() {
		fail(c, http.StatusTooManyRequests, "SHARK_CHECK_LIMIT", "Shark checks are busy. Try again shortly.")
		c.Abort()
		return
	}
	c.Next()
}

func sharkRespond(c *gin.Context, result any, err error) {
	switch {
	case errors.Is(err, trade.ErrSharkChanged):
		fail(c, http.StatusConflict, "SHARK_CONNECTION_CHANGED", "The Shark connection changed. Refresh and try again.")
	case errors.Is(err, trade.ErrSharkRejected):
		fail(c, http.StatusUnprocessableEntity, "SHARK_WALLET_REJECTED", "Shark rejected the wallet check. Review the API key, secret, and futures margin asset.")
	case errors.Is(err, trade.ErrSharkUnavailable):
		fail(c, http.StatusBadGateway, "SHARK_WALLET_UNAVAILABLE", "Shark did not return a verifiable futures wallet. Try again shortly.")
	case errors.Is(err, trade.ErrSharkSealed):
		fail(c, http.StatusServiceUnavailable, "SHARK_RECONNECT_REQUIRED", "Replace the saved credentials to reconnect this Shark account.")
	default:
		respond(c, result, err)
	}
}
