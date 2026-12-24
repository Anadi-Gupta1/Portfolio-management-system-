package exchanges

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// MockFailureMode allows deterministic testing of partial fills, timeouts, rejections, and rate limits.
type MockFailureMode string

const (
	MockNormal      MockFailureMode = "NORMAL"
	MockPartialFill MockFailureMode = "PARTIAL_FILL"
	MockReject      MockFailureMode = "REJECT"
	MockTimeout     MockFailureMode = "TIMEOUT"
	MockRateLimit   MockFailureMode = "RATE_LIMIT"
)

// MockAdapter implements ExchangeAdapter for DEMO, PAPER, and automated test suites.
type MockAdapter struct {
	mu           sync.RWMutex
	code         string
	name         string
	prices       map[string]decimal.Decimal
	orders       map[string]OrderResponse
	failureByKey map[string]MockFailureMode
}

func NewMockAdapter(code, name string) *MockAdapter {
	return &MockAdapter{
		code: code,
		name: name,
		prices: map[string]decimal.Decimal{
			"BTC/USD":  decimal.NewFromFloat(94250.5),
			"ETH/USD":  decimal.NewFromFloat(3380.25),
			"SOL/USD":  decimal.NewFromFloat(188.4),
			"BTC/USDT": decimal.NewFromFloat(94250.50),
			"ETH/USDT": decimal.NewFromFloat(3380.25),
			"SOL/USDT": decimal.NewFromFloat(188.40),
			"BNB/USDT": decimal.NewFromFloat(645.10),
		},
		orders:       make(map[string]OrderResponse),
		failureByKey: make(map[string]MockFailureMode),
	}
}

func (m *MockAdapter) SetFailureMode(apiKey string, mode MockFailureMode) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failureByKey[apiKey] = mode
}

func (m *MockAdapter) Code() string { return m.code }
func (m *MockAdapter) Name() string { return m.name }

func (m *MockAdapter) Capabilities() Capabilities {
	return Capabilities{
		SupportsSpot:           m.code != DeltaIndia,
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

func (m *MockAdapter) ValidateCredentials(_ context.Context, creds Credentials) (string, bool, error) {
	if creds.APIKey == "" {
		return "INVALID", false, ErrAuthFailed
	}
	return "READ_TRADE", true, nil
}

func (m *MockAdapter) GetBalances(_ context.Context, _ Credentials) ([]Balance, error) {
	return []Balance{
		{Asset: SettlementAsset(m.code), Available: decimal.NewFromFloat(25000.00), Locked: decimal.NewFromFloat(1200.00)},
		{Asset: "BTC", Available: decimal.NewFromFloat(0.25), Locked: decimal.Zero},
	}, nil
}

func (m *MockAdapter) GetTicker(_ context.Context, symbol string) (*Ticker, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	px, ok := m.prices[symbol]
	if !ok {
		px = decimal.NewFromFloat(100.00)
	}
	return &Ticker{
		Symbol:    symbol,
		LastPrice: px,
		BidPrice:  px.Sub(decimal.NewFromFloat(0.5)),
		AskPrice:  px.Add(decimal.NewFromFloat(0.5)),
		Timestamp: time.Now().UTC(),
	}, nil
}

func (m *MockAdapter) PlaceOrder(ctx context.Context, creds Credentials, req OrderRequest) (*OrderResponse, error) {
	start := time.Now()

	m.mu.Lock()
	defer m.mu.Unlock()

	// Idempotency check by ClientOrderID
	if existing, ok := m.orders[req.ClientOrderID]; ok && req.ClientOrderID != "" {
		return &existing, nil
	}

	mode := m.failureByKey[creds.APIKey]
	switch mode {
	case MockReject:
		return nil, fmt.Errorf("%w: simulated exchange rejection", ErrOrderRejected)
	case MockTimeout:
		// Simulate order actually reaching the exchange before response times out
		px := m.prices[req.Symbol]
		if px.IsZero() {
			px = decimal.NewFromFloat(100.0)
		}
		m.orders[req.ClientOrderID] = OrderResponse{
			ExchangeOrderID: "sim-" + uuid.NewString()[:8],
			ClientOrderID:   req.ClientOrderID,
			Status:          "FILLED",
			FilledQty:       req.Quantity,
			AvgFillPrice:    px,
			FeeAmount:       req.Quantity.Mul(px).Mul(decimal.NewFromFloat(0.0005)),
			FeeAsset:        SettlementAsset(m.code),
			ExchangeTime:    time.Now().UTC(),
		}
		return nil, ErrTimeoutUnknown
	case MockRateLimit:
		return nil, ErrRateLimited
	}

	select {
	case <-ctx.Done():
		return nil, ErrTimeoutUnknown
	case <-time.After(12 * time.Millisecond):
	}

	px := m.prices[req.Symbol]
	if px.IsZero() {
		px = decimal.NewFromFloat(100.00)
	}
	if req.Price != nil && req.Price.GreaterThan(decimal.Zero) {
		px = *req.Price
	}

	filledQty := req.Quantity
	status := "FILLED"
	if mode == MockPartialFill {
		filledQty = req.Quantity.Mul(decimal.NewFromFloat(0.6))
		status = "PARTIALLY_FILLED"
	}

	fee := filledQty.Mul(px).Mul(decimal.NewFromFloat(0.0005))
	resp := OrderResponse{
		ExchangeOrderID: "sim-" + uuid.NewString()[:8],
		ClientOrderID:   req.ClientOrderID,
		Status:          status,
		FilledQty:       filledQty,
		AvgFillPrice:    px,
		FeeAmount:       fee,
		FeeAsset:        SettlementAsset(m.code),
		AckLatencyMs:    time.Since(start).Milliseconds(),
		ExchangeTime:    time.Now().UTC(),
	}
	if req.ClientOrderID != "" {
		m.orders[req.ClientOrderID] = resp
	}
	return &resp, nil
}

func (m *MockAdapter) GetOrderStatus(_ context.Context, _ Credentials, _ string, _ string, clientOrderID string) (*OrderResponse, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if ord, ok := m.orders[clientOrderID]; ok {
		return &ord, nil
	}
	return nil, fmt.Errorf("order not found")
}

func (m *MockAdapter) GetOpenOrders(_ context.Context, _ Credentials, _ string) ([]OrderResponse, error) {
	return []OrderResponse{}, nil
}

func (m *MockAdapter) CancelOrder(_ context.Context, _ Credentials, _, _ string) error {
	return nil
}

func (m *MockAdapter) GetPositions(_ context.Context, _ Credentials, _ string) ([]Position, error) {
	return []Position{}, nil
}

func (m *MockAdapter) HealthCheck(_ context.Context) error {
	return nil
}
