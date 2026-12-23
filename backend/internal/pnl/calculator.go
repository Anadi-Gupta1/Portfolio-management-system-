package pnl

import (
	"github.com/shopspring/decimal"
)

// CostBasisMethod documents the accounting method used for realized P&L.
const CostBasisWeightedAverage = "WEIGHTED_AVERAGE"

type PositionBook struct {
	Quantity        decimal.Decimal
	AvgEntryPrice   decimal.Decimal
	RealizedPnL     decimal.Decimal
	TotalFees       decimal.Decimal
	TotalFunding    decimal.Decimal
	CostBasisMethod string
}

type FillInput struct {
	Side      string // BUY | SELL
	Quantity  decimal.Decimal
	Price     decimal.Decimal
	FeeAmount decimal.Decimal
}

// ApplyFill updates position quantity, weighted-average entry price, realized P&L,
// and cumulative fees from an immutable exchange fill record.
func (b *PositionBook) ApplyFill(fill FillInput) (realizedDelta decimal.Decimal) {
	if !fill.Quantity.IsPositive() || !fill.Price.IsPositive() || (fill.Side != "BUY" && fill.Side != "SELL") {
		return decimal.Zero
	}
	b.CostBasisMethod = CostBasisWeightedAverage
	b.TotalFees = b.TotalFees.Add(fill.FeeAmount)
	change := fill.Quantity
	if fill.Side == "SELL" {
		change = change.Neg()
	}
	next := b.Quantity.Add(change)
	if b.Quantity.IsZero() || b.Quantity.Sign() == change.Sign() {
		b.AvgEntryPrice = b.Quantity.Abs().Mul(b.AvgEntryPrice).Add(fill.Quantity.Mul(fill.Price)).Div(next.Abs())
	} else {
		realizedDelta = decimal.Min(fill.Quantity, b.Quantity.Abs()).Mul(fill.Price.Sub(b.AvgEntryPrice))
		if b.Quantity.IsNegative() {
			realizedDelta = realizedDelta.Neg()
		}
		b.RealizedPnL = b.RealizedPnL.Add(realizedDelta)
		if next.IsZero() {
			b.AvgEntryPrice = decimal.Zero
		} else if next.Sign() != b.Quantity.Sign() {
			b.AvgEntryPrice = fill.Price
		}
	}
	b.Quantity = next
	return realizedDelta
}

func (b *PositionBook) UnrealizedPnL(markPrice decimal.Decimal) decimal.Decimal {
	if b.Quantity.IsZero() {
		return decimal.Zero
	}
	return markPrice.Sub(b.AvgEntryPrice).Mul(b.Quantity)
}

func (b *PositionBook) NetPnL(markPrice decimal.Decimal) decimal.Decimal {
	return b.RealizedPnL.Add(b.UnrealizedPnL(markPrice)).Sub(b.TotalFees).Add(b.TotalFunding)
}
