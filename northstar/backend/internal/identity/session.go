// Package identity delegates JWT signature verification to the configured
// Supabase Auth server and validates the authenticated claims locally.
package identity

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"northstar/internal/trade"
)

var ErrUnauthorized = errors.New("invalid or expired session")

type Principal struct {
	User, AAL string
	Expires   time.Time
}

type Verifier struct {
	mode, issuer, key string
	client            *http.Client
}

func New(mode, base, key string) (*Verifier, error) {
	v := &Verifier{mode: mode, key: key, client: &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if mode == "demo" {
		return v, nil
	}
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" && u.Path != "/" ||
		u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost")) || key == "" {
		return nil, errors.New("paper mode requires a valid Supabase URL and publishable key")
	}
	v.issuer = strings.TrimSuffix(base, "/") + "/auth/v1"
	return v, nil
}

func (v *Verifier) Verify(ctx context.Context, token, peer string) (Principal, error) {
	if len(token) > 8192 || token == "" {
		return Principal{}, ErrUnauthorized
	}
	if v.mode == "demo" {
		host, _, _ := net.SplitHostPort(peer)
		if !net.ParseIP(host).IsLoopback() {
			return Principal{}, ErrUnauthorized
		}
		uid := map[string]string{"demo-master": trade.DemoMaster, "demo-client": trade.DemoClient}[token]
		if uid == "" {
			return Principal{}, ErrUnauthorized
		}
		return Principal{uid, "aal2", time.Now().Add(10 * time.Minute)}, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.issuer+"/user", nil)
	if err != nil {
		return Principal{}, ErrUnauthorized
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("apikey", v.key)
	resp, err := v.client.Do(req)
	if err != nil {
		return Principal{}, ErrUnauthorized
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Principal{}, ErrUnauthorized
	}
	var user struct {
		ID string `json:"id"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 128<<10)).Decode(&user) != nil {
		return Principal{}, ErrUnauthorized
	}
	claims := struct {
		jwt.RegisteredClaims
		AAL  string `json:"aal"`
		Role string `json:"role"`
	}{}
	// The JWT was sent intact to Supabase Auth above. Bind the resulting user
	// to the same token's subject before consuming its other claims.
	if _, _, err = jwt.NewParser().ParseUnverified(token, &claims); err != nil {
		return Principal{}, ErrUnauthorized
	}
	vld := jwt.NewValidator(jwt.WithIssuer(v.issuer), jwt.WithAudience("authenticated"), jwt.WithExpirationRequired())
	if _, err = uuid.Parse(user.ID); err != nil || user.ID != claims.Subject || claims.Role != "authenticated" || vld.Validate(&claims) != nil {
		return Principal{}, ErrUnauthorized
	}
	return Principal{user.ID, claims.AAL, claims.ExpiresAt.Time}, nil
}
