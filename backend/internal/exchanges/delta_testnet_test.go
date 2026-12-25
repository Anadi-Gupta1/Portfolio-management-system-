package exchanges

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
)

// Explicitly opt in on a dedicated, flat India demo account. Never accept
// a host override or fall back to the production client configuration.
func TestDeltaAuthenticatedTestnet(t *testing.T) {
	if os.Getenv("APEX_DELTA_DEMO_ORDER") != "1" {
		t.Skip("requires dedicated Delta India testnet account")
	}
	c := Credentials{APIKey: os.Getenv("DELTA_TESTNET_API_KEY"), APISecret: os.Getenv("DELTA_TESTNET_API_SECRET")}
	if c.APIKey == "" || c.APISecret == "" {
		t.Fatal("missing Delta testnet environment")
	}
	a := NewDeltaTestnetAdapter(8 * time.Second)
	if a.base != "https://cdn-ind.testnet.deltaex.org" {
		t.Fatal("unexpected host")
	}
	ctx := context.Background()
	const s = "BTC/USD"
	if _, err := a.GetBalances(ctx, c); err != nil {
		t.Fatal(err)
	}
	if pos, err := a.GetPositions(ctx, c, s); err != nil || len(pos) != 0 {
		t.Fatal("need a flat testnet BTC position", err)
	}
	if orders, err := a.GetOpenOrders(ctx, c, s); err != nil || len(orders) != 0 {
		t.Fatal("need no open testnet BTC orders", err)
	}
	q, err := a.GetTicker(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	px := q.BidPrice.Mul(decimal.New(99, -2)).Floor()
	r := OrderRequest{ClientOrderID: strings.ReplaceAll(uuid.NewString(), "-", ""), Symbol: s, MarketType: "FUTURES", Side: "BUY", OrderType: "LIMIT", Quantity: decimal.New(1, -3), Price: &px}
	guard, err := a.PrepareDelta(ctx, c, r, q.BidPrice, decimal.NewFromInt(2))
	if err != nil {
		t.Fatal(err)
	}
	r.DeltaProtection = &guard
	t.Log("demo client order ID", r.ClientOrderID)
	ack, submitErr := a.PlaceOrder(ctx, c, r)
	// Always reconcile by the client-generated identity. Never resubmit.
	var found *OrderResponse
	for i := 0; i < 3; i++ {
		found, err = a.GetOrderStatus(ctx, c, s, "", r.ClientOrderID)
		if err == nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if err != nil {
		if ack != nil && ack.ExchangeOrderID != "" {
			if cancelErr := a.CancelOrder(ctx, c, s, ack.ExchangeOrderID); cancelErr != nil {
				t.Error(cancelErr)
			}
		}
		t.Fatal("inspect demo account before retrying", submitErr, err)
	}
	if found.Status == "ACCEPTED" || found.Status == "PARTIALLY_FILLED" {
		if err = a.CancelOrder(ctx, c, s, found.ExchangeOrderID); err != nil {
			t.Fatal("inspect demo order", err)
		}
	}
	final, err := a.GetOrderStatus(ctx, c, s, found.ExchangeOrderID, r.ClientOrderID)
	if err != nil || final.Status != "CANCELLED" || !final.FilledQty.IsZero() {
		t.Fatal("inspect demo position for fills", err)
	}
	if ack != nil && ack.ExchangeOrderID != final.ExchangeOrderID {
		t.Fatal("identity mismatch")
	}
	if pos, err := a.GetPositions(ctx, c, s); err != nil || len(pos) != 0 {
		t.Fatal("demo position not flat", err)
	}
}
