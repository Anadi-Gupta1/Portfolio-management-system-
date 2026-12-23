package exchanges

import "testing"

func TestMatchSharkOrder(t *testing.T) {
	row := `{"orderId":"42","clientOrderId":"local","symbol":"BTCUSDT","status":"FILLED","executedQty":"2","avgPrice":"3"}`
	for _, raw := range []string{row, `{"data":` + row + `}`, `[{"orderId":"other"},` + row + `]`, `{"data":[` + row + `]}`} {
		r, e := matchSharkOrder([]byte(raw), "BTC/USDT", "42", "local")
		if e != nil || r.ExchangeOrderID != "42" || r.FilledQty.String() != "2" {
			t.Fatal(raw, e)
		}
	}
	for _, raw := range []string{`[]`, `null`, `{"orderId":"43","status":"NEW"}`, `[` + row + "," + row + "]", `{"orderId":"42","status":"FILLED"}`, `{"orderId":"42","status":"UNKNOWN"}`, `{"orderId":"42","status":"OPEN","symbol":"ETHUSDT"}`} {
		if _, e := matchSharkOrder([]byte(raw), "BTC/USDT", "42", "local"); e != ErrTimeoutUnknown {
			t.Fatal(raw)
		}
	}
}
