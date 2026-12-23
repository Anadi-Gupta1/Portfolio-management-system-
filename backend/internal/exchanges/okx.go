package exchanges

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// OKXAdapter integrates with the official OKX V5 REST API
// (https://www.okx.com/docs-v5/en/).
type OKXAdapter struct {
	baseURL    string
	httpClient *http.Client
}

func NewOKXAdapter(baseURL string, timeout time.Duration) *OKXAdapter {
	if baseURL == "" {
		baseURL = "https://www.okx.com"
	}
	return &OKXAdapter{
		baseURL: strings.TrimRight(baseURL, "/"),
		httpClient: &http.Client{
			Timeout: timeout,
		},
	}
}

func (o *OKXAdapter) Code() string { return "okx" }
func (o *OKXAdapter) Name() string { return "OKX" }

func (o *OKXAdapter) Capabilities() Capabilities {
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

func (o *OKXAdapter) sign(secret, ts, method, requestPath, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + strings.ToUpper(method) + requestPath + body))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func (o *OKXAdapter) doSigned(ctx context.Context, creds Credentials, method, requestPath string, body any) ([]byte, int, error) {
	var bodyBytes []byte
	var err error
	if body != nil {
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
	}
	ts := time.Now().UTC().Format(time.RFC3339Nano)
	sig := o.sign(creds.APISecret, ts, method, requestPath, string(bodyBytes))

	req, err := http.NewRequestWithContext(ctx, method, o.baseURL+requestPath, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("OK-ACCESS-KEY", creds.APIKey)
	req.Header.Set("OK-ACCESS-SIGN", sig)
	req.Header.Set("OK-ACCESS-TIMESTAMP", ts)
	req.Header.Set("OK-ACCESS-PASSPHRASE", creds.Passphrase)

	resp, err := o.httpClient.Do(req)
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

func (o *OKXAdapter) ValidateCredentials(ctx context.Context, creds Credentials) (string, bool, error) {
	if creds.APIKey == "" || creds.APISecret == "" || creds.Passphrase == "" {
		return "INVALID", false, fmt.Errorf("%w: OKX requires api_key, api_secret, and passphrase", ErrAuthFailed)
	}
	raw, status, err := o.doSigned(ctx, creds, http.MethodGet, "/api/v5/account/config", nil)
	if err != nil {
		return "INVALID", false, err
	}
	if status >= 400 {
		return "INVALID", false, fmt.Errorf("okx account/config failed: HTTP %d", status)
	}
	var parsed struct {
		Code string `json:"code"`
		Msg  string `json:"msg"`
		Data []struct {
			Perm string `json:"perm"` // e.g. "read_only,trade" or "withdraw"
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "INVALID", false, err
	}
	if parsed.Code != "0" || len(parsed.Data) == 0 {
		return "INVALID", false, fmt.Errorf("okx auth rejected: %s", parsed.Msg)
	}
	perm := strings.ToLower(parsed.Data[0].Perm)
	if strings.Contains(perm, "withdraw") {
		return "WITHDRAWAL_ENABLED_REJECTED", false, ErrInvalidPermissions
	}
	if perm == "" {
		return "UNKNOWN", false, nil
	}
	if strings.Contains(","+perm+",", ",trade,") {
		return "READ_TRADE", true, nil
	}
	return "READ_ONLY", true, nil
}

func (o *OKXAdapter) GetBalances(ctx context.Context, creds Credentials) ([]Balance, error) {
	raw, status, err := o.doSigned(ctx, creds, http.MethodGet, "/api/v5/account/balance", nil)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("okx balance failed: HTTP %d", status)
	}
	var parsed struct {
		Code string `json:"code"`
		Data []struct {
			Details []struct {
				Ccy      string `json:"ccy"`
				AvailBal string `json:"availBal"`
				Frozen   string `json:"frozenBal"`
			} `json:"details"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	out := make([]Balance, 0)
	for _, acct := range parsed.Data {
		for _, d := range acct.Details {
			avail, _ := decimal.NewFromString(d.AvailBal)
			locked, _ := decimal.NewFromString(d.Frozen)
			if avail.IsZero() && locked.IsZero() {
				continue
			}
			out = append(out, Balance{Asset: d.Ccy, Available: avail, Locked: locked})
		}
	}
	return out, nil
}

func (o *OKXAdapter) GetTicker(ctx context.Context, symbol string) (*Ticker, error) {
	instID := strings.ReplaceAll(symbol, "/", "-")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.baseURL+"/api/v5/market/ticker?instId="+url.QueryEscape(instID), nil)
	if err != nil {
		return nil, err
	}
	resp, err := o.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var parsed struct {
		Data []struct {
			Last  string `json:"last"`
			BidPx string `json:"bidPx"`
			AskPx string `json:"askPx"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, err
	}
	if len(parsed.Data) == 0 {
		return nil, fmt.Errorf("okx ticker not found for %s", symbol)
	}
	d := parsed.Data[0]
	last, _ := decimal.NewFromString(d.Last)
	bid, _ := decimal.NewFromString(d.BidPx)
	ask, _ := decimal.NewFromString(d.AskPx)
	return &Ticker{Symbol: symbol, LastPrice: last, BidPrice: bid, AskPrice: ask, Timestamp: time.Now().UTC()}, nil
}

func (o *OKXAdapter) PlaceOrder(ctx context.Context, creds Credentials, req OrderRequest) (*OrderResponse, error) {
	start := time.Now()
	instID := strings.ReplaceAll(req.Symbol, "/", "-")
	tdMode := "cash"
	if req.MarketType == "FUTURES" {
		instID += "-SWAP"
		tdMode = "cross"
	}
	payload := map[string]any{
		"instId":     instID,
		"tdMode":     tdMode,
		"side":       strings.ToLower(req.Side),
		"ordType":    strings.ToLower(req.OrderType),
		"sz":         req.Quantity.String(),
		"clOrdId":    req.ClientOrderID,
		"reduceOnly": req.ReduceOnly,
	}
	if req.Price != nil && req.OrderType == "LIMIT" {
		payload["px"] = req.Price.String()
	}

	raw, status, err := o.doSigned(ctx, creds, http.MethodPost, "/api/v5/trade/order", payload)
	ackMs := time.Since(start).Milliseconds()
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("%w: HTTP %d", ErrOrderRejected, status)
	}
	var parsed struct {
		Code string `json:"code"`
		Msg  string `json:"msg"`
		Data []struct {
			OrdID   string `json:"ordId"`
			ClOrdID string `json:"clOrdId"`
			SCode   string `json:"sCode"`
			SMsg    string `json:"sMsg"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("%w: decode okx order response", ErrTimeoutUnknown)
	}
	if parsed.Code != "0" || len(parsed.Data) == 0 || parsed.Data[0].SCode != "0" {
		msg := parsed.Msg
		if len(parsed.Data) > 0 && parsed.Data[0].SMsg != "" {
			msg = parsed.Data[0].SMsg
		}
		return nil, fmt.Errorf("%w: %s", ErrOrderRejected, msg)
	}
	return &OrderResponse{
		ExchangeOrderID: parsed.Data[0].OrdID,
		ClientOrderID:   parsed.Data[0].ClOrdID,
		Status:          "ACCEPTED",
		AckLatencyMs:    ackMs,
		ExchangeTime:    time.Now().UTC(),
	}, nil
}

func (o *OKXAdapter) GetOrderStatus(ctx context.Context, creds Credentials, symbol, exchangeOrderID, clientOrderID string) (*OrderResponse, error) {
	q := url.Values{}
	q.Set("instId", strings.ReplaceAll(symbol, "/", "-"))
	if exchangeOrderID != "" {
		q.Set("ordId", exchangeOrderID)
	} else if clientOrderID != "" {
		q.Set("clOrdId", clientOrderID)
	}
	raw, status, err := o.doSigned(ctx, creds, http.MethodGet, "/api/v5/trade/order?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("okx order status failed: HTTP %d", status)
	}
	var parsed struct {
		Data []struct {
			OrdID     string `json:"ordId"`
			ClOrdID   string `json:"clOrdId"`
			State     string `json:"state"`
			AccFillSz string `json:"accFillSz"`
			AvgPx     string `json:"avgPx"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if len(parsed.Data) == 0 {
		return nil, fmt.Errorf("okx order not found")
	}
	d := parsed.Data[0]
	filled, _ := decimal.NewFromString(d.AccFillSz)
	avgPx, _ := decimal.NewFromString(d.AvgPx)
	return &OrderResponse{
		ExchangeOrderID: d.OrdID,
		ClientOrderID:   d.ClOrdID,
		Status:          normalizeOKXStatus(d.State),
		FilledQty:       filled,
		AvgFillPrice:    avgPx,
		ExchangeTime:    time.Now().UTC(),
	}, nil
}

func (o *OKXAdapter) GetOpenOrders(ctx context.Context, creds Credentials, symbol string) ([]OrderResponse, error) {
	path := "/api/v5/trade/orders-pending"
	if symbol != "" {
		path += "?instId=" + url.QueryEscape(strings.ReplaceAll(symbol, "/", "-"))
	}
	raw, status, err := o.doSigned(ctx, creds, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("okx open orders failed: HTTP %d", status)
	}
	var parsed struct {
		Data []struct {
			OrdID     string `json:"ordId"`
			ClOrdID   string `json:"clOrdId"`
			State     string `json:"state"`
			AccFillSz string `json:"accFillSz"`
			AvgPx     string `json:"avgPx"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	out := make([]OrderResponse, 0, len(parsed.Data))
	for _, d := range parsed.Data {
		filled, _ := decimal.NewFromString(d.AccFillSz)
		avgPx, _ := decimal.NewFromString(d.AvgPx)
		out = append(out, OrderResponse{
			ExchangeOrderID: d.OrdID,
			ClientOrderID:   d.ClOrdID,
			Status:          normalizeOKXStatus(d.State),
			FilledQty:       filled,
			AvgFillPrice:    avgPx,
			ExchangeTime:    time.Now().UTC(),
		})
	}
	return out, nil
}

func (o *OKXAdapter) CancelOrder(ctx context.Context, creds Credentials, symbol, exchangeOrderID string) error {
	_, status, err := o.doSigned(ctx, creds, http.MethodPost, "/api/v5/trade/cancel-order", map[string]string{
		"instId": strings.ReplaceAll(symbol, "/", "-"),
		"ordId":  exchangeOrderID,
	})
	if err != nil {
		return err
	}
	if status >= 400 {
		return fmt.Errorf("okx cancel failed: HTTP %d", status)
	}
	return nil
}

func (o *OKXAdapter) GetPositions(ctx context.Context, creds Credentials, symbol string) ([]Position, error) {
	path := "/api/v5/account/positions"
	if symbol != "" {
		path += "?instId=" + url.QueryEscape(strings.ReplaceAll(symbol, "/", "-")+"-SWAP")
	}
	raw, status, err := o.doSigned(ctx, creds, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	if status >= 400 {
		return nil, fmt.Errorf("okx positions failed: HTTP %d", status)
	}
	var parsed struct {
		Data []struct {
			InstID  string `json:"instId"`
			PosSide string `json:"posSide"`
			Pos     string `json:"pos"`
			AvgPx   string `json:"avgPx"`
			MarkPx  string `json:"markPx"`
			Upl     string `json:"upl"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	out := make([]Position, 0, len(parsed.Data))
	for _, p := range parsed.Data {
		qty, _ := decimal.NewFromString(p.Pos)
		if qty.IsZero() {
			continue
		}
		entry, _ := decimal.NewFromString(p.AvgPx)
		mark, _ := decimal.NewFromString(p.MarkPx)
		upl, _ := decimal.NewFromString(p.Upl)
		side := "LONG"
		if strings.EqualFold(p.PosSide, "short") || qty.IsNegative() {
			side = "SHORT"
		}
		out = append(out, Position{
			Symbol:        p.InstID,
			MarketType:    "FUTURES",
			Side:          side,
			Quantity:      qty.Abs(),
			EntryPrice:    entry,
			MarkPrice:     mark,
			UnrealizedPnL: upl,
		})
	}
	return out, nil
}

func (o *OKXAdapter) HealthCheck(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, o.baseURL+"/api/v5/public/time", nil)
	if err != nil {
		return err
	}
	resp, err := o.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 500 {
		return fmt.Errorf("okx health check HTTP %d", resp.StatusCode)
	}
	return nil
}

func normalizeOKXStatus(raw string) string {
	switch strings.ToLower(raw) {
	case "filled":
		return "FILLED"
	case "partially_filled":
		return "PARTIALLY_FILLED"
	case "canceled":
		return "CANCELLED"
	default:
		return "ACCEPTED"
	}
}
