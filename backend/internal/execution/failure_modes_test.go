package execution

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"github.com/trading-platform/backend/internal/exchanges"
)

type observedAdapter struct {
	*exchanges.MockAdapter
	submitted, lookedUp int
}

func (a *observedAdapter) PlaceOrder(ctx context.Context, c exchanges.Credentials, r exchanges.OrderRequest) (*exchanges.OrderResponse, error) {
	a.submitted++
	return a.MockAdapter.PlaceOrder(ctx, c, r)
}
func (a *observedAdapter) GetOrderStatus(ctx context.Context, c exchanges.Credentials, s, id, client string) (*exchanges.OrderResponse, error) {
	a.lookedUp++
	return a.MockAdapter.GetOrderStatus(ctx, c, s, id, client)
}

func TestDispatchFailureMatrix(t *testing.T) {
	for _, tc := range []struct {
		name             string
		mode             exchanges.MockFailureMode
		start, want      Status
		submits, lookups int
		filled           string
	}{
		{"normal", exchanges.MockNormal, StatusCLAIMED, StatusFILLED, 1, 0, "1"},
		{"partial", exchanges.MockPartialFill, StatusCLAIMED, StatusPARTIALLY_FILLED, 1, 0, "0.6"},
		{"rejected", exchanges.MockReject, StatusCLAIMED, StatusREJECTED, 1, 0, "0"},
		{"lost ack", exchanges.MockTimeout, StatusCLAIMED, StatusFILLED, 1, 1, "1"},
		{"throttled", exchanges.MockRateLimit, StatusCLAIMED, StatusRECONCILIATION_REQUIRED, 1, 1, "0"},
		{"uncertain on restart", exchanges.MockNormal, StatusSUBMITTING, StatusRECONCILIATION_REQUIRED, 0, 1, "0"},
		{"pending lookup", exchanges.MockNormal, StatusRECONCILIATION_REQUIRED, StatusRECONCILIATION_REQUIRED, 0, 1, "0"},
		{"revoked", exchanges.MockNormal, StatusCLAIMED, StatusREJECTED, 0, 0, "0"},
		{"missing key", exchanges.MockNormal, StatusCLAIMED, StatusFAILED, 0, 0, "0"},
		{"missing key on restart", exchanges.MockNormal, StatusSUBMITTING, StatusRECONCILIATION_REQUIRED, 0, 0, "0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &observedAdapter{MockAdapter: exchanges.NewMockAdapter("fixture", "local")}
			a.SetFailureMode("fixture", tc.mode)
			reg := exchanges.NewRegistry()
			reg.Register(a)
			p := NewWorkerPool(reg, slog.Default(), 1, 1, time.Second, nil)
			job := Job{Status: tc.start, ExchangeCode: "fixture", ClientOrderID: "id", Symbol: "BTC/USDT", Side: "BUY", Quantity: decimal.NewFromInt(1), Credentials: exchanges.Credentials{APIKey: "fixture"}}
			switch tc.name {
			case "revoked":
				job.BeforeSubmit = func(context.Context) error { return errors.New("revoked") }
			case "missing key", "missing key on restart":
				job.Resolve = func(context.Context) (exchanges.Credentials, error) {
					return exchanges.Credentials{}, errors.New("unavailable")
				}
			}
			result := p.executeOne(context.Background(), 0, job)
			if result.Status != tc.want || result.FilledQuantity.String() != tc.filled || a.submitted != tc.submits || a.lookedUp != tc.lookups || (result.DispatchedAt != nil) != (tc.submits > 0) {
				t.Fatalf("status %s filled %s submissions %d lookups %d", result.Status, result.FilledQuantity, a.submitted, a.lookedUp)
			}
		})
	}
}
