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
