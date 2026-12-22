package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"golang.org/x/time/rate"
	"northstar/internal/identity"
	"northstar/internal/shark"
	"northstar/internal/trade"
)

type Server struct {
	store        *trade.Store
	auth         *identity.Verifier
	mode, origin string
	log          *slog.Logger
	public       *shark.Public
	shark        *trade.SharkConnections
	sharkBudget  *rate.Limiter
	sharkLive    *trade.SharkLive
	allowLive    bool
	budget       *rate.Limiter
	sockets      chan struct{}
}

func New(s *trade.Store, v *identity.Verifier, mode, origin string, logger *slog.Logger, sharkConnections *trade.SharkConnections, live *trade.SharkLive, allowLive bool) *gin.Engine {
	h := &Server{store: s, auth: v, mode: mode, origin: origin, log: logger, public: shark.NewPublic(),
		shark: sharkConnections, sharkLive: live, allowLive: allowLive, sharkBudget: rate.NewLimiter(rate.Every(time.Second), 8),
		budget: rate.NewLimiter(90, 120), sockets: make(chan struct{}, 32)}
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	_ = r.SetTrustedProxies(nil)
	r.Use(h.guard)
	r.GET("/healthz", func(c *gin.Context) { h.health(c) })
	g := r.Group("/api/v1")
	g.GET("/health", h.health)
	g.GET("/config", func(c *gin.Context) { ok(c, gin.H{"mode": mode, "live_enabled": h.sharkLiveAvailable()}) })
	g.GET("/stream", h.stream)
	g.Use(h.authenticated)
	h.sharkRoutes(g)
	h.sharkLiveRoutes(g)
	g.GET("/auth/me", func(c *gin.Context) {
		ok(c, gin.H{"active": scope(c), "memberships": c.MustGet("memberships"), "aal": c.MustGet("aal")})
	})
	g.GET("/users", func(c *gin.Context) { ok(c, c.MustGet("memberships")) })
	g.GET("/overview", func(c *gin.Context) { x, e := s.Summary(c.Request.Context(), scope(c)); respond(c, x, e) })
	for _, resource := range []string{"accounts", "executions", "orders", "positions", "notifications", "audit", "fills"} {
		g.GET("/"+resource, func(c *gin.Context) { h.read(c, resource) })
	}
	g.GET("/clients", func(c *gin.Context) { h.read(c, "accounts") })
	g.GET("/pnl", func(c *gin.Context) { x, e := s.Summary(c.Request.Context(), scope(c)); respond(c, x, e) })
	g.GET("/reports", func(c *gin.Context) { h.read(c, "fills") })
	g.GET("/reports/range", func(c *gin.Context) {
		from, fromErr := time.Parse(time.RFC3339, c.Query("from"))
		to, toErr := time.Parse(time.RFC3339, c.Query("to"))
		if fromErr != nil || toErr != nil {
			respond(c, nil, trade.ErrInvalid)
			return
		}
		x, e := s.FillReport(c.Request.Context(), scope(c), from, to, c.Query("id"))
		respond(c, x, e)
	})
	g.GET("/executions/batches/:id", func(c *gin.Context) {
		x, e := s.BatchTiming(c.Request.Context(), scope(c), c.Param("id"))
		respond(c, x, e)
	})
	g.GET("/analytics/profile", func(c *gin.Context) {
		x, e := s.LatencyProfile(c.Request.Context(), scope(c))
		respond(c, x, e)
	})
	g.GET("/reports/daily", func(c *gin.Context) { h.read(c, "daily") })
	g.GET("/notifications/deliveries", func(c *gin.Context) { h.read(c, "deliveries") })
	g.GET("/analytics", func(c *gin.Context) { h.read(c, "executions") })
	g.GET("/settings", func(c *gin.Context) {
		data, err := s.Preferences(c.Request.Context(), scope(c))
		respond(c, data, err)
	})
	g.PATCH("/settings", func(c *gin.Context) {
		var patch trade.PreferencesPatch
		if !decode(c, &patch) {
			return
		}
		respond(c, struct{}{}, s.UpdatePreferences(c.Request.Context(), scope(c), patch))
	})
	g.GET("/exchanges", func(c *gin.Context) {
		ok(c, []gin.H{{"name": "Atlas Paper", "available": true, "market": "Spot", "types": []string{"MARKET", "LIMIT"}},
			{"name": "Meridian Paper", "available": true, "market": "Spot", "types": []string{"MARKET", "LIMIT"}},
			{"name": "Shark Exchange", "available": false, "market": "Derivatives", "types": []string{}, "public_ticker": true}})
	})
	g.GET("/exchanges/shark/ticker/:symbol", func(c *gin.Context) {
		if mode == "demo" {
			fail(c, 403, "MODE_RESTRICTED", "Public exchange requests are disabled in demo.")
			return
		}
		x, e := h.public.Ticker(c.Request.Context(), c.Param("symbol"))
		if e != nil {
			fail(c, 502, "VENUE_UNAVAILABLE", "The public market feed could not be read.")
			return
		}
		ok(c, x)
	})
	g.GET("/trading/markets", func(c *gin.Context) { ok(c, trade.Prices()) })
	g.POST("/trading/preview", func(c *gin.Context) {
		var in trade.Command
		if !decode(c, &in) {
			return
		}
		x, e := s.Preview(c.Request.Context(), scope(c), in)
		respond(c, x, e)
	})
	g.POST("/trading/commands", h.stepUp, func(c *gin.Context) {
		var in struct {
			Command trade.Command  `json:"command"`
			Preview []trade.Target `json:"preview"`
		}
		if !decode(c, &in) {
			return
		}
		id, e := s.Submit(c.Request.Context(), scope(c), in.Command, c.GetHeader("Idempotency-Key"), in.Preview)
		respond(c, gin.H{"id": id}, e)
	})
	g.POST("/accounts", h.stepUp, func(c *gin.Context) {
		var in trade.AccountInput
		if !decode(c, &in) {
			return
		}
		id, e := s.AddAccount(c.Request.Context(), scope(c), in)
		respond(c, gin.H{"id": id}, e)
	})
	g.PATCH("/accounts/:id", h.stepUp, func(c *gin.Context) {
		var in trade.AccountPatch
		if !decode(c, &in) {
			return
		}
		respond(c, struct{}{}, s.ChangeAccount(c.Request.Context(), scope(c), c.Param("id"), in))
	})
	g.POST("/risk/stop", h.stepUp, func(c *gin.Context) {
		var in struct {
			Venue   string `json:"venue"`
			Stopped *bool  `json:"stopped"`
		}
		if !decode(c, &in) {
			return
		}
		if in.Stopped == nil {
			respond(c, nil, trade.ErrInvalid)
			return
		}
		respond(c, struct{}{}, s.Stop(c.Request.Context(), scope(c), in.Venue, *in.Stopped))
	})
	return r
}

func (h *Server) guard(c *gin.Context) {
	defer func() {
		if v := recover(); v != nil {
			h.log.Error("request panicked", "request_id", c.GetString("id"))
			if !c.Writer.Written() {
				fail(c, 500, "INTERNAL", "The request could not be completed.")
			}
		}
	}()
	c.Set("id", uuid.NewString())
	c.Header("X-Request-ID", c.GetString("id"))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("X-Frame-Options", "DENY")
	c.Header("Referrer-Policy", "no-referrer")
	c.Header("Cache-Control", "no-store")
	if h.mode == "demo" {
		host := c.Request.Host
		if name, _, err := net.SplitHostPort(host); err == nil {
			host = name
		}
		if host != "127.0.0.1" && host != "localhost" && host != "[::1]" {
			fail(c, 403, "DEMO_LOCAL_ONLY", "Demo requests must use localhost.")
			c.Abort()
			return
		}
	}
	origin := c.Request.Header.Get("Origin")
	if origin != "" && origin != h.origin {
		fail(c, 403, "ORIGIN_DENIED", "Request origin is not allowed.")
		c.Abort()
		return
	}
	if !h.budget.Allow() {
		fail(c, 429, "RATE_LIMIT", "Request limit reached.")
		c.Abort()
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10)
	if c.Request.URL.Path == "/api/v1/stream" {
		c.Next()
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 12*time.Second)
	defer cancel()
	c.Request = c.Request.WithContext(ctx)
	c.Next()
	if c.Writer.Status() >= 500 {
		h.log.Error("request failed", "status", c.Writer.Status(), "route", c.FullPath(), "request_id", c.GetString("id"))
	}
}

func (h *Server) health(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), time.Second)
	defer cancel()
	if h.store.Ping(ctx) != nil {
		fail(c, 503, "DATABASE_UNAVAILABLE", "Database unavailable.")
		return
	}
	ok(c, gin.H{"status": "ready", "mode": h.mode})
}

func (h *Server) resolve(ctx context.Context, token, peer, org string) (identity.Principal, []trade.Scope, trade.Scope, error) {
	p, err := h.auth.Verify(ctx, token, peer)
	if err != nil {
		return p, nil, trade.Scope{}, err
	}
	scopes, err := h.store.Memberships(ctx, p.User)
	if err != nil {
		return p, nil, trade.Scope{}, err
	}
	for _, s := range scopes {
		if org == "" || org == s.Org {
			return p, scopes, s, nil
		}
	}
	return p, scopes, trade.Scope{}, trade.ErrDenied
}

func (h *Server) authenticated(c *gin.Context) {
	token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !ok {
		respond(c, nil, identity.ErrUnauthorized)
		c.Abort()
		return
	}
	p, scopes, s, err := h.resolve(c.Request.Context(), token, c.Request.RemoteAddr, c.GetHeader("X-Organization"))
	if err != nil {
		respond(c, nil, err)
		c.Abort()
		return
	}
	c.Set("scope", s)
	c.Set("memberships", scopes)
	c.Set("aal", p.AAL)
	c.Next()
}

func (h *Server) stepUp(c *gin.Context) {
	if c.GetString("aal") != "aal2" {
		fail(c, 403, "MFA_REQUIRED", "Complete MFA before changing accounts or submitting orders.")
		c.Abort()
		return
	}
	c.Next()
}

func (h *Server) read(c *gin.Context, resource string) {
	offset, err := strconv.Atoi(c.DefaultQuery("offset", "0"))
	if err != nil {
		respond(c, nil, trade.ErrInvalid)
		return
	}
	x, e := h.store.Read(c.Request.Context(), scope(c), resource, c.Query("id"), offset)
	respond(c, x, e)
}

func (h *Server) stream(c *gin.Context) {
	if c.GetHeader("Origin") != h.origin {
		fail(c, 403, "ORIGIN_DENIED", "WebSocket origin is not allowed.")
		return
	}
	select {
	case h.sockets <- struct{}{}:
		defer func() { <-h.sockets }()
	default:
		fail(c, 429, "STREAM_LIMIT", "Stream capacity reached.")
		return
	}
	u := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return r.Header.Get("Origin") == h.origin }}
	conn, err := u.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetReadLimit(10 << 10)
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var msg struct {
		Token string `json:"token"`
		Org   string `json:"org_id"`
	}
	if conn.ReadJSON(&msg) != nil {
		return
	}
	p, _, a, err := h.resolve(c.Request.Context(), msg.Token, c.Request.RemoteAddr, msg.Org)
	if err != nil || a.Role == "admin" {
		_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "Access denied"), time.Now().Add(time.Second))
		return
	}
	ctx, cancel := context.WithCancel(c.Request.Context())
	defer cancel()
	_ = conn.SetReadDeadline(time.Now().Add(25 * time.Second))
	conn.SetPongHandler(func(string) error { return conn.SetReadDeadline(time.Now().Add(25 * time.Second)) })
	go func() {
		defer cancel()
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()
	poll := time.NewTicker(time.Second)
	defer poll.Stop()
	heartbeat := time.NewTicker(10 * time.Second)
	defer heartbeat.Stop()
	refresh := time.NewTicker(30 * time.Second)
	defer refresh.Stop()
	var last string
	for {
		select {
		case <-ctx.Done():
			return
		case <-refresh.C:
			_, _, updated, e := h.resolve(ctx, msg.Token, c.Request.RemoteAddr, a.Org)
			if e != nil || updated.Role != a.Role {
				return
			}
		case <-heartbeat.C:
			if conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(2*time.Second)) != nil {
				return
			}
		case <-poll.C:
			if time.Now().After(p.Expires) {
				return
			}
			dbctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			seq, err := h.store.Sequence(dbctx, a)
			cancel()
			if err != nil {
				return
			}
			if seq == last {
				continue
			}
			_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
			if conn.WriteJSON(gin.H{"type": "changed", "sequence": seq}) != nil {
				return
			}
			last = seq
		}
	}
}

func scope(c *gin.Context) trade.Scope { return c.MustGet("scope").(trade.Scope) }
func decode(c *gin.Context, out any) bool {
	if c.ContentType() != "application/json" {
		fail(c, 415, "BODY_FORMAT", "Send a JSON request body.")
		return false
	}
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		respond(c, nil, trade.ErrInvalid)
		return false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		respond(c, nil, trade.ErrInvalid)
		return false
	}
	return true
}
func ok(c *gin.Context, x any) {
	c.JSON(200, gin.H{"success": true, "data": x, "request_id": c.GetString("id")})
}
func fail(c *gin.Context, status int, code, msg string) {
	c.JSON(status, gin.H{"success": false, "error_code": code, "message": msg, "request_id": c.GetString("id")})
}
func respond(c *gin.Context, x any, err error) {
	switch {
	case err == nil:
		ok(c, x)
	case errors.Is(err, identity.ErrUnauthorized):
		fail(c, 401, "UNAUTHORIZED", "Sign in to continue.")
	case errors.Is(err, trade.ErrDenied):
		fail(c, 403, "FORBIDDEN", "You do not have access to this action.")
	case errors.Is(err, trade.ErrInvalid):
		fail(c, 400, "VALIDATION_ERROR", "Check the request values.")
	case trade.IsMissing(err):
		fail(c, 404, "NOT_FOUND", "The requested record was not found.")
	case errors.Is(err, trade.ErrConflict):
		fail(c, 409, "IDEMPOTENCY_CONFLICT", err.Error())
	case errors.Is(err, trade.ErrPreviewChanged):
		fail(c, 409, "PREVIEW_CHANGED", err.Error())
	case errors.Is(err, trade.ErrStopped):
		fail(c, 409, "EMERGENCY_STOP", err.Error())
	default:
		_ = c.Error(err)
		fail(c, 500, "INTERNAL", "The request could not be completed.")
	}
}
