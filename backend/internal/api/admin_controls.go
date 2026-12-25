package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/trading-platform/backend/internal/config"
	"github.com/trading-platform/backend/internal/database"
	"github.com/trading-platform/backend/internal/exchanges"
	"github.com/trading-platform/backend/internal/middleware"
	"github.com/trading-platform/backend/internal/response"
	"github.com/trading-platform/backend/internal/websocket"
)

const liveConfirmPhrase = "ENABLE LIVE TRADING"

var sha256HexRe = regexp.MustCompile(`^[a-f0-9]{64}$`)

type deltaApprovalEntry struct {
	Fingerprint string    `json:"fingerprint"`
	ExpiresUnix int64     `json:"expires_unix"`
	ExpiresAt   time.Time `json:"expires_at"`
	Active      bool      `json:"active"`
}

// RegisterModeAdapters populates the registry according to the active runtime mode.
// Safe to call concurrently with execution workers because Registry holds its own RWMutex.
func RegisterModeAdapters(registry *exchanges.Registry, cfg *config.Config) {
	mode := cfg.GetTradingMode()
	if mode == config.ModeLive && cfg.IsLiveTradingEnabled() {
		registry.Register(exchanges.NewSharkAdapter(cfg.SharkBaseURL, cfg.SharkTimeout))
		registry.Register(exchanges.NewBinanceAdapter(cfg.BinanceBaseURL, cfg.BinanceTimeout))
		registry.Register(exchanges.NewBybitAdapter(cfg.BybitBaseURL, cfg.BybitTimeout))
		if cfg.IsDeltaIndiaLiveEnabled() && cfg.DeltaIndiaApprovalFile != "" {
			registry.Register(exchanges.NewDeltaLiveAdapter(8*time.Second, cfg.DeltaIndiaApprovalFile))
		} else {
			registry.Register(exchanges.NewDeltaIndiaAdapter(8 * time.Second))
		}
		registry.Register(exchanges.NewOKXAdapter(cfg.OKXBaseURL, cfg.OKXTimeout))
		return
	}
	registry.Register(exchanges.NewMockAdapter("shark", "Shark Exchange ("+string(mode)+")"))
	registry.Register(exchanges.NewMockAdapter("binance", "Binance ("+string(mode)+")"))
	registry.Register(exchanges.NewMockAdapter("bybit", "Bybit ("+string(mode)+")"))
	registry.Register(exchanges.NewMockAdapter(exchanges.DeltaIndia, "Delta Exchange India (simulated)"))
	registry.Register(exchanges.NewMockAdapter("okx", "OKX ("+string(mode)+")"))
}

func readDeltaApprovals(path string) ([]deltaApprovalEntry, error) {
	if path == "" {
		return nil, errors.New("DELTA_INDIA_APPROVAL_FILE is not configured")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []deltaApprovalEntry{}, nil
		}
		return nil, err
	}
	now := time.Now().Unix()
	out := []deltaApprovalEntry{}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 || !sha256HexRe.MatchString(f[0]) {
			continue
		}
		exp, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil {
			continue
		}
		out = append(out, deltaApprovalEntry{
			Fingerprint: f[0],
			ExpiresUnix: exp,
			ExpiresAt:   time.Unix(exp, 0).UTC(),
			Active:      exp > now,
		})
	}
	return out, nil
}

func writeDeltaApprovals(path string, entries []deltaApprovalEntry) error {
	if path == "" {
		return errors.New("DELTA_INDIA_APPROVAL_FILE is not configured")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0750); err != nil {
		return err
	}
	var b strings.Builder
	for _, e := range entries {
		if sha256HexRe.MatchString(e.Fingerprint) && e.ExpiresUnix > 0 {
			fmt.Fprintf(&b, "%s %d\n", e.Fingerprint, e.ExpiresUnix)
		}
	}
	tmp := make([]byte, 6)
	_, _ = rand.Read(tmp)
	tmpPath := path + ".tmp-" + hex.EncodeToString(tmp)
	if err := os.WriteFile(tmpPath, []byte(b.String()), 0640); err != nil {
		return err
	}
	if err := os.Chmod(tmpPath, 0640); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, path)
}

func insertAdminAudit(c *gin.Context, db *database.DB, action, resourceType, resourceID string, details map[string]any) {
	if db == nil {
		return
	}
	raw, _ := json.Marshal(details)
	_, _ = db.Pool.Exec(c.Request.Context(),
		`INSERT INTO public.audit_logs (organization_id, actor_user_id, actor_role, action, resource_type, resource_id, request_id, details)
		 VALUES ($1::uuid, NULLIF($2,'')::uuid, $3, $4, $5, $6, $7, $8::jsonb)`,
		c.GetString(middleware.ContextOrgIDKey),
		c.GetString(middleware.ContextUserIDKey),
		c.GetString(middleware.ContextRoleKey),
		action, resourceType, resourceID,
		response.RequestID(c),
		string(raw),
	)
}

func registerAdminControls(protected *gin.RouterGroup, cfg *config.Config, db *database.DB, registry *exchanges.Registry, hub *websocket.Hub) {
	masterOnly := protected.Group("/admin")
	masterOnly.Use(middleware.RequireRole("master_trader"))

	masterOnly.GET("/trading-mode", func(c *gin.Context) {
		activeKeys := 0
		if entries, err := readDeltaApprovals(cfg.DeltaIndiaApprovalFile); err == nil {
			for _, e := range entries {
				if e.Active {
					activeKeys++
				}
			}
		}
		response.OK(c, "Trading mode status", gin.H{
			"trading_mode":                  cfg.GetTradingMode(),
			"live_trading_enabled":          cfg.IsLiveTradingEnabled(),
			"delta_india_live_enabled":      cfg.IsDeltaIndiaLiveEnabled(),
			"delta_approval_file_ready":     cfg.DeltaIndiaApprovalFile != "",
			"active_delta_approved_keys":    activeKeys,
			"encryption_key_configured":     cfg.CredentialMasterKeyB64 != "",
			"supabase_auth_configured":      cfg.AuthURL != "" && cfg.AuthKey != "",
			"database_connected":            db != nil,
		})
	})

	masterOnly.POST("/trading-mode", func(c *gin.Context) {
		var req struct {
			Mode          string `json:"mode" binding:"required"`
			ConfirmPhrase string `json:"confirm_phrase"`
			Reason        string `json:"reason"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			response.Error(c, http.StatusBadRequest, "VALIDATION_ERROR", "mode is required")
			return
		}
		target := config.TradingMode(strings.ToUpper(strings.TrimSpace(req.Mode)))
		if target != config.ModePaper && target != config.ModeLive {
			response.Error(c, http.StatusBadRequest, "INVALID_MODE", "Mode must be PAPER or LIVE")
			return
		}
		if db == nil {
			response.Error(c, http.StatusServiceUnavailable, "NO_DATABASE", "Database connection required to switch trading mode")
			return
		}

		orgID := c.GetString(middleware.ContextOrgIDKey)
		prevMode := cfg.GetTradingMode()
		liveEnabled := target == config.ModeLive
		deltaLive := false

		if target == config.ModeLive {
			if strings.TrimSpace(req.ConfirmPhrase) != liveConfirmPhrase {
				response.Error(c, http.StatusBadRequest, "CONFIRMATION_REQUIRED", "Type ENABLE LIVE TRADING to confirm switching to live mode")
				return
			}
			if cfg.CredentialMasterKeyB64 == "" || cfg.AuthURL == "" || cfg.AuthKey == "" {
				response.Error(c, http.StatusServiceUnavailable, "LIVE_PREREQS_MISSING", "Encryption key and Supabase Auth must be configured before enabling LIVE mode")
				return
			}
			if cfg.DeltaIndiaApprovalFile != "" {
				if _, err := os.Stat(cfg.DeltaIndiaApprovalFile); os.IsNotExist(err) {
					if err := writeDeltaApprovals(cfg.DeltaIndiaApprovalFile, []deltaApprovalEntry{}); err != nil {
						response.Error(c, http.StatusInternalServerError, "APPROVAL_FILE_ERROR", "Could not initialize Delta approval file")
						return
					}
				}
				deltaLive = true
			}
		}

		tx, err := db.Pool.Begin(c.Request.Context())
		if err != nil {
			response.Error(c, http.StatusInternalServerError, "DB_ERROR", "Unable to start transaction")
			return
		}
		defer func() { _ = tx.Rollback(c.Request.Context()) }()

		tag, err := tx.Exec(c.Request.Context(),
			`UPDATE public.organizations SET trading_mode = $1, live_trading_enabled = $2, updated_at = now() WHERE id = $3::uuid`,
			string(target), liveEnabled, orgID,
		)
		if err != nil || tag.RowsAffected() != 1 {
			response.Error(c, http.StatusInternalServerError, "MODE_UPDATE_FAILED", "Could not persist trading mode change")
			return
		}
		details, _ := json.Marshal(map[string]any{
			"previous_mode":            prevMode,
			"new_mode":                 target,
			"delta_india_live_enabled": deltaLive,
			"reason":                   strings.TrimSpace(req.Reason),
		})
		if _, err := tx.Exec(c.Request.Context(),
			`INSERT INTO public.audit_logs (organization_id, actor_user_id, actor_role, action, resource_type, resource_id, request_id, details)
			 VALUES ($1::uuid, NULLIF($2,'')::uuid, $3, $4, 'organization', $1, $5, $6::jsonb)`,
			orgID, c.GetString(middleware.ContextUserIDKey), c.GetString(middleware.ContextRoleKey),
			"TRADING_MODE_CHANGED", response.RequestID(c), string(details),
		); err != nil {
			response.Error(c, http.StatusInternalServerError, "AUDIT_FAILED", "Could not write audit log for mode change")
			return
		}
		if err := tx.Commit(c.Request.Context()); err != nil {
			response.Error(c, http.StatusInternalServerError, "DB_COMMIT_FAILED", "Could not commit trading mode change")
			return
		}

		cfg.SetTradingMode(target, liveEnabled, deltaLive)
		RegisterModeAdapters(registry, cfg)
		if hub != nil {
			hub.Broadcast(orgID, "", "TRADING_MODE_CHANGED", gin.H{
				"trading_mode":             target,
				"live_trading_enabled":     liveEnabled,
				"delta_india_live_enabled": deltaLive,
			})
		}

		response.OK(c, "Trading mode updated to "+string(target), gin.H{
			"trading_mode":             target,
			"live_trading_enabled":     liveEnabled,
			"delta_india_live_enabled": deltaLive,
		})
	})

	masterOnly.GET("/delta-approvals", func(c *gin.Context) {
		entries, err := readDeltaApprovals(cfg.DeltaIndiaApprovalFile)
		if err != nil {
			response.Error(c, http.StatusServiceUnavailable, "APPROVAL_FILE_UNAVAILABLE", "Delta approval file is not configured or readable")
			return
		}
		response.OK(c, "Delta live key approvals", entries)
	})

	masterOnly.POST("/delta-approvals", func(c *gin.Context) {
		var req struct {
			APIKey   string `json:"api_key" binding:"required"`
			TTLHours int    `json:"ttl_hours"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			response.Error(c, http.StatusBadRequest, "VALIDATION_ERROR", "api_key is required")
			return
		}
		key := strings.TrimSpace(req.APIKey)
		if key == "" {
			response.Error(c, http.StatusBadRequest, "VALIDATION_ERROR", "api_key cannot be empty")
			return
		}
		ttl := req.TTLHours
		if ttl <= 0 {
			ttl = 24
		}
		if ttl > 720 {
			ttl = 720
		}
		fp := exchanges.DeltaFingerprint(key)
		exp := time.Now().UTC().Add(time.Duration(ttl) * time.Hour).Unix()

		entries, err := readDeltaApprovals(cfg.DeltaIndiaApprovalFile)
		if err != nil {
			response.Error(c, http.StatusServiceUnavailable, "APPROVAL_FILE_UNAVAILABLE", "Delta approval file is not configured")
			return
		}
		now := time.Now().Unix()
		next := make([]deltaApprovalEntry, 0, len(entries)+1)
		for _, e := range entries {
			if e.Fingerprint != fp && e.ExpiresUnix > now {
				next = append(next, e)
			}
		}
		next = append(next, deltaApprovalEntry{
			Fingerprint: fp,
			ExpiresUnix: exp,
			ExpiresAt:   time.Unix(exp, 0).UTC(),
			Active:      true,
		})
		if err := writeDeltaApprovals(cfg.DeltaIndiaApprovalFile, next); err != nil {
			response.Error(c, http.StatusInternalServerError, "APPROVAL_SAVE_FAILED", "Could not update Delta approval file")
			return
		}
		insertAdminAudit(c, db, "DELTA_KEY_APPROVED", "delta_approval", fp[:12], map[string]any{
			"fingerprint_prefix": fp[:12],
			"ttl_hours":          ttl,
			"expires_at":         time.Unix(exp, 0).UTC().Format(time.RFC3339),
		})
		response.OK(c, "Delta API key fingerprint approved", gin.H{
			"fingerprint":  fp,
			"expires_unix": exp,
			"expires_at":   time.Unix(exp, 0).UTC(),
			"active":       true,
		})
	})

	masterOnly.DELETE("/delta-approvals/:fingerprint", func(c *gin.Context) {
		fp := strings.ToLower(strings.TrimSpace(c.Param("fingerprint")))
		if !sha256HexRe.MatchString(fp) {
			response.Error(c, http.StatusBadRequest, "INVALID_FINGERPRINT", "Valid SHA-256 fingerprint required")
			return
		}
		entries, err := readDeltaApprovals(cfg.DeltaIndiaApprovalFile)
		if err != nil {
			response.Error(c, http.StatusServiceUnavailable, "APPROVAL_FILE_UNAVAILABLE", "Delta approval file is not configured")
			return
		}
		next := make([]deltaApprovalEntry, 0, len(entries))
		removed := false
		for _, e := range entries {
			if e.Fingerprint == fp {
				removed = true
				continue
			}
			next = append(next, e)
		}
		if err := writeDeltaApprovals(cfg.DeltaIndiaApprovalFile, next); err != nil {
			response.Error(c, http.StatusInternalServerError, "APPROVAL_SAVE_FAILED", "Could not update Delta approval file")
			return
		}
		insertAdminAudit(c, db, "DELTA_KEY_REVOKED", "delta_approval", fp[:12], map[string]any{
			"fingerprint_prefix": fp[:12],
			"removed":            removed,
		})
		response.OK(c, "Delta API key approval revoked", gin.H{"removed": removed})
	})

	masterOnly.GET("/members", func(c *gin.Context) {
		if db == nil {
			response.Error(c, http.StatusServiceUnavailable, "NO_DATABASE", "Database unavailable")
			return
		}
		orgID := c.GetString(middleware.ContextOrgIDKey)
		rows, err := db.Pool.Query(c.Request.Context(),
			`SELECT p.id::text, p.email, p.full_name, r.name, m.is_active AND p.is_active AS active, m.created_at
			 FROM public.organization_members m
			 JOIN public.profiles p ON p.id = m.user_id
			 JOIN public.roles r ON r.id = m.role_id
			 WHERE m.organization_id = $1::uuid
			 ORDER BY CASE r.name WHEN 'master_trader' THEN 1 WHEN 'platform_admin' THEN 2 ELSE 3 END, p.email`,
			orgID,
		)
		if err != nil {
			response.Error(c, http.StatusInternalServerError, "MEMBERS_FETCH_FAILED", "Could not load organization members")
			return
		}
		defer rows.Close()
		type memberRow struct {
			UserID    string    `json:"user_id"`
			Email     string    `json:"email"`
			FullName  string    `json:"full_name"`
			Role      string    `json:"role"`
			Active    bool      `json:"active"`
			CreatedAt time.Time `json:"created_at"`
		}
		members := []memberRow{}
		for rows.Next() {
			var m memberRow
			if err := rows.Scan(&m.UserID, &m.Email, &m.FullName, &m.Role, &m.Active, &m.CreatedAt); err != nil {
				continue
			}
			members = append(members, m)
		}
		response.OK(c, "Organization members retrieved", members)
	})

	masterOnly.POST("/members", func(c *gin.Context) {
		if db == nil {
			response.Error(c, http.StatusServiceUnavailable, "NO_DATABASE", "Database unavailable")
			return
		}
		var req struct {
			Email    string `json:"email" binding:"required,email"`
			FullName string `json:"full_name" binding:"required"`
			Role     string `json:"role" binding:"required"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			response.Error(c, http.StatusBadRequest, "VALIDATION_ERROR", "Valid email, full name, and role are required")
			return
		}
		roleName := strings.TrimSpace(req.Role)
		if roleName != "platform_admin" && roleName != "client" {
			response.Error(c, http.StatusBadRequest, "INVALID_ROLE", "Role must be platform_admin or client")
			return
		}
		email := strings.ToLower(strings.TrimSpace(req.Email))
		fullName := strings.TrimSpace(req.FullName)
		orgID := c.GetString(middleware.ContextOrgIDKey)

		var uid string
		var actualEmail string
		err := db.Pool.QueryRow(c.Request.Context(),
			`SELECT id::text, email FROM auth.users WHERE lower(email) = $1 AND deleted_at IS NULL LIMIT 1`,
			email,
		).Scan(&uid, &actualEmail)
		if err != nil {
			response.Error(c, http.StatusNotFound, "AUTH_USER_NOT_FOUND", "Create this user in Supabase Auth first, then link them here")
			return
		}
		var roleID string
		if err := db.Pool.QueryRow(c.Request.Context(), `SELECT id::text FROM public.roles WHERE name = $1`, roleName).Scan(&roleID); err != nil {
			response.Error(c, http.StatusInternalServerError, "ROLE_LOOKUP_FAILED", "Role not found")
			return
		}
		tx, err := db.Pool.Begin(c.Request.Context())
		if err != nil {
			response.Error(c, http.StatusInternalServerError, "DB_ERROR", "Unable to start transaction")
			return
		}
		defer func() { _ = tx.Rollback(c.Request.Context()) }()
		if _, err := tx.Exec(c.Request.Context(),
			`INSERT INTO public.profiles (id, email, full_name) VALUES ($1::uuid, $2, $3)
			 ON CONFLICT (id) DO NOTHING`,
			uid, actualEmail, fullName,
		); err != nil {
			response.Error(c, http.StatusInternalServerError, "PROFILE_CREATE_FAILED", "Could not create profile")
			return
		}
		if _, err := tx.Exec(c.Request.Context(),
			`INSERT INTO public.organization_members (organization_id, user_id, role_id, is_active)
			 VALUES ($1::uuid, $2::uuid, $3::uuid, true)
			 ON CONFLICT (organization_id, user_id) DO NOTHING`,
			orgID, uid, roleID,
		); err != nil {
			response.Error(c, http.StatusInternalServerError, "MEMBER_CREATE_FAILED", "Could not link member")
			return
		}
		if err := tx.Commit(c.Request.Context()); err != nil {
			response.Error(c, http.StatusInternalServerError, "DB_COMMIT_FAILED", "Could not save member")
			return
		}
		insertAdminAudit(c, db, "MEMBER_LINKED", "organization_member", uid, map[string]any{
			"email": actualEmail,
			"role":  roleName,
		})
		response.Created(c, "Team member linked", gin.H{
			"user_id":   uid,
			"email":     actualEmail,
			"full_name": fullName,
			"role":      roleName,
			"active":    true,
		})
	})

	masterOnly.PATCH("/members/:user_id", func(c *gin.Context) {
		if db == nil {
			response.Error(c, http.StatusServiceUnavailable, "NO_DATABASE", "Database unavailable")
			return
		}
		targetUID := strings.TrimSpace(c.Param("user_id"))
		if targetUID == c.GetString(middleware.ContextUserIDKey) {
			response.Error(c, http.StatusBadRequest, "SELF_UPDATE_BLOCKED", "You cannot deactivate your own master admin account")
			return
		}
		var req struct {
			Active bool `json:"active"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			response.Error(c, http.StatusBadRequest, "VALIDATION_ERROR", "active boolean is required")
			return
		}
		orgID := c.GetString(middleware.ContextOrgIDKey)
		var targetRole string
		err := db.Pool.QueryRow(c.Request.Context(),
			`SELECT r.name FROM public.organization_members m
			 JOIN public.roles r ON r.id = m.role_id
			 WHERE m.organization_id = $1::uuid AND m.user_id = $2::uuid`,
			orgID, targetUID,
		).Scan(&targetRole)
		if err != nil {
			response.Error(c, http.StatusNotFound, "MEMBER_NOT_FOUND", "Member not found")
			return
		}
		if targetRole == "master_trader" {
			response.Error(c, http.StatusForbidden, "MASTER_PROTECTED", "Master admin membership cannot be deactivated from the UI")
			return
		}
		if _, err := db.Pool.Exec(c.Request.Context(),
			`UPDATE public.organization_members SET is_active = $1, updated_at = now()
			 WHERE organization_id = $2::uuid AND user_id = $3::uuid`,
			req.Active, orgID, targetUID,
		); err != nil {
			response.Error(c, http.StatusInternalServerError, "MEMBER_UPDATE_FAILED", "Could not update member status")
			return
		}
		insertAdminAudit(c, db, "MEMBER_STATUS_CHANGED", "organization_member", targetUID, map[string]any{
			"role":   targetRole,
			"active": req.Active,
		})
		response.OK(c, "Member status updated", gin.H{"user_id": targetUID, "active": req.Active})
	})
}
