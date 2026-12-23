package exchanges_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/trading-platform/backend/internal/exchanges"
)

func hmacHex(secret, data string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(data))
	return hex.EncodeToString(mac.Sum(nil))
}

func TestSharkAdapter_GETSigningHeadersAndTimestamp(t *testing.T) {
	fixedTime := time.UnixMilli(1735000000123).UTC()
	const apiKey = "shark_test_key"
	const apiSecret = "shark_test_secret"

	var capturedMethod, capturedPath, capturedQuery, capturedAPIKey, capturedSig string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedMethod = r.Method
		capturedPath = r.URL.Path
		capturedQuery = r.URL.RawQuery
		capturedAPIKey = r.Header.Get("api-key")
		capturedSig = r.Header.Get("signature")

		// Ensure legacy wrong headers are NOT sent
		if r.Header.Get("X-API-Key") != "" || r.Header.Get("X-Timestamp") != "" || r.Header.Get("X-Signature") != "" {
			t.Fatalf("unexpected legacy X-* headers sent: %+v", r.Header)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()

	adapter := exchanges.NewSharkAdapter(srv.URL, 2*time.Second)
	adapter.SetClockForTesting(func() time.Time { return fixedTime })

	perm, wdDisabled, err := adapter.ValidateMasterReadCredentials(context.Background(), exchanges.Credentials{
		APIKey:    apiKey,
		APISecret: apiSecret,
	})
	if err != nil || perm != "READ_ONLY" || !wdDisabled {
		t.Fatalf("expected READ_ONLY validation success, got perm=%s wd=%v err=%v", perm, wdDisabled, err)
	}
	if capturedMethod != http.MethodGet || capturedPath != "/v1/order/open-orders" {
		t.Fatalf("unexpected request: %s %s", capturedMethod, capturedPath)
	}
	if capturedAPIKey != apiKey {
		t.Fatalf("expected api-key=%s, got %s", apiKey, capturedAPIKey)
	}
	if capturedQuery != "timestamp=1735000000123" {
		t.Fatalf("expected signed query timestamp=1735000000123, got %s", capturedQuery)
	}
	expectedSig := hmacHex(apiSecret, capturedQuery)
	if capturedSig != expectedSig {
		t.Fatalf("signature mismatch: expected %s, got %s", expectedSig, capturedSig)
	}
}

func TestSharkAdapter_POSTListenKeyAndPlaceOrderSigning(t *testing.T) {
	fixedTime := time.UnixMilli(1735000000999).UTC()
	const apiKey = "shark_key_2"
	const apiSecret = "shark_secret_2"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(r.Body)
		if r.Header.Get("api-key") != apiKey {
			t.Fatalf("missing api-key header")
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Fatalf("expected Content-Type application/json")
		}
		expectedSig := hmacHex(apiSecret, string(bodyBytes))
		if r.Header.Get("signature") != expectedSig {
			t.Fatalf("POST signature mismatch: expected %s, got %s (body=%s)", expectedSig, r.Header.Get("signature"), string(bodyBytes))
		}
		var bodyMap map[string]any
		if err := json.Unmarshal(bodyBytes, &bodyMap); err != nil {
			t.Fatalf("invalid JSON body: %v", err)
		}
		tsStr, ok := bodyMap["timestamp"].(string)
		if !ok || tsStr != "1735000000999" {
			t.Fatalf("expected string timestamp \"1735000000999\" in POST/PUT body, got %T (%v)", bodyMap["timestamp"], bodyMap["timestamp"])
		}

		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/v1/retail/listen-key" && r.Method == http.MethodPost {
			_, _ = w.Write([]byte(`{"listenKey":"lk_live_123"}`))
			return
		}
		if r.URL.Path == "/v1/retail/listen-key" && r.Method == http.MethodPut {
			_, _ = w.Write([]byte(`{"listenKey":"lk_live_123"}`))
			return
		}
		if r.URL.Path == "/v1/order/place-order" && r.Method == http.MethodPost {
			_, _ = w.Write([]byte(`{"orderId":"ord-999","status":"FILLED","executedQty":"0.05","avgPrice":"94100"}`))
			return
		}
		if r.URL.Path == "/v1/order/delete-order" && r.Method == http.MethodPost {
			_, _ = w.Write([]byte(`{"orderId":"ord-999","status":"CANCELLED"}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	adapter := exchanges.NewSharkAdapter(srv.URL, 2*time.Second)
	adapter.SetClockForTesting(func() time.Time { return fixedTime })

	lk, err := adapter.CreateListenKey(context.Background(), exchanges.Credentials{APIKey: apiKey, APISecret: apiSecret})
	if err != nil || lk != "lk_live_123" {
		t.Fatalf("expected listenKey lk_live_123, got %q err=%v", lk, err)
	}

	if err := adapter.RenewListenKey(context.Background(), exchanges.Credentials{APIKey: apiKey, APISecret: apiSecret}, lk); err != nil {
		t.Fatalf("expected RenewListenKey to succeed, got %v", err)
	}

	limitPx := decimal.NewFromFloat(94000)
	resp, err := adapter.PlaceOrder(context.Background(), exchanges.Credentials{APIKey: apiKey, APISecret: apiSecret}, exchanges.OrderRequest{
		ClientOrderID: "cli-001",
		Symbol:        "BTC/USDT",
		MarketType:    "SPOT",
		Side:          "BUY",
		OrderType:     "LIMIT",
		Quantity:      decimal.NewFromFloat(0.05),
		Price:         &limitPx,
	})
	if err != nil || resp.ExchangeOrderID != "ord-999" {
		t.Fatalf("expected order ord-999, got %+v err=%v", resp, err)
	}

	// Verify LIMIT order without price is rejected safely before API call
	_, err = adapter.PlaceOrder(context.Background(), exchanges.Credentials{APIKey: apiKey, APISecret: apiSecret}, exchanges.OrderRequest{
		ClientOrderID: "cli-002",
		Symbol:        "BTC/USDT",
		MarketType:    "SPOT",
		Side:          "BUY",
		OrderType:     "LIMIT",
		Quantity:      decimal.NewFromFloat(0.05),
	})
	if err == nil {
		t.Fatal("expected LIMIT order with missing price to fail validation")
	}

	if err := adapter.CancelOrder(context.Background(), exchanges.Credentials{APIKey: apiKey, APISecret: apiSecret}, "BTC/USDT", "ord-999"); err != nil {
		t.Fatalf("expected CancelOrder to succeed, got %v", err)
	}
}

func TestSharkAdapter_UnknownPermissionsAndMarketType(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()

	adapter := exchanges.NewSharkAdapter(srv.URL, 2*time.Second)
	perm, wdDisabled, err := adapter.ValidateCredentials(context.Background(), exchanges.Credentials{
		APIKey:    "cli_key",
		APISecret: "cli_sec",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if perm != "UNKNOWN" || wdDisabled {
		t.Fatalf("expected UNKNOWN/false for unverified client permissions, got perm=%s wdDisabled=%v", perm, wdDisabled)
	}

	if got := exchanges.NormalizeSharkMarketType("", "", ""); got != "UNKNOWN" {
		t.Fatalf("expected UNKNOWN for empty market type, got %s", got)
	}
	if got := exchanges.NormalizeSharkMarketType("EXOTIC_SWAP", "", ""); got != "UNKNOWN" {
		t.Fatalf("expected UNKNOWN for unrecognized market type, got %s", got)
	}
	if got := exchanges.NormalizeSharkMarketType("SPOT", "", ""); got != "SPOT" {
		t.Fatalf("expected SPOT, got %s", got)
	}
	if got := exchanges.NormalizeSharkMarketType("", "PERPETUAL", ""); got != "FUTURES" {
		t.Fatalf("expected FUTURES, got %s", got)
	}
}

func TestSharkAdapter_GetOrderStatusHandlesArrayAndWrapped(t *testing.T) {
	mode := "array"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch mode {
		case "array":
			_, _ = w.Write([]byte(`[{"orderId":"ord-arr-1","clientOrderId":"cli-1","symbol":"BTCUSDT","marketType":"FUTURES","side":"BUY","type":"MARKET","quantity":"0.1","executedQty":"0.1","avgPrice":"94000","status":"FILLED"}]`))
		case "wrapped":
			_, _ = w.Write([]byte(`{"data":[{"orderId":"ord-wrap-2","clientOrderId":"cli-2","symbol":"ETHUSDT","marketType":"SPOT","side":"SELL","type":"LIMIT","price":"3300","quantity":"1","executedQty":"0.5","avgPrice":"3300","status":"PARTIALLY_FILLED"}]}`))
		}
	}))
	defer srv.Close()

	adapter := exchanges.NewSharkAdapter(srv.URL, 2*time.Second)
	creds := exchanges.Credentials{APIKey: "k", APISecret: "s"}

	res1, err := adapter.GetOrderStatus(context.Background(), creds, "BTC/USDT", "", "cli-1")
	if err != nil || res1.ExchangeOrderID != "ord-arr-1" || res1.Status != "FILLED" {
		t.Fatalf("array GetOrderStatus failed: %+v err=%v", res1, err)
	}

	mode = "wrapped"
	res2, err := adapter.GetOrderStatus(context.Background(), creds, "ETH/USDT", "", "cli-2")
	if err != nil || res2.ExchangeOrderID != "ord-wrap-2" || res2.Status != "PARTIALLY_FILLED" {
		t.Fatalf("wrapped GetOrderStatus failed: %+v err=%v", res2, err)
	}
}
