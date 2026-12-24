package exchanges

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

const DeltaIndia = "delta_india"

func SettlementAsset(code string) string {
	if code == DeltaIndia {
		return "USD"
	}
	return "USDT"
}

type deltaSpec struct{ unit, tick decimal.Decimal }

var deltaSpecs = map[string]deltaSpec{
	"BTC/USD": {decimal.New(1, -3), decimal.New(5, -1)},
	"ETH/USD": {decimal.New(1, -2), decimal.New(5, -2)},
	"SOL/USD": {decimal.NewFromInt(1), decimal.New(1, -4)},
}

func DeltaTarget(symbol, market string) (string, bool) {
	if market != "FUTURES" || !strings.HasSuffix(symbol, "/USDT") {
		return "", false
	}
	target := strings.TrimSuffix(symbol, "T")
	_, ok := deltaSpecs[target]
	return target, ok
}

func DeltaContracts(symbol, kind string, qty decimal.Decimal, price *decimal.Decimal) (int64, error) {
	spec, ok := deltaSpecs[symbol]
	if !ok || !qty.IsPositive() || !qty.Mod(spec.unit).IsZero() {
		return 0, ErrOrderRejected
	}
	n := qty.Div(spec.unit)
	if n.GreaterThan(decimal.NewFromInt(2147483647)) {
		return 0, ErrOrderRejected
	}
	if kind == "LIMIT" {
		if price == nil || !price.IsPositive() || !price.Mod(spec.tick).IsZero() {
			return 0, ErrOrderRejected
		}
	} else if kind != "MARKET" {
		return 0, ErrUnsupportedOperation
	}
	return n.IntPart(), nil
}

type DeltaIndiaAdapter struct {
	approvalFile string
	base         string
	client       *http.Client
}

func NewDeltaIndiaAdapter(timeout time.Duration) *DeltaIndiaAdapter {
	return &DeltaIndiaAdapter{base: "https://api.india.delta.exchange", client: &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (*DeltaIndiaAdapter) Code() string { return DeltaIndia }

func (*DeltaIndiaAdapter) Name() string { return "Delta Exchange India" }

func (*DeltaIndiaAdapter) Capabilities() Capabilities {
	return Capabilities{SupportsFutures: true, SupportsMarketOrders: true, SupportsLimitOrders: true, SupportsReduceOnly: true, SupportsClientOrderID: true}
}

var errDeltaResponse = errors.New("invalid Delta India response")

func (a *DeltaIndiaAdapter) call(ctx context.Context, c *Credentials, method, path string, body, out any) error {
	var data []byte
	var err error
	if body != nil {
		data, err = json.Marshal(body)
		if err != nil {
			return err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "ApexSync/1.0")
	req.Header.Set("Content-Type", "application/json")
	if c != nil {
		if c.APIKey == "" || c.APISecret == "" {
			return ErrAuthFailed
		}
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		req.Header.Set("api-key", c.APIKey)
		req.Header.Set("timestamp", ts)
		req.Header.Set("signature", computeHMACSHA256Hex(c.APISecret, method+ts+path+string(data)))
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return ErrTimeoutUnknown
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 401, 403:
		return ErrAuthFailed
	case 429:
		return ErrRateLimited
	}
	var env struct {
		Success bool
		Result  json.RawMessage
		Error   struct{ Code string }
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil || json.Unmarshal(raw, &env) != nil || resp.StatusCode >= 500 {
		return ErrTimeoutUnknown
	}
	if !env.Success && env.Error.Code != "" && (resp.StatusCode == 400 || resp.StatusCode == 422) && !strings.Contains(env.Error.Code, "duplicate") {
		return ErrOrderRejected
	}
	if resp.StatusCode/100 != 2 || !env.Success || len(env.Result) == 0 || string(env.Result) == "null" || json.Unmarshal(env.Result, out) != nil {
		return ErrTimeoutUnknown
	}
	return nil
}

func (a *DeltaIndiaAdapter) ValidateCredentials(ctx context.Context, c Credentials) (string, bool, error) {
	// Wallet access proves authentication only. Never grant trading based on a read.
	_, err := a.GetBalances(ctx, c)
	if err == nil && a.approved(c.APIKey) {
		return "READ_TRADE", true, nil
	}
	return "UNKNOWN", false, err
}

func (a *DeltaIndiaAdapter) GetBalances(ctx context.Context, c Credentials) ([]Balance, error) {
	var rows []struct {
		Asset     string           `json:"asset_symbol"`
		Available *decimal.Decimal `json:"available_balance"`
		Locked    decimal.Decimal  `json:"blocked_margin"`
	}
	if err := a.call(ctx, &c, "GET", "/v2/wallet/balances", nil, &rows); err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.Asset == "USD" && r.Available != nil {
			return []Balance{{Asset: r.Asset, Available: *r.Available, Locked: r.Locked}}, nil
		}
	}
	return nil, errDeltaResponse
}

func (a *DeltaIndiaAdapter) product(ctx context.Context, s string, reduce bool) (int64, error) {
	return a.lookupProduct(ctx, s, reduce, true)
}

func (a *DeltaIndiaAdapter) lookupProduct(ctx context.Context, s string, reduce, submitting bool) (int64, error) {
	spec, ok := deltaSpecs[s]
	if !ok {
		return 0, ErrUnsupportedOperation
	}
	var p struct {
		ID            int64
		Symbol, State string
		Status        string                  `json:"trading_status"`
		Type          string                  `json:"contract_type"`
		Notional      string                  `json:"notional_type"`
		Unit          decimal.Decimal         `json:"contract_value"`
		Base          string                  `json:"contract_unit_currency"`
		Tick          decimal.Decimal         `json:"tick_size"`
		Settlement    struct{ Symbol string } `json:"settling_asset"`
		Specs         struct {
			Reduce bool `json:"only_reduce_only_orders_allowed"`
		} `json:"product_specs"`
	}
	symbol := strings.ReplaceAll(s, "/", "")
	if err := a.call(ctx, nil, "GET", "/v2/products/"+symbol, nil, &p); err != nil {
		return 0, err
	}
	if p.ID <= 0 || p.Symbol != symbol || p.Base+"/USD" != s || p.Settlement.Symbol != "USD" || p.Type != "perpetual_futures" || p.Notional != "vanilla" || !p.Unit.Equal(spec.unit) || !p.Tick.Equal(a.spec(s).tick) {
		return 0, errDeltaResponse
	}
	if submitting && (p.State != "live" || p.Status != "operational" || (!reduce && p.Specs.Reduce)) {
		return 0, ErrAdapterPaused
	}
	return p.ID, nil
}

func (a *DeltaIndiaAdapter) HealthCheck(ctx context.Context) error {
	_, err := a.product(ctx, "BTC/USD", false)
	return err
}

func (a *DeltaIndiaAdapter) GetTicker(ctx context.Context, s string) (*Ticker, error) {
	if _, ok := deltaSpecs[s]; !ok {
		return nil, ErrUnsupportedOperation
	}
	var row struct {
		Close     decimal.Decimal
		Timestamp int64
		Quotes    struct {
			Bid decimal.Decimal `json:"best_bid"`
			Ask decimal.Decimal `json:"best_ask"`
		}
		Symbol string
	}
	if err := a.call(ctx, nil, "GET", "/v2/tickers/"+strings.ReplaceAll(s, "/", ""), nil, &row); err != nil {
		return nil, err
	}
	if row.Symbol != strings.ReplaceAll(s, "/", "") || !row.Close.IsPositive() {
		return nil, errDeltaResponse
	}
	return &Ticker{Symbol: s, LastPrice: row.Close, BidPrice: row.Quotes.Bid, AskPrice: row.Quotes.Ask, Timestamp: time.UnixMicro(row.Timestamp).UTC()}, nil
}
