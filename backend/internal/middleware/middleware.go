package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/trading-platform/backend/internal/config"
	"github.com/trading-platform/backend/internal/response"
	"golang.org/x/time/rate"
)

const (
	ContextUserIDKey   = "auth_user_id"
	ContextOrgIDKey    = "auth_org_id"
	ContextRoleKey     = "auth_role"
	ContextClientIDKey = "auth_client_id"
	ContextEmailKey    = "auth_email"
	ContextAALKey      = "auth_aal"
)

type AuthClaims struct {
	UserID   string `json:"sub"`
	OrgID    string `json:"org_id"`
	Role     string `json:"role"`
	ClientID string `json:"client_id,omitempty"`
	Email    string `json:"email"`
	AAL      string `json:"aal,omitempty"`
	jwt.RegisteredClaims
}

func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		reqID := strings.TrimSpace(c.GetHeader("X-Request-ID"))
		if reqID == "" {
			reqID = uuid.NewString()
		}
		c.Set(response.ContextRequestIDKey, reqID)
		c.Header("X-Request-ID", reqID)
		c.Next()
	}
}

func SecurityHeaders() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("X-Frame-Options", "DENY")
		c.Header("Referrer-Policy", "strict-origin-when-cross-origin")
		c.Header("X-XSS-Protection", "0")
		c.Header("Cache-Control", "no-store")
		c.Next()
	}
}

func CORS(allowedOrigins []string) gin.HandlerFunc {
	allowed := make(map[string]struct{}, len(allowedOrigins))
	for _, o := range allowedOrigins {
		o = strings.TrimSpace(o)
		if o != "" {
			allowed[o] = struct{}{}
		}
	}
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if _, ok := allowed[origin]; ok {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Vary", "Origin")
			c.Header("Access-Control-Allow-Credentials", "true")
			c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Request-ID, Idempotency-Key")
			c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		}
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

type ipLimiterStore struct {
	mu       sync.Mutex
	limiters map[string]*rate.Limiter
	rps      rate.Limit
	burst    int
}

func RateLimiter(rps float64, burst int) gin.HandlerFunc {
	store := &ipLimiterStore{
		limiters: make(map[string]*rate.Limiter),
		rps:      rate.Limit(rps),
		burst:    burst,
	}
	return func(c *gin.Context) {
		ip := c.ClientIP()
		store.mu.Lock()
		lim, ok := store.limiters[ip]
		if !ok {
			lim = rate.NewLimiter(store.rps, store.burst)
			store.limiters[ip] = lim
		}
		store.mu.Unlock()

		if !lim.Allow() {
			response.Error(c, http.StatusTooManyRequests, "RATE_LIMIT_EXCEEDED", "Too many requests; please retry shortly")
			c.Abort()
			return
		}
		c.Next()
	}
}

func RequestSizeLimit(maxBytes int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBytes)
		c.Next()
	}
}

func Timeout(d time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), d)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}

func StructuredLogger(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		path := c.Request.URL.Path
		c.Next()
		logger.Info("http_request",
			"request_id", response.RequestID(c),
			"method", c.Request.Method,
			"path", path,
			"status", c.Writer.Status(),
			"latency_ms", time.Since(start).Milliseconds(),
			"client_ip", c.ClientIP(),
		)
	}
}

func Recovery(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				logger.Error("panic_recovered",
					"request_id", response.RequestID(c),
					"path", c.Request.URL.Path,
				)
				response.Error(c, http.StatusInternalServerError, "INTERNAL_ERROR", "An unexpected internal error occurred")
				c.Abort()
			}
		}()
		c.Next()
	}
}

func Auth(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := strings.TrimSpace(c.GetHeader("Authorization"))
		if authHeader == "" || !strings.HasPrefix(authHeader, "Bearer ") {
			response.Error(c, http.StatusUnauthorized, "UNAUTHORIZED", "Missing or invalid authorization header")
			c.Abort()
			return
		}
		tokenStr := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
		claims, err := VerifyToken(cfg, tokenStr)
		if err != nil {
			response.Error(c, http.StatusUnauthorized, "INVALID_TOKEN", "Authentication token is invalid or expired")
			c.Abort()
			return
		}

		c.Set(ContextUserIDKey, claims.UserID)
		c.Set(ContextOrgIDKey, claims.OrgID)
		c.Set(ContextRoleKey, claims.Role)
		c.Set(ContextClientIDKey, claims.ClientID)
		c.Set(ContextEmailKey, claims.Email)
		aal := claims.AAL
		if aal == "" {
			aal = "aal1"
		}
		c.Set(ContextAALKey, aal)
		c.Next()
	}
}

func VerifyToken(cfg *config.Config, tokenStr string) (*AuthClaims, error) {
	// When SupabaseURL + SupabasePublishableKey are configured (and not using local dev HS256 secret),
	// verify the live token against Supabase Auth `/auth/v1/user` and extract AAL & app_metadata claims.
	if cfg.SupabaseURL != "" && cfg.SupabasePublishableKey != "" && cfg.SupabaseJWTSecret == "" {
		return verifyWithSupabaseServer(cfg, tokenStr)
	}
	if cfg.SupabaseJWTSecret == "" {
		return nil, errors.New("JWT signing secret not configured")
	}

	parserOpts := []jwt.ParserOption{
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
	}
	if cfg.SupabaseJWTIssuer != "" {
		parserOpts = append(parserOpts, jwt.WithIssuer(cfg.SupabaseJWTIssuer))
	}
	if cfg.SupabaseJWTAudience != "" {
		parserOpts = append(parserOpts, jwt.WithAudience(cfg.SupabaseJWTAudience))
	}

	claims := &AuthClaims{}
	token, err := jwt.ParseWithClaims(tokenStr, claims, func(t *jwt.Token) (any, error) {
		return []byte(cfg.SupabaseJWTSecret), nil
	}, parserOpts...)
	if err != nil || !token.Valid {
		return nil, errors.New("invalid token")
	}
	if claims.UserID == "" || claims.OrgID == "" || claims.Role == "" {
		return nil, errors.New("missing required identity claims")
	}
	if claims.Role != "master_trader" && claims.Role != "client" && claims.Role != "platform_admin" {
		return nil, errors.New("invalid role claim")
	}
	return claims, nil
}

// RequireAAL2 enforces verified multi-factor authentication (AAL2) for sensitive
// credential, authorization, risk, and live-trading operations in PAPER/LIVE/production.
// In local DEMO mode (when AppEnv != "production" and TradingMode == "DEMO"), local demo
// sessions are permitted unless explicitly downgraded.
func RequireAAL2(cfg *config.Config) gin.HandlerFunc {
	return func(c *gin.Context) {
		if cfg != nil && cfg.AppEnv != "production" && cfg.TradingMode == config.ModeDemo {
			c.Next()
			return
		}
		aal := c.GetString(ContextAALKey)
		if aal != "aal2" {
			response.Error(c, http.StatusForbidden, "MFA_REQUIRED", "Verified MFA (AAL2) is required for this sensitive operation")
			c.Abort()
			return
		}
		c.Next()
	}
}

func RequireRole(allowedRoles ...string) gin.HandlerFunc {
	allowed := make(map[string]struct{}, len(allowedRoles))
	for _, r := range allowedRoles {
		allowed[r] = struct{}{}
	}
	return func(c *gin.Context) {
		role := c.GetString(ContextRoleKey)
		if _, ok := allowed[role]; !ok {
			response.Error(c, http.StatusForbidden, "FORBIDDEN", "Insufficient permissions for this operation")
			c.Abort()
			return
		}
		c.Next()
	}
}

func verifyWithSupabaseServer(cfg *config.Config, tokenStr string) (*AuthClaims, error) {
	if len(tokenStr) > 8192 || tokenStr == "" {
		return nil, errors.New("invalid token length")
	}
	issuer := strings.TrimRight(cfg.SupabaseURL, "/") + "/auth/v1"
	req, err := http.NewRequest(http.MethodGet, issuer+"/user", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tokenStr)
	req.Header.Set("apikey", cfg.SupabasePublishableKey)
	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("supabase auth verification failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New("supabase session invalid or expired")
	}
	var supaUser struct {
		ID          string         `json:"id"`
		Email       string         `json:"email"`
		AppMetadata map[string]any `json:"app_metadata"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 128<<10)).Decode(&supaUser); err != nil {
		return nil, errors.New("invalid supabase user payload")
	}

	var rawClaims struct {
		jwt.RegisteredClaims
		AAL      string `json:"aal"`
		OrgID    string `json:"org_id"`
		Role     string `json:"role"`
		AppRole  string `json:"app_role"`
		ClientID string `json:"client_id"`
	}
	if _, _, err := jwt.NewParser().ParseUnverified(tokenStr, &rawClaims); err != nil {
		return nil, errors.New("malformed jwt")
	}
	vld := jwt.NewValidator(
		jwt.WithIssuer(issuer),
		jwt.WithAudience("authenticated"),
		jwt.WithExpirationRequired(),
	)
	if supaUser.ID == "" || supaUser.ID != rawClaims.Subject || vld.Validate(&rawClaims) != nil {
		return nil, errors.New("supabase token subject/expiry validation failed")
	}

	appRole := rawClaims.AppRole
	if appRole == "" {
		if r, ok := supaUser.AppMetadata["role"].(string); ok {
			appRole = r
		}
	}
	if appRole == "" {
		appRole = "client"
	}
	if appRole != "master_trader" && appRole != "client" && appRole != "platform_admin" {
		return nil, errors.New("invalid role claim")
	}
	orgID := rawClaims.OrgID
	if orgID == "" {
		if o, ok := supaUser.AppMetadata["org_id"].(string); ok {
			orgID = o
		}
	}
	if orgID == "" {
		return nil, errors.New("missing organization claim")
	}
	clientID := rawClaims.ClientID
	if clientID == "" {
		if cid, ok := supaUser.AppMetadata["client_id"].(string); ok {
			clientID = cid
		}
	}
	aal := rawClaims.AAL
	if aal == "" {
		aal = "aal1"
	}
	return &AuthClaims{
		UserID:           supaUser.ID,
		OrgID:            orgID,
		Role:             appRole,
		ClientID:         clientID,
		Email:            supaUser.Email,
		AAL:              aal,
		RegisteredClaims: rawClaims.RegisteredClaims,
	}, nil
}
