package trade

import (
	"testing"

	"github.com/shopspring/decimal"
)

func d(value string) decimal.Decimal { return decimal.RequireFromString(value) }

func TestAccounting(t *testing.T) {
	p := Position{}
	p, cash, fee, realized := ApplyFill(p, "BUY", d("0.03"), d("10000"))
	if !p.Cost.Equal(d("300.30")) || !p.Qty.Equal(d("0.03")) || !cash.Equal(d("-300.30")) || !fee.Equal(d("0.30")) || !realized.IsZero() {
		t.Fatalf("unexpected buy accounting %v %v %v %v", p, cash, fee, realized)
	}
	p, cash, fee, realized = ApplyFill(p, "SELL", d("0.01"), d("12000"))
	if !p.Cost.Equal(d("200.20")) || !p.Qty.Equal(d("0.02")) || !cash.Equal(d("119.88")) || !fee.Equal(d("0.12")) || !realized.Equal(d("19.78")) {
		t.Fatalf("unexpected partial close %v %v %v %v", p, cash, fee, realized)
	}
	p, _, _, _ = ApplyFill(p, "EXIT", d("0.02"), d("11000"))
	if !p.Qty.IsZero() || !p.Cost.IsZero() {
		t.Fatal("remaining cost after complete exit", p)
	}
}
