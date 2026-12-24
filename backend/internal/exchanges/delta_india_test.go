package exchanges

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shopspring/decimal"
)

func TestDeltaContractMapping(t *testing.T) {
	for _, tt := range []struct {
		source, qty string
		want        int64
	}{{"BTC/USDT", "0.012", 12}, {"ETH/USDT", "0.02", 2}, {"SOL/USDT", "4", 4}} {
		s, ok := DeltaTarget(tt.source, "FUTURES")
		n, err := DeltaContracts(s, "MARKET", decimal.RequireFromString(tt.qty), nil)
		if !ok || err != nil || n != tt.want {
			t.Fatal(tt, n, err)
		}
	}
	for _, pair := range [][2]string{{"BTC/USDT", "SPOT"}, {"BNB/USDT", "FUTURES"}, {"BTC/USD", "FUTURES"}} {
		if _, ok := DeltaTarget(pair[0], pair[1]); ok {
			t.Fatal(pair)
		}
	}
	price := decimal.RequireFromString("50000.1")
	for _, qty := range []string{"0", "-1", "0.0012", "100000000"} {
		if _, err := DeltaContracts("BTC/USD", "MARKET", decimal.RequireFromString(qty), nil); err == nil {
			t.Fatal(qty)
		}
	}
	if _, err := DeltaContracts("BTC/USD", "LIMIT", decimal.NewFromInt(1), &price); err == nil {
		t.Fatal("tick")
	}
}

func TestDeltaIndiaProtocol(t *testing.T) {
	var posts atomic.Int32
	const partial = `{"id":42,"client_order_id":"mc-123","product_id":27,"size":3,"unfilled_size":1,"average_fill_price":"90000","state":"open","paid_commission":"0.1","side":"sell","reduce_only":true}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		result := func(v string) { fmt.Fprintf(w, `{"success":true,"result":%s}`, v) }
		if r.URL.Path == "/v2/products/BTCUSD" {
			if r.Header.Get("api-key") != "" {
				t.Error("private header on product request")
			}
			result(`{"symbol":"BTCUSD","id":27,"state":"live","trading_status":"operational","contract_value":"0.001","contract_unit_currency":"BTC","tick_size":"0.5","settling_asset":{"symbol":"USD"},"notional_type":"vanilla","contract_type":"perpetual_futures"}`)
			return
		}
		data, _ := io.ReadAll(r.Body)
		mac := hmac.New(sha256.New, []byte("fixture-secret"))
		ts := r.Header.Get("timestamp")
		mac.Write([]byte(r.Method + ts + r.RequestURI + string(data)))
		if len(ts) != 10 || r.Header.Get("signature") != hex.EncodeToString(mac.Sum(nil)) || r.Header.Get("api-key") != "fixture" {
			t.Error("bad signature")
		}
		switch r.Method + " " + r.RequestURI {
		case "GET /v2/wallet/balances":
			result(`[{"asset_symbol":"USD","available_balance":"22","blocked_margin":"2"}]`)
		case "POST /v2/orders":
			if string(data) != `{"client_order_id":"mc-123","limit_price":"90000","order_type":"limit_order","product_id":27,"reduce_only":true,"side":"sell","size":3}` {
				t.Error(string(data))
			}
			posts.Add(1)
			w.WriteHeader(504)
		case "GET /v2/orders/client_order_id/mc-123", "GET /v2/orders/99":
			result(partial)
		case "GET /v2/orders?product_ids=27&page_size=100":
			result("[" + partial + "]")
		case "GET /v2/positions?product_id=27":
			result(`{"product_id":27,"size":-2,"entry_price":"91000"}`)
		case "DELETE /v2/orders":
			if string(data) != `{"id":42,"product_id":27}` {
				t.Error(string(data))
			}
			result(`{"product_id":27,"id":42,"state":"cancelled"}`)
		default:
			t.Error(r.RequestURI)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	a := NewDeltaIndiaAdapter(time.Second * 2)
	a.base = srv.URL
	a.approvalFile = t.TempDir() + "/approvals"
	defer func() {
		if err := os.Remove(a.approvalFile); err != nil {
			t.Error(err)
		}
	}()
	c := Credentials{APIKey: "fixture", APISecret: "fixture-secret"}
	ctx := context.Background()
	if p, safe, err := a.ValidateCredentials(ctx, c); err != nil || p != "UNKNOWN" || safe {
		t.Fatal(p, safe, err)
	}
	const s = "BTC/USD"
	price := decimal.NewFromInt(90000)
	if err := os.WriteFile(a.approvalFile, []byte(fmt.Sprintf("%s %d", DeltaFingerprint(c.APIKey), time.Now().Unix()+60)), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := a.PlaceOrder(ctx, c, OrderRequest{DeltaProtection: &DeltaProtection{Price: price, ProductID: 27, Expires: time.Now().Add(time.Minute)}, Symbol: s, MarketType: "FUTURES", Quantity: decimal.New(3, -3), Side: "SELL", ReduceOnly: true, OrderType: "LIMIT", Price: &price, ClientOrderID: "mc-123"})
	if !errors.Is(err, ErrTimeoutUnknown) {
		t.Fatal(err)
	}
	o, err := a.GetOrderStatus(ctx, c, s, "", "mc-123")
	if err != nil || o.Status != "PARTIALLY_FILLED" || o.FilledQty.String() != "0.002" || o.FeeAsset != "USD" || posts.Load() != 1 {
		t.Fatal(o, err)
	}
	if _, err = a.GetOrderStatus(ctx, c, s, "99", "mc-123"); err == nil {
		t.Fatal("mismatched order")
	}
	pos, err := a.GetPositions(ctx, c, s)
	if err != nil || len(pos) != 1 || pos[0].PositionID != "27" || pos[0].Side != "SHORT" || pos[0].Quantity.String() != "0.002" {
		t.Fatal(pos, err)
	}
	orders, err := a.GetOpenOrders(ctx, c, s)
	if err != nil || len(orders) != 1 {
		t.Fatal(orders, err)
	}
	if err = a.CancelOrder(ctx, c, s, "42"); err != nil {
		t.Fatal(err)
	}
}
