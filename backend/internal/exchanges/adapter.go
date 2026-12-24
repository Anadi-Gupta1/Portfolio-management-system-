package exchanges

import (
	"context"
	"errors"
	"time"

	"github.com/shopspring/decimal"
)

var (
	ErrUnsupportedOperation = errors.New("operation not supported by exchange adapter")
	ErrTimeoutUnknown       = errors.New("order submission timed out; exchange state unknown, reconciliation required")
	ErrRateLimited          = errors.New("exchange rate limit exceeded")
	ErrInsufficientBalance  = errors.New("insufficient account balance")
	ErrInvalidPermissions   = errors.New("api key permissions insufficient or withdrawal enabled")
	ErrAuthFailed           = errors.New("exchange api authentication failed")
	ErrOrderRejected        = errors.New("order rejected by exchange")
	ErrAdapterPaused        = errors.New("exchange adapter is currently paused")
)

type Credentials struct {
	APIKey     string
	APISecret  string
	Passphrase string
}

type Capabilities struct {
	SupportsSpot           bool `json:"supports_spot"`
	SupportsFutures        bool `json:"supports_futures"`
	SupportsMargin         bool `json:"supports_margin"`
	SupportsMarketOrders   bool `json:"supports_market_orders"`
	SupportsLimitOrders    bool `json:"supports_limit_orders"`
	SupportsReduceOnly     bool `json:"supports_reduce_only"`
	SupportsClientOrderID  bool `json:"supports_client_order_id"`
	SupportsPrivateWS      bool `json:"supports_private_ws"`
	SupportsFundingHistory bool `json:"supports_funding_history"`
}

type Balance struct {
	Unavailable bool            `json:"unavailable,omitempty"`
	Asset       string          `json:"asset"`
	Available   decimal.Decimal `json:"available"`
	Locked      decimal.Decimal `json:"locked"`
}

type Ticker struct {
	Symbol    string          `json:"symbol"`
	LastPrice decimal.Decimal `json:"last_price"`
	BidPrice  decimal.Decimal `json:"bid_price"`
	AskPrice  decimal.Decimal `json:"ask_price"`
	Timestamp time.Time       `json:"timestamp"`
}

type OrderRequest struct {
	DeltaProtection *DeltaProtection
	ClientOrderID   string
	Symbol          string
	MarketType      string // SPOT | FUTURES
	Side            string // BUY | SELL
	OrderType       string // MARKET | LIMIT
	Quantity        decimal.Decimal
	Price           *decimal.Decimal
	ReduceOnly      bool
	PositionID      string // Used by Shark Exchange when closing an existing position (placeType=POSITION)
}

type OrderResponse struct {
	ExchangeOrderID string          `json:"exchange_order_id"`
	ClientOrderID   string          `json:"client_order_id"`
	Status          string          `json:"status"` // ACCEPTED | PARTIALLY_FILLED | FILLED | REJECTED
	FilledQty       decimal.Decimal `json:"filled_qty"`
	AvgFillPrice    decimal.Decimal `json:"avg_fill_price"`
	FeeAmount       decimal.Decimal `json:"fee_amount"`
	FeeAsset        string          `json:"fee_asset"`
	AckLatencyMs    int64           `json:"ack_latency_ms"`
	ExchangeTime    time.Time       `json:"exchange_time"`
}

type Position struct {
	PositionID    string          `json:"position_id"`
	Symbol        string          `json:"symbol"`
	MarketType    string          `json:"market_type"`
	Side          string          `json:"side"` // LONG | SHORT
	Quantity      decimal.Decimal `json:"quantity"`
	EntryPrice    decimal.Decimal `json:"entry_price"`
	MarkPrice     decimal.Decimal `json:"mark_price"`
	UnrealizedPnL decimal.Decimal `json:"unrealized_pnl"`
}

type ExchangeAdapter interface {
	Code() string
	Name() string
	Capabilities() Capabilities
	ValidateCredentials(ctx context.Context, creds Credentials) (permissionStatus string, withdrawalDisabled bool, err error)
	GetBalances(ctx context.Context, creds Credentials) ([]Balance, error)
	GetTicker(ctx context.Context, symbol string) (*Ticker, error)
	PlaceOrder(ctx context.Context, creds Credentials, req OrderRequest) (*OrderResponse, error)
	GetOrderStatus(ctx context.Context, creds Credentials, symbol, exchangeOrderID, clientOrderID string) (*OrderResponse, error)
	GetOpenOrders(ctx context.Context, creds Credentials, symbol string) ([]OrderResponse, error)
	CancelOrder(ctx context.Context, creds Credentials, symbol, exchangeOrderID string) error
	GetPositions(ctx context.Context, creds Credentials, symbol string) ([]Position, error)
	HealthCheck(ctx context.Context) error
}
