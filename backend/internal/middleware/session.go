package middleware

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/trading-platform/backend/internal/config"
	"github.com/trading-platform/backend/internal/database"
)

func LocalDemo(cfg *config.Config) bool {
	return cfg.GetTradingMode() == config.ModeDemo && (cfg.AppEnv == "development" || cfg.AppEnv == "test" || cfg.AppEnv == "")
}

var denied = errors.New("verified membership and MFA required")

// Authenticate the exact bearer at the configured Auth server before reading
// its assurance claim. Authorization always comes from active database rows.
func Session(ctx context.Context, cfg *config.Config, db *database.DB, token, org string) (*AuthClaims, error) {
	if LocalDemo(cfg) {
		return VerifyToken(cfg, token)
	}
	if db == nil || cfg.AuthKey == "" {
		return nil, denied
	}
	base := strings.TrimRight(cfg.AuthURL, "/")
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost"))) {
		return nil, denied
	}
	var claims struct {
		jwt.RegisteredClaims
		AAL  string `json:"aal"`
		Role string `json:"role"`
	}
	if _, _, err = jwt.NewParser().ParseUnverified(token, &claims); err != nil || claims.AAL != "aal2" || claims.Role != "authenticated" || claims.Issuer != base+"/auth/v1" || claims.ExpiresAt == nil || !claims.ExpiresAt.After(time.Now()) {
		return nil, denied
	}
	if _, err = uuid.Parse(claims.Subject); err != nil {
		return nil, denied
	}
	req, err := http.NewRequestWithContext(ctx, "GET", base+"/auth/v1/user", nil)
	if err != nil {
		return nil, denied
	}
	req.Header.Set("apikey", cfg.AuthKey)
	req.Header.Set("Authorization", "Bearer "+token)
	client := http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, denied
	}
	defer resp.Body.Close()
	var identity struct{ ID, Email string }
	if resp.StatusCode != 200 || json.NewDecoder(resp.Body).Decode(&identity) != nil || identity.ID != claims.Subject {
		return nil, denied
	}
	a := &AuthClaims{UserID: identity.ID, Email: identity.Email, RegisteredClaims: claims.RegisteredClaims}
	err = db.Pool.QueryRow(ctx, `select organization_id::text,role_name,coalesce(client_id::text,'') from apex_membership($1,$2,$3)`, identity.ID, org, string(cfg.GetTradingMode())).Scan(&a.OrgID, &a.Role, &a.ClientID)
	if err != nil || a.Role == "client" && a.ClientID == "" {
		return nil, denied
	}
	return a, nil
}
