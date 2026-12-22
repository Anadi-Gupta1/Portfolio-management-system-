package main

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"testing"

	"github.com/shopspring/decimal"
	"northstar/internal/shark"
)

type stubSubmit func(context.Context, shark.Order) (shark.Receipt, error)

func (fn stubSubmit) Place(ctx context.Context, o shark.Order) (shark.Receipt, error) {
	return fn(ctx, o)
}

func TestSubmissionJournalPrecedesNetworkAndBlocksReplay(t *testing.T) {
	journal := filepath.Join(t.TempDir(), "attempt.json")
	origin := "https://sandbox.example.test"
	order := shark.Order{Symbol: "BTCUSDT", Kind: "LIMIT", Side: "BUY", MarginAsset: "USDT", Quantity: decimal.RequireFromString("0.001"), LimitPrice: decimal.RequireFromString("40000")}
	calls := 0
	client := stubSubmit(func(_ context.Context, _ shark.Order) (shark.Receipt, error) {
		calls++
		record, err := readAttempt(journal)
		if err != nil || record.State != "SUBMISSION_UNKNOWN" || record.ClientOrderID != "" {
			t.Fatalf("pre-submission journal not readable: %v", err)
		}
		return shark.Receipt{}, shark.ErrSubmissionUnknown
	})
	if err := submit(t.Context(), client, origin, order, journal, io.Discard); !errors.Is(err, shark.ErrSubmissionUnknown) {
		t.Fatal(err)
	}
	if err := submit(t.Context(), client, origin, order, journal, io.Discard); err == nil || calls != 1 {
		t.Fatal("an ambiguous submission was replayed")
	}
	if record, err := readAttempt(journal); err != nil || record.State != "SUBMISSION_UNKNOWN" {
		t.Fatal("ambiguous state was not preserved", err)
	}
}

func TestAcknowledgementPersistsVenueOrderIdentifier(t *testing.T) {
	journal := filepath.Join(t.TempDir(), "attempt.json")
	order := shark.Order{Symbol: "BTCUSDT", Kind: "MARKET", Side: "BUY", MarginAsset: "USDT", Quantity: decimal.RequireFromString("0.001")}
	client := stubSubmit(func(_ context.Context, _ shark.Order) (shark.Receipt, error) {
		return shark.Receipt{ClientOrderID: "verified-order-1"}, nil
	})
	if err := submit(t.Context(), client, "https://sandbox.example.test", order, journal, io.Discard); err != nil {
		t.Fatal(err)
	}
	record, err := readAttempt(journal)
	if err != nil || record.State != "ACKNOWLEDGED" || record.ClientOrderID != "verified-order-1" {
		t.Fatal("receipt was not persisted", err)
	}
}
