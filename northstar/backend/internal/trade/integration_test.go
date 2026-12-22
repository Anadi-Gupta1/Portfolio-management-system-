package trade

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPostgresExecution(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL must point to a freshly seeded demo database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store, err := Open(ctx, dsn, "demo")
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	master := Scope{Org: DemoOrg, Role: "master", User: DemoMaster}
	client := Scope{Org: DemoOrg, Role: "client", User: DemoClient}
	wrongOrg := Scope{Org: uuid.NewString(), Role: "master", User: DemoMaster}
	type account struct {
		ID string `json:"id"`
	}
	list := func(a Scope) []account {
		t.Helper()
		b, err := store.Read(ctx, a, "accounts", "", 0)
		if err != nil {
			t.Fatal(err)
		}
		var rows []account
		if err = json.Unmarshal(b, &rows); err != nil {
			t.Fatal(err)
		}
		return rows
	}
	all := list(master)
	own := list(client)
	if len(all) != 12 || len(own) != 1 || len(list(wrongOrg)) != 0 {
		t.Fatalf("account isolation failed; master %d client %d", len(all), len(own))
	}
	for _, a := range all {
		if a.ID == own[0].ID {
			continue
		}
		flag := false
		if err := store.ChangeAccount(ctx, client, a.ID, AccountPatch{Enabled: &flag}); !errors.Is(err, ErrMissing) {
			t.Fatalf("cross-client write returned %v", err)
		}
	}
	if _, err := store.Summary(ctx, client); err != nil {
		t.Fatal("client summary:", err)
	}
	if _, err := store.Summary(ctx, master); err != nil {
		t.Fatal("master summary:", err)
	}
	command := Command{Pair: "BTC/USDT", Side: "BUY", OrderType: "MARKET", Sizing: "fixed", Strategy: "integration", Quantity: "0.01"}
	for _, a := range all {
		command.Accounts = append(command.Accounts, a.ID)
	}
	preview, err := store.Preview(ctx, master, command)
	if err != nil {
		t.Fatal("preview:", err)
	}
	if len(preview) != 12 {
		t.Fatal("expected all targets", preview)
	}
	if _, err = store.Preview(ctx, client, command); !errors.Is(err, ErrDenied) {
		t.Fatal("client preview allowed", err)
	}
	key := uuid.NewString()
	ids := make([]string, 4)
	failures := make([]error, len(ids))
	var requests sync.WaitGroup
	for i := range ids {
		requests.Go(func() { ids[i], failures[i] = store.Submit(ctx, master, command, key, preview) })
	}
	requests.Wait()
	for i, id := range ids {
		if failures[i] != nil || id == "" || id != ids[0] {
			t.Fatalf("idempotency result %d: %q %v", i, id, failures[i])
		}
	}
	changed := command
	changed.Quantity = "0.02"
	if _, err = store.Submit(ctx, master, changed, key, preview); !errors.Is(err, ErrConflict) {
		t.Fatal("changed payload did not conflict", err)
	}
	var stop func()
	start := func() { stop = store.Workers(ctx, 10, slog.New(slog.NewTextHandler(io.Discard, nil))) }
	start()
	defer func() { stop() }()
	type execution struct {
		State  string
		Filled string `json:"filled_quantity"`
	}
	await := func(id string) (map[string]int, int) {
		t.Helper()
		for range 100 {
			raw, e := store.Read(ctx, master, "executions", id, 0)
			if e != nil {
				t.Fatal("execution read:", e)
			}
			var rows []execution
			if e = json.Unmarshal(raw, &rows); e != nil {
				t.Fatal(e)
			}
			counts := map[string]int{}
			fills := 0
			for _, r := range rows {
				counts[r.State]++
				if d(r.Filled).IsPositive() {
					fills++
				}
			}
			if counts["QUEUED"]+counts["ACCEPTED"]+counts["UNKNOWN"]+counts["PARTIALLY_FILLED"] == 0 {
				return counts, fills
			}
			time.Sleep(80 * time.Millisecond)
		}
		t.Fatal("simulated orders did not settle")
		return nil, 0
	}
	states, fills := await(ids[0])
	if states["FILLED"] != 8 || states["REJECTED"] != 3 || states["CANCELLED"] != 1 || fills != 9 {
		t.Fatalf("buy outcomes %v, fill count %d", states, fills)
	}
	audit, err := store.Read(ctx, master, "audit", "", 0)
	if err != nil || !json.Valid(audit) {
		t.Fatal("audit read:", err)
	}
	raw, err := store.Read(ctx, client, "executions", ids[0], 0)
	if err != nil {
		t.Fatal(err)
	}
	var clientRows []execution
	if err = json.Unmarshal(raw, &clientRows); err != nil || len(clientRows) != 1 {
		t.Fatalf("client execution isolation: %d %v", len(clientRows), err)
	}
	command.Side = "SELL"
	command.Quantity = "0.001"
	preview, err = store.Preview(ctx, master, command)
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.Submit(ctx, master, command, uuid.NewString(), preview)
	if err != nil {
		t.Fatal("sell:", err)
	}
	states, fills = await(id)
	if states["FILLED"] != 8 || fills != 9 {
		t.Fatalf("sell outcomes %v, fills %d", states, fills)
	}
	command.Side = "EXIT"
	preview, err = store.Preview(ctx, master, command)
	if err != nil {
		t.Fatal(err)
	}
	id, err = store.Submit(ctx, master, command, uuid.NewString(), preview)
	if err != nil {
		t.Fatal("exit:", err)
	}
	stop()
	start()
	states, fills = await(id)
	if states["FILLED"] != 8 || states["CANCELLED"] != 1 || fills != 9 {
		t.Fatalf("exit outcomes %v, fills %d", states, fills)
	}
	positions, err := store.Read(ctx, master, "positions", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	var remaining []struct{ Quantity string }
	if err = json.Unmarshal(positions, &remaining); err != nil || len(remaining) != 1 || !d(remaining[0].Quantity).Equal(d("0.00225")) {
		t.Fatalf("partial EXIT remaining: %s, %v", positions, err)
	}
	command = Command{Pair: "ETH/USDT", Side: "BUY", OrderType: "MARKET", Sizing: "fixed", Strategy: "ten-ready", Quantity: "0.01", Accounts: command.Accounts}
	preview, err = store.Preview(ctx, master, command)
	if err != nil {
		t.Fatal(err)
	}
	id, err = store.Submit(ctx, master, command, uuid.NewString(), preview)
	if err != nil {
		t.Fatal(err)
	}
	_, fills = await(id)
	if fills != 10 {
		t.Fatalf("expected 10 independent accounts with fills, got %d", fills)
	}

	batch, err := store.BatchTiming(ctx, master, id)
	var timing struct {
		Targets      int      `json:"targets"`
		Submitted    int      `json:"submitted"`
		Distribution *float64 `json:"distribution_ms"`
	}
	if err != nil || json.Unmarshal(batch, &timing) != nil || timing.Targets != 12 || timing.Submitted < 10 || timing.Distribution == nil {
		t.Fatalf("batch dispatch timing: %s %v", batch, err)
	}
	if _, err := store.BatchTiming(ctx, client, id); !errors.Is(err, ErrDenied) {
		t.Fatal("client accessed workspace batch timing", err)
	}
	if _, err := store.BatchTiming(ctx, wrongOrg, id); !IsMissing(err) {
		t.Fatal("batch timing crossed organizations", err)
	}
	type reportRow struct {
		Dimension string `json:"dimension"`
		AccountID string `json:"account_id"`
		Fills     int    `json:"fills"`
		Realized  string `json:"realized"`
		Fees      string `json:"fees"`
	}
	windowEnd := time.Now().UTC()
	windowStart := windowEnd.Add(-time.Hour)
	for _, viewer := range []Scope{master, client, wrongOrg} {
		report, err := store.FillReport(ctx, viewer, windowStart, windowEnd, "")
		var breakdown []reportRow
		if err != nil || json.Unmarshal(report, &breakdown) != nil {
			t.Fatalf("range report: %s %v", report, err)
		}
		var total reportRow
		var clientFills int
		fees, realized := d("0"), d("0")
		for _, row := range breakdown {
			switch row.Dimension {
			case "client":
				if viewer.Role == "client" && row.AccountID != own[0].ID {
					t.Fatal("range report crossed clients")
				}
				clientFills += row.Fills
				fees = fees.Add(d(row.Fees))
				realized = realized.Add(d(row.Realized))
			case "total":
				total = row
			}
		}
		if total.Dimension != "total" || total.Fills != clientFills || !fees.Equal(d(total.Fees)) || !realized.Equal(d(total.Realized)) ||
			viewer.Org == DemoOrg && total.Fills == 0 || viewer.Org != DemoOrg && total.Fills != 0 {
			t.Fatalf("range totals did not match scope and breakdown: %s", report)
		}
	}
	if _, err = store.FillReport(ctx, master, windowEnd, windowStart, ""); !errors.Is(err, ErrInvalid) {
		t.Fatal("invalid report range accepted", err)
	}
	profile, err := store.LatencyProfile(ctx, master)
	var metrics []struct {
		Metric      string    `json:"metric"`
		Samples     int       `json:"samples"`
		Percentiles []float64 `json:"percentiles"`
	}
	if err != nil || json.Unmarshal(profile, &metrics) != nil || len(metrics) != 5 {
		t.Fatalf("latency percentiles: %s %v", profile, err)
	}
	for _, metric := range metrics {
		if metric.Samples == 0 || len(metric.Percentiles) != 100 || metric.Percentiles[99] < metric.Percentiles[0] {
			t.Fatalf("invalid %s percentiles: %+v", metric.Metric, metric)
		}
	}

	// Verify that queued work remains rejected even when the workspace resumes
	// before a worker can claim it.
	stop()
	command.Strategy = "stopped-before-claim"
	preview, err = store.Preview(ctx, master, command)
	if err != nil {
		t.Fatal(err)
	}
	unsafePreview := append([]Target(nil), preview...)
	unsafePreview[0].Quantity = d("0.456")
	if _, err = store.Submit(ctx, master, command, uuid.NewString(), unsafePreview); !errors.Is(err, ErrPreviewChanged) {
		t.Fatal("stale confirmation:", err)
	}
	id, err = store.Submit(ctx, master, command, uuid.NewString(), preview)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Stop(ctx, master, "", true); err != nil {
		t.Fatal("stop:", err)
	}
	if _, err = store.Submit(ctx, master, command, uuid.NewString(), preview); !errors.Is(err, ErrStopped) {
		t.Fatal("emergency stop:", err)
	}
	if err = store.Stop(ctx, master, "", false); err != nil {
		t.Fatal("resume:", err)
	}
	start()
	states, fills = await(id)
	if states["REJECTED"] != 12 || fills != 0 {
		t.Fatalf("stopped queue outcomes %v, fills %d", states, fills)
	}
	zone, inApp := "UTC", false
	if err = store.UpdatePreferences(ctx, client, PreferencesPatch{Timezone: &zone, InApp: &inApp}); err != nil {
		t.Fatal(err)
	}
	prefs, err := store.Preferences(ctx, client)
	if err != nil || prefs.Timezone != "UTC" || prefs.InApp {
		t.Fatalf("client preferences %v %v", prefs, err)
	}
	prefs, err = store.Preferences(ctx, master)
	if err != nil || prefs.Timezone != "Asia/Kolkata" || !prefs.InApp {
		t.Fatalf("preferences leaked to master %v %v", prefs, err)
	}
	for range 2 {
		if err = store.ScheduleDaily(ctx, DemoOrg, []string{"email", "whatsapp"}); err != nil {
			t.Fatal("daily schedule:", err)
		}
	}
	daily, err := store.Read(ctx, master, "daily", "", 0)
	var reports []json.RawMessage
	if err != nil || json.Unmarshal(daily, &reports) != nil || len(reports) != 1 {
		t.Fatalf("daily report idempotency: %s %v", daily, err)
	}
	deliveries, err := store.Read(ctx, master, "deliveries", "", 0)
	if err != nil || string(deliveries) != "[]" {
		t.Fatalf("demo created external deliveries: %s %v", deliveries, err)
	}

}
