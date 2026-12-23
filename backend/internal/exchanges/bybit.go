package exchanges

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// BybitAdapter integrates with the official Bybit V5 REST API
// (https://bybit-exchange.github.io/docs/v5/intro).
type BybitAdapter struct {
	baseURL    string
	httpClient *http.Client
}

func NewBybitAdapter(baseURL string, timeout time.Duration) *BybitAdapter {
	if baseURL == "" {
		baseURL = "https://api.bybit.com"
	}
	return &BybitAdapter{
		baseURL: strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}
}

func (b *BybitAdapter) Code() string { return "bybit" }
func (b *BybitAdapter) Name() string { return "Bybit" }

func (b *BybitAdapter) Capabilities() Capabilities {
	return Capabilities{
		SupportsSpot:           true,
		SupportsFutures:        true,
		SupportsMargin:         false,
		SupportsMarketOrders:   true,
		SupportsLimitOrders:    true,
		SupportsReduceOnly:     true,
		SupportsClientOrderID:  true,
		SupportsPrivateWS:      true,
		SupportsFundingHistory: true,
	}
}

func (b *BybitAdapter) sign(secret, ts, apiKey, recvWindow, payload string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + apiKey + recvWindow + payload))
	return hex.EncodeToString(mac.Sum(nil))
}

func (b *BybitAdapter) doSigned(ctx context.Context, creds Credentials, method, path, rawQuery string, body any) ([]byte, int, error) {
	var bodyBytes []byte
	var err error
	if body != nil {
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
	}
	payloadToSign := rawQuery
	if method == http.MethodPost {
		payloadToSign = string(bodyBytes)
	}
	ts := strconv.FormatInt(time.Now().UTC().UnixMilli(), 10)
	recvWindow := "5000"
	sig := b.sign(creds.APISecret, ts, creds.APIKey, recvWindow, payloadToSign)

	fullURL := b.baseURL + path
	if rawQuery != "" {
		fullURL += "?" + rawQuery
	}
	req, err := http.NewRequestWithContext(ctx, method, fullURL, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-BAPI-API-KEY", creds.APIKey)
	req.Header.Set("X-BAPI-TIMESTAMP", ts)
	req.Header.Set("X-BAPI-RECV-WINDOW", recvWindow)
	req.Header.Set("X-BAPI-SIGN", sig)

	resp, err := b.httpClient.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, 0, ErrTimeoutUnknown
		}
		return nil, 0, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return respBytes, resp.StatusCode, ErrRateLimited
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return respBytes, resp.StatusCode, ErrAuthFailed
	}
	return respBytes, resp.StatusCode, nil
}

func (b *BybitAdapter) ValidateCredentials(ctx context.Context, creds Credentials) (string, bool, error) {
	if creds.APIKey == "" || creds.APISecret == "" {
		return "INVALID", false, ErrAuthFailed
	}
	raw, status, err := b.doSigned(ctx, creds, http.MethodGet, "/v5/user/query-api", "", nil)
	if err != nil {
		return "INVALID", false, err
	}
	if status >= 400 {
		return "INVALID", false, fmt.Errorf("bybit query-api failed: HTTP %d", status)
	}
	var parsed struct {
		RetCode int    `json:"retCode"`
		RetMsg  string `json:"retMsg"`
		Result  struct {
			ReadOnly    *int `json:"readOnly"`
			Permissions struct {
				Wallet        []string `json:"Wallet"`
				ContractTrade []string `json:"ContractTrade"`
				Spot          []string `json:"Spot"`
			} `json:"permissions"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "INVALID", false, err
	}
	if parsed.RetCode != 0 {
		return "INVALID", false, fmt.Errorf("bybit auth rejected: %s", parsed.RetMsg)
	}
	for _, p := range parsed.Result.Permissions.Wallet {
		if strings.EqualFold(p, "Withdraw") {
			return "WITHDRAWAL_ENABLED_REJECTED", false, ErrInvalidPermissions
		}
	}
	if parsed.Result.Permissions.Wallet == nil || parsed.Result.ReadOnly == nil {
		return "UNKNOWN", false, nil
	}
	if *parsed.Result.ReadOnly != 0 {
		return "READ_ONLY", true, nil
	}
	if len(parsed.Result.Permissions.Spot) > 0 || len(parsed.Result.Permissions.ContractTrade) > 0 {
		return "READ_TRADE", true, nil
	}
	return "READ_ONLY", true, nil
}

func (b *BybitAdapter) GetBalances(ctx context.Context, creds Credentials) ([]Balance, error) {
	raw, status, err := b.doSigned(ctx, creds, http.MethodGet, "/v5/account/wallet-balance", "accountType=UNIFIED", nil)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("bybit balance failed: HTTP %d", status)
	}
	var parsed struct {
		RetCode int `json:"retCode"`
		Result  struct {
			List []struct {
				Coin []struct {
					Coin                string `json:"coin"`
					AvailableToWithdraw string `json:"availableToWithdraw"`
					Locked              string `json:"locked"`
				} `json:"coin"`
			} `json:"list"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	out := make([]Balance, 0)
	for _, acct := range parsed.Result.List {
		for _, c := range acct.Coin {
			avail, _ := decimal.NewFromString(c.AvailableToWithdraw)
			locked, _ := decimal.NewFromString(c.Locked)
			if avail.IsZero() && locked.IsZero() {
				continue
			}
			out = append(out, Balance{Asset: c.Coin, Available: avail, Locked: locked})
		}
	}
	return out, nil
}

func (b *BybitAdapter) GetTicker(ctx context.Context, symbol string) (*Ticker, error) {
	native := strings.ReplaceAll(symbol, "/", "")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.baseURL+"/v5/market/tickers?category=linear&symbol="+url.QueryEscape(native), nil)
	if err != nil {
		return nil, err
	}
	resp, err := b.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var parsed struct {
		Result struct {
			List []struct {
				LastPrice string `json:"lastPrice"`
				Bid1Price string `json:"bid1Price"`
				Ask1Price string `json:"ask1Price"`
			} `json:"list"`
		} `json:"result"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}
	if len(parsed.Result.List) == 0 {
		return nil, fmt.Errorf("bybit ticker not found for %s", symbol)
	}
	item := parsed.Result.List[0]
	last, _ := decimal.NewFromString(item.LastPrice)
	bid, _ := decimal.NewFromString(item.Bid1Price)
	ask, _ := decimal.NewFromString(item.Ask1Price)
	return &Ticker{Symbol: symbol, LastPrice: last, BidPrice: bid, AskPrice: ask, Timestamp: time.Now().UTC()}, nil
}

func (b *BybitAdapter) PlaceOrder(ctx context.Context, creds Credentials, req OrderRequest) (*OrderResponse, error) {
	start := time.Now()
	category := "linear"
	if req.MarketType == "SPOT" {
		category = "spot"
	}
	side := "Buy"
	if req.Side == "SELL" {
		side = "Sell"
	}
	orderType := "Market"
	if req.OrderType == "LIMIT" {
		orderType = "Limit"
	}
	payload := map[string]any{
		"category":    category,
		"symbol":      strings.ReplaceAll(req.Symbol, "/", ""),
		"side":        side,
		"orderType":   orderType,
		"qty":         req.Quantity.String(),
		"orderLinkId": req.ClientOrderID,
		"reduceOnly":  req.ReduceOnly,
	}
	if req.Price != nil && req.OrderType == "LIMIT" {
		payload["price"] = req.Price.String()
	}

	raw, status, err := b.doSigned(ctx, creds, http.MethodPost, "/v5/order/create", "", payload)
	ackMs := time.Since(start).Milliseconds()
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("%w: HTTP %d", ErrOrderRejected, status)
	}
	var parsed struct {
		RetCode int    `json:"retCode"`
		RetMsg  string `json:"retMsg"`
		Result  struct {
			OrderID     string `json:"orderId"`
			OrderLinkID string `json:"orderLinkId"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("%w: decode bybit order response", ErrTimeoutUnknown)
	}
	if parsed.RetCode != 0 {
		return nil, fmt.Errorf("%w: %s", ErrOrderRejected, parsed.RetMsg)
	}
	return &OrderResponse{
		ExchangeOrderID: parsed.Result.OrderID,
		ClientOrderID:   parsed.Result.OrderLinkID,
		Status:          "ACCEPTED",
		AckLatencyMs:    ackMs,
		ExchangeTime:    time.Now().UTC(),
	}, nil
}

func (b *BybitAdapter) GetOrderStatus(ctx context.Context, creds Credentials, symbol, exchangeOrderID, clientOrderID string) (*OrderResponse, error) {
	q := url.Values{}
	q.Set("category", "linear")
	if symbol != "" {
		q.Set("symbol", strings.ReplaceAll(symbol, "/", ""))
	}
	if exchangeOrderID != "" {
		q.Set("orderId", exchangeOrderID)
	} else if clientOrderID != "" {
		q.Set("orderLinkId", clientOrderID)
	}
	raw, status, err := b.doSigned(ctx, creds, http.MethodGet, "/v5/order/realtime", q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("bybit order status failed: HTTP %d", status)
	}
	var parsed struct {
		Result struct {
			List []struct {
				OrderID     string `json:"orderId"`
				OrderLinkID string `json:"orderLinkId"`
				OrderStatus string `json:"orderStatus"`
				CumExecQty  string `json:"cumExecQty"`
				AvgPrice    string `json:"avgPrice"`
			} `json:"list"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if len(parsed.Result.List) == 0 {
		return nil, fmt.Errorf("bybit order not found")
	}
	o := parsed.Result.List[0]
	filled, _ := decimal.NewFromString(o.CumExecQty)
	avgPx, _ := decimal.NewFromString(o.AvgPrice)
	return &OrderResponse{
		ExchangeOrderID: o.OrderID,
		ClientOrderID:   o.OrderLinkID,
		Status:          normalizeBybitStatus(o.OrderStatus),
		FilledQty:       filled,
		AvgFillPrice:    avgPx,
		ExchangeTime:    time.Now().UTC(),
	}, nil
}

func (b *BybitAdapter) GetOpenOrders(ctx context.Context, creds Credentials, symbol string) ([]OrderResponse, error) {
	q := url.Values{}
	q.Set("category", "linear")
	if symbol != "" {
		q.Set("symbol", strings.ReplaceAll(symbol, "/", ""))
	}
	raw, status, err := b.doSigned(ctx, creds, http.MethodGet, "/v5/order/realtime", q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("bybit open orders failed: HTTP %d", status)
	}
	var parsed struct {
		Result struct {
			List []struct {
				OrderID     string `json:"orderId"`
				OrderLinkID string `json:"orderLinkId"`
				OrderStatus string `json:"orderStatus"`
				CumExecQty  string `json:"cumExecQty"`
				AvgPrice    string `json:"avgPrice"`
			} `json:"list"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	out := make([]OrderResponse, 0, len(parsed.Result.List))
	for _, o := range parsed.Result.List {
		filled, _ := decimal.NewFromString(o.CumExecQty)
		avgPx, _ := decimal.NewFromString(o.AvgPrice)
		out = append(out, OrderResponse{
			ExchangeOrderID: o.OrderID,
			ClientOrderID:   o.OrderLinkID,
			Status:          normalizeBybitStatus(o.OrderStatus),
			FilledQty:       filled,
			AvgFillPrice:    avgPx,
			ExchangeTime:    time.Now().UTC(),
		})
	}
	return out, nil
}

func (b *BybitAdapter) CancelOrder(ctx context.Context, creds Credentials, symbol, exchangeOrderID string) error {
	_, status, err := b.doSigned(ctx, creds, http.MethodPost, "/v5/order/cancel", "", map[string]string{
		"category": "linear",
		"symbol":   strings.ReplaceAll(symbol, "/", ""),
		"orderId":  exchangeOrderID,
	})
	if err != nil {
		return err
	}
	if status >= 400 {
		return fmt.Errorf("bybit cancel failed: HTTP %d", status)
	}
	return nil
}

func (b *BybitAdapter) GetPositions(ctx context.Context, creds Credentials, symbol string) ([]Position, error) {
	q := url.Values{}
	q.Set("category", "linear")
	q.Set("settleCoin", "USDT")
	if symbol != "" {
		q.Set("symbol", strings.ReplaceAll(symbol, "/", ""))
	}
	raw, status, err := b.doSigned(ctx, creds, http.MethodGet, "/v5/position/list", q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("bybit positions failed: HTTP %d", status)
	}
	var parsed struct {
		Result struct {
			List []struct {
				Symbol        string `json:"symbol"`
				Side          string `json:"side"`
				Size          string `json:"size"`
				AvgPrice      string `json:"avgPrice"`
				MarkPrice     string `json:"markPrice"`
				UnrealisedPnl string `json:"unrealisedPnl"`
			} `json:"list"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	out := make([]Position, 0, len(parsed.Result.List))
	for _, p := range parsed.Result.List {
		qty, _ := decimal.NewFromString(p.Size)
		if qty.IsZero() {
			continue
		}
		entry, _ := decimal.NewFromString(p.AvgPrice)
		mark, _ := decimal.NewFromString(p.MarkPrice)
		upnl, _ := decimal.NewFromString(p.UnrealisedPnl)
		side := "LONG"
		if strings.EqualFold(p.Side, "Sell") {
			side = "SHORT"
		}
		out = append(out, Position{
			Symbol:        p.Symbol,
			MarketType:    "FUTURES",
			Side:          side,
			Quantity:      qty,
			EntryPrice:    entry,
			MarkPrice:     mark,
			UnrealizedPnL: upnl,
		})
	}
	return out, nil
}

func (b *BybitAdapter) HealthCheck(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.baseURL+"/v5/market/time", nil)
	if err != nil {
		return err
	}
	resp, err := b.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 500 {
		return fmt.Errorf("bybit health check HTTP %d", resp.StatusCode)
	}
	return nil
}

func normalizeBybitStatus(raw string) string {
	switch strings.ToUpper(raw) {
	case "FILLED":
		return "FILLED"
	case "PARTIALLYFILLED":
		return "PARTIALLY_FILLED"
	case "REJECTED":
		return "REJECTED"
	case "CANCELLED", "DEACTIVATED":
		return "CANCELLED"
	default:
		return "ACCEPTED"
	}
}
