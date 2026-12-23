package pnl_test

import (
	"testing"

	"github.com/shopspring/decimal"
	"github.com/trading-platform/backend/internal/pnl"
)

func TestPositionBook_WeightedAverageAndRealizedPnL(t *testing.T) {
	book := &pnl.PositionBook{CostBasisMethod: pnl.CostBasisWeightedAverage}

	// Buy 0.1 BTC @ 90,000, fee 4.5
	book.ApplyFill(pnl.FillInput{
		Side:      "BUY",
		Quantity:  decimal.NewFromFloat(0.1),
		Price:     decimal.NewFromFloat(90000),
		FeeAmount: decimal.NewFromFloat(4.5),
	})
	// Buy 0.1 BTC @ 92,000, fee 4.6 -> avg entry = 91,000
	book.ApplyFill(pnl.FillInput{
		Side:      "BUY",
		Quantity:  decimal.NewFromFloat(0.1),
		Price:     decimal.NewFromFloat(92000),
		FeeAmount: decimal.NewFromFloat(4.6),
	})

	if !book.AvgEntryPrice.Equal(decimal.NewFromFloat(91000)) {
		t.Fatalf("expected avg entry 91000, got %s", book.AvgEntryPrice.String())
	}

	// Sell 0.1 BTC @ 95,000 -> realized = (95000 - 91000) * 0.1 = 400
	realized := book.ApplyFill(pnl.FillInput{
		Side:      "SELL",
		Quantity:  decimal.NewFromFloat(0.1),
		Price:     decimal.NewFromFloat(95000),
		FeeAmount: decimal.NewFromFloat(4.75),
	})
	if !realized.Equal(decimal.NewFromFloat(400)) {
		t.Fatalf("expected realized 400, got %s", realized.String())
	}
	if !book.Quantity.Equal(decimal.NewFromFloat(0.1)) {
		t.Fatalf("expected remaining qty 0.1, got %s", book.Quantity.String())
	}
}

func TestShortAndReverse(t *testing.T) {
	b := pnl.PositionBook{}
	b.ApplyFill(pnl.FillInput{Side: "SELL", Quantity: decimal.NewFromInt(2), Price: decimal.NewFromInt(90)})
	delta := b.ApplyFill(pnl.FillInput{Side: "BUY", Quantity: decimal.NewFromInt(3), Price: decimal.NewFromInt(80)})
	if delta.String() != "20" || b.Quantity.String() != "1" || b.AvgEntryPrice.String() != "80" {
		t.Fatal(b)
	}
}
