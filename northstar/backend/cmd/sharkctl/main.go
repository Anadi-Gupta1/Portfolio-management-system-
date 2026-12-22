// sharkctl is an operator's one-order verification tool. It is independent of
// the web app and is never run by the Northstar API, workers, or deployment.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/shopspring/decimal"
	"northstar/internal/shark"
)

type attempt struct {
	State         string      `json:"state"`
	Origin        string      `json:"origin"`
	CreatedAt     time.Time   `json:"created_at"`
	Order         shark.Order `json:"order"`
	ClientOrderID string      `json:"client_order_id,omitempty"`
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: sharkctl probe|lookup|recover|place [flags]")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	origin := flags.String("origin", shark.ProductionOrigin, "explicit Shark HTTPS origin")
	asset := flags.String("margin-asset", "", "Shark futures margin asset")
	id := flags.String("id", "", "known Shark client order ID")
	symbol := flags.String("market", "", "Shark contract symbol")
	side := flags.String("side", "", "BUY or SELL")
	typ := flags.String("type", "", "MARKET or LIMIT")
	qty := flags.String("quantity", "", "order quantity as a decimal")
	price := flags.String("price", "0", "limit price as a decimal")
	reduce := flags.Bool("reduce-only", false, "only reduce an existing position")
	journal := flags.String("attempt", "", "new path for the private submission journal")
	confirm := flags.Bool("confirm-submit", false, "explicitly authorize this one order on the selected origin")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected Shark verification arguments")
	}
	if args[0] != "probe" && args[0] != "lookup" && args[0] != "recover" && args[0] != "place" {
		return errors.New("use probe, lookup, recover, or place")
	}
	client, err := shark.NewPrivate(*origin, os.Getenv("SHARK_API_KEY"), os.Getenv("SHARK_API_SECRET"))
	if err != nil {
		return err
	}

	switch args[0] {
	case "probe":
		if err = client.VerifyFuturesWallet(ctx, *asset); err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(map[string]any{"authenticated_futures_wallet": true, "margin_asset": *asset})
	case "lookup":
		status, err := client.Lookup(ctx, *id)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(status)
	case "recover":
		if *journal == "" {
			return errors.New("recover requires --attempt")
		}
		record, err := readAttempt(*journal)
		if err != nil {
			return err
		}
		if *origin != record.Origin {
			return errors.New("recovery origin must match the original attempt")
		}
		if record.ClientOrderID != "" {
			order, err := client.Lookup(ctx, record.ClientOrderID)
			if err != nil {
				return err
			}
			return json.NewEncoder(out).Encode(order)
		}
		matches, err := client.Candidates(ctx, record.Order, record.CreatedAt)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(map[string]any{"state": "SUBMISSION_UNKNOWN", "candidates": matches})

	case "place":
		if !*confirm || *journal == "" {
			return errors.New("place requires an approved order, --confirm-submit, and a new --attempt path")
		}
		quantity, err := parseDecimal(*qty)
		if err != nil {
			return err
		}
		limit, err := parseDecimal(*price)
		if err != nil {
			return err
		}
		order := shark.Order{Symbol: *symbol, Side: *side, Kind: *typ, MarginAsset: *asset, Quantity: quantity, LimitPrice: limit, ReduceOnly: *reduce}
		if err = order.Validate(); err != nil {
			return err
		}
		return submit(ctx, client, *origin, order, *journal, out)
	}
	return nil
}

func parseDecimal(raw string) (decimal.Decimal, error) {
	if len(raw) > 32 {
		return decimal.Zero, errors.New("invalid order decimal")
	}
	d, err := decimal.NewFromString(raw)
	if err != nil {
		return decimal.Zero, errors.New("invalid order decimal")
	}
	return d, nil
}

type submitter interface {
	Place(context.Context, shark.Order) (shark.Receipt, error)
}

func submit(ctx context.Context, client submitter, origin string, order shark.Order, journal string, out io.Writer) error {
	record := attempt{State: "SUBMISSION_UNKNOWN", Origin: origin, CreatedAt: time.Now().UTC(), Order: order}
	marker, err := os.OpenFile(journal, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(err, os.ErrExist) {
		return errors.New("attempt journal already exists; no order was sent for this invocation")
	}
	if err != nil {
		return fmt.Errorf("create submission journal: %w", err)
	}
	if err = writeAttempt(marker, record); err != nil {
		return fmt.Errorf("persist submission journal: %w", err)
	}
	if err = syncDir(filepath.Dir(journal)); err != nil {
		return fmt.Errorf("sync submission journal directory: %w", err)
	}
	receipt, err := client.Place(ctx, order)
	if err != nil {
		return err
	}
	record.State = "ACKNOWLEDGED"
	record.ClientOrderID = receipt.ClientOrderID
	updated, err := os.CreateTemp(filepath.Dir(journal), ".shark-attempt-*")
	if err != nil {
		return fmt.Errorf("order acknowledged as %s; could not open receipt journal: %w", receipt.ClientOrderID, err)
	}
	defer os.Remove(updated.Name())
	if err = writeAttempt(updated, record); err == nil {
		err = os.Rename(updated.Name(), journal)
	}
	if err == nil {
		err = syncDir(filepath.Dir(journal))
	}
	if err != nil {
		return fmt.Errorf("order acknowledged as %s; receipt journal write failed: %w", receipt.ClientOrderID, err)
	}
	return json.NewEncoder(out).Encode(record)
}

func writeAttempt(file *os.File, record attempt) error {
	err := json.NewEncoder(file).Encode(record)
	if err == nil {
		err = file.Sync()
	}
	return errors.Join(err, file.Close())
}

func syncDir(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(file.Sync(), file.Close())
}

func readAttempt(path string) (attempt, error) {
	var record attempt
	file, err := os.Open(path)
	if err != nil {
		return record, err
	}
	defer file.Close()
	if err = json.NewDecoder(io.LimitReader(file, 32<<10)).Decode(&record); err != nil {
		return record, errors.New("invalid Shark attempt journal")
	}
	if record.State != "SUBMISSION_UNKNOWN" && record.State != "ACKNOWLEDGED" {
		return record, errors.New("invalid Shark attempt state")
	}
	if err = record.Order.Validate(); err != nil {
		return record, err
	}
	return record, nil
}
