package api

import (
	"github.com/gin-gonic/gin"
	"github.com/trading-platform/backend/internal/middleware"
	"github.com/trading-platform/backend/internal/response"
	"github.com/trading-platform/backend/internal/trading"
	"time"
)

func latencyHandler(service *trading.Service) gin.HandlerFunc {
	return func(c *gin.Context) {
		f := trading.LatencyFilter{Account: c.Query("account"), Exchange: c.Query("exchange"), Symbol: c.Query("symbol"), Master: c.Query("master"), Side: c.Query("side"), Status: c.Query("status"), OrderType: c.Query("order_type"), Action: c.Query("action"), Metric: c.DefaultQuery("metric", "worker_latency_ms")}
		for key, target := range map[string]*time.Time{"from": &f.From, "to": &f.To} {
			if v := c.Query(key); v != "" {
				d, err := time.Parse(time.RFC3339, v)
				if err != nil {
					response.Error(c, 400, "INVALID_TIME", "Use RFC3339 timestamps")
					return
				}
				*target = d
			}
		}
		if (!f.To.IsZero() && !f.To.After(f.From)) || (f.Action != "" && f.Action != "exit" && f.Action != "entry") || (f.Metric != "worker_latency_ms" && f.Metric != "api_submission_ms") {
			response.Error(c, 400, "INVALID_FILTER", "Check the interval, action and duration metric")
			return
		}
		rows := service.ListExecutions(c.GetString(middleware.ContextOrgIDKey), c.GetString(middleware.ContextRoleKey), c.GetString(middleware.ContextClientIDKey))
		response.OK(c, "Session percentiles", trading.ComputeLatencyPercentiles(rows, f))
	}
}
