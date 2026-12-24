package trading

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/trading-platform/backend/internal/exchanges"
)

// Intercept the real adapter inside this isolated non-parallel test. No
// requests to external destinations are delegated to the network.
type deltaTransport struct {
	t      *testing.T
	local  http.RoundTripper
	mu     sync.Mutex
	orders map[string]string
}

func (f *deltaTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Hostname() == "127.0.0.1" {
		return f.local.RoundTrip(req)
	}
	if req.URL.Host != "api.india.delta.exchange" {
		return nil, fmt.Errorf("unexpected host")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if req.Body != nil {
		defer req.Body.Close()
	}
	result := func(status int, s string) (*http.Response, error) {
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"success":true,"result":` + s + "}")), Request: req}, nil
	}
	switch req.URL.Path {
	case "/v2/products/BTCUSD":
		return result(200, `{"symbol":"BTCUSD","id":27,"state":"live","trading_status":"operational","contract_value":"0.001","contract_unit_currency":"BTC","tick_size":"0.5","settling_asset":{"symbol":"USD"},"notional_type":"vanilla","contract_type":"perpetual_futures"}`)
	case "/v2/tickers/BTCUSD":
		return result(200, fmt.Sprintf(`{"symbol":"BTCUSD","close":"90000","timestamp":%d,"quotes":{"best_bid":"89999.5","best_ask":"90000"}}`, time.Now().UnixMicro()))
	}
	if req.Header.Get("signature") == "" || req.Header.Get("api-key") != "client-3" {
		return nil, fmt.Errorf("wrong credentials")
	}
	switch req.URL.Path {
	case "/v2/wallet/balances":
		return result(200, `[{"asset_symbol":"USD","available_balance":"25000","blocked_margin":"0"}]`)
	case "/v2/positions":
		return result(200, `{"product_id":27,"size":10,"entry_price":"90000"}`)
	case "/v2/orders":
		var order struct {
			ID      string `json:"client_order_id"`
			Product int    `json:"product_id"`
			Size    int
			Side    string
			Price   string `json:"limit_price"`
			Reduce  bool   `json:"reduce_only"`
		}
		if req.Method != "POST" || json.NewDecoder(req.Body).Decode(&order) != nil || order.Product != 27 || order.Size != 10 || order.Price != "90000" || len(order.ID) != 32 || f.orders[order.ID] != "" || order.Reduce != (len(f.orders) == 1) || (order.Reduce && order.Side != "sell") || (!order.Reduce && order.Side != "buy") {
			f.t.Error("unexpected Delta order", order)
			return result(400, "null")
		}
		response := fmt.Sprintf(`{"id":%d,"client_order_id":%q,"product_id":27,"size":10,"unfilled_size":0,"side":%q,"reduce_only":%t,"average_fill_price":"90000","state":"closed"}`, 100+len(f.orders), order.ID, order.Side, order.Reduce)
		f.orders[order.ID] = response
		if !order.Reduce {
			return result(504, "null")
		}
		return result(200, response)
	}
	if order := f.orders[strings.TrimPrefix(req.URL.Path, "/v2/orders/client_order_id/")]; order != "" {
		return result(200, order)
	}
	return nil, fmt.Errorf("unexpected Delta path %s", req.URL.Path)
}

func deltaWorkflowFixture(t *testing.T) *exchanges.DeltaIndiaAdapter {
	file := t.TempDir() + "/approvals"
	if err := os.WriteFile(file, []byte(fmt.Sprintf("%s %d", exchanges.DeltaFingerprint("client-3"), time.Now().Unix()+60)), 0600); err != nil {
		t.Fatal(err)
	}
	old := http.DefaultTransport
	transport := &deltaTransport{t: t, local: old, orders: map[string]string{}}
	http.DefaultTransport = transport
	t.Cleanup(func() {
		http.DefaultTransport = old
		transport.mu.Lock()
		defer transport.mu.Unlock()
		if len(transport.orders) != 2 {
			t.Error("expected one Delta submission for each event")
		}
	})
	return exchanges.NewDeltaLiveAdapter(time.Second, file)
}
