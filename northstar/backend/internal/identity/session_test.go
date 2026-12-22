package identity

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func TestVerifiedSubjectAndClaims(t *testing.T) {
	secret := []byte("isolated test fixture signature material")
	id := uuid.NewString()
	auth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/auth/v1/user" || r.Header.Get("apikey") != "fixture" {
			w.WriteHeader(404)
			return
		}
		raw := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		token, err := jwt.Parse(raw, func(*jwt.Token) (any, error) { return secret, nil }, jwt.WithValidMethods([]string{"HS256"}))
		if err != nil || !token.Valid {
			w.WriteHeader(401)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"id": id})
	}))
	defer auth.Close()
	v, err := New("paper", auth.URL, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name, audience, subject, role string
		expiry                        time.Time
		secret                        []byte
		accepted                      bool
	}{
		{"valid", "authenticated", id, "authenticated", time.Now().Add(time.Hour), secret, true},
		{"expired", "authenticated", id, "authenticated", time.Now().Add(-time.Hour), secret, false},
		{"bad_signature", "authenticated", id, "authenticated", time.Now().Add(time.Hour), []byte("other test signer"), false},
		{"wrong_subject", "authenticated", uuid.NewString(), "authenticated", time.Now().Add(time.Hour), secret, false},
		{"wrong_audience", "anon", id, "authenticated", time.Now().Add(time.Hour), secret, false},
		{"service_role", "authenticated", id, "service_role", time.Now().Add(time.Hour), secret, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
				"iss": auth.URL + "/auth/v1", "sub": test.subject, "aud": test.audience, "exp": test.expiry.Unix(), "role": test.role, "aal": "aal2",
			}).SignedString(test.secret)
			if err != nil {
				t.Fatal(err)
			}
			p, err := v.Verify(t.Context(), token, "")
			if test.accepted && (err != nil || p.User != id || p.AAL != "aal2") {
				t.Fatalf("valid fixture rejected: %v", err)
			}
			if !test.accepted && err == nil {
				t.Fatal("invalid fixture accepted")
			}
		})
	}
}

func TestDemoLoopback(t *testing.T) {
	v, err := New("demo", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = v.Verify(t.Context(), "demo-master", "192.0.2.2:9000"); err == nil {
		t.Fatal("demo session accepted remotely")
	}
	if _, err = v.Verify(t.Context(), "demo-master", "127.0.0.1:9000"); err != nil {
		t.Fatal(err)
	}
}
