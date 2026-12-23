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

// SharkAdapter integrates with the official Shark Exchange REST API (https://docs.sharkexchange.in/).
// Authentication per official docs:
//   - Headers: `api-key`, `signature`, and `Content-Type: application/json` (for POST)
//   - GET requests: `timestamp` included in query parameters; HMAC-SHA256 hex digest computed over exact query string
//   - POST requests: `timestamp` included in compact JSON request body; HMAC-SHA256 hex digest computed over exact JSON body
type SharkAdapter struct {
	baseURL    string
	wsURL      string
	httpClient *http.Client
	nowFn      func() time.Time
}

func NewSharkAdapter(baseURL string, timeout time.Duration) *SharkAdapter {
	return &SharkAdapter{
		baseURL: strings.TrimRight(baseURL, "/"),
		wsURL:   "wss://fawss-uds.sharkexchange.in/auth-stream",
		httpClient: &http.Client{
			Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		nowFn: func() time.Time { return time.Now().UTC() },
	}
}

// SetClockForTesting overrides timestamp generation for deterministic signature tests.
func (s *SharkAdapter) SetClockForTesting(fn func() time.Time) {
	s.nowFn = fn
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
		SupportsClientOrderID:  false,
		SupportsPrivateWS:      true,
		SupportsFundingHistory: false,
	}
}

func computeHMACSHA256Hex(secret, data string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(data))
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *SharkAdapter) doSignedGET(ctx context.Context, creds Credentials, path string, params url.Values) ([]byte, int, error) {
	if params == nil {
		params = url.Values{}
	}
	params.Set("timestamp", strconv.FormatInt(s.nowFn().UnixMilli(), 10))
	queryStr := params.Encode()
	sig := computeHMACSHA256Hex(creds.APISecret, queryStr)

	fullURL := s.baseURL + path + "?" + queryStr
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("api-key", creds.APIKey)
	req.Header.Set("signature", sig)

	return s.execHTTP(req)
}

func (s *SharkAdapter) doSignedPOST(ctx context.Context, creds Credentials, path string, payload map[string]any) ([]byte, int, error) {
	return s.doSignedJSON(ctx, http.MethodPost, creds, path, payload)
}

func (s *SharkAdapter) doSignedPUT(ctx context.Context, creds Credentials, path string, payload map[string]any) ([]byte, int, error) {
	return s.doSignedJSON(ctx, http.MethodPut, creds, path, payload)
}

func (s *SharkAdapter) doSignedJSON(ctx context.Context, method string, creds Credentials, path string, payload map[string]any) ([]byte, int, error) {
	if payload == nil {
		payload = make(map[string]any)
	}
	// Official SharkExchange docs: timestamp: Date.now().toString()
	payload["timestamp"] = strconv.FormatInt(s.nowFn().UnixMilli(), 10)

	// json.Marshal produces compact JSON without extra whitespace (equivalent to separators=(',', ':'))
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, err
	}
	sig := computeHMACSHA256Hex(creds.APISecret, string(bodyBytes))

	req, err := http.NewRequestWithContext(ctx, method, s.baseURL+path, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("api-key", creds.APIKey)
	req.Header.Set("signature", sig)

	return s.execHTTP(req)
}

func (s *SharkAdapter) execHTTP(req *http.Request) ([]byte, int, error) {
	resp, err := s.httpClient.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, 0, ErrTimeoutUnknown
		}
		return nil, 0, err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}

	if resp.StatusCode == http.StatusTooManyRequests {
		return respBytes, resp.StatusCode, ErrRateLimited
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return respBytes, resp.StatusCode, ErrAuthFailed
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 || resp.StatusCode >= 500 || resp.StatusCode == 408 {
		return nil, resp.StatusCode, ErrTimeoutUnknown
	}
	return respBytes, resp.StatusCode, nil
}

// ValidateMasterReadCredentials verifies a Master Trader API key using read-only endpoints only,
// returning READ_ONLY so trading/withdrawal permissions are never required for the master listener.
func (s *SharkAdapter) ValidateMasterReadCredentials(ctx context.Context, creds Credentials) (string, bool, error) {
	if creds.APIKey == "" || creds.APISecret == "" {
		return "INVALID", false, ErrAuthFailed
	}
	raw, status, err := s.doSignedGET(ctx, creds, "/v1/order/open-orders", nil)
	if err != nil {
		return "INVALID", false, err
	}
	if status >= 400 {
		return "INVALID", false, fmt.Errorf("shark master credential check failed with HTTP %d", status)
	}
	if _, err := parseSharkOrderSnapshots(raw); err != nil {
		return "INVALID", false, ErrAuthFailed
	}
	return "READ_ONLY", false, nil
}

// CreateListenKey calls POST /v1/retail/listen-key with timestamp in the signed JSON body
// to obtain a listenKey for SharkExchange's authenticated Socket.IO /auth-stream/{listenKey} feed.
func (s *SharkAdapter) CreateListenKey(ctx context.Context, creds Credentials) (string, error) {
	raw, status, err := s.doSignedPOST(ctx, creds, "/v1/retail/listen-key", map[string]any{})
	if err != nil {
		return "", err
	}
	if status >= 400 {
		return "", fmt.Errorf("shark create listen-key failed: HTTP %d", status)
	}
	var parsed struct {
		ListenKey string `json:"listenkey"`
		AltKey    string `json:"listenKey"`
		Data      struct {
			ListenKey string `json:"listenkey"`
			AltKey    string `json:"listenKey"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", fmt.Errorf("decode shark listen-key: %w", err)
	}
	for _, k := range []string{parsed.ListenKey, parsed.AltKey, parsed.Data.ListenKey, parsed.Data.AltKey} {
		if k != "" {
			return k, nil
		}
	}
	return "", fmt.Errorf("shark listen-key missing in response")
}

// RenewListenKey calls PUT /v1/retail/listen-key to keep the authenticated stream alive
// (SharkExchange requires listenKey renewal at least once per hour).
func (s *SharkAdapter) RenewListenKey(ctx context.Context, creds Credentials, listenKey string) error {
	payload := map[string]any{}
	if listenKey != "" {
		payload["listenKey"] = listenKey
	}
	_, status, err := s.doSignedPUT(ctx, creds, "/v1/retail/listen-key", payload)
	if err != nil {
		return err
	}
	if status >= 400 {
		return fmt.Errorf("shark renew listen-key failed: HTTP %d", status)
	}
	return nil
}

// SharkOrderSnapshot represents a normalized order retrieved via REST reconciliation
// (/v1/order/open-orders or /v1/order/order-history).
type SharkOrderSnapshot struct {
	OrderID     string
	ClientOrdID string
	Symbol      string
	MarketType  string // SPOT | FUTURES
	Side        string // BUY | SELL
	OrderType   string // MARKET | LIMIT
	LimitPrice  *decimal.Decimal
	ReduceOnly  bool
	Status      string
	Quantity    decimal.Decimal
	FilledQty   decimal.Decimal
	AvgPrice    decimal.Decimal
	UpdatedAt   time.Time
}

func (s *SharkAdapter) GetOrderHistorySnapshots(ctx context.Context, creds Credentials, limit int) ([]SharkOrderSnapshot, error) {
	if limit <= 0 {
		limit = 50
	}
	params := url.Values{}
	params.Set("pageSize", strconv.Itoa(limit))
	raw, status, err := s.doSignedGET(ctx, creds, "/v1/order/order-history", params)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("shark order-history failed: HTTP %d", status)
	}
	return parseSharkOrderSnapshots(raw)
}

func (s *SharkAdapter) GetOpenOrderSnapshots(ctx context.Context, creds Credentials) ([]SharkOrderSnapshot, error) {
	raw, status, err := s.doSignedGET(ctx, creds, "/v1/order/open-orders", nil)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("shark open-orders failed: HTTP %d", status)
	}
	return parseSharkOrderSnapshots(raw)
}

func parseSharkOrderSnapshots(raw []byte) ([]SharkOrderSnapshot, error) {
	type rawOrder struct {
		OrderID       string      `json:"orderId"`
		ClientOrderID string      `json:"clientOrderId"`
		Symbol        string      `json:"symbol"`
		MarketType    string      `json:"marketType"`
		ProductType   string      `json:"productType"`
		Side          string      `json:"side"`
		Type          string      `json:"type"`
		PlaceType     string      `json:"placeType"`
		ReduceOnly    bool        `json:"reduceOnly"`
		Status        string      `json:"status"`
		Quantity      json.Number `json:"quantity"`
		Price         json.Number `json:"price"`
		ExecutedQty   json.Number `json:"executedQty"`
		FilledAmount  json.Number `json:"filledAmount"`
		AvgPrice      json.Number `json:"avgPrice"`
		UpdatedAt     int64       `json:"updateTime"`
	}
	var rows []rawOrder
	if err := json.Unmarshal(raw, &rows); err != nil {
		var wrapped struct {
			Data []rawOrder `json:"data"`
		}
		if err2 := json.Unmarshal(raw, &wrapped); err2 != nil {
			return nil, err
		}
		rows = wrapped.Data
	}
	if rows == nil {
		return nil, ErrAuthFailed
	}
	out := make([]SharkOrderSnapshot, 0, len(rows))
	for _, r := range rows {
		if r.OrderID == "" {
			r.OrderID = r.ClientOrderID
		}
		if r.ExecutedQty == "" {
			r.ExecutedQty = r.FilledAmount
		}
		qty, _ := decimal.NewFromString(string(r.Quantity))
		filled, _ := decimal.NewFromString(string(r.ExecutedQty))
		avgPx, _ := decimal.NewFromString(string(r.AvgPrice))
		var limitPx *decimal.Decimal
		if r.Price != "" {
			if p, pErr := decimal.NewFromString(string(r.Price)); pErr == nil && p.GreaterThan(decimal.Zero) {
				limitPx = &p
			}
		}
		ts := time.Now().UTC()
		if r.UpdatedAt > 0 {
			ts = time.UnixMilli(r.UpdatedAt).UTC()
		}
		mkt := NormalizeSharkMarketType(r.MarketType, r.ProductType, r.PlaceType)
		out = append(out, SharkOrderSnapshot{
			OrderID:     r.OrderID,
			ClientOrdID: r.ClientOrderID,
			Symbol:      NormalizeSharkSymbol(r.Symbol),
			MarketType:  mkt,
			Side:        strings.ToUpper(r.Side),
			OrderType:   strings.ToUpper(r.Type),
			LimitPrice:  limitPx,
			ReduceOnly:  r.ReduceOnly || strings.EqualFold(r.PlaceType, "POSITION"),
			Status:      normalizeSharkStatus(r.Status),
			Quantity:    qty,
			FilledQty:   filled,
			AvgPrice:    avgPx,
			UpdatedAt:   ts,
		})
	}
	return out, nil
}

// NormalizeSharkSymbol converts native Shark symbols (e.g. "BTCUSDT" or "BTC-USDT") into "BTC/USDT".
func NormalizeSharkSymbol(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, "-", "/")
	if strings.Contains(s, "/") {
		return s
	}
	for _, quote := range []string{"USDT", "INR", "USDC", "BTC", "ETH"} {
		if strings.HasSuffix(s, quote) && len(s) > len(quote) {
			return strings.TrimSuffix(s, quote) + "/" + quote
		}
	}
	return s
}

// NormalizeSharkMarketType normalizes SharkExchange market/product types strictly.
// Never silently defaults unknown market types to SPOT.
func NormalizeSharkMarketType(marketType, productType, placeType string) string {
	for _, v := range []string{marketType, productType} {
		u := strings.ToUpper(strings.TrimSpace(v))
		if u == "SPOT" {
			return "SPOT"
		}
		if u == "FUTURES" || u == "PERPETUAL" || u == "CONTRACT" || u == "LINEAR" {
			return "FUTURES"
		}
	}
	if strings.EqualFold(placeType, "POSITION") {
		return "FUTURES"
	}
	return "UNKNOWN"
}

// ValidateCredentials verifies API key/secret authentication against SharkExchange.
// Because GET /v1/order/open-orders only proves READ access and SharkExchange does not expose
// a dedicated trading/withdrawal permission metadata endpoint, this method returns "UNKNOWN"
// and withdrawalDisabled=false so automated trading remains blocked until an operator verifies
// permissions or a verified permission endpoint is available.
func (s *SharkAdapter) ValidateCredentials(ctx context.Context, creds Credentials) (string, bool, error) {
	if creds.APIKey == "" || creds.APISecret == "" {
		return "INVALID", false, ErrAuthFailed
	}
	raw, status, err := s.doSignedGET(ctx, creds, "/v1/order/open-orders", nil)
	if err != nil {
		return "INVALID", false, err
	}
	if status >= 400 {
		return "INVALID", false, fmt.Errorf("shark credential check failed with HTTP %d", status)
	}
	if _, err := parseSharkOrderSnapshots(raw); err != nil {
		return "INVALID", false, ErrAuthFailed
	}
	return "UNKNOWN", false, nil
}

func (s *SharkAdapter) GetBalances(ctx context.Context, creds Credentials) ([]Balance, error) {
	raw, status, err := s.doSignedGET(ctx, creds, "/v1/wallet/futures-wallet/details", url.Values{"marginAsset": {"USDT"}})
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("shark balance fetch failed with HTTP %d", status)
	}
	var wallet struct {
		MarginAsset      string
		WalletBalance    *decimal.Decimal
		AvailableBalance *decimal.Decimal
		LockedBalance    decimal.Decimal
	}
	if json.Unmarshal(raw, &wallet) != nil || wallet.MarginAsset != "USDT" || (wallet.AvailableBalance == nil && wallet.WalletBalance == nil) || (wallet.AvailableBalance != nil && wallet.AvailableBalance.IsNegative()) {
		return nil, ErrUnsupportedOperation
	}
	if wallet.AvailableBalance == nil {
		return []Balance{{Asset: wallet.MarginAsset, Unavailable: true, Locked: wallet.LockedBalance}}, nil
	}
	return []Balance{{Asset: wallet.MarginAsset, Available: *wallet.AvailableBalance, Locked: wallet.LockedBalance}}, nil
}

func (s *SharkAdapter) GetTicker(ctx context.Context, symbol string) (*Ticker, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+"/v1/market/ticker?symbol="+url.QueryEscape(strings.ReplaceAll(symbol, "/", "")), nil)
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
	return &Ticker{Symbol: symbol, LastPrice: last, BidPrice: bid, AskPrice: ask, Timestamp: s.nowFn()}, nil
}

func (s *SharkAdapter) PlaceOrder(ctx context.Context, creds Credentials, req OrderRequest) (*OrderResponse, error) {
	if req.OrderType == "LIMIT" && (req.Price == nil || req.Price.LessThanOrEqual(decimal.Zero)) {
		return nil, fmt.Errorf("%w: LIMIT order requires positive limit price", ErrOrderRejected)
	}
	start := time.Now()
	payload := map[string]any{
		"symbol":   strings.ReplaceAll(req.Symbol, "/", ""),
		"side":     req.Side,
		"type":     req.OrderType,
		"quantity": json.Number(req.Quantity.String()), "placeType": "ORDER_FORM", "marginAsset": "USDT",
		"reduceOnly": req.ReduceOnly,
	}
	if req.Price != nil {
		payload["price"] = json.Number(req.Price.String())
	}
	if req.PositionID != "" {
		payload["placeType"] = "POSITION"
		payload["positionId"] = req.PositionID
	}

	raw, status, err := s.doSignedPOST(ctx, creds, "/v1/order/place-order", payload)
	ackMs := time.Since(start).Milliseconds()
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("%w: HTTP %d", ErrOrderRejected, status)
	}

	resp, err := parseOrder(raw, req.ClientOrderID)
	if err != nil {
		return nil, err
	}
	resp.AckLatencyMs = ackMs
	return resp, nil
}

func parseOrder(raw []byte, local string) (*OrderResponse, error) {
	var v struct {
		ID           string `json:"clientOrderId"`
		LegacyID     string `json:"orderId"`
		Status       string
		Filled       decimal.Decimal `json:"filledAmount"`
		LegacyFilled decimal.Decimal `json:"executedQty"`
		Avg          decimal.Decimal `json:"avgPrice"`
		Fee          decimal.Decimal
		FeeAsset     string
		Time         int64
	}
	if json.Unmarshal(raw, &v) != nil {
		return nil, ErrTimeoutUnknown
	}
	if v.ID == "" {
		v.ID = v.LegacyID
	}
	if v.Filled.IsZero() {
		v.Filled = v.LegacyFilled
	}
	status := normalizeSharkStatus(v.Status)
	if v.ID == "" || status == "UNKNOWN" || v.Filled.IsNegative() || ((status == "FILLED" || status == "PARTIALLY_FILLED") && (!v.Filled.IsPositive() || !v.Avg.IsPositive())) {
		return nil, ErrTimeoutUnknown
	}
	out := &OrderResponse{ExchangeOrderID: v.ID, ClientOrderID: local, Status: status, FilledQty: v.Filled, AvgFillPrice: v.Avg, FeeAmount: v.Fee, FeeAsset: v.FeeAsset}
	if v.Time > 0 {
		out.ExchangeTime = time.UnixMilli(v.Time).UTC()
	}
	return out, nil
}

func (s *SharkAdapter) GetOrderStatus(ctx context.Context, creds Credentials, symbol, exchangeOrderID, clientOrderID string) (*OrderResponse, error) {
	if exchangeOrderID == "" || strings.ContainsAny(exchangeOrderID, "/?#") || exchangeOrderID == "." || exchangeOrderID == ".." {
		return nil, ErrTimeoutUnknown
	}
	raw, status, err := s.doSignedGET(ctx, creds, "/v1/order/"+url.PathEscape(exchangeOrderID), nil)
	if err != nil || status != 200 {
		return nil, ErrTimeoutUnknown
	}
	resp, err := parseOrder(raw, clientOrderID)
	if err != nil || resp.ExchangeOrderID != exchangeOrderID {
		return nil, ErrTimeoutUnknown
	}
	return resp, nil
}

func (s *SharkAdapter) GetOpenOrders(ctx context.Context, creds Credentials, symbol string) ([]OrderResponse, error) {
	params := url.Values{}
	if symbol != "" {
		params.Set("symbol", strings.ReplaceAll(symbol, "/", ""))
	}
	raw, status, err := s.doSignedGET(ctx, creds, "/v1/order/open-orders", params)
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
		filled, _ := decimal.NewFromString(string(r.ExecutedQty))
		avgPx, _ := decimal.NewFromString(string(r.AvgPrice))
		out = append(out, OrderResponse{
			ExchangeOrderID: r.OrderID,
			Status:          normalizeSharkStatus(r.Status),
			FilledQty:       filled,
			AvgFillPrice:    avgPx,
			ExchangeTime:    s.nowFn(),
		})
	}
	return out, nil
}

func (s *SharkAdapter) CancelOrder(ctx context.Context, creds Credentials, symbol, exchangeOrderID string) error {
	raw, status, err := s.doSignedPOST(ctx, creds, "/v1/order/delete-order", map[string]any{
		"symbol":  strings.ReplaceAll(symbol, "/", ""),
		"orderId": exchangeOrderID,
	})
	if err != nil {
		return err
	}
	if status >= 400 {
		return fmt.Errorf("shark cancel order failed: HTTP %d", status)
	}
	confirmation, err := parseOrder(raw, "")
	if err != nil || confirmation.Status != "CANCELLED" || confirmation.ExchangeOrderID != exchangeOrderID {
		return ErrTimeoutUnknown
	}
	return nil
}

func (s *SharkAdapter) GetPositions(ctx context.Context, creds Credentials, symbol string) ([]Position, error) {
	params := url.Values{}
	if symbol != "" {
		params.Set("symbol", strings.ReplaceAll(symbol, "/", ""))
	}
	raw, status, err := s.doSignedGET(ctx, creds, "/v1/positions", params)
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
		qty, _ := decimal.NewFromString(string(r.Quantity))
		entry, _ := decimal.NewFromString(r.EntryPrice)
		mark, _ := decimal.NewFromString(r.MarkPrice)
		out = append(out, Position{
			PositionID: r.PositionID,
			Symbol:     NormalizeSharkSymbol(r.Symbol),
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
	case "ACCEPTED", "NEW", "OPEN", "PENDING":
		return "ACCEPTED"
	default:
		return "UNKNOWN"
	}
}
