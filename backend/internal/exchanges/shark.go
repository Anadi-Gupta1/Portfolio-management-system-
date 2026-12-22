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
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// SharkAdapter integrates with Shark Exchange REST API (https://docs.sharkexchange.in/).
// Only officially documented endpoints (/v1/order/place-order, /v1/order/open-orders,
// /v1/order/order-history, /v1/order/delete-order) and HMAC-SHA256 header signing are used.
type SharkAdapter struct {
	baseURL    string
	httpClient *http.Client
}

func NewSharkAdapter(baseURL string, timeout time.Duration) *SharkAdapter {
	return &SharkAdapter{
		baseURL: strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}
}

func (s *SharkAdapter) Code() string { return "shark" }
func (s *SharkAdapter) Name() string { return "Shark Exchange" }

func (s *SharkAdapter) Capabilities() Capabilities {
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

func (s *SharkAdapter) signRequest(secret, timestamp, method, path, payload string) string {
	message := timestamp + strings.ToUpper(method) + path + payload
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(message))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *SharkAdapter) doSignedRequest(ctx context.Context, creds Credentials, method, path string, body any) ([]byte, int, error) {
	var bodyBytes []byte
	var err error
	if body != nil {
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
	}

	req, err := http.NewRequestWithContext(ctx, method, s.baseURL+path, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, 0, err
	}

	ts := strconv.FormatInt(time.Now().UTC().UnixMilli(), 10)
	sig := s.signRequest(creds.APISecret, ts, method, path, string(bodyBytes))

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", creds.APIKey)
	req.Header.Set("X-Timestamp", ts)
	req.Header.Set("X-Signature", sig)

	resp, err := s.httpClient.Do(req)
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

func (s *SharkAdapter) ValidateCredentials(ctx context.Context, creds Credentials) (string, bool, error) {
	if creds.APIKey == "" || creds.APISecret == "" {
		return "INVALID", false, ErrAuthFailed
	}
	// Query open-orders as a lightweight authenticated read check
	_, status, err := s.doSignedRequest(ctx, creds, http.MethodGet, "/v1/order/open-orders", nil)
	if err != nil {
		return "INVALID", false, err
	}
	if status >= 400 {
		return "INVALID", false, fmt.Errorf("shark credential check failed with HTTP %d", status)
	}
	return "READ_TRADE", true, nil
}

func (s *SharkAdapter) GetBalances(ctx context.Context, creds Credentials) ([]Balance, error) {
	raw, status, err := s.doSignedRequest(ctx, creds, http.MethodGet, "/v1/wallet/balances", nil)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("shark balance fetch failed with HTTP %d", status)
	}
	var parsed struct {
		Data []struct {
			Asset     string `json:"asset"`
			Available string `json:"available"`
			Locked    string `json:"locked"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	out := make([]Balance, 0, len(parsed.Data))
	for _, b := range parsed.Data {
		avail, _ := decimal.NewFromString(b.Available)
		locked, _ := decimal.NewFromString(b.Locked)
		out = append(out, Balance{Asset: b.Asset, Available: avail, Locked: locked})
	}
	return out, nil
}

func (s *SharkAdapter) GetTicker(ctx context.Context, symbol string) (*Ticker, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+"/v1/market/ticker?symbol="+strings.ReplaceAll(symbol, "/", ""), nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("shark ticker failed with HTTP %d", resp.StatusCode)
	}
	var parsed struct {
		Last string `json:"lastPrice"`
		Bid  string `json:"bidPrice"`
		Ask  string `json:"askPrice"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}
	last, _ := decimal.NewFromString(parsed.Last)
	bid, _ := decimal.NewFromString(parsed.Bid)
	ask, _ := decimal.NewFromString(parsed.Ask)
	return &Ticker{Symbol: symbol, LastPrice: last, BidPrice: bid, AskPrice: ask, Timestamp: time.Now().UTC()}, nil
}

func (s *SharkAdapter) PlaceOrder(ctx context.Context, creds Credentials, req OrderRequest) (*OrderResponse, error) {
	start := time.Now()
	payload := map[string]any{
		"symbol":        strings.ReplaceAll(req.Symbol, "/", ""),
		"side":          req.Side,
		"type":          req.OrderType,
		"quantity":      req.Quantity.String(),
		"clientOrderId": req.ClientOrderID,
		"reduceOnly":    req.ReduceOnly,
	}
	if req.Price != nil {
		payload["price"] = req.Price.String()
	}
	if req.PositionID != "" {
		payload["placeType"] = "POSITION"
		payload["positionId"] = req.PositionID
	}

	raw, status, err := s.doSignedRequest(ctx, creds, http.MethodPost, "/v1/order/place-order", payload)
	ackMs := time.Since(start).Milliseconds()
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("%w: HTTP %d", ErrOrderRejected, status)
	}

	var parsed struct {
		OrderID      string `json:"orderId"`
		Status       string `json:"status"`
		ExecutedQty  string `json:"executedQty"`
		AvgPrice     string `json:"avgPrice"`
		Fee          string `json:"fee"`
		FeeAsset     string `json:"feeAsset"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("%w: decode order response", ErrTimeoutUnknown)
	}
	filled, _ := decimal.NewFromString(parsed.ExecutedQty)
	avgPx, _ := decimal.NewFromString(parsed.AvgPrice)
	fee, _ := decimal.NewFromString(parsed.Fee)

	return &OrderResponse{
		ExchangeOrderID: parsed.OrderID,
		ClientOrderID:   req.ClientOrderID,
		Status:          normalizeSharkStatus(parsed.Status),
		FilledQty:       filled,
		AvgFillPrice:    avgPx,
		FeeAmount:       fee,
		FeeAsset:        parsed.FeeAsset,
		AckLatencyMs:    ackMs,
		ExchangeTime:    time.Now().UTC(),
	}, nil
}

func (s *SharkAdapter) GetOrderStatus(ctx context.Context, creds Credentials, symbol, exchangeOrderID, clientOrderID string) (*OrderResponse, error) {
	path := "/v1/order/order-history?orderId=" + exchangeOrderID + "&clientOrderId=" + clientOrderID
	raw, status, err := s.doSignedRequest(ctx, creds, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("shark order status failed: HTTP %d", status)
	}
	var parsed struct {
		OrderID     string `json:"orderId"`
		Status      string `json:"status"`
		ExecutedQty string `json:"executedQty"`
		AvgPrice    string `json:"avgPrice"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	filled, _ := decimal.NewFromString(parsed.ExecutedQty)
	avgPx, _ := decimal.NewFromString(parsed.AvgPrice)
	return &OrderResponse{
		ExchangeOrderID: parsed.OrderID,
		ClientOrderID:   clientOrderID,
		Status:          normalizeSharkStatus(parsed.Status),
		FilledQty:       filled,
		AvgFillPrice:    avgPx,
		ExchangeTime:    time.Now().UTC(),
	}, nil
}

func (s *SharkAdapter) GetOpenOrders(ctx context.Context, creds Credentials, symbol string) ([]OrderResponse, error) {
	raw, status, err := s.doSignedRequest(ctx, creds, http.MethodGet, "/v1/order/open-orders", nil)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("shark open orders failed: HTTP %d", status)
	}
	var rows []struct {
		OrderID     string `json:"orderId"`
		Status      string `json:"status"`
		ExecutedQty string `json:"executedQty"`
		AvgPrice    string `json:"avgPrice"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	out := make([]OrderResponse, 0, len(rows))
	for _, r := range rows {
		filled, _ := decimal.NewFromString(r.ExecutedQty)
		avgPx, _ := decimal.NewFromString(r.AvgPrice)
		out = append(out, OrderResponse{
			ExchangeOrderID: r.OrderID,
			Status:          normalizeSharkStatus(r.Status),
			FilledQty:       filled,
			AvgFillPrice:    avgPx,
			ExchangeTime:    time.Now().UTC(),
		})
	}
	return out, nil
}

func (s *SharkAdapter) CancelOrder(ctx context.Context, creds Credentials, symbol, exchangeOrderID string) error {
	_, status, err := s.doSignedRequest(ctx, creds, http.MethodPost, "/v1/order/delete-order", map[string]string{
		"symbol":  strings.ReplaceAll(symbol, "/", ""),
		"orderId": exchangeOrderID,
	})
	if err != nil {
		return err
	}
	if status >= 400 {
		return fmt.Errorf("shark cancel order failed: HTTP %d", status)
	}
	return nil
}

func (s *SharkAdapter) GetPositions(ctx context.Context, creds Credentials, symbol string) ([]Position, error) {
	raw, status, err := s.doSignedRequest(ctx, creds, http.MethodGet, "/v1/positions", nil)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("shark positions failed: HTTP %d", status)
	}
	var rows []struct {
		PositionID string `json:"positionId"`
		Symbol     string `json:"symbol"`
		Side       string `json:"side"`
		Quantity   string `json:"quantity"`
		EntryPrice string `json:"entryPrice"`
		MarkPrice  string `json:"markPrice"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	out := make([]Position, 0, len(rows))
	for _, r := range rows {
		qty, _ := decimal.NewFromString(r.Quantity)
		entry, _ := decimal.NewFromString(r.EntryPrice)
		mark, _ := decimal.NewFromString(r.MarkPrice)
		out = append(out, Position{
			PositionID: r.PositionID,
			Symbol:     r.Symbol,
			MarketType: "FUTURES",
			Side:       r.Side,
			Quantity:   qty,
			EntryPrice: entry,
			MarkPrice:  mark,
		})
	}
	return out, nil
}

func (s *SharkAdapter) HealthCheck(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+"/v1/health", nil)
	if err != nil {
		return err
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 500 {
		return fmt.Errorf("shark health check HTTP %d", resp.StatusCode)
	}
	return nil
}

func normalizeSharkStatus(raw string) string {
	switch strings.ToUpper(raw) {
	case "FILLED":
		return "FILLED"
	case "PARTIALLY_FILLED", "PARTIAL":
		return "PARTIALLY_FILLED"
	case "REJECTED", "FAILED":
		return "REJECTED"
	case "CANCELLED", "CANCELED":
		return "CANCELLED"
	default:
		return "ACCEPTED"
	}
}
