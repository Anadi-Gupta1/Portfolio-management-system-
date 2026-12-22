package shark

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestPrivateExchangeContract(t *testing.T) {
	c, err := NewPrivate("https://sandbox.example.test", "fixture-key", "fixture-secret")
	if err != nil {
		t.Fatal(err)
	}
	c.client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "sandbox.example.test" || r.Header.Get("api-key") != "fixture-key" {
			t.Fatal("unexpected destination or auth header")
		}
		signed := []byte(r.URL.RawQuery)
		var response string
		switch r.Method {
		case "POST":
			if r.URL.Path != "/v1/order/place-order" {
				t.Fatal(r.URL.Path)
			}
			signed, err = io.ReadAll(r.Body)
			if err != nil {
				t.Fatal(err)
			}
			var wire struct {
				Quantity json.Number `json:"quantity"`
				Price    json.Number `json:"price"`
				Type     string      `json:"type"`
			}
			if err = json.Unmarshal(signed, &wire); err != nil {
				t.Fatal(err)
			}
			if wire.Quantity.String() != "0.00012345" || wire.Price.String() != "64320.01" || wire.Type != "LIMIT" {
				t.Fatal("order changed on the wire")
			}
			response = `{"clientOrderId":"test-abc-001","filledAmount":0}`
		case "GET":
			if r.URL.Path != "/v1/order/test-abc-001" || r.URL.Query().Get("timestamp") == "" {
				t.Fatal("wrong lookup")
			}
			response = `{"clientOrderId":"test-abc-001","status":"FILLED","filledQty":"0.00012345","avgPrice":"64320.01","symbol":"BTCUSDT","side":"BUY"}`
		default:
			t.Fatal("unexpected HTTP method")
		}
		mac := hmac.New(sha256.New, []byte("fixture-secret"))
		mac.Write(signed)
		if r.Header.Get("signature") != hex.EncodeToString(mac.Sum(nil)) {
			t.Fatal("request signature did not cover the transmitted bytes")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(response))}, nil
	})
	order := Order{Symbol: "BTCUSDT", Side: "BUY", Kind: "LIMIT", MarginAsset: "USDT", Quantity: decimal.RequireFromString("0.00012345"), LimitPrice: decimal.RequireFromString("64320.01")}
	receipt, err := c.Place(t.Context(), order)
	if err != nil || receipt.ClientOrderID != "test-abc-001" {
		t.Fatalf("place: %v", err)
	}
	seen, err := c.Lookup(t.Context(), receipt.ClientOrderID)
	if err != nil || seen.Status != "FILLED" || !seen.FilledQuantity.Equal(order.Quantity) {
		t.Fatalf("lookup: %v", err)
	}
}

func TestSubmissionTimeoutIsAmbiguousAndNeverRetried(t *testing.T) {
	c, err := NewPrivate("https://sandbox.example.test", "fixture-key", "fixture-secret")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	c.client.Transport = transport(func(*http.Request) (*http.Response, error) { calls++; return nil, context.DeadlineExceeded })
	order := Order{Symbol: "BTCUSDT", Side: "SELL", Kind: "MARKET", MarginAsset: "USDT", Quantity: decimal.RequireFromString("0.001")}
	receipt, err := c.Place(t.Context(), order)
	if !errors.Is(err, ErrSubmissionUnknown) || calls != 1 || receipt.ClientOrderID != "" {
		t.Fatalf("ambiguous submission classification: calls=%d, err=%v", calls, err)
	}
	if _, err = c.Lookup(t.Context(), ""); err == nil || calls != 1 {
		t.Fatal("lookup requires an attributable exchange order identifier")
	}
}

func TestTimeoutCandidatesAreReadOnlyAndFiltered(t *testing.T) {
	c, err := NewPrivate("https://sandbox.example.test", "fixture-key", "fixture-secret")
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	c.client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.Query().Get("symbol") != "BTCUSDT" || r.URL.Query().Get("startTimestamp") == "" {
			t.Fatal("recovery must use scoped GET requests")
		}
		fixture := `[{"clientOrderId":"open-1","symbol":"BTCUSDT","side":"BUY","type":"LIMIT"},
   {"clientOrderId":"unrelated","symbol":"ETHUSDT","side":"BUY","type":"LIMIT"}]`
		if r.URL.Path == "/v1/order/order-history" {
			fixture = `[{"clientOrderId":"open-1","symbol":"BTCUSDT","side":"BUY","type":"LIMIT","status":"FILLED"},
   {"clientOrderId":"other-side","symbol":"BTCUSDT","side":"SELL","type":"LIMIT"}]`
		} else if r.URL.Path != "/v1/order/open-orders" {
			t.Fatal("unexpected recovery endpoint")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(fixture))}, nil
	})
	order := Order{Symbol: "BTCUSDT", Side: "BUY", Kind: "LIMIT", MarginAsset: "USDT",
		Quantity: decimal.RequireFromString("0.001"), LimitPrice: decimal.RequireFromString("60000")}
	rows, err := c.Candidates(t.Context(), order, time.Now())
	if err != nil || calls != 2 || len(rows) != 1 || rows[0].ClientOrderID != "open-1" {
		t.Fatalf("recovery candidate selection: calls=%d rows=%d err=%v", calls, len(rows), err)
	}
}

func TestFuturesWalletReadOnly(t *testing.T) {
	c, err := NewPrivate("https://sandbox.example.test", "fixture-key", "fixture-secret")
	if err != nil {
		t.Fatal(err)
	}
	code := 200
	c.client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Path != "/v1/wallet/futures-wallet/details" || r.URL.Query().Get("marginAsset") != "USDT" || r.URL.Query().Get("timestamp") == "" {
			t.Fatal("unexpected wallet verification request")
		}
		mac := hmac.New(sha256.New, []byte("fixture-secret"))
		mac.Write([]byte(r.URL.RawQuery))
		if r.Header.Get("signature") != hex.EncodeToString(mac.Sum(nil)) {
			t.Fatal("wallet query signature is wrong")
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(`{"walletBalance":"0.00"}`))}, nil
	})
	if err = c.VerifyFuturesWallet(t.Context(), "USDT"); err != nil {
		t.Fatal(err)
	}
	code = 401
	if err = c.VerifyFuturesWallet(t.Context(), "USDT"); !errors.Is(err, ErrWalletRejected) {
		t.Fatal(err)
	}
}
