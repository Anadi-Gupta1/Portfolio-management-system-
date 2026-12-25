package risk_test

import (
	"github.com/shopspring/decimal"
	"github.com/trading-platform/backend/internal/risk"
	"slices"
	"testing"
)

func TestEntryAndExitBoundaries(t *testing.T) {
	d := decimal.RequireFromString
	for _, tc := range []struct {
		name, reason string
		change       func(*risk.GlobalContext, *risk.AccountState, *risk.OrderCheckInput)
	}{
		{"exact limits", "", func(_ *risk.GlobalContext, a *risk.AccountState, o *risk.OrderCheckInput) {
			a.AvailableBalance = d("20000")
			a.CurrentOpenExposure = d("30000")
			price := d("20400")
			o.OrderType = "LIMIT"
			o.LimitPrice = &price
		}},
		{"zero", "INVALID_QUANTITY", func(_ *risk.GlobalContext, _ *risk.AccountState, o *risk.OrderCheckInput) { o.Quantity = decimal.Zero }},
		{"negative", "INVALID_QUANTITY", func(_ *risk.GlobalContext, _ *risk.AccountState, o *risk.OrderCheckInput) { o.Quantity = d("-1") }},
		{"no price", "MISSING_REFERENCE_PRICE", func(_ *risk.GlobalContext, _ *risk.AccountState, o *risk.OrderCheckInput) {
			o.ReferencePrice = decimal.Zero
		}},
		{"max size", "EXCEEDS_MAX_QTY_PER_TRADE", func(_ *risk.GlobalContext, _ *risk.AccountState, o *risk.OrderCheckInput) {
			o.Quantity = d("1.00000001")
		}},
		{"value", "EXCEEDS_MAX_ORDER_VALUE", func(_ *risk.GlobalContext, _ *risk.AccountState, o *risk.OrderCheckInput) {
			o.ReferencePrice = d("20000.0001")
		}},
		{"price deviation", "EXCEEDS_MAX_PRICE_DEVIATION", func(_ *risk.GlobalContext, _ *risk.AccountState, o *risk.OrderCheckInput) {
			price := d("19599.9999")
			o.OrderType = "LIMIT"
			o.LimitPrice = &price
		}},
		{"paused", "EXCHANGE_PAUSED", func(g *risk.GlobalContext, _ *risk.AccountState, _ *risk.OrderCheckInput) { g.ExchangePaused = true }},
		{"outage", "EXCHANGE_UNHEALTHY", func(g *risk.GlobalContext, _ *risk.AccountState, _ *risk.OrderCheckInput) { g.ExchangeHealthy = false }},
		{"insufficient", "INSUFFICIENT_AVAILABLE_BALANCE", func(_ *risk.GlobalContext, a *risk.AccountState, _ *risk.OrderCheckInput) {
			a.AvailableBalance = d("19999.9999")
		}},
		{"loss", "DAILY_LOSS_LIMIT_REACHED", func(_ *risk.GlobalContext, a *risk.AccountState, _ *risk.OrderCheckInput) {
			a.DailyRealizedLoss = d("2000")
		}},
		{"exposure", "EXCEEDS_MAX_OPEN_EXPOSURE", func(_ *risk.GlobalContext, a *risk.AccountState, _ *risk.OrderCheckInput) {
			a.CurrentOpenExposure = d("30000.01")
		}},
		{"positions", "MAX_OPEN_POSITIONS_REACHED", func(_ *risk.GlobalContext, a *risk.AccountState, _ *risk.OrderCheckInput) {
			a.CurrentOpenPositions = 10
		}},
		{"frequency", "MAX_TRADES_PER_DAY_REACHED", func(_ *risk.GlobalContext, a *risk.AccountState, _ *risk.OrderCheckInput) { a.TradesToday = 50 }},
		{"leverage", "EXCEEDS_MAX_LEVERAGE", func(_ *risk.GlobalContext, _ *risk.AccountState, o *risk.OrderCheckInput) { o.Leverage = 6 }},
		{"reduce while capped", "", func(_ *risk.GlobalContext, a *risk.AccountState, o *risk.OrderCheckInput) {
			o.ReduceOnly = true
			a.TradesToday = 50
			a.CurrentOpenPositions = 10
			a.DailyRealizedLoss = d("2500")
			a.AvailableBalance = decimal.Zero
		}},
		{"exit after revoke", "AUTOMATED_TRADING_DISABLED", func(_ *risk.GlobalContext, a *risk.AccountState, o *risk.OrderCheckInput) {
			o.ReduceOnly = true
			a.AutomatedTradingEnabled = false
		}},
		{"exit while stopped", "GLOBAL_EMERGENCY_STOP_ACTIVE", func(g *risk.GlobalContext, _ *risk.AccountState, o *risk.OrderCheckInput) {
			o.ReduceOnly = true
			g.GlobalEmergencyStop = true
		}},
		{"unknown permissions", "INSUFFICIENT_OR_UNSAFE_API_PERMISSIONS", func(_ *risk.GlobalContext, a *risk.AccountState, _ *risk.OrderCheckInput) {
			a.PermissionStatus = "UNKNOWN"
		}},
		{"wrong exchange", "EXCHANGE_NOT_ALLOWED", func(_ *risk.GlobalContext, _ *risk.AccountState, o *risk.OrderCheckInput) { o.ExchangeCode = "other" }},
		{"margin", "UNKNOWN_MARKET", func(_ *risk.GlobalContext, _ *risk.AccountState, o *risk.OrderCheckInput) { o.MarketType = "MARGIN" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, a := baseGlobal(), baseAccount()
			o := risk.OrderCheckInput{ExchangeCode: "shark", Symbol: "BTC/USDT", MarketType: "FUTURES", Side: "BUY", OrderType: "MARKET", Leverage: 5, Quantity: d("1"), ReferencePrice: d("20000")}
			tc.change(&g, &a, &o)
			r := risk.Validate(g, a, baseLimits(), o)
			if r.Passed != (tc.reason == "") || tc.reason != "" && !slices.Contains(r.FailedChecks, tc.reason) {
				t.Fatal(r)
			}
		})
	}
}
