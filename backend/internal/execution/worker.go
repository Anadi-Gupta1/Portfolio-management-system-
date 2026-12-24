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
	DeltaProtection                       *exchanges.DeltaProtection
	Resolve                               func(context.Context) (exchanges.Credentials, error)
	OnDone                                func()
	PreviousQty, PreviousAvg, PreviousFee decimal.Decimal
	BeforeSubmit                          func(context.Context) error
	ID                                    string
	OrganizationID                        string
	MasterTradeID                         string
	MasterEventID                         string
	ClientID                              string
	ClientName                            string
	AccountID                             string
	ExchangeCode                          string
	Symbol                                string
	MarketType                            string
	Side                                  string
	OrderType                             string
	ReduceOnly                            bool
	PositionID                            string
	Quantity                              decimal.Decimal
	LimitPrice                            *decimal.Decimal
	ClientOrderID                         string
	ExchangeOrderID                       string
	AttemptNumber                         int
	LeaseExpiresAt                        *time.Time
	Credentials                           exchanges.Credentials
	Status                                Status
}

// AttemptRecord captures an exchange submission or reconciliation attempt for durable auditability.
type AttemptRecord struct {
	ExecutionJobID       string
	OrganizationID       string
	ClientAccountID      string
	MasterEventID        string
	ClientOrderID        string
	AttemptNumber        int
	RequestPayload       map[string]any
	SubmittedAt          time.Time
	ExchangeOrderID      string
	ExchangeResponse     map[string]any
	ErrorMessage         string
	ReconciliationStatus string
}

type JobResult struct {
	OrderType                             string          `json:"order_type"`
	ReduceOnly                            bool            `json:"reduce_only"`
	PreviousQty, PreviousAvg, PreviousFee decimal.Decimal `json:"-"`
	MarketType                            string          `json:"market_type"`
	FeeAsset                              string          `json:"fee_asset,omitempty"`
	AckAt                                 *time.Time      `json:"acknowledged_at,omitempty"`
	Lease                                 *time.Time      `json:"-"`
	DispatchedAt                          *time.Time      `json:"dispatched_at,omitempty"`
	JobID                                 string          `json:"job_id"`
	MasterTradeID                         string          `json:"master_trade_id"`
	AccountID                             string          `json:"account_id"`
	ClientName                            string          `json:"client_name"`
	ExchangeCode                          string          `json:"exchange_code"`
	Symbol                                string          `json:"symbol"`
	Side                                  string          `json:"side"`
	RequestedQuantity                     decimal.Decimal `json:"requested_quantity"`
	FilledQuantity                        decimal.Decimal `json:"filled_quantity"`
	AvgFillPrice                          decimal.Decimal `json:"avg_fill_price"`
	FeeAmount                             decimal.Decimal `json:"fee_amount"`
	Status                                Status          `json:"status"`
	ExchangeOrderID                       string          `json:"exchange_order_id,omitempty"`
	ErrorCode                             string          `json:"error_code,omitempty"`
	ErrorMessage                          string          `json:"error_message,omitempty"`
	WorkerLatencyMs                       int64           `json:"worker_latency_ms"`
	APISubmissionMs                       int64           `json:"api_submission_ms"`
	FillTime                              *time.Time      `json:"fill_time,omitempty"`
}

// WorkerPool executes isolated per-account jobs concurrently with bounded
// global workers and per-exchange concurrency semaphores.
type WorkerPool struct {
	registry     *exchanges.Registry
	logger       *slog.Logger
	workerCount  int
	perExchLimit int
	execTimeout  time.Duration
	queueMu      sync.RWMutex
	stopped      bool
	jobsCh       chan Job
	exchMu       sync.Mutex
	exchSem      map[string]chan struct{}
	onResult     func(JobResult)
	onAttempt    func(AttemptRecord)
	wg           sync.WaitGroup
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

func (p *WorkerPool) SetAttemptRecorder(fn func(AttemptRecord)) {
	p.exchMu.Lock()
	defer p.exchMu.Unlock()
	p.onAttempt = fn
}

func (p *WorkerPool) recordAttempt(rec AttemptRecord) {
	p.exchMu.Lock()
	fn := p.onAttempt
	p.exchMu.Unlock()
	if fn != nil {
		fn(rec)
	}
}

func (p *WorkerPool) Start(ctx context.Context) {
	for i := 0; i < p.workerCount; i++ {
		p.wg.Add(1)
		go p.workerLoop(ctx, i)
	}
}

func (p *WorkerPool) Stop() {
	p.queueMu.Lock()
	if !p.stopped {
		p.stopped = true
		close(p.jobsCh)
	}
	p.queueMu.Unlock()
	p.wg.Wait()
}

func (p *WorkerPool) Enqueue(job Job) bool {
	p.queueMu.RLock()
	defer p.queueMu.RUnlock()
	if p.stopped {
		return false
	}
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
			if job.OnDone != nil {
				job.OnDone()
			}
		}
	}
}

func (p *WorkerPool) executeOne(ctx context.Context, workerID int, job Job) JobResult {
	workerStart := time.Now()
	res := JobResult{OrderType: job.OrderType, ReduceOnly: job.ReduceOnly, PreviousQty: job.PreviousQty, PreviousAvg: job.PreviousAvg, PreviousFee: job.PreviousFee, MarketType: job.MarketType, Lease: job.LeaseExpiresAt,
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
		res.Status = StatusRECONCILIATION_REQUIRED
		if job.Status == StatusCLAIMED || job.Status == StatusQUEUED {
			res.Status = StatusREJECTED
		}
		res.ErrorCode = "ADAPTER_UNAVAILABLE"
		res.ErrorMessage = "exchange request unsuccessful"
		res.WorkerLatencyMs = time.Since(workerStart).Milliseconds()
		return res
	}

	// Guard: a worker must never submit after losing its lease
	if job.LeaseExpiresAt != nil && time.Now().UTC().After(*job.LeaseExpiresAt) {
		res.Status = StatusRECONCILIATION_REQUIRED
		res.ErrorCode = "LEASE_EXPIRED"
		res.ErrorMessage = "Worker lease expired before exchange submission"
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

	if job.Resolve != nil {
		loadCtx, cancel := context.WithTimeout(ctx, p.execTimeout)
		job.Credentials, err = job.Resolve(loadCtx)
		cancel()
		if err != nil {
			res.Status = StatusRECONCILIATION_REQUIRED
			if job.Status == StatusCLAIMED {
				res.Status = StatusFAILED
			}
			res.ErrorCode = "CREDENTIAL_UNAVAILABLE"
			return res
		}
	}
	if job.Status != StatusQUEUED && job.Status != StatusCLAIMED {
		return p.reconcileOnly(ctx, adapter, job, res, workerStart)
	}
	if ctx.Err() != nil || (job.LeaseExpiresAt != nil && !time.Now().Before(*job.LeaseExpiresAt)) || (job.BeforeSubmit != nil && job.BeforeSubmit(ctx) != nil) {
		res.Status = StatusREJECTED
		res.ErrorCode = "PREFLIGHT_BLOCKED"
		return res
	}
	attemptNum := job.AttemptNumber
	if attemptNum <= 0 {
		attemptNum = 1
	}
	reqPayload := map[string]any{
		"clientOrderId": job.ClientOrderID,
		"symbol":        job.Symbol,
		"marketType":    job.MarketType,
		"side":          job.Side,
		"orderType":     job.OrderType,
		"quantity":      job.Quantity.String(),
		"reduceOnly":    job.ReduceOnly,
	}
	if job.LimitPrice != nil {
		reqPayload["price"] = job.LimitPrice.String()
	}

	reqCtx, cancel := context.WithTimeout(ctx, p.execTimeout)
	defer cancel()

	apiStart := time.Now()
	stamp := apiStart.UTC()
	res.DispatchedAt = &stamp
	resp, err := adapter.PlaceOrder(reqCtx, job.Credentials, exchanges.OrderRequest{
		DeltaProtection: job.DeltaProtection,
		ClientOrderID:   job.ClientOrderID,
		Symbol:          job.Symbol,
		MarketType:      job.MarketType,
		Side:            job.Side,
		OrderType:       job.OrderType,
		Quantity:        job.Quantity,
		Price:           job.LimitPrice,
		ReduceOnly:      job.ReduceOnly,
		PositionID:      job.PositionID,
	})
	res.APISubmissionMs = time.Since(apiStart).Milliseconds()

	if err != nil {
		// Never blindly retry an uncertain timeout! Query exchange for reconciliation.
		if !errors.Is(err, exchanges.ErrOrderRejected) {
			p.recordAttempt(AttemptRecord{
				ExecutionJobID:       job.ID,
				OrganizationID:       job.OrganizationID,
				ClientAccountID:      job.AccountID,
				MasterEventID:        job.MasterEventID,
				ClientOrderID:        job.ClientOrderID,
				AttemptNumber:        attemptNum,
				RequestPayload:       reqPayload,
				SubmittedAt:          apiStart.UTC(),
				ErrorMessage:         "exchange request unsuccessful",
				ReconciliationStatus: "TIMEOUT_PENDING_RECONCILE",
			})
			return p.reconcileOnly(ctx, adapter, job, res, workerStart)
		}

		res.Status = StatusREJECTED
		res.ErrorCode = "EXCHANGE_REJECTED"
		res.ErrorMessage = "exchange request unsuccessful"
		res.WorkerLatencyMs = time.Since(workerStart).Milliseconds()
		p.recordAttempt(AttemptRecord{
			ExecutionJobID:       job.ID,
			OrganizationID:       job.OrganizationID,
			ClientAccountID:      job.AccountID,
			MasterEventID:        job.MasterEventID,
			ClientOrderID:        job.ClientOrderID,
			AttemptNumber:        attemptNum,
			RequestPayload:       reqPayload,
			SubmittedAt:          apiStart.UTC(),
			ErrorMessage:         "exchange request unsuccessful",
			ReconciliationStatus: string(res.Status),
		})
		p.logger.Warn("execution_job_failed",
			"worker_id", workerID,
			"job_id", job.ID,
			"account_id", job.AccountID,
			"error_code", res.ErrorCode,
		)
		return res
	}

	if !validResponse(resp, job) {
		res.Status = StatusRECONCILIATION_REQUIRED
		return res
	}
	now := time.Now().UTC()
	res.AckAt = &now
	res.ExchangeOrderID = resp.ExchangeOrderID
	res.FilledQuantity = resp.FilledQty
	res.AvgFillPrice = resp.AvgFillPrice
	res.FeeAsset = resp.FeeAsset
	res.FeeAmount = resp.FeeAmount
	res.Status = Status(resp.Status)
	if res.FilledQuantity.IsPositive() {
		res.FillTime = &now
	}
	res.WorkerLatencyMs = time.Since(workerStart).Milliseconds()
	p.recordAttempt(AttemptRecord{
		ExecutionJobID:  job.ID,
		OrganizationID:  job.OrganizationID,
		ClientAccountID: job.AccountID,
		MasterEventID:   job.MasterEventID,
		ClientOrderID:   job.ClientOrderID,
		AttemptNumber:   attemptNum,
		RequestPayload:  reqPayload,
		SubmittedAt:     apiStart.UTC(),
		ExchangeOrderID: resp.ExchangeOrderID,
		ExchangeResponse: map[string]any{
			"status":     resp.Status,
			"filledQty":  resp.FilledQty.String(),
			"avgPrice":   resp.AvgFillPrice.String(),
			"feeAmount":  resp.FeeAmount.String(),
			"ackLatency": resp.AckLatencyMs,
		},
		ReconciliationStatus: "CONFIRMED",
	})
	return res
}

func (p *WorkerPool) reconcileOnly(ctx context.Context, adapter exchanges.ExchangeAdapter, job Job, res JobResult, workerStart time.Time) JobResult {
	ctx, cancel := context.WithTimeout(ctx, p.execTimeout)
	defer cancel()
	recResp, recErr := adapter.GetOrderStatus(ctx, job.Credentials, job.Symbol, job.ExchangeOrderID, job.ClientOrderID)
	if recErr == nil && validResponse(recResp, job) {
		res.ExchangeOrderID = recResp.ExchangeOrderID
		res.FilledQuantity = recResp.FilledQty
		res.AvgFillPrice = recResp.AvgFillPrice
		res.FeeAsset = recResp.FeeAsset
		res.FeeAmount = recResp.FeeAmount
		res.Status = Status(recResp.Status)
		now := time.Now().UTC()
		if res.FilledQuantity.IsPositive() {
			res.FillTime = &now
		}
		res.WorkerLatencyMs = time.Since(workerStart).Milliseconds()
		return res
	}
	res.Status = StatusRECONCILIATION_REQUIRED
	res.ErrorCode = "TIMEOUT_RECONCILIATION_REQUIRED"
	if recErr != nil {
		res.ErrorMessage = "Reconciliation lookup failed"
	} else {
		res.ErrorMessage = "Order state ambiguous; awaiting exchange reconciliation"
	}
	res.WorkerLatencyMs = time.Since(workerStart).Milliseconds()
	return res
}

func validResponse(resp *exchanges.OrderResponse, job Job) bool {
	if resp == nil || resp.ExchangeOrderID == "" || (job.ExchangeOrderID != "" && job.ExchangeOrderID != resp.ExchangeOrderID) || (resp.ClientOrderID != "" && resp.ClientOrderID != job.ClientOrderID) || resp.FilledQty.IsNegative() || resp.FilledQty.GreaterThan(job.Quantity) || (resp.FilledQty.IsPositive() && !resp.AvgFillPrice.IsPositive()) {
		return false
	}
	switch Status(resp.Status) {
	case StatusFILLED:
		return resp.FilledQty.IsPositive() && resp.FilledQty.Equal(job.Quantity)
	case StatusPARTIALLY_FILLED:
		return resp.FilledQty.IsPositive() && resp.FilledQty.LessThan(job.Quantity)
	case StatusREJECTED, StatusACCEPTED, StatusSUBMITTED:
		return resp.FilledQty.IsZero()
	case StatusCANCELLED:
		return true
	}
	return false
}
