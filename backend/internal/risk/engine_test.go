package risk_test

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/trading-platform/backend/internal/risk"
)

func baseGlobal() risk.GlobalContext {
	return risk.GlobalContext{GlobalEmergencyStop: false, ExchangePaused: false, ExchangeHealthy: true}
}

func baseAccount() risk.AccountState {
	return risk.AccountState{
		AccountID:               "acct-01",
		AccountEnabled:          true,
		ConnectionHealthy:       true,
		CopyAuthorized:          true,
		PermissionStatus:        "READ_TRADE",
		WithdrawalDisabled:      true,
		AutomatedTradingEnabled: true,
		CopyBuy:                 true,
		CopySell:                true,
		CopyExit:                true,
		AllowSpot:               true,
		AllowDerivatives:        true,
		AvailableBalance:        decimal.NewFromFloat(25000),
		CurrentOpenExposure:     decimal.NewFromFloat(5000),
		DailyRealizedLoss:       decimal.NewFromFloat(100),
		CurrentOpenPositions:    2,
		TradesToday:             5,
	}
}

func baseLimits() risk.RiskLimits {
	return risk.RiskLimits{
		RiskProtectionEnabled: true,
		MaxQtyPerTrade:        decimal.NewFromFloat(1.0),
		MaxOrderValueUSDT:     decimal.NewFromFloat(20000),
		MaxOpenExposureUSDT:   decimal.NewFromFloat(50000),
		MaxDailyLossUSDT:      decimal.NewFromFloat(2000),
		MaxOpenPositions:      10,
		MaxTradesPerDay:       50,
		MaxPriceDeviationPct:  decimal.NewFromFloat(2.0),
		MaxLeverage:           5,
		AllowedSymbols:        []string{"BTC/USDT", "ETH/USDT"},
		AllowedExchanges:      []string{"shark"},
		AllowedMarketTypes:    []string{"SPOT", "FUTURES"},
	}
}

func TestValidate_PassesValidOrder(t *testing.T) {
	res := risk.Validate(baseGlobal(), baseAccount(), baseLimits(), risk.OrderCheckInput{
		ExchangeCode:   "shark",
		Symbol:         "BTC/USDT",
		MarketType:     "FUTURES",
		Side:           "BUY",
		Quantity:       decimal.NewFromFloat(0.1),
		ReferencePrice: decimal.NewFromFloat(90000),
		Leverage:       2,
	})
	if !res.Passed {
		t.Fatalf("expected order to pass, failed checks: %v", res.FailedChecks)
	}
}

func TestValidate_GlobalEmergencyStopBlocks(t *testing.T) {
	g := baseGlobal()
	g.GlobalEmergencyStop = true
	res := risk.Validate(g, baseAccount(), baseLimits(), risk.OrderCheckInput{
		ExchangeCode:   "shark",
		Symbol:         "BTC/USDT",
		MarketType:     "FUTURES",
		Side:           "BUY",
		Quantity:       decimal.NewFromFloat(0.1),
		ReferencePrice: decimal.NewFromFloat(90000),
	})
	if res.Passed {
		t.Fatal("expected global emergency stop to block order")
	}
}

func TestValidate_WithdrawalEnabledRejected(t *testing.T) {
	acct := baseAccount()
	acct.WithdrawalDisabled = false
	res := risk.Validate(baseGlobal(), acct, baseLimits(), risk.OrderCheckInput{
		ExchangeCode:   "shark",
		Symbol:         "BTC/USDT",
		MarketType:     "SPOT",
		Side:           "BUY",
		Quantity:       decimal.NewFromFloat(0.05),
		ReferencePrice: decimal.NewFromFloat(90000),
	})
	if res.Passed {
		t.Fatal("expected unsafe API key with withdrawal enabled to be rejected")
	}
}

func TestValidate_EnforcesAllClientPermissionsAndLimitPrice(t *testing.T) {
	// 1. CopyBuy disabled blocks BUY
	a := baseAccount()
	a.CopyBuy = false
	res := risk.Validate(baseGlobal(), a, baseLimits(), risk.OrderCheckInput{
		ExchangeCode: "shark", Symbol: "BTC/USDT", MarketType: "SPOT", Side: "BUY", OrderType: "MARKET",
		Quantity: decimal.NewFromFloat(0.05), ReferencePrice: decimal.NewFromFloat(90000),
	})
	if res.Passed {
		t.Fatal("expected CopyBuy=false to block BUY")
	}

	// 2. CopySell disabled blocks SELL, CopyExit disabled blocks ReduceOnly
	a = baseAccount()
	a.CopySell = false
	res = risk.Validate(baseGlobal(), a, baseLimits(), risk.OrderCheckInput{
		ExchangeCode: "shark", Symbol: "BTC/USDT", MarketType: "FUTURES", Side: "SELL", OrderType: "MARKET",
		Quantity: decimal.NewFromFloat(0.05), ReferencePrice: decimal.NewFromFloat(90000),
	})
	if res.Passed {
		t.Fatal("expected CopySell=false to block non-reduce-only SELL")
	}

	a = baseAccount()
	a.CopyExit = false
	res = risk.Validate(baseGlobal(), a, baseLimits(), risk.OrderCheckInput{
		ExchangeCode: "shark", Symbol: "BTC/USDT", MarketType: "FUTURES", Side: "SELL", OrderType: "MARKET", ReduceOnly: true,
		Quantity: decimal.NewFromFloat(0.05), ReferencePrice: decimal.NewFromFloat(90000),
	})
	if res.Passed {
		t.Fatal("expected CopyExit=false to block reduce-only exit")
	}

	// 3. AllowSpot=false blocks SPOT
	a = baseAccount()
	a.AllowSpot = false
	res = risk.Validate(baseGlobal(), a, baseLimits(), risk.OrderCheckInput{
		ExchangeCode: "shark", Symbol: "BTC/USDT", MarketType: "SPOT", Side: "BUY", OrderType: "MARKET",
		Quantity: decimal.NewFromFloat(0.05), ReferencePrice: decimal.NewFromFloat(90000),
	})
	if res.Passed {
		t.Fatal("expected AllowSpot=false to block SPOT order")
	}

	// 4. Disallowed symbol rejected even on reduce-only or normal order
	res = risk.Validate(baseGlobal(), baseAccount(), baseLimits(), risk.OrderCheckInput{
		ExchangeCode: "shark", Symbol: "DOGE/USDT", MarketType: "SPOT", Side: "BUY", OrderType: "MARKET",
		Quantity: decimal.NewFromFloat(10), ReferencePrice: decimal.NewFromFloat(0.2),
	})
	if res.Passed {
		t.Fatal("expected disallowed symbol DOGE/USDT to be rejected")
	}

	// 5. LIMIT order without price rejected
	res = risk.Validate(baseGlobal(), baseAccount(), baseLimits(), risk.OrderCheckInput{
		ExchangeCode: "shark", Symbol: "BTC/USDT", MarketType: "SPOT", Side: "BUY", OrderType: "LIMIT",
		Quantity: decimal.NewFromFloat(0.05), ReferencePrice: decimal.NewFromFloat(90000),
	})
	if res.Passed {
		t.Fatal("expected LIMIT order without LimitPrice to be rejected")
	}
}
