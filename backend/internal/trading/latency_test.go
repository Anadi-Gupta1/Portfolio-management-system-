package trading

import (
	"github.com/trading-platform/backend/internal/execution"
	"testing"
	"time"
)

func TestScopedTiming(t *testing.T) {
	stamp := time.Now()
	rows := []*execution.JobResult{{}, {DispatchedAt: &stamp, AccountID: "other", ClientName: "same"}}
	for i := 0; i < 1000; i++ {
		rows = append(rows, &execution.JobResult{DispatchedAt: &stamp, ClientName: "same", AccountID: "a", ReduceOnly: true, Symbol: "ETH/USDT", APISubmissionMs: int64(i)})
	}
	f := LatencyFilter{Account: "a", Metric: "api_submission_ms", Action: "exit", Symbol: "eth", From: stamp}
	s := ComputeLatencyPercentiles(rows, f)
	if len(s.Samples) != 1000 || s.Percentiles[1] != 9 || s.Percentiles[100] != 999 || *s.P999 != 998 || *s.Mean != 499.5 {
		t.Fatal("rank or sample scope")
	}
	f.To = stamp
	if ComputeLatencyPercentiles(rows, f).P999 != nil {
		t.Fatal("exclusive end")
	}
}
func TestSyncStates(t *testing.T) {
	now := time.Now()
	a := ClientAccount{APIKeyMasked: "masked", ConnectionStatus: "CONNECTED", LastSyncAt: now, PermissionStatus: "READ_TRADE", WithdrawalDisabled: true, BalanceAvailable: true}
	if syncState(a, false, now) != "SYNCED" || syncState(a, true, now) != "SYNCING" || syncState(a, false, now.Add(91*time.Second)) != "STALE" {
		t.Fatal("freshness")
	}
	a.ConnectionStatus = "REVOKED"
	if syncState(a, true, now) != "REVOKED" {
		t.Fatal("revocation takes precedence")
	}
}

func TestAllSyncStates(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		want   string
		change func(*ClientAccount)
	}{
		{"NOT_CONNECTED", func(a *ClientAccount) { a.APIKeyMasked = "" }},
		{"PENDING", func(a *ClientAccount) { a.LastSyncAt = time.Time{} }},
		{"SYNC_FAILED", func(a *ClientAccount) { a.ConnectionStatus = "ERROR" }},
		{"WITHDRAWAL_ENABLED", func(a *ClientAccount) { a.PermissionStatus = "WITHDRAWAL_ENABLED_REJECTED" }},
		{"UNVERIFIED", func(a *ClientAccount) { a.WithdrawalDisabled = false }},
		{"READ_ONLY", func(a *ClientAccount) { a.PermissionStatus = "READ_ONLY" }},
		{"BALANCE_UNKNOWN", func(a *ClientAccount) { a.BalanceAvailable = false }},
		{"SYNCED", func(a *ClientAccount) { a.LastSyncAt = now.Add(-90 * time.Second) }},
		{"STALE", func(a *ClientAccount) { a.LastSyncAt = now.Add(-90*time.Second - time.Nanosecond) }},
	} {
		t.Run(tc.want, func(t *testing.T) {
			a := ClientAccount{ConnectionStatus: "CONNECTED", APIKeyMasked: "fixture", LastSyncAt: now, PermissionStatus: "READ_TRADE", WithdrawalDisabled: true, BalanceAvailable: true}
			tc.change(&a)
			if got := syncState(a, false, now); got != tc.want {
				t.Fatal(got)
			}
		})
	}
}

func TestLatencyFilterExclusions(t *testing.T) {
	now := time.Now()
	rows := []*execution.JobResult{{AccountID: "a", MasterTradeID: "m", ExchangeCode: "shark", Symbol: "BTC/USDT", OrderType: "LIMIT", Side: "BUY", Status: execution.StatusFILLED, DispatchedAt: &now}}
	for _, f := range []LatencyFilter{{Account: "b"}, {Master: "other"}, {Exchange: "other"}, {Symbol: "ETH"}, {OrderType: "MARKET"}, {Side: "SELL"}, {Status: "REJECTED"}, {Action: "exit"}, {From: now.Add(time.Second)}, {To: now}} {
		got := ComputeLatencyPercentiles(rows, f)
		if len(got.Samples) != 0 || got.Mean != nil || got.P999 != nil {
			t.Errorf("filter ignored %+v", f)
		}
	}
	got := ComputeLatencyPercentiles(rows, LatencyFilter{Symbol: "btc", Action: "entry", Status: "filled"})
	if len(got.Samples) != 1 || got.Mean == nil || *got.Mean != 0 {
		t.Fatal("lost zero-duration measurement")
	}
}
