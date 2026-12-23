package trading

import (
	"math"
	"sort"
	"strings"
	"time"

	"github.com/trading-platform/backend/internal/execution"
)

type LatencyFilter struct {
	Account, Exchange, Symbol, Master, Status, Side, OrderType, Action, Metric string
	From, To                                                                   time.Time
}

type LatencyStats struct {
	Samples     []*execution.JobResult `json:"samples"`
	Percentiles map[int]int64          `json:"percentiles"`
	P999        *int64                 `json:"p99_9_ms"`
	Mean        *float64               `json:"mean_ms"`
}

// Callers supply ListExecutions snapshots, already scoped by tenant and owner.
// Selection and sorting happen outside the service lock.
func ComputeLatencyPercentiles(rows []*execution.JobResult, f LatencyFilter) LatencyStats {
	out := LatencyStats{Samples: []*execution.JobResult{}, Percentiles: map[int]int64{}}
	values := []int64{}
	var sum float64
	for _, r := range rows {
		stamp := r.DispatchedAt
		if stamp == nil || stamp.IsZero() || stamp.Before(f.From) || (!f.To.IsZero() && !stamp.Before(f.To)) {
			continue
		}
		if f.Account != "" && f.Account != r.AccountID || f.Master != "" && f.Master != r.MasterTradeID {
			continue
		}
		if !matches(f.Exchange, r.ExchangeCode) || !matches(f.Status, string(r.Status)) || !matches(f.Side, r.Side) || !matches(f.OrderType, r.OrderType) {
			continue
		}
		if !strings.Contains(strings.ToUpper(r.Symbol), strings.ToUpper(f.Symbol)) {
			continue
		}
		if f.Action != "" && (f.Action == "exit") != r.ReduceOnly {
			continue
		}
		v := r.WorkerLatencyMs
		if f.Metric == "api_submission_ms" {
			v = r.APISubmissionMs
		}
		if v < 0 {
			continue
		}
		values = append(values, v)
		sum += float64(v)
		out.Samples = append(out.Samples, r)
	}
	if len(values) == 0 {
		return out
	}
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	rank := func(p float64) int64 { return values[int(math.Ceil(float64(len(values))*p/100))-1] }
	for i := 1; i <= 100; i++ {
		out.Percentiles[i] = rank(float64(i))
	}
	mean, p999 := sum/float64(len(values)), rank(99.9)
	out.Mean = &mean
	out.P999 = &p999
	return out
}

func matches(filter, value string) bool { return filter == "" || strings.EqualFold(filter, value) }
