package trade

import (
	"errors"
	"regexp"
	"slices"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

var (
	ErrPreviewChanged = errors.New("Account eligibility or size changed. Preview again before submitting.")
	ErrInvalid        = errors.New("invalid request")
	ErrDenied         = errors.New("access denied")
	ErrConflict       = errors.New("idempotency key already used for another instruction")
	ErrStopped        = errors.New("workspace emergency stop is active")
	ErrMissing        = errors.New("record not found")
	groupPattern      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,39}$`)
	feeRate           = decimal.RequireFromString("0.001")
	reference         = map[string]decimal.Decimal{
		"BTC/USDT": decimal.NewFromInt(68420),
		"ETH/USDT": decimal.NewFromInt(3480),
		"SOL/USDT": decimal.NewFromInt(148),
	}
)

type Scope struct {
	Org  string `json:"org_id"`
	User string `json:"user_id"`
	Name string `json:"organization"`
	Role string `json:"role"`
	Mode string `json:"mode"`
}

type Command struct {
	Pair       string   `json:"pair"`
	Strategy   string   `json:"strategy"`
	Side       string   `json:"side"`
	OrderType  string   `json:"order_type"`
	Sizing     string   `json:"sizing"`
	Quantity   string   `json:"quantity"`
	LimitPrice string   `json:"limit_price"`
	Accounts   []string `json:"accounts"`
}

type Position struct {
	Qty  decimal.Decimal
	Cost decimal.Decimal
}

func Prices() map[string]decimal.Decimal {
	return map[string]decimal.Decimal{"BTC/USDT": reference["BTC/USDT"], "ETH/USDT": reference["ETH/USDT"], "SOL/USDT": reference["SOL/USDT"]}
}

func amount(value string, places int32) (decimal.Decimal, error) {
	if len(value) > 24 || !regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`).MatchString(value) {
		return decimal.Zero, ErrInvalid
	}
	n, err := decimal.NewFromString(value)
	if err != nil || !n.IsPositive() || !n.Equal(n.Truncate(places)) || n.GreaterThan(decimal.NewFromInt(1_000_000_000)) {
		return decimal.Zero, ErrInvalid
	}
	return n, nil
}

func (c Command) validate() (Command, error) {
	if _, ok := reference[c.Pair]; !ok || !groupPattern.MatchString(c.Strategy) || len(c.Accounts) == 0 || len(c.Accounts) > 100 {
		return c, ErrInvalid
	}
	if c.Side == "EXIT" {
		c.Quantity, c.Sizing = "0", "fixed"
	} else {
		if c.Side != "BUY" && c.Side != "SELL" {
			return c, ErrInvalid
		}
		switch c.Sizing {
		case "fixed", "multiplier":
			n, err := amount(c.Quantity, 6)
			if err != nil {
				return c, err
			}
			c.Quantity = n.String()
		case "allocation":
			if c.Side != "BUY" {
				return c, ErrInvalid
			}
			c.Quantity = "0"
		default:
			return c, ErrInvalid
		}
	}
	switch c.OrderType {
	case "MARKET":
		c.LimitPrice = ""
	case "LIMIT":
		n, err := amount(c.LimitPrice, 2)
		if err != nil {
			return c, err
		}
		c.LimitPrice = n.String()
	default:
		return c, ErrInvalid
	}
	c.Accounts = slices.Clone(c.Accounts)
	for i, id := range c.Accounts {
		parsed, err := uuid.Parse(id)
		if err != nil {
			return c, ErrInvalid
		}
		c.Accounts[i] = parsed.String()
	}
	slices.Sort(c.Accounts)
	if len(slices.Compact(slices.Clone(c.Accounts))) != len(c.Accounts) {
		return c, ErrInvalid
	}
	return c, nil
}

func ApplyFill(p Position, side string, qty, price decimal.Decimal) (Position, decimal.Decimal, decimal.Decimal, decimal.Decimal) {
	notional := qty.Mul(price).Round(12)
	fee := notional.Mul(feeRate).Round(12)
	if side == "BUY" {
		debit := notional.Add(fee)
		return Position{p.Qty.Add(qty), p.Cost.Add(debit)}, debit.Neg(), fee, decimal.Zero
	}
	basis := p.Cost
	if qty.LessThan(p.Qty) {
		basis = p.Cost.Mul(qty).DivRound(p.Qty, 12)
	}
	proceeds := notional.Sub(fee)
	return Position{p.Qty.Sub(qty), p.Cost.Sub(basis)}, proceeds, fee, proceeds.Sub(basis)
}

func TransitionAllowed(from, to string) bool {
	switch from {
	case "QUEUED":
		return to == "VALIDATING"
	case "VALIDATING":
		return to == "SUBMITTING" || to == "REJECTED"
	case "SUBMITTING":
		return to == "ACCEPTED" || to == "UNKNOWN" || to == "REJECTED"
	case "ACCEPTED", "UNKNOWN":
		return to == "FILLED" || to == "PARTIALLY_FILLED" || to == "CANCELLED" || to == "RECONCILIATION_REQUIRED"
	case "PARTIALLY_FILLED":
		return to == "CANCELLED" || to == "RECONCILIATION_REQUIRED"
	default:
		return false
	}
}
