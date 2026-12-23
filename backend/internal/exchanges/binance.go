package exchanges

import (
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

// BinanceAdapter integrates with the official Binance Spot REST API v3
// (https://developers.binance.com/docs/binance-spot-api-docs/rest-api).
// It explicitly verifies withdrawal permissions are disabled via /sapi/v1/account/apiRestrictions.
type BinanceAdapter struct {
	baseURL    string
	httpClient *http.Client
}

func NewBinanceAdapter(baseURL string, timeout time.Duration) *BinanceAdapter {
	if baseURL == "" {
		baseURL = "https://api.binance.com"
	}
	return &BinanceAdapter{
		baseURL: strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}
}

func (b *BinanceAdapter) Code() string { return "binance" }
func (b *BinanceAdapter) Name() string { return "Binance" }

func (b *BinanceAdapter) Capabilities() Capabilities {
	return Capabilities{
		SupportsSpot:           true,
		SupportsFutures:        false, // Spot adapter only; USD-M Futures requires fapi.binance.com
		SupportsMargin:         false,
		SupportsMarketOrders:   true,
		SupportsLimitOrders:    true,
		SupportsReduceOnly:     false,
		SupportsClientOrderID:  true,
		SupportsPrivateWS:      true,
		SupportsFundingHistory: false,
	}
}

func (b *BinanceAdapter) signQuery(secret string, params url.Values) string {
	params.Set("timestamp", strconv.FormatInt(time.Now().UTC().UnixMilli(), 10))
	params.Set("recvWindow", "5000")
	query := params.Encode()
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(query))
	sig := hex.EncodeToString(mac.Sum(nil))
	return query + "&signature=" + sig
}

func (b *BinanceAdapter) doSigned(ctx context.Context, creds Credentials, method, path string, params url.Values) ([]byte, int, error) {
	if params == nil {
		params = url.Values{}
	}
	signed := b.signQuery(creds.APISecret, params)
	fullURL := b.baseURL + path + "?" + signed

	req, err := http.NewRequestWithContext(ctx, method, fullURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("X-MBX-APIKEY", creds.APIKey)

	resp, err := b.httpClient.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, 0, ErrTimeoutUnknown
		}
		return nil, 0, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == 418 {
		return body, resp.StatusCode, ErrRateLimited
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return body, resp.StatusCode, ErrAuthFailed
	}
	return body, resp.StatusCode, nil
}

func (b *BinanceAdapter) ValidateCredentials(ctx context.Context, creds Credentials) (string, bool, error) {
	if creds.APIKey == "" || creds.APISecret == "" {
		return "INVALID", false, ErrAuthFailed
	}

	raw, status, err := b.doSigned(ctx, creds, http.MethodGet, "/sapi/v1/account/apiRestrictions", nil)
	if err != nil {
		return "INVALID", false, err
	}
	if status >= 400 {
		return "INVALID", false, fmt.Errorf("binance apiRestrictions check failed: HTTP %d", status)
	}

	var perms struct {
		EnableReading       bool  `json:"enableReading"`
		EnableSpotAndMargin bool  `json:"enableSpotAndMarginTrading"`
		EnableWithdrawals   *bool `json:"enableWithdrawals"`
	}
	if err := json.Unmarshal(raw, &perms); err != nil {
		return "INVALID", false, fmt.Errorf("decode binance apiRestrictions: %w", err)
	}
	if perms.EnableWithdrawals == nil {
		return "UNKNOWN", false, nil
	}
	if *perms.EnableWithdrawals {
		return "WITHDRAWAL_ENABLED_REJECTED", false, ErrInvalidPermissions
	}
	if !perms.EnableReading {
		return "INVALID", true, ErrInvalidPermissions
	}
	if perms.EnableSpotAndMargin {
		return "READ_TRADE", true, nil
	}
	return "READ_ONLY", true, nil
}

func (b *BinanceAdapter) GetBalances(ctx context.Context, creds Credentials) ([]Balance, error) {
	raw, status, err := b.doSigned(ctx, creds, http.MethodGet, "/api/v3/account", nil)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("binance balance fetch failed: HTTP %d", status)
	}
	var parsed struct {
		Balances []struct {
			Asset  string `json:"asset"`
			Free   string `json:"free"`
			Locked string `json:"locked"`
		} `json:"balances"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	out := make([]Balance, 0)
	for _, bal := range parsed.Balances {
		avail, _ := decimal.NewFromString(bal.Free)
		locked, _ := decimal.NewFromString(bal.Locked)
		if avail.IsZero() && locked.IsZero() {
			continue
		}
		out = append(out, Balance{Asset: bal.Asset, Available: avail, Locked: locked})
	}
	return out, nil
}

func (b *BinanceAdapter) GetTicker(ctx context.Context, symbol string) (*Ticker, error) {
	native := strings.ReplaceAll(symbol, "/", "")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.baseURL+"/api/v3/ticker/bookTicker?symbol="+url.QueryEscape(native), nil)
	if err != nil {
		return nil, err
	}
	resp, err := b.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("binance ticker failed: HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		BidPrice string `json:"bidPrice"`
		AskPrice string `json:"askPrice"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}
	bid, _ := decimal.NewFromString(parsed.BidPrice)
	ask, _ := decimal.NewFromString(parsed.AskPrice)
	last := bid.Add(ask).Div(decimal.NewFromInt(2))
	return &Ticker{Symbol: symbol, LastPrice: last, BidPrice: bid, AskPrice: ask, Timestamp: time.Now().UTC()}, nil
}

func (b *BinanceAdapter) PlaceOrder(ctx context.Context, creds Credentials, req OrderRequest) (*OrderResponse, error) {
	if req.MarketType == "FUTURES" {
		return nil, ErrUnsupportedOperation
	}
	start := time.Now()
	params := url.Values{}
	params.Set("symbol", strings.ReplaceAll(req.Symbol, "/", ""))
	params.Set("side", req.Side)
	params.Set("type", req.OrderType)
	params.Set("quantity", req.Quantity.String())
	if req.ClientOrderID != "" {
		params.Set("newClientOrderId", req.ClientOrderID)
	}
	if req.OrderType == "LIMIT" && req.Price != nil {
		params.Set("price", req.Price.String())
		params.Set("timeInForce", "GTC")
	}

	raw, status, err := b.doSigned(ctx, creds, http.MethodPost, "/api/v3/order", params)
	ackMs := time.Since(start).Milliseconds()
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("%w: HTTP %d", ErrOrderRejected, status)
	}
	var parsed struct {
		OrderID            int64  `json:"orderId"`
		ClientOrderID      string `json:"clientOrderId"`
		Status             string `json:"status"`
		ExecutedQty        string `json:"executedQty"`
		CumulativeQuoteQty string `json:"cummulativeQuoteQty"`
		TransactTime       int64  `json:"transactTime"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("%w: decode binance order response", ErrTimeoutUnknown)
	}
	filled, _ := decimal.NewFromString(parsed.ExecutedQty)
	cumQuote, _ := decimal.NewFromString(parsed.CumulativeQuoteQty)
	avgPx := decimal.Zero
	if filled.GreaterThan(decimal.Zero) {
		avgPx = cumQuote.Div(filled)
	}
	return &OrderResponse{
		ExchangeOrderID: strconv.FormatInt(parsed.OrderID, 10),
		ClientOrderID:   parsed.ClientOrderID,
		Status:          normalizeBinanceStatus(parsed.Status),
		FilledQty:       filled,
		AvgFillPrice:    avgPx,
		AckLatencyMs:    ackMs,
		ExchangeTime:    time.UnixMilli(parsed.TransactTime).UTC(),
	}, nil
}

func (b *BinanceAdapter) GetOrderStatus(ctx context.Context, creds Credentials, symbol, exchangeOrderID, clientOrderID string) (*OrderResponse, error) {
	params := url.Values{}
	params.Set("symbol", strings.ReplaceAll(symbol, "/", ""))
	if exchangeOrderID != "" {
		params.Set("orderId", exchangeOrderID)
	} else if clientOrderID != "" {
		params.Set("origClientOrderId", clientOrderID)
	}
	raw, status, err := b.doSigned(ctx, creds, http.MethodGet, "/api/v3/order", params)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("binance order status failed: HTTP %d", status)
	}
	var parsed struct {
		OrderID            int64  `json:"orderId"`
		ClientOrderID      string `json:"clientOrderId"`
		Status             string `json:"status"`
		ExecutedQty        string `json:"executedQty"`
		CumulativeQuoteQty string `json:"cummulativeQuoteQty"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	filled, _ := decimal.NewFromString(parsed.ExecutedQty)
	cumQuote, _ := decimal.NewFromString(parsed.CumulativeQuoteQty)
	avgPx := decimal.Zero
	if filled.GreaterThan(decimal.Zero) {
		avgPx = cumQuote.Div(filled)
	}
	return &OrderResponse{
		ExchangeOrderID: strconv.FormatInt(parsed.OrderID, 10),
		ClientOrderID:   parsed.ClientOrderID,
		Status:          normalizeBinanceStatus(parsed.Status),
		FilledQty:       filled,
		AvgFillPrice:    avgPx,
		ExchangeTime:    time.Now().UTC(),
	}, nil
}

func (b *BinanceAdapter) GetOpenOrders(ctx context.Context, creds Credentials, symbol string) ([]OrderResponse, error) {
	params := url.Values{}
	if symbol != "" {
		params.Set("symbol", strings.ReplaceAll(symbol, "/", ""))
	}
	raw, status, err := b.doSigned(ctx, creds, http.MethodGet, "/api/v3/openOrders", params)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("binance open orders failed: HTTP %d", status)
	}
	var rows []struct {
		OrderID       int64  `json:"orderId"`
		ClientOrderID string `json:"clientOrderId"`
		Status        string `json:"status"`
		ExecutedQty   string `json:"executedQty"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	out := make([]OrderResponse, 0, len(rows))
	for _, r := range rows {
		filled, _ := decimal.NewFromString(r.ExecutedQty)
		out = append(out, OrderResponse{
			ExchangeOrderID: strconv.FormatInt(r.OrderID, 10),
			ClientOrderID:   r.ClientOrderID,
			Status:          normalizeBinanceStatus(r.Status),
			FilledQty:       filled,
			ExchangeTime:    time.Now().UTC(),
		})
	}
	return out, nil
}

func (b *BinanceAdapter) CancelOrder(ctx context.Context, creds Credentials, symbol, exchangeOrderID string) error {
	params := url.Values{}
	params.Set("symbol", strings.ReplaceAll(symbol, "/", ""))
	params.Set("orderId", exchangeOrderID)
	_, status, err := b.doSigned(ctx, creds, http.MethodDelete, "/api/v3/order", params)
	if err != nil {
		return err
	}
	if status >= 400 {
		return fmt.Errorf("binance cancel failed: HTTP %d", status)
	}
	return nil
}

func (b *BinanceAdapter) GetPositions(_ context.Context, _ Credentials, _ string) ([]Position, error) {
	return []Position{}, nil // Spot adapter holds asset balances rather than leveraged positions
}

func (b *BinanceAdapter) HealthCheck(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.baseURL+"/api/v3/ping", nil)
	if err != nil {
		return err
	}
	resp, err := b.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 500 {
		return fmt.Errorf("binance health check HTTP %d", resp.StatusCode)
	}
	return nil
}

func normalizeBinanceStatus(raw string) string {
	switch strings.ToUpper(raw) {
	case "FILLED":
		return "FILLED"
	case "PARTIALLY_FILLED":
		return "PARTIALLY_FILLED"
	case "REJECTED", "EXPIRED":
		return "REJECTED"
	case "CANCELED", "PENDING_CANCEL":
		return "CANCELLED"
	default:
		return "ACCEPTED"
	}
}
