package pnl

import (
	"github.com/shopspring/decimal"
)

// CostBasisMethod documents the accounting method used for realized P&L.
const CostBasisWeightedAverage = "WEIGHTED_AVERAGE"

type PositionBook struct {
	Quantity          decimal.Decimal
	AvgEntryPrice     decimal.Decimal
	RealizedPnL       decimal.Decimal
	TotalFees         decimal.Decimal
	TotalFunding      decimal.Decimal
	CostBasisMethod   string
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
	if b.CostBasisMethod == "" {
		b.CostBasisMethod = CostBasisWeightedAverage
	}
	b.TotalFees = b.TotalFees.Add(fill.FeeAmount)

	if fill.Side == "BUY" {
		totalCost := b.Quantity.Mul(b.AvgEntryPrice).Add(fill.Quantity.Mul(fill.Price))
		newQty := b.Quantity.Add(fill.Quantity)
		if newQty.GreaterThan(decimal.Zero) {
			b.AvgEntryPrice = totalCost.Div(newQty)
		}
		b.Quantity = newQty
		return decimal.Zero
	}

	// SELL reduces/closes long exposure and realizes P&L
	closedQty := fill.Quantity
	if closedQty.GreaterThan(b.Quantity) {
		closedQty = b.Quantity
	}
	if closedQty.GreaterThan(decimal.Zero) {
		realizedDelta = fill.Price.Sub(b.AvgEntryPrice).Mul(closedQty)
		b.RealizedPnL = b.RealizedPnL.Add(realizedDelta)
		b.Quantity = b.Quantity.Sub(closedQty)
		if b.Quantity.IsZero() {
			b.AvgEntryPrice = decimal.Zero
		}
	}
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
