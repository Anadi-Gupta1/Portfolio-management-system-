package pnl

import (
	"github.com/shopspring/decimal"
	"math/rand"
	"testing"
)

// Compare against independent signed cash flow, including reversals and fees.
func TestCashFlowConservation(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	b := PositionBook{TotalFunding: decimal.RequireFromString("-1.25")}
	cash, qty := b.TotalFunding, decimal.Zero
	for i := 0; i < 1000; i++ {
		side := "BUY"
		q := decimal.New(int64(1+rng.Intn(100)), -2)
		signed := q
		if rng.Intn(2) == 0 {
			side = "SELL"
			signed = q.Neg()
		}
		px := decimal.New(int64(100+rng.Intn(100000)), -2)
		fee := decimal.New(1, -3)
		b.ApplyFill(FillInput{Side: side, Quantity: q, Price: px, FeeAmount: fee})
		qty = qty.Add(signed)
		cash = cash.Sub(signed.Mul(px)).Sub(fee)
		want := cash.Add(qty.Mul(px))
		if !b.Quantity.Equal(qty) || !b.NetPnL(px).Round(10).Equal(want.Round(10)) {
			t.Fatalf("step %d: got %s expected %s", i, b.NetPnL(px), want)
		}
	}
}
func TestInvalidFillIsInert(t *testing.T) {
	one := decimal.NewFromInt(1)
	for _, f := range []FillInput{{Side: "UNKNOWN", Quantity: one, Price: one, FeeAmount: one}, {Side: "BUY", Price: one, FeeAmount: one}, {Side: "SELL", Quantity: one, Price: one.Neg(), FeeAmount: one}} {
		b := PositionBook{Quantity: one, AvgEntryPrice: one}
		if !b.ApplyFill(f).IsZero() || !b.Quantity.Equal(one) || !b.AvgEntryPrice.Equal(one) || !b.TotalFees.IsZero() {
			t.Fatal(f)
		}
	}
}
