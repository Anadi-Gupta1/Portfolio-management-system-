package exchanges

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/shopspring/decimal"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestDeltaQuoteGuard(t *testing.T) {
	d := decimal.RequireFromString
	now := time.Now()
	q := Ticker{Symbol: "BTC/USD", BidPrice: d("99.9"), AskPrice: d("100.1"), Timestamp: now}
	r := OrderRequest{Symbol: q.Symbol, MarketType: "FUTURES", Side: "BUY", Quantity: d("0.001"), OrderType: "MARKET"}
	for _, tc := range []struct{ side, ref, expected string }{{"BUY", "100", "101"}, {"SELL", "100", "99"}, {"BUY", "98", ""}, {"BUY", "0", ""}} {
		r.Side = tc.side
		cap, err := deltaCap(r, q, d(tc.ref), d("1"), d("0.5"), now)
		if tc.expected == "" {
			if err == nil {
				t.Fatal(tc)
			}
		} else if err != nil || cap.String() != tc.expected {
			t.Fatal(tc, cap, err)
		}
	}
	for _, bad := range []Ticker{{Symbol: q.Symbol, Timestamp: now}, {Symbol: q.Symbol, Timestamp: now.Add(-time.Minute), BidPrice: q.BidPrice, AskPrice: q.AskPrice}, {Symbol: q.Symbol, Timestamp: now, BidPrice: q.AskPrice, AskPrice: q.BidPrice}} {
		if _, err := deltaCap(r, bad, d("100"), d("1"), d("0.5"), now); err == nil {
			t.Fatal("bad quote accepted")
		}
	}
	r.OrderType = "LIMIT"
	price := d("110")
	r.Price = &price
	if _, err := deltaCap(r, q, d("100"), d("1"), d("0.5"), now); err == nil {
		t.Fatal("unsafe limit")
	}
}

func TestDeltaLiveApproval(t *testing.T) {
	c := Credentials{APIKey: "fixture", APISecret: "fixture-secret"}
	path := t.TempDir() + "/approvals"
	a := NewDeltaLiveAdapter(time.Second, path)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/wallet/balances" {
			t.Error("unexpected request", r.URL.Path)
		}
		fmt.Fprint(w, `{"success":true,"result":[{"asset_symbol":"USD","available_balance":"25"}]}`)
	}))
	defer srv.Close()
	a.base = srv.URL
	for _, tc := range []struct {
		key    string
		expiry int64
		ok     bool
	}{{"other", 3600, false}, {"fixture", -2, false}, {"fixture", 3600, true}} {
		if err := os.WriteFile(path, []byte(fmt.Sprintf("%s %d\n", DeltaFingerprint(tc.key), time.Now().Unix()+tc.expiry)), 0600); err != nil {
			t.Fatal(err)
		}
		permission, safe, err := a.ValidateCredentials(context.Background(), c)
		if err != nil || safe != tc.ok || (permission == "READ_TRADE") != tc.ok {
			t.Fatal(permission, safe, err)
		}
	}
}

func TestDeltaPublicTestnet(t *testing.T) {
	if os.Getenv("APEX_DELTA_PUBLIC_TEST") != "1" {
		t.Skip("opt in to public testnet")
	}
	a := NewDeltaTestnetAdapter(8 * time.Second)
	for _, symbol := range []string{"BTC/USD", "ETH/USD", "SOL/USD"} {
		pid, err := a.product(context.Background(), symbol, false)
		if err != nil {
			t.Fatal(symbol, err)
		}
		q, err := a.GetTicker(context.Background(), symbol)
		if err != nil || !q.BidPrice.IsPositive() || q.AskPrice.LessThan(q.BidPrice) {
			t.Fatal(symbol, q, err)
		}
		t.Log(symbol, pid, q.BidPrice, q.AskPrice, q.Timestamp)
	}
}

func TestGuardedDeltaIOC(t *testing.T) {
	var posts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/products/BTCUSD":
			fmt.Fprint(w, `{"success":true,"result":{"symbol":"BTCUSD","id":27,"state":"live","trading_status":"operational","contract_value":"0.001","contract_unit_currency":"BTC","tick_size":"0.5","settling_asset":{"symbol":"USD"},"notional_type":"vanilla","contract_type":"perpetual_futures"}}`)
		case "/v2/tickers/BTCUSD":
			fmt.Fprintf(w, `{"success":true,"result":{"symbol":"BTCUSD","close":"50000","timestamp":%d,"quotes":{"best_bid":"49999","best_ask":"50001"}}}`, time.Now().UnixMicro())
		case "/v2/orders":
			if r.Method != "POST" {
				t.Error("unapproved mutation", r.Method)
				return
			}
			posts++
			var body map[string]any
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["time_in_force"] != "ioc" || body["limit_price"] != "50500" || body["size"] != float64(1) || body["order_type"] != "limit_order" || body["side"] != "buy" {
				t.Error(body)
			}
			fmt.Fprint(w, `{"success":true,"result":{"id":9,"product_id":27,"client_order_id":"copy1","side":"buy","size":1,"unfilled_size":0,"average_fill_price":"50001","state":"closed"}}`)
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer srv.Close()
	a := NewDeltaLiveAdapter(time.Second, t.TempDir()+"/approved")
	a.base = srv.URL
	c := Credentials{APIKey: "fixture", APISecret: "fixture"}
	ctx := context.Background()
	r := OrderRequest{Symbol: "BTC/USD", MarketType: "FUTURES", Side: "BUY", OrderType: "MARKET", Quantity: decimal.New(1, -3), ClientOrderID: "copy1"}
	if err := os.WriteFile(a.approvalFile, []byte(fmt.Sprintf("%s %d", DeltaFingerprint(c.APIKey), time.Now().Unix()+60)), 0600); err != nil {
		t.Fatal(err)
	}
	guard, err := a.PrepareDelta(ctx, c, r, decimal.NewFromInt(50000), decimal.NewFromInt(1))
	if err != nil {
		t.Fatal(err)
	}
	r.DeltaProtection = &guard
	o, err := a.PlaceOrder(ctx, c, r)
	if err != nil || o.Status != "FILLED" || !o.FilledQty.Equal(r.Quantity) {
		t.Fatal(o, err)
	}
	if err := os.Remove(a.approvalFile); err != nil {
		t.Fatal(err)
	}
	if _, err = a.PlaceOrder(ctx, c, r); err == nil {
		t.Fatal("revoked approval")
	}
	if err = a.CancelOrder(ctx, c, r.Symbol, "9"); err == nil {
		t.Fatal("unapproved cancel")
	}
	if posts != 1 {
		t.Fatal(posts)
	}
}
