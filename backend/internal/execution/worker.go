package execution

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/shopspring/decimal"
	"github.com/trading-platform/backend/internal/exchanges"
)

type Job struct {
	ID            string
	MasterTradeID string
	ClientID      string
	ClientName    string
	AccountID     string
	ExchangeCode  string
	Symbol        string
	MarketType    string
	Side          string
	OrderType     string
	ReduceOnly    bool
	PositionID    string
	Quantity      decimal.Decimal
	LimitPrice    *decimal.Decimal
	ClientOrderID string
	Credentials   exchanges.Credentials
	Status        Status
}

type JobResult struct {
	JobID             string          `json:"job_id"`
	MasterTradeID     string          `json:"master_trade_id"`
	AccountID         string          `json:"account_id"`
	ClientName        string          `json:"client_name"`
	ExchangeCode      string          `json:"exchange_code"`
	Symbol            string          `json:"symbol"`
	Side              string          `json:"side"`
	RequestedQuantity decimal.Decimal `json:"requested_quantity"`
	FilledQuantity    decimal.Decimal `json:"filled_quantity"`
	AvgFillPrice      decimal.Decimal `json:"avg_fill_price"`
	FeeAmount         decimal.Decimal `json:"fee_amount"`
	Status            Status          `json:"status"`
	ExchangeOrderID   string          `json:"exchange_order_id,omitempty"`
	ErrorCode         string          `json:"error_code,omitempty"`
	ErrorMessage      string          `json:"error_message,omitempty"`
	WorkerLatencyMs   int64           `json:"worker_latency_ms"`
	APISubmissionMs   int64           `json:"api_submission_ms"`
	FillTime          *time.Time      `json:"fill_time,omitempty"`
}

// WorkerPool executes isolated per-account jobs concurrently with bounded
// global workers and per-exchange concurrency semaphores.
type WorkerPool struct {
	registry      *exchanges.Registry
	logger        *slog.Logger
	workerCount   int
	perExchLimit  int
	execTimeout   time.Duration
	jobsCh        chan Job
	exchMu        sync.Mutex
	exchSem       map[string]chan struct{}
	onResult      func(JobResult)
	wg            sync.WaitGroup
}

func NewWorkerPool(
	registry *exchanges.Registry,
	logger *slog.Logger,
	workerCount int,
	perExchLimit int,
	execTimeout time.Duration,
	onResult func(JobResult),
) *WorkerPool {
	return &WorkerPool{
		registry:     registry,
		logger:       logger,
		workerCount:  workerCount,
		perExchLimit: perExchLimit,
		execTimeout:  execTimeout,
		jobsCh:       make(chan Job, 512),
		exchSem:      make(map[string]chan struct{}),
		onResult:     onResult,
	}
}

func (p *WorkerPool) Start(ctx context.Context) {
	for i := 0; i < p.workerCount; i++ {
		p.wg.Add(1)
		go p.workerLoop(ctx, i)
	}
}

func (p *WorkerPool) Stop() {
	close(p.jobsCh)
	p.wg.Wait()
}

func (p *WorkerPool) Enqueue(job Job) bool {
	select {
	case p.jobsCh <- job:
		return true
	default:
		return false
	}
}

func (p *WorkerPool) semaphoreFor(exchangeCode string) chan struct{} {
	p.exchMu.Lock()
	defer p.exchMu.Unlock()
	sem, ok := p.exchSem[exchangeCode]
	if !ok {
		sem = make(chan struct{}, p.perExchLimit)
		p.exchSem[exchangeCode] = sem
	}
	return sem
}

func (p *WorkerPool) workerLoop(ctx context.Context, workerID int) {
	defer p.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case job, ok := <-p.jobsCh:
			if !ok {
				return
			}
			res := p.executeOne(ctx, workerID, job)
			if p.onResult != nil {
				p.onResult(res)
			}
		}
	}
}

func (p *WorkerPool) executeOne(ctx context.Context, workerID int, job Job) JobResult {
	workerStart := time.Now()
	res := JobResult{
		JobID:             job.ID,
		MasterTradeID:     job.MasterTradeID,
		AccountID:         job.AccountID,
		ClientName:        job.ClientName,
		ExchangeCode:      job.ExchangeCode,
		Symbol:            job.Symbol,
		Side:              job.Side,
		RequestedQuantity: job.Quantity,
		Status:            StatusSUBMITTING,
	}

	adapter, err := p.registry.Get(job.ExchangeCode)
	if err != nil {
		res.Status = StatusREJECTED
		res.ErrorCode = "ADAPTER_UNAVAILABLE"
		res.ErrorMessage = err.Error()
		res.WorkerLatencyMs = time.Since(workerStart).Milliseconds()
		return res
	}

	// Acquire per-exchange semaphore respecting context cancellation
	sem := p.semaphoreFor(job.ExchangeCode)
	select {
	case sem <- struct{}{}:
		defer func() { <-sem }()
	case <-ctx.Done():
		res.Status = StatusFAILED
		res.ErrorCode = "CONTEXT_CANCELLED"
		res.ErrorMessage = "Execution cancelled before exchange dispatch"
		return res
	}

	reqCtx, cancel := context.WithTimeout(ctx, p.execTimeout)
	defer cancel()

	apiStart := time.Now()
	resp, err := adapter.PlaceOrder(reqCtx, job.Credentials, exchanges.OrderRequest{
		ClientOrderID: job.ClientOrderID,
		Symbol:        job.Symbol,
		MarketType:    job.MarketType,
		Side:          job.Side,
		OrderType:     job.OrderType,
		Quantity:      job.Quantity,
		Price:         job.LimitPrice,
		ReduceOnly:    job.ReduceOnly,
		PositionID:    job.PositionID,
	})
	res.APISubmissionMs = time.Since(apiStart).Milliseconds()

	if err != nil {
		// Never blindly retry an uncertain timeout! Query exchange for reconciliation.
		if errors.Is(err, exchanges.ErrTimeoutUnknown) {
			recResp, recErr := adapter.GetOrderStatus(ctx, job.Credentials, job.Symbol, "", job.ClientOrderID)
			if recErr == nil && recResp != nil {
				res.ExchangeOrderID = recResp.ExchangeOrderID
				res.FilledQuantity = recResp.FilledQty
				res.AvgFillPrice = recResp.AvgFillPrice
				res.FeeAmount = recResp.FeeAmount
				res.Status = Status(recResp.Status)
				now := time.Now().UTC()
				res.FillTime = &now
				res.WorkerLatencyMs = time.Since(workerStart).Milliseconds()
				return res
			}
			res.Status = StatusRECONCILIATION_REQUIRED
			res.ErrorCode = "TIMEOUT_RECONCILIATION_REQUIRED"
			res.ErrorMessage = "Order submission timed out; state requires reconciliation"
			res.WorkerLatencyMs = time.Since(workerStart).Milliseconds()
			return res
		}

		if errors.Is(err, exchanges.ErrOrderRejected) {
			res.Status = StatusREJECTED
			res.ErrorCode = "EXCHANGE_REJECTED"
		} else if errors.Is(err, exchanges.ErrRateLimited) {
			res.Status = StatusFAILED
			res.ErrorCode = "RATE_LIMITED"
		} else {
			res.Status = StatusFAILED
			res.ErrorCode = "EXCHANGE_ERROR"
		}
		res.ErrorMessage = err.Error()
		res.WorkerLatencyMs = time.Since(workerStart).Milliseconds()
		p.logger.Warn("execution_job_failed",
			"worker_id", workerID,
			"job_id", job.ID,
			"account_id", job.AccountID,
			"error_code", res.ErrorCode,
		)
		return res
	}

	now := time.Now().UTC()
	res.ExchangeOrderID = resp.ExchangeOrderID
	res.FilledQuantity = resp.FilledQty
	res.AvgFillPrice = resp.AvgFillPrice
	res.FeeAmount = resp.FeeAmount
	res.Status = Status(resp.Status)
	res.FillTime = &now
	res.WorkerLatencyMs = time.Since(workerStart).Milliseconds()
	return res
}
