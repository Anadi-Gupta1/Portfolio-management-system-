package trade

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"northstar/internal/shark"
)

type liveFixture struct {
	mu      sync.Mutex
	calls   int
	unknown bool
}

func (f *liveFixture) Place(_ context.Context, order shark.Order) (shark.Receipt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.unknown {
		return shark.Receipt{}, shark.ErrSubmissionUnknown
	}
	return shark.Receipt{ClientOrderID: "fixture-order-" + uuid.NewString()}, nil
}

func (f *liveFixture) Lookup(_ context.Context, id string) (shark.OrderStatus, error) {
	return shark.OrderStatus{ClientOrderID: id, Symbol: "BTCUSDT", Side: "BUY", Status: "FILLED", FilledQuantity: decimal.RequireFromString("0.001"), AveragePrice: decimal.NewFromInt(50000)}, nil
}

func TestSharkLiveDurability(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("requires TEST_DATABASE_URL with the Shark live migration")
	}
	ctx := t.Context()
	db, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(context.Background())
	a := Scope{Org: uuid.NewString(), User: uuid.NewString(), Role: "master", Mode: "paper"}
	if _, err = db.Exec(ctx, `insert into desk.organizations(id,name,mode) values($1,'Shark live fixture','paper')`, a.Org); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(ctx, `insert into desk.memberships(org_id,user_id,role) values($1,$2,'master')`, a.Org, a.User); err != nil {
		t.Fatal(err)
	}
	store, err := Open(ctx, dsn, "paper")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	connection, err := NewSharkConnections(store, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{23}, 32)),
		func(context.Context, string, string, string) (shark.Wallet, error) { return shark.Wallet{}, nil })
	if err != nil {
		t.Fatal(err)
	}
	fixture := &liveFixture{unknown: true}
	live := NewSharkLive(connection, func(key, secret string) (LiveVenue, error) {
		if key != "fixture-read-key" || secret != "fixture-read-secret" {
			t.Fatal("wrong fixture credentials")
		}
		return fixture, nil
	})
	order := LiveOrderInput{RequestID: uuid.NewString(), SettingsRevision: uuid.NewString(), Symbol: "BTCUSDT",
		Side: "BUY", Quantity: "0.001", LimitPrice: "50000", Confirm: true}
	if _, err = live.Submit(ctx, a, order); !errors.Is(err, ErrLiveDisabled) {
		t.Fatal("disabled submit", err)
	}
	link, err := connection.Connect(ctx, a, SharkConnectInput{MarginAsset: "USDT", APIKey: "fixture-read-key", APISecret: "fixture-read-secret"})
	if err != nil {
		t.Fatal(err)
	}
	enable := EnableLiveInput{ConnectionRevision: link.Revision, Symbol: "BTCUSDT", MaxQuantity: "0.005", Confirm: true}
	if err = live.Enable(ctx, a, enable); err != nil {
		t.Fatal("enable", err)
	}
	status, err := live.Status(ctx, a)
	if err != nil || !status.Ready || status.Settings == nil {
		t.Fatalf("unexpected enabled state: %#v %v", status, err)
	}
	order.SettingsRevision = status.Settings.Revision
	bad := order
	bad.Quantity = "0.006"
	if _, err = live.Submit(ctx, a, bad); !errors.Is(err, ErrLiveBounds) {
		t.Fatal("cap", err)
	}
	states := make([]string, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range states {
		wg.Go(func() { record, err := live.Submit(ctx, a, order); states[i], errs[i] = record.State, err })
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil || fixture.calls != 1 ||
		(states[0] != "unknown" && states[0] != "pending") || (states[1] != "unknown" && states[1] != "pending") {
		t.Fatalf("idempotent timeout states=%v errors=%v calls=%d", states, errs, fixture.calls)
	}
	next := order
	next.RequestID = uuid.NewString()
	if _, err = live.Submit(ctx, a, next); !errors.Is(err, ErrLiveUnresolved) {
		t.Fatal("new submissions should be held", err)
	}
	if err = live.Reviewed(ctx, a, order.RequestID, false); !errors.Is(err, ErrInvalid) {
		t.Fatal("review requires explicit confirmation", err)
	}
	if err = live.Reviewed(ctx, a, order.RequestID, true); err != nil {
		t.Fatal("review", err)
	}
	fixture.unknown = false
	record, err := live.Submit(ctx, a, next)
	if err != nil || record.State != "acknowledged" || record.ExchangeID == nil || record.ExchangeStatus != nil || fixture.calls != 2 {
		t.Fatalf("acknowledged state: %#v %v", record, err)
	}
	record, err = live.Refresh(ctx, a, next.RequestID)
	if err != nil || record.ExchangeStatus == nil || record.ExchangeStatus.Status != "FILLED" {
		t.Fatalf("read fill: %#v %v", record, err)
	}
	if err = store.Stop(ctx, a, "", true); err != nil {
		t.Fatal("stop", err)
	}
	if err = store.Stop(ctx, a, "", false); err != nil {
		t.Fatal("resume", err)
	}
	status, err = live.Status(ctx, a)
	if err != nil || status.Ready || status.Settings == nil || status.Settings.Enabled {
		t.Fatalf("stop must disarm live: %#v %v", status, err)
	}
	enable.SettingsRevision = status.Settings.Revision
	if err = live.Enable(ctx, a, enable); err != nil {
		t.Fatal("enable again", err)
	}
	if _, err = connection.Connect(ctx, a, SharkConnectInput{Revision: link.Revision, MarginAsset: "USDT", APIKey: "fixture-read-key", APISecret: "fixture-read-secret"}); err != nil {
		t.Fatal("replace connection", err)
	}
	status, err = live.Status(ctx, a)
	if err != nil || status.Ready {
		t.Fatalf("rotating keys must disarm effective routing: %#v %v", status, err)
	}
}
