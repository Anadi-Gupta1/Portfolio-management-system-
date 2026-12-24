package exchanges

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

var deltaClientID = regexp.MustCompile("^[a-zA-Z0-9_-]{1,32}$")

type deltaOrder struct {
	ID          int64
	Product     int64  `json:"product_id"`
	Client      string `json:"client_order_id"`
	Size        int64
	Remaining   *int64          `json:"unfilled_size"`
	Price       decimal.Decimal `json:"average_fill_price"`
	Fee         decimal.Decimal `json:"paid_commission"`
	State, Side string
	Reduce      bool `json:"reduce_only"`
}

func (o deltaOrder) response(s string, pid int64) (*OrderResponse, error) {
	if o.ID <= 0 || o.Product != pid || o.Size <= 0 || o.Remaining == nil || *o.Remaining < 0 || *o.Remaining > o.Size {
		return nil, ErrTimeoutUnknown
	}
	n := o.Size - *o.Remaining
	if n > 0 && !o.Price.IsPositive() {
		return nil, ErrTimeoutUnknown
	}
	status := "ACCEPTED"
	switch o.State {
	case "open", "pending":
		if n > 0 {
			status = "PARTIALLY_FILLED"
		}
	case "closed":
		if *o.Remaining != 0 {
			return nil, ErrTimeoutUnknown
		}
		status = "FILLED"
	case "cancelled":
		status = "CANCELLED"
	default:
		return nil, ErrTimeoutUnknown
	}
	return &OrderResponse{ExchangeOrderID: strconv.FormatInt(o.ID, 10), ClientOrderID: o.Client, Status: status, FilledQty: decimal.NewFromInt(n).Mul(deltaSpecs[s].unit), AvgFillPrice: o.Price, FeeAmount: o.Fee, FeeAsset: "USD"}, nil
}

func (a *DeltaIndiaAdapter) PlaceOrder(ctx context.Context, c Credentials, r OrderRequest) (*OrderResponse, error) {
	if r.MarketType != "FUTURES" || (r.Side != "BUY" && r.Side != "SELL") || !deltaClientID.MatchString(r.ClientOrderID) {
		return nil, ErrOrderRejected
	}
	guard := r.DeltaProtection
	if guard == nil || guard.ProductID <= 0 || !guard.Price.IsPositive() || !time.Now().Before(guard.Expires) || (a.base != deltaTestnet && !a.approved(c.APIKey)) {
		return nil, ErrOrderRejected
	}
	if r.OrderType != "MARKET" && (r.OrderType != "LIMIT" || r.Price == nil || !r.Price.Equal(guard.Price)) {
		return nil, ErrOrderRejected
	}
	n, err := DeltaContracts(r.Symbol, "MARKET", r.Quantity, nil)
	if err != nil {
		return nil, err
	}
	pid := guard.ProductID
	side := strings.ToLower(r.Side)
	body := map[string]any{"product_id": pid, "size": n, "side": side, "order_type": "limit_order", "reduce_only": r.ReduceOnly, "client_order_id": r.ClientOrderID}
	body["limit_price"] = guard.Price.String()
	if r.OrderType == "MARKET" {
		body["time_in_force"] = "ioc"
	}
	var o deltaOrder
	start := time.Now()
	if err = a.call(ctx, &c, "POST", "/v2/orders", body, &o); err != nil {
		return nil, err
	}
	if o.Size != n || o.Client != r.ClientOrderID || o.Side != side || o.Reduce != r.ReduceOnly {
		return nil, ErrTimeoutUnknown
	}
	res, err := o.response(r.Symbol, pid)
	if err == nil {
		res.AckLatencyMs = time.Since(start).Milliseconds()
	}
	return res, err
}

func (a *DeltaIndiaAdapter) GetOrderStatus(ctx context.Context, c Credentials, s, id, client string) (*OrderResponse, error) {
	path := "/v2/orders/"
	if id != "" {
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil || n <= 0 {
			return nil, ErrOrderRejected
		}
		path += id
	} else if deltaClientID.MatchString(client) {
		path += "client_order_id/" + client
	} else {
		return nil, ErrOrderRejected
	}
	pid, err := a.lookupProduct(ctx, s, true, false)
	if err != nil {
		return nil, err
	}
	var o deltaOrder
	if err = a.call(ctx, &c, "GET", path, nil, &o); err != nil {
		return nil, err
	}
	if (id != "" && strconv.FormatInt(o.ID, 10) != id) || (client != "" && o.Client != client) {
		return nil, ErrTimeoutUnknown
	}
	return o.response(s, pid)
}

func (a *DeltaIndiaAdapter) GetOpenOrders(ctx context.Context, c Credentials, s string) ([]OrderResponse, error) {
	pid, err := a.lookupProduct(ctx, s, true, false)
	if err != nil {
		return nil, err
	}
	var rows []deltaOrder
	if err = a.call(ctx, &c, "GET", "/v2/orders?product_ids="+strconv.FormatInt(pid, 10)+"&page_size=100", nil, &rows); err != nil {
		return nil, err
	}
	if len(rows) >= 100 {
		return nil, ErrUnsupportedOperation
	}
	out := []OrderResponse{}
	for _, o := range rows {
		r, err := o.response(s, pid)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, nil
}

func (a *DeltaIndiaAdapter) CancelOrder(ctx context.Context, c Credentials, s, id string) error {
	if a.base != deltaTestnet && !a.approved(c.APIKey) {
		return ErrInvalidPermissions
	}
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n <= 0 {
		return ErrOrderRejected
	}
	pid, err := a.lookupProduct(ctx, s, true, false)
	if err != nil {
		return err
	}
	var o deltaOrder
	if err = a.call(ctx, &c, "DELETE", "/v2/orders", map[string]int64{"id": n, "product_id": pid}, &o); err != nil {
		return err
	}
	if o.ID != n || o.Product != pid || o.State != "cancelled" {
		return ErrTimeoutUnknown
	}
	return nil
}

func (a *DeltaIndiaAdapter) GetPositions(ctx context.Context, c Credentials, s string) ([]Position, error) {
	pid, err := a.lookupProduct(ctx, s, true, false)
	if err != nil {
		return nil, err
	}
	var row struct {
		Product int64 `json:"product_id"`
		Size    *int64
		Price   decimal.Decimal `json:"entry_price"`
	}
	if err = a.call(ctx, &c, "GET", "/v2/positions?product_id="+strconv.FormatInt(pid, 10), nil, &row); err != nil {
		return nil, err
	}
	if row.Product != pid || row.Size == nil {
		return nil, errDeltaResponse
	}
	if *row.Size == 0 {
		return []Position{}, nil
	}
	side := "LONG"
	if *row.Size < 0 {
		side = "SHORT"
	}
	return []Position{{PositionID: strconv.FormatInt(pid, 10), Symbol: s, MarketType: "FUTURES", Side: side, Quantity: decimal.NewFromInt(*row.Size).Abs().Mul(deltaSpecs[s].unit), EntryPrice: row.Price}}, nil
}
