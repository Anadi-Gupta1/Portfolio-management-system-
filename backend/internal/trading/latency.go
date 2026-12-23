package trading

import (
	"math"
	"sort"
	"strings"
	"time"
)

// LatencyFilter scopes server-side P1-P100 latency percentile calculations.
type LatencyFilter struct {
	ClientName    string
	ExchangeCode  string
	Symbol        string
	MasterTradeID string
	OrderType     string
	IsExit        *bool
	Status        string
	From          *time.Time
	To            *time.Time
}

type LatencyStats struct {
	SampleCount        int           `json:"sample_count"`
	MinMs              int64         `json:"min_ms"`
	MaxMs              int64         `json:"max_ms"`
	MeanMs             float64       `json:"mean_ms"`
	MedianMs           int64         `json:"median_ms"`
	P90Ms              int64         `json:"p90_ms"`
	P95Ms              int64         `json:"p95_ms"`
	P99Ms              int64         `json:"p99_ms"`
	P999Ms             int64         `json:"p99_9_ms"`
	DistributionSkewMs int64         `json:"distribution_skew_ms"`
	Percentiles        map[int]int64 `json:"percentiles"` // P1 through P100
	APISubmissionP95Ms int64         `json:"api_submission_p95_ms"`
}

// ComputeLatencyPercentiles computes P1-P100, min, max, mean, median, P90, P95, P99, P99.9,
// and parallel distribution skew across matching latency records, excluding missing measurements.
func (s *Service) ComputeLatencyPercentiles(orgID string, f LatencyFilter) LatencyStats {
	s.mu.RLock()
	records := append([]LatencyRecord(nil), s.latencyRecords...)
	execs := make(map[string]string, len(s.executions))
	for k, v := range s.executions {
		execs[k] = string(v.Status)
	}
	acctOrg := make(map[string]string, len(s.accounts))
	for _, a := range s.accounts {
		acctOrg[a.ClientName] = a.OrganizationID
	}
	s.mu.RUnlock()

	var workerVals []int64
	var apiVals []int64
	groupMin := make(map[string]int64)
	groupMax := make(map[string]int64)

	for _, r := range records {
		if org := acctOrg[r.ClientName]; org != "" && org != orgID {
			continue
		}
		if f.ClientName != "" && !strings.EqualFold(r.ClientName, f.ClientName) {
			continue
		}
		if f.ExchangeCode != "" && !strings.EqualFold(r.ExchangeCode, f.ExchangeCode) {
			continue
		}
		if f.Symbol != "" && !strings.EqualFold(r.Symbol, f.Symbol) {
			continue
		}
		if f.MasterTradeID != "" && r.MasterTradeID != f.MasterTradeID {
			continue
		}
		if f.From != nil && r.RecordedAt.Before(*f.From) {
			continue
		}
		if f.To != nil && r.RecordedAt.After(*f.To) {
			continue
		}
		if f.Status != "" {
			if st := execs[r.JobID]; st != "" && !strings.EqualFold(st, f.Status) {
				continue
			}
		}

		// Exclude missing measurements rather than recording fake zeroes
		if r.WorkerLatencyMs > 0 {
			workerVals = append(workerVals, r.WorkerLatencyMs)
		}
		if r.APISubmissionMs > 0 {
			apiVals = append(apiVals, r.APISubmissionMs)
			if r.MasterTradeID != "" {
				if curMin, ok := groupMin[r.MasterTradeID]; !ok || r.APISubmissionMs < curMin {
					groupMin[r.MasterTradeID] = r.APISubmissionMs
				}
				if curMax, ok := groupMax[r.MasterTradeID]; !ok || r.APISubmissionMs > curMax {
					groupMax[r.MasterTradeID] = r.APISubmissionMs
				}
			}
		}
	}

	stats := LatencyStats{
		Percentiles: make(map[int]int64, 100),
	}
	if len(workerVals) == 0 {
		return stats
	}

	sort.Slice(workerVals, func(i, j int) bool { return workerVals[i] < workerVals[j] })
	sort.Slice(apiVals, func(i, j int) bool { return apiVals[i] < apiVals[j] })

	var sum int64
	for _, v := range workerVals {
		sum += v
	}

	stats.SampleCount = len(workerVals)
	stats.MinMs = workerVals[0]
	stats.MaxMs = workerVals[len(workerVals)-1]
	stats.MeanMs = math.Round((float64(sum)/float64(len(workerVals)))*100) / 100
	stats.MedianMs = nearestRank(workerVals, 50)
	stats.P90Ms = nearestRank(workerVals, 90)
	stats.P95Ms = nearestRank(workerVals, 95)
	stats.P99Ms = nearestRank(workerVals, 99)
	if len(workerVals) >= 1000 {
		stats.P999Ms = nearestRankFloat(workerVals, 99.9)
	} else {
		stats.P999Ms = stats.MaxMs
	}
	for p := 1; p <= 100; p++ {
		stats.Percentiles[p] = nearestRank(workerVals, p)
	}
	if len(apiVals) > 0 {
		stats.APISubmissionP95Ms = nearestRank(apiVals, 95)
	}

	var maxSkew int64
	for mtID, mx := range groupMax {
		if skew := mx - groupMin[mtID]; skew > maxSkew {
			maxSkew = skew
		}
	}
	stats.DistributionSkewMs = maxSkew
	return stats
}

func nearestRank(sorted []int64, pct int) int64 {
	return nearestRankFloat(sorted, float64(pct))
}

func nearestRankFloat(sorted []int64, pct float64) int64 {
	if len(sorted) == 0 {
		return 0
	}
	if pct <= 0 {
		return sorted[0]
	}
	idx := int(math.Ceil((pct/100.0)*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}
