package shark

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
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// ProductionOrigin is the exchange's documented API origin.
const ProductionOrigin = baseURL

var (
	ErrWalletRejected    = errors.New("Shark rejected the authenticated wallet check")
	ErrSubmissionUnknown = errors.New("Shark submission outcome is unknown; reconcile before another submission")
	orderIdentifier      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)
	marginIdentifier     = regexp.MustCompile(`^[A-Z0-9]{2,12}$`)
)

type Private struct {
	origin string
	key    string
	secret []byte
	client *http.Client
}

// NewPrivate binds credentials to one explicit HTTPS origin. The main
// Northstar server never instantiates this trading client.
func NewPrivate(origin, key, secret string) (*Private, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.Path != "" && u.Path != "/" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return nil, errors.New("Shark requires an explicit HTTPS API origin with no path or query")
	}
	if strings.TrimSpace(key) == "" || strings.TrimSpace(secret) == "" || strings.ContainsAny(key, "\r\n") {
		return nil, errors.New("Shark API key and secret are required")
	}
	return &Private{origin: strings.TrimSuffix(origin, "/"), key: key, secret: []byte(secret),
		client: &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

type Order struct {
	Symbol      string          `json:"symbol"`
	Side        string          `json:"side"`
	Kind        string          `json:"type"`
	MarginAsset string          `json:"margin_asset"`
	Quantity    decimal.Decimal `json:"quantity"`
	LimitPrice  decimal.Decimal `json:"limit_price"`
	ReduceOnly  bool            `json:"reduce_only"`
}

func (o Order) Validate() error {
	if !contract.MatchString(o.Symbol) || !marginIdentifier.MatchString(o.MarginAsset) {
		return errors.New("use an exchange contract symbol and margin asset")
	}
	if o.Side != "BUY" && o.Side != "SELL" {
		return errors.New("Shark side must be BUY or SELL")
	}
	if !decimalRange(o.Quantity) {
		return errors.New("Shark quantity must be a positive decimal of at most 18 decimal places")
	}
	switch o.Kind {
	case "MARKET":
		if !o.LimitPrice.IsZero() {
			return errors.New("market orders do not have a limit price")
		}
	case "LIMIT":
		if !decimalRange(o.LimitPrice) {
			return errors.New("a positive limit price is required")
		}
	default:
		return errors.New("Shark verification supports MARKET and LIMIT orders")
	}
	return nil
}

func decimalRange(d decimal.Decimal) bool {
	return d.IsPositive() && d.Exponent() >= -18 && d.Exponent() <= 18 && d.Cmp(decimal.New(1, 18)) <= 0
}

type Receipt struct {
	ClientOrderID string `json:"clientOrderId"`
}

type OrderStatus struct {
	ClientOrderID  string          `json:"clientOrderId"`
	Symbol         string          `json:"symbol"`
	Side           string          `json:"side"`
	Status         string          `json:"status"`
	FilledQuantity decimal.Decimal `json:"filledQty"`
	AveragePrice   decimal.Decimal `json:"avgPrice"`
}

func (c *Private) Place(ctx context.Context, order Order) (Receipt, error) {
	if err := order.Validate(); err != nil {
		return Receipt{}, err
	}
	form := struct {
		Timestamp   string      `json:"timestamp"`
		PlaceType   string      `json:"placeType"`
		Quantity    json.Number `json:"quantity"`
		Side        string      `json:"side"`
		Symbol      string      `json:"symbol"`
		Kind        string      `json:"type"`
		ReduceOnly  bool        `json:"reduceOnly"`
		MarginAsset string      `json:"marginAsset"`
		LimitPrice  json.Number `json:"price,omitempty"`
	}{
		Timestamp: timestamp(), PlaceType: "ORDER_FORM", Quantity: json.Number(order.Quantity.String()),
		Side: order.Side, Symbol: order.Symbol, Kind: order.Kind, ReduceOnly: order.ReduceOnly, MarginAsset: order.MarginAsset,
	}
	if order.Kind == "LIMIT" {
		form.LimitPrice = json.Number(order.LimitPrice.String())
	}
	payload, err := json.Marshal(form)
	if err != nil {
		return Receipt{}, errors.New("invalid Shark order request")
	}
	var result Receipt
	if err = c.call(ctx, http.MethodPost, "/v1/order/place-order", nil, payload, &result); err != nil {
		return Receipt{}, fmt.Errorf("%w: %v", ErrSubmissionUnknown, err)
	}
	if !orderIdentifier.MatchString(result.ClientOrderID) {
		return Receipt{}, ErrSubmissionUnknown
	}
	return result, nil
}

func (c *Private) Lookup(ctx context.Context, id string) (OrderStatus, error) {
	if !orderIdentifier.MatchString(id) {
		return OrderStatus{}, errors.New("a known Shark client order ID is required")
	}
	var result OrderStatus
	if err := c.call(ctx, http.MethodGet, "/v1/order/"+id, url.Values{"timestamp": {timestamp()}}, nil, &result); err != nil {
		return OrderStatus{}, err
	}
	if result.ClientOrderID != id || result.Status == "" || result.FilledQuantity.IsNegative() || result.AveragePrice.IsNegative() {
		return OrderStatus{}, errors.New("Shark lookup did not return a matching order status")
	}
	return result, nil
}

type Wallet struct {
	WalletBalance *decimal.Decimal `json:"walletBalance"`
	MarginBalance *decimal.Decimal `json:"marginBalance"`
	MarginAsset   string           `json:"marginAsset"`
}

func ReadProductionWallet(ctx context.Context, key, secret, marginAsset string) (Wallet, error) {
	client, err := NewPrivate(ProductionOrigin, key, secret)
	if err != nil {
		return Wallet{}, err
	}
	return client.FuturesWallet(ctx, marginAsset)
}

type httpStatusError int

func (e httpStatusError) Error() string { return fmt.Sprintf("Shark HTTP %d", e) }

func (c *Private) VerifyFuturesWallet(ctx context.Context, marginAsset string) error {
	_, err := c.FuturesWallet(ctx, marginAsset)
	return err
}

func (c *Private) FuturesWallet(ctx context.Context, marginAsset string) (Wallet, error) {
	if !marginIdentifier.MatchString(marginAsset) {
		return Wallet{}, errors.New("a Shark margin asset is required")
	}
	var result Wallet
	query := url.Values{"marginAsset": {marginAsset}, "timestamp": {timestamp()}}
	if err := c.call(ctx, http.MethodGet, "/v1/wallet/futures-wallet/details", query, nil, &result); err != nil {
		var status httpStatusError
		if errors.As(err, &status) {
			switch status {
			case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusUnprocessableEntity:
				return Wallet{}, ErrWalletRejected
			}
		}
		return Wallet{}, err
	}
	if result.WalletBalance == nil || result.MarginAsset != "" && result.MarginAsset != marginAsset {
		return Wallet{}, errors.New("Shark response did not include a matching futures wallet")
	}
	return result, nil
}

func timestamp() string { return strconv.FormatInt(time.Now().UnixMilli(), 10) }

func (c *Private) call(ctx context.Context, method, route string, query url.Values, payload []byte, out any) error {
	target := c.origin + route
	sign := payload
	if method == http.MethodGet {
		raw := query.Encode()
		target += "?" + raw
		sign = []byte(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(payload))
	if err != nil {
		return errors.New("invalid Shark API request")
	}
	mac := hmac.New(sha256.New, c.secret)
	mac.Write(sign)
	req.Header.Set("api-key", c.key)
	req.Header.Set("signature", hex.EncodeToString(mac.Sum(nil)))
	req.Header.Set("Accept", "application/json")
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json")
		req.GetBody = nil
	}
	response, err := c.client.Do(req)
	if err != nil {
		return errors.New("Shark transport failed")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return httpStatusError(response.StatusCode)
	}
	if err = decodeResponse(response.Body, out); err != nil {
		return err
	}
	return nil
}

func decodeResponse(body io.Reader, out any) error {
	const limit = 1 << 20
	payload, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil || len(payload) > limit || json.Unmarshal(payload, out) != nil {
		return errors.New("invalid Shark JSON response")
	}
	return nil
}

// Candidate is a recent order to compare with the saved attempt. A match on
// market, side, and time alone does not establish order identity.
type Candidate struct {
	ClientOrderID    string           `json:"clientOrderId"`
	Symbol           string           `json:"symbol"`
	Side             string           `json:"side"`
	Kind             string           `json:"type"`
	Status           string           `json:"status,omitempty"`
	CreatedAt        string           `json:"time,omitempty"`
	UpdatedAt        string           `json:"updatedAt,omitempty"`
	Price            *decimal.Decimal `json:"price,omitempty"`
	OrderAmount      *decimal.Decimal `json:"orderAmount,omitempty"`
	OriginalQuantity *decimal.Decimal `json:"origQty,omitempty"`
}

func (c *Private) Candidates(ctx context.Context, order Order, attempted time.Time) ([]Candidate, error) {
	if err := order.Validate(); err != nil {
		return nil, err
	}
	if attempted.IsZero() || attempted.After(time.Now().Add(5*time.Second)) {
		return nil, errors.New("invalid attempt timestamp")
	}
	result := make([]Candidate, 0)
	seen := make(map[string]bool)
	for _, route := range []string{"/v1/order/open-orders", "/v1/order/order-history"} {
		query := url.Values{
			"timestamp": {timestamp()}, "symbol": {order.Symbol}, "pageSize": {"100"}, "sortOrder": {"desc"},
			"startTimestamp": {strconv.FormatInt(attempted.Add(-30*time.Second).UnixMilli(), 10)},
			"endTimestamp":   {strconv.FormatInt(min(time.Now().UnixMilli(), attempted.Add(5*time.Minute).UnixMilli()), 10)},
		}
		var rows []Candidate
		if err := c.call(ctx, http.MethodGet, route, query, nil, &rows); err != nil {
			return nil, err
		}
		for _, row := range rows {
			if row.Symbol == order.Symbol && row.Side == order.Side && row.Kind == order.Kind &&
				orderIdentifier.MatchString(row.ClientOrderID) && !seen[row.ClientOrderID] {
				seen[row.ClientOrderID] = true
				result = append(result, row)
			}
		}
	}
	return result, nil
}
