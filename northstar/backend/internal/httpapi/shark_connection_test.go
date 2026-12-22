package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"northstar/internal/identity"
	"northstar/internal/shark"
	"northstar/internal/trade"
)

func TestSharkDashboardConnection(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires migrated PostgreSQL via TEST_DATABASE_URL")
	}
	ctx := t.Context()
	db, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(context.Background())
	org, other, user, client, anotherClient := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	if _, err = db.Exec(ctx, `insert into desk.organizations(id,name,mode) values($1,'Shark connection test','paper'),($2,'Second organization','paper')`, org, other); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `insert into desk.memberships(org_id,user_id,role) values($1,$2,'master'),($1,$3,'client'),($1,$4,'client')`, org, user, client, anotherClient); err != nil {
		t.Fatal(err)
	}

	tokens := map[string]string{}
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := tokens[r.Header.Get("Authorization")]
		if id == "" || r.URL.Path != "/auth/v1/user" {
			w.WriteHeader(401)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"id": id})
	}))
	defer remote.Close()
	sign := func(id, aal string) string {
		t.Helper()
		token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
			"sub": id, "exp": time.Now().Add(time.Hour).Unix(), "iss": remote.URL + "/auth/v1",
			"aud": "authenticated", "role": "authenticated", "aal": aal,
		}).SignedString([]byte("isolated browser identity fixture"))
		if err != nil {
			t.Fatal(err)
		}
		tokens["Bearer "+token] = id
		return token
	}
	low, high, clientToken := sign(user, "aal1"), sign(user, "aal2"), sign(client, "aal2")
	clientLow, otherClientToken := sign(client, "aal1"), sign(anotherClient, "aal2")
	verifier, err := identity.New("paper", remote.URL, "fixture")
	if err != nil {
		t.Fatal(err)
	}
	store, err := trade.Open(ctx, dsn, "paper")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	calls := 0
	reject := false
	const key = "shark-key-only-for-fixture"
	const secret = "shark-secret-only-for-fixture"
	check := func(_ context.Context, k, s, asset string) (shark.Wallet, error) {
		calls++
		if k != key || s != secret || asset != "USDT" {
			t.Fatalf("wallet verifier did not receive expected fixture fields")
		}
		if reject {
			return shark.Wallet{}, shark.ErrWalletRejected
		}
		balance := decimal.RequireFromString("1941.50")
		margin := decimal.RequireFromString("1468.52")
		return shark.Wallet{WalletBalance: &balance, MarginBalance: &margin, MarginAsset: asset}, nil
	}
	c, err := trade.NewSharkConnections(store, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)), check)
	if err != nil {
		t.Fatal(err)
	}
	handler := New(store, verifier, "paper", "https://northstar.example.test", slog.New(slog.NewTextHandler(io.Discard, nil)), c, nil, false)

	send := func(method, path, token, org string, body map[string]string, want int) []byte {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(method, path, bytes.NewReader(raw))
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("Content-Type", "application/json")
		if org != "" {
			request.Header.Set("X-Organization", org)
		}
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, request)
		if out.Code != want {
			t.Fatalf("%s %s: HTTP %d, wanted %d: %s", method, path, out.Code, want, out.Body.String())
		}
		if bytes.Contains(out.Body.Bytes(), []byte(key)) || bytes.Contains(out.Body.Bytes(), []byte(secret)) {
			t.Fatal("response exposed credentials")
		}
		return out.Body.Bytes()
	}
	path := "/api/v1" + sharkConnectionRoute
	input := map[string]string{"api_key": key, "api_secret": secret, "margin_asset": "USDT", "revision": ""}
	send("PUT", path, low, "", input, 403)
	send("PUT", path, clientToken, "", input, 403)
	send("GET", path, high, other, nil, 403)
	if calls != 0 {
		t.Fatal("unauthorized request contacted Shark")
	}
	reject = true
	send("PUT", path, high, "", input, 422)
	if info, err := c.Status(ctx, trade.Scope{Org: org, User: user, Role: "master", Mode: "paper"}); err != nil || info != nil {
		t.Fatal("failed check persisted credentials", err)
	}
	reject = false
	connection := send("PUT", path, high, "", input, 200)
	var result struct {
		Data trade.SharkConnection `json:"data"`
	}
	if json.Unmarshal(connection, &result) != nil || result.Data.CheckStatus != "verified" || result.Data.Revision == "" {
		t.Fatal("verified metadata not returned")
	}
	revision := result.Data.Revision
	var ciphertext []byte
	if err = db.QueryRow(ctx, `select sealed_credentials from desk.shark_connections where org_id=$1`, org).Scan(&ciphertext); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ciphertext, []byte(key)) || bytes.Contains(ciphertext, []byte(secret)) {
		t.Fatal("credentials stored in plaintext")
	}
	send("PUT", path, high, "", input, 409)
	reject = true
	checkBody := map[string]string{"revision": revision}
	recheck := send("POST", path+"/recheck", high, "", checkBody, 200)
	if json.Unmarshal(recheck, &result) != nil || result.Data.CheckStatus != "rejected" || result.Data.VerifiedAt.IsZero() {
		t.Fatal("recheck did not record rejection and retain last verification")
	}
	reject = false
	send("POST", path+"/recheck", high, "", checkBody, 200)
	send("DELETE", path, low, "", checkBody, 403)
	send("DELETE", path, high, "", checkBody, 200)
	send("POST", path+"/recheck", high, "", checkBody, 409)
	status := send("GET", path, high, "", nil, 200)
	if !bytes.Contains(status, []byte(`"connection":null`)) {
		t.Fatal("connection remains after disconnect")
	}
	if err = db.QueryRow(ctx, `select sealed_credentials from desk.shark_connections where org_id=$1`, org).Scan(&ciphertext); err != pgx.ErrNoRows {
		t.Fatal("ciphertext remains after disconnect", err)
	}
	// Use a fresh limiter for the independent client-wallet flow.
	handler = New(store, verifier, "paper", "https://northstar.example.test", slog.New(slog.NewTextHandler(io.Discard, nil)), c, nil, false)
	masterScope := trade.Scope{Org: org, User: user, Role: "master", Mode: "paper"}
	account, err := store.AddAccount(ctx, masterScope, trade.AccountInput{Name: "Client wallet", Venue: "Atlas Paper", Owner: client})
	if err != nil {
		t.Fatal(err)
	}
	clientPath := "/api/v1/accounts/" + account + "/shark"
	callsBefore := calls
	send("PUT", clientPath, clientLow, "", input, 403)
	send("PUT", clientPath, high, "", input, 403)
	send("PUT", clientPath, otherClientToken, "", input, 404)
	send("GET", clientPath, otherClientToken, "", nil, 404)
	if calls != callsBefore {
		t.Fatal("unauthorized client-wallet request contacted Shark")
	}
	clientConnection := send("PUT", clientPath, clientToken, "", input, 200)
	var clientResult struct {
		Data trade.SharkClientConnection `json:"data"`
	}
	if err := json.Unmarshal(clientConnection, &clientResult); err != nil || clientResult.Data.WalletBalance == nil ||
		*clientResult.Data.WalletBalance != "1941.5" || clientResult.Data.MarginBalance == nil || *clientResult.Data.MarginBalance != "1468.52" {
		t.Fatal("wallet balances were not returned", err)
	}
	clientRevision := clientResult.Data.Revision
	clientCheckBody := map[string]string{"revision": clientRevision}
	masterStatus := send("GET", clientPath, high, "", nil, 200)
	if !bytes.Contains(masterStatus, []byte(`"check_status":"verified"`)) {
		t.Fatal("master cannot see client wallet status")
	}
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, "set local role desk_app"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `select set_config('desk.org',$1,true),set_config('desk.user',$2,true),
		set_config('desk.role','master',true),set_config('desk.mode','paper',true)`, org, user); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `select sealed_credentials from desk.shark_client_credentials where org_id=$1 and account_id=$2`, org, account).
		Scan(&ciphertext); err != pgx.ErrNoRows {
		t.Fatal("master could access client ciphertext", err)
	}
	_ = tx.Rollback(ctx)
	send("POST", clientPath+"/recheck", high, "", clientCheckBody, 403)
	reject = true
	failed := send("POST", clientPath+"/recheck", clientToken, "", clientCheckBody, 200)
	if !bytes.Contains(failed, []byte(`"check_status":"rejected"`)) || !bytes.Contains(failed, []byte(`"wallet_balance":null`)) {
		t.Fatal("rejected wallet check exposed a stale balance")
	}
	reject = false
	send("POST", clientPath+"/recheck", clientToken, "", clientCheckBody, 200)
	input["revision"] = clientRevision
	rotated := send("PUT", clientPath, clientToken, "", input, 200)
	if err := json.Unmarshal(rotated, &clientResult); err != nil || clientResult.Data.Revision == clientRevision {
		t.Fatal("rotation did not replace client revision", err)
	}
	send("DELETE", clientPath, clientToken, "", clientCheckBody, 409)
	send("DELETE", clientPath, clientToken, "", map[string]string{"revision": clientResult.Data.Revision}, 200)
	if err = db.QueryRow(ctx, `select sealed_credentials from desk.shark_client_credentials where org_id=$1 and account_id=$2`, org, account).
		Scan(&ciphertext); err != pgx.ErrNoRows {
		t.Fatal("client ciphertext remains after disconnect", err)
	}
	send("POST", "/api/v1/exchanges/shark/live/orders", high, "", nil, 409)
	config := send("GET", "/api/v1/config", high, "", nil, 200)
	if !bytes.Contains(config, []byte(`"live_enabled":false`)) {
		t.Fatal("Shark connection enabled live routing")
	}
}
