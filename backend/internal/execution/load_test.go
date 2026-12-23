package execution_test

import (
	"context"
	"fmt"
	"github.com/shopspring/decimal"
	"github.com/trading-platform/backend/internal/exchanges"
	"github.com/trading-platform/backend/internal/execution"
	"log/slog"
	"runtime"
	"sort"
	"testing"
	"time"
)

type fixture struct{ *exchanges.MockAdapter }

func (f fixture) PlaceOrder(ctx context.Context, c exchanges.Credentials, r exchanges.OrderRequest) (*exchanges.OrderResponse, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(12 * time.Millisecond):
	}
	return &exchanges.OrderResponse{ExchangeOrderID: r.ClientOrderID, Status: "FILLED", FilledQty: r.Quantity, AvgFillPrice: decimal.NewFromInt(10)}, nil
}
func TestParallelBatches(t *testing.T) {
	for _, n := range []int{1, 5, 10, 25, 50, 100, 250, 500} {
		reg := exchanges.NewRegistry()
		reg.Register(fixture{exchanges.NewMockAdapter("fixture", "local")})
		out := make(chan execution.JobResult, n)
		pool := execution.NewWorkerPool(reg, slog.Default(), 32, 16, 2*time.Second, func(r execution.JobResult) { out <- r })
		pool.Start(context.Background())
		var mem runtime.MemStats
		runtime.ReadMemStats(&mem)
		before := mem.TotalAlloc
		start := time.Now()
		for i := 0; i < n; i++ {
			id := fmt.Sprint(i)
			if !pool.Enqueue(execution.Job{ID: id, ClientOrderID: id, ExchangeCode: "fixture", Quantity: decimal.NewFromInt(1), Status: execution.StatusQUEUED}) {
				t.Fatal("lost job")
			}
		}
		goroutines := runtime.NumGoroutine()
		pool.Stop()
		duration := time.Since(start)
		close(out)
		seen := map[string]bool{}
		var stamps []time.Time
		var times []int
		for r := range out {
			if seen[r.JobID] || r.Status != execution.StatusFILLED || r.DispatchedAt == nil {
				t.Fatal(r.JobID)
			}
			seen[r.JobID] = true
			stamps = append(stamps, *r.DispatchedAt)
			times = append(times, int(r.WorkerLatencyMs))
		}
		if len(seen) != n {
			t.Fatal("missing result")
		}
		sort.Slice(stamps, func(i, j int) bool { return stamps[i].Before(stamps[j]) })
		sort.Ints(times)
		runtime.ReadMemStats(&mem)
		t.Logf("| %d | %.3f | %.1f | %d | %d | %d | %d | %d |", n, float64(stamps[n-1].Sub(stamps[0]))/1e6, float64(n)/duration.Seconds(), times[(n*50-1)/100], times[(n*95-1)/100], times[(n*99-1)/100], goroutines, (mem.TotalAlloc-before)/1024)
	}
}
func TestRevokeWhileQueued(t *testing.T) {
	reg := exchanges.NewRegistry()
	reg.Register(fixture{exchanges.NewMockAdapter("fixture", "local")})
	var result execution.JobResult
	p := execution.NewWorkerPool(reg, slog.Default(), 1, 1, time.Second, func(r execution.JobResult) { result = r })
	p.Enqueue(execution.Job{Status: execution.StatusCLAIMED, ExchangeCode: "fixture", BeforeSubmit: func(context.Context) error { return fmt.Errorf("revoked") }})
	p.Start(context.Background())
	p.Stop()
	if result.ErrorCode != "PREFLIGHT_BLOCKED" || result.DispatchedAt != nil {
		t.Fatal(result)
	}
}
