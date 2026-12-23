package risk

import (
	"slices"
	"time"

	"github.com/shopspring/decimal"
)

type GlobalContext struct {
	GlobalEmergencyStop bool
	ExchangePaused      bool
	ExchangeHealthy     bool
}

type AccountState struct {
	AccountID                string
	AccountEnabled           bool
	ConnectionHealthy        bool
	SyncStatus               string // READY | STALE | DISCONNECTED | ...
	LastSyncAt               time.Time
	CopyAuthorized           bool
	PermissionStatus         string // READ_TRADE | READ_ONLY | ...
	PermissionEvidenceStatus string // VERIFIED | UNVERIFIED | REJECTED | EXPIRED | UNSUPPORTED
	WithdrawalDisabled       bool
	AutomatedTradingEnabled  bool
	CopyBuy                  bool
	CopySell                 bool
	CopyExit                 bool
	AllowSpot                bool
	AllowDerivatives         bool
	AvailableBalance         decimal.Decimal
	CurrentOpenExposure      decimal.Decimal
	DailyRealizedLoss        decimal.Decimal
	CurrentOpenPositions     int
	TradesToday              int
}

type RiskLimits struct {
	RiskProtectionEnabled   bool
	MaxQtyPerTrade          decimal.Decimal
	MaxOrderValueUSDT       decimal.Decimal
	MaxOpenExposureUSDT     decimal.Decimal
	MaxDailyLossUSDT        decimal.Decimal
	MinAvailableBalanceUSDT decimal.Decimal
	MaxOpenPositions        int
	MaxTradesPerDay         int
	MaxPriceDeviationPct    decimal.Decimal
	MaxSlippagePct          decimal.Decimal
	MaxSyncAgeSeconds       int
	MaxLeverage             int
	AllowedSymbols          []string
	AllowedExchanges        []string
	AllowedMarketTypes      []string
}

type OrderCheckInput struct {
	ExchangeCode   string
	Symbol         string
	MarketType     string // SPOT | FUTURES
	Side           string // BUY | SELL | EXIT
	OrderType      string // MARKET | LIMIT
	ReduceOnly     bool
	Quantity       decimal.Decimal
	ReferencePrice decimal.Decimal
	LimitPrice     *decimal.Decimal
	Leverage       int
}

type ValidationResult struct {
	Passed       bool     `json:"passed"`
	FailedChecks []string `json:"failed_checks"`
}

// Validate performs all global and account-level risk checks before order dispatch.
func Validate(global GlobalContext, acct AccountState, limits RiskLimits, order OrderCheckInput) ValidationResult {
	var failures []string

	if global.GlobalEmergencyStop {
		failures = append(failures, "GLOBAL_EMERGENCY_STOP_ACTIVE")
	}
	if global.ExchangePaused {
		failures = append(failures, "EXCHANGE_PAUSED")
	}
	if !global.ExchangeHealthy {
		failures = append(failures, "EXCHANGE_UNHEALTHY")
	}
	if !acct.AccountEnabled {
		failures = append(failures, "ACCOUNT_DISABLED")
	}
	if !acct.ConnectionHealthy {
		failures = append(failures, "EXCHANGE_CONNECTION_UNHEALTHY")
	}
	if acct.SyncStatus == "AUTHORIZATION_REVOKED" || !acct.CopyAuthorized {
		failures = append(failures, "CLIENT_AUTHORIZATION_REVOKED")
	}
	if acct.PermissionStatus != "READ_TRADE" || !acct.WithdrawalDisabled {
		failures = append(failures, "INSUFFICIENT_OR_UNSAFE_API_PERMISSIONS")
	}
	if acct.PermissionEvidenceStatus != "" && acct.PermissionEvidenceStatus != "VERIFIED" {
		failures = append(failures, "PERMISSION_EVIDENCE_NOT_VERIFIED")
	}
	if !acct.AutomatedTradingEnabled {
		failures = append(failures, "AUTOMATED_TRADING_DISABLED")
	}
	if !order.ReduceOnly && order.Side != "EXIT" && limits.MaxSyncAgeSeconds > 0 && !acct.LastSyncAt.IsZero() {
		if time.Since(acct.LastSyncAt) > time.Duration(limits.MaxSyncAgeSeconds)*time.Second {
			failures = append(failures, "ACCOUNT_SYNC_STALE")
		}
	}

	if order.ReduceOnly || order.Side == "EXIT" {
		if !acct.CopyExit {
			failures = append(failures, "COPY_EXIT_DISABLED")
		}
	} else {
		switch order.Side {
		case "BUY":
			if !acct.CopyBuy {
				failures = append(failures, "COPY_BUY_DISABLED")
			}
		case "SELL":
			if !acct.CopySell {
				failures = append(failures, "COPY_SELL_DISABLED")
			}
		}
	}

	if order.OrderType == "LIMIT" && (order.LimitPrice == nil || order.LimitPrice.LessThanOrEqual(decimal.Zero)) {
		failures = append(failures, "MISSING_LIMIT_PRICE")
	}

	if order.MarketType == "SPOT" && !acct.AllowSpot {
		failures = append(failures, "SPOT_TRADING_DISABLED")
	}
	if order.MarketType == "FUTURES" && !acct.AllowDerivatives {
		failures = append(failures, "DERIVATIVES_TRADING_DISABLED")
	}

	if len(limits.AllowedSymbols) > 0 && !slices.Contains(limits.AllowedSymbols, order.Symbol) {
		failures = append(failures, "SYMBOL_NOT_ALLOWED")
	}
	if len(limits.AllowedExchanges) > 0 && !slices.Contains(limits.AllowedExchanges, order.ExchangeCode) {
		failures = append(failures, "EXCHANGE_NOT_ALLOWED")
	}
	if len(limits.AllowedMarketTypes) > 0 && !slices.Contains(limits.AllowedMarketTypes, order.MarketType) {
		failures = append(failures, "MARKET_TYPE_NOT_ALLOWED")
	}

	// Reduce-only / EXIT orders are allowed to reduce exposure even when entry limits are near capacity,
	// unless account/emergency/permission checks failed above.
	if !order.ReduceOnly && order.Side != "EXIT" && limits.RiskProtectionEnabled {
		if order.Quantity.LessThanOrEqual(decimal.Zero) {
			failures = append(failures, "INVALID_QUANTITY")
		}
		if limits.MaxQtyPerTrade.GreaterThan(decimal.Zero) && order.Quantity.GreaterThan(limits.MaxQtyPerTrade) {
			failures = append(failures, "EXCEEDS_MAX_QTY_PER_TRADE")
		}

		orderValue := order.Quantity.Mul(order.ReferencePrice)
		if limits.MaxOrderValueUSDT.GreaterThan(decimal.Zero) && orderValue.GreaterThan(limits.MaxOrderValueUSDT) {
			failures = append(failures, "EXCEEDS_MAX_ORDER_VALUE")
		}
		if order.Side == "BUY" && acct.AvailableBalance.LessThan(orderValue) {
			failures = append(failures, "INSUFFICIENT_AVAILABLE_BALANCE")
		}
		if limits.MinAvailableBalanceUSDT.GreaterThan(decimal.Zero) && acct.AvailableBalance.LessThan(limits.MinAvailableBalanceUSDT) {
			failures = append(failures, "BELOW_MIN_AVAILABLE_BALANCE")
		}
		if limits.MaxOpenExposureUSDT.GreaterThan(decimal.Zero) && acct.CurrentOpenExposure.Add(orderValue).GreaterThan(limits.MaxOpenExposureUSDT) {
			failures = append(failures, "EXCEEDS_MAX_OPEN_EXPOSURE")
		}
		if limits.MaxDailyLossUSDT.GreaterThan(decimal.Zero) && acct.DailyRealizedLoss.GreaterThanOrEqual(limits.MaxDailyLossUSDT) {
			failures = append(failures, "DAILY_LOSS_LIMIT_REACHED")
		}
		if limits.MaxOpenPositions > 0 && acct.CurrentOpenPositions >= limits.MaxOpenPositions {
			failures = append(failures, "MAX_OPEN_POSITIONS_REACHED")
		}
		if limits.MaxTradesPerDay > 0 && acct.TradesToday >= limits.MaxTradesPerDay {
			failures = append(failures, "MAX_TRADES_PER_DAY_REACHED")
		}
		if order.MarketType == "FUTURES" && limits.MaxLeverage > 0 && order.Leverage > limits.MaxLeverage {
			failures = append(failures, "EXCEEDS_MAX_LEVERAGE")
		}
		if order.LimitPrice != nil && order.ReferencePrice.GreaterThan(decimal.Zero) && limits.MaxPriceDeviationPct.GreaterThan(decimal.Zero) {
			diff := order.LimitPrice.Sub(order.ReferencePrice).Abs()
			devPct := diff.Div(order.ReferencePrice).Mul(decimal.NewFromInt(100))
			if devPct.GreaterThan(limits.MaxPriceDeviationPct) {
				failures = append(failures, "EXCEEDS_MAX_PRICE_DEVIATION")
			}
		}
	}

	return ValidationResult{
		Passed:       len(failures) == 0,
		FailedChecks: failures,
	}
}
