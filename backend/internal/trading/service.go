package trading

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/trading-platform/backend/internal/config"
	"github.com/trading-platform/backend/internal/exchanges"
	"github.com/trading-platform/backend/internal/execution"
	"github.com/trading-platform/backend/internal/notifications"
	"github.com/trading-platform/backend/internal/pnl"
	"github.com/trading-platform/backend/internal/risk"
	"github.com/trading-platform/backend/internal/websocket"
)

type SizingMode string

const (
	SizingFixed        SizingMode = "FIXED_QUANTITY"
	SizingMultiplier   SizingMode = "MASTER_MULTIPLIER"
	SizingAllocation   SizingMode = "ALLOCATION_PERCENTAGE"
)

type ClientAccount struct {
	ID                     string          `json:"id"`
	OrganizationID         string          `json:"organization_id"`
	ClientID               string          `json:"client_id"`
	ClientName             string          `json:"client_name"`
	ExchangeCode           string          `json:"exchange_code"`
	AccountLabel           string          `json:"account_label"`
	AccountStatus          string          `json:"account_status"`
	ConnectionStatus       string          `json:"connection_status"`
	APIKeyMasked           string          `json:"api_key_masked"`
	PermissionStatus       string          `json:"permission_status"`
	WithdrawalDisabled     bool            `json:"withdrawal_disabled"`
	AutomatedTrading       bool            `json:"automated_trading_enabled"`
	CopyBuy                bool            `json:"copy_master_buy"`
	CopySell               bool            `json:"copy_master_sell"`
	CopyExit               bool            `json:"copy_master_exit"`
	AllowSpot              bool            `json:"allow_spot_trading"`
	AllowDerivatives       bool            `json:"allow_derivatives_trading"`
	SizingMode             SizingMode      `json:"sizing_mode"`
	FixedQuantity          decimal.Decimal `json:"fixed_quantity"`
	MasterMultiplier       decimal.Decimal `json:"master_multiplier"`
	AllocationPct          decimal.Decimal `json:"allocation_percentage"`
	AvailableBalance       decimal.Decimal `json:"available_balance"`
	OpenExposure           decimal.Decimal `json:"open_exposure"`
	DailyRealizedPnL       decimal.Decimal `json:"daily_realized_pnl"`
	TradesToday            int             `json:"trades_today"`
	RiskLimits             risk.RiskLimits `json:"risk_limits"`
	LastSyncAt             time.Time       `json:"last_sync_at"`
}

type ManagedPosition struct {
	ID              string          `json:"id"`
	OrganizationID  string          `json:"organization_id"`
	AccountID       string          `json:"account_id"`
	ClientName      string          `json:"client_name"`
	ExchangeCode    string          `json:"exchange_code"`
	StrategyGroupID string          `json:"strategy_group_id"`
	Symbol          string          `json:"symbol"`
	MarketType      string          `json:"market_type"`
	Side            string          `json:"side"`
	Quantity        decimal.Decimal `json:"quantity"`
	AvgEntryPrice   decimal.Decimal `json:"avg_entry_price"`
	MarkPrice       decimal.Decimal `json:"mark_price"`
	UnrealizedPnL   decimal.Decimal `json:"unrealized_pnl"`
	RealizedPnL     decimal.Decimal `json:"realized_pnl"`
	TotalFees       decimal.Decimal `json:"total_fees"`
	Status          string          `json:"status"`
	OpenedAt        time.Time       `json:"opened_at"`
}

type MasterCommandRequest struct {
	IdempotencyKey   string           `json:"idempotency_key" binding:"required"`
	ExchangeCode     string           `json:"exchange_code" binding:"required"`
	MarketType       string           `json:"market_type" binding:"required,oneof=SPOT FUTURES"`
	Symbol           string           `json:"symbol" binding:"required"`
	Side             string           `json:"side" binding:"required,oneof=BUY SELL EXIT"`
	OrderType        string           `json:"order_type" binding:"required,oneof=MARKET LIMIT"`
	Quantity         decimal.Decimal  `json:"quantity"`
	LimitPrice       *decimal.Decimal `json:"limit_price"`
	StrategyGroupID  string           `json:"strategy_group_id"`
	TargetAccountIDs []string         `json:"target_account_ids"`
}

type AccountPreview struct {
	AccountID       string          `json:"account_id"`
	ClientName      string          `json:"client_name"`
	ExchangeCode    string          `json:"exchange_code"`
	Eligible        bool            `json:"eligible"`
	FinalQuantity   decimal.Decimal `json:"final_quantity"`
	AvailableBalance decimal.Decimal `json:"available_balance"`
	FailedChecks    []string        `json:"failed_checks,omitempty"`
}

type MasterCommandResponse struct {
	MasterTradeID   string               `json:"master_trade_id"`
	Status          string               `json:"status"`
	TradingMode     config.TradingMode   `json:"trading_mode"`
	EligibleCount   int                  `json:"eligible_count"`
	IneligibleCount int                  `json:"ineligible_count"`
	Jobs            []execution.JobResult `json:"jobs"`
	CreatedAt       time.Time            `json:"created_at"`
}

type AuditLogEntry struct {
	ID           string    `json:"id"`
	OrgID        string    `json:"organization_id"`
	ActorUserID  string    `json:"actor_user_id"`
	ActorRole    string    `json:"actor_role"`
	Action       string    `json:"action"`
	ResourceType string    `json:"resource_type"`
	ResourceID   string    `json:"resource_id"`
	Details      string    `json:"details"`
	CreatedAt    time.Time `json:"created_at"`
}

type LatencyRecord struct {
	MasterTradeID   string    `json:"master_trade_id"`
	JobID           string    `json:"job_id"`
	ClientName      string    `json:"client_name"`
	ExchangeCode    string    `json:"exchange_code"`
	Symbol          string    `json:"symbol"`
	WorkerLatencyMs int64     `json:"worker_latency_ms"`
	APISubmissionMs int64     `json:"api_submission_ms"`
	RecordedAt      time.Time `json:"recorded_at"`
}

type Service struct {
	mu                  sync.RWMutex
	cfg                 *config.Config
	logger              *slog.Logger
	registry            *exchanges.Registry
	hub                 *websocket.Hub
	notif               *notifications.Service
	pool                *execution.WorkerPool
	globalEmergencyStop bool
	accounts            map[string]*ClientAccount
	positions           map[string]*ManagedPosition
	commands            map[string]*MasterCommandResponse
	executions          map[string]*execution.JobResult
	auditLogs           []AuditLogEntry
	latencyRecords      []LatencyRecord
	books               map[string]*pnl.PositionBook
}

func NewService(
	cfg *config.Config,
	logger *slog.Logger,
	registry *exchanges.Registry,
	hub *websocket.Hub,
	notif *notifications.Service,
) *Service {
	s := &Service{
		cfg:            cfg,
		logger:         logger,
		registry:       registry,
		hub:            hub,
		notif:          notif,
		accounts:       make(map[string]*ClientAccount),
		positions:      make(map[string]*ManagedPosition),
		commands:       make(map[string]*MasterCommandResponse),
		executions:     make(map[string]*execution.JobResult),
		auditLogs:      make([]AuditLogEntry, 0, 256),
		latencyRecords: make([]LatencyRecord, 0, 256),
		books:          make(map[string]*pnl.PositionBook),
	}

	s.pool = execution.NewWorkerPool(
		registry,
		logger,
		cfg.WorkerPoolSize,
		cfg.MaxConcurrencyPerExch,
		cfg.ExecutionTimeout,
		s.handleJobResult,
	)

	if cfg.TradingMode == config.ModeDemo || cfg.TradingMode == config.ModePaper {
		s.seedDemoAccounts()
	}
	return s
}

func (s *Service) StartWorkers(ctx context.Context) {
	s.pool.Start(ctx)
}

func (s *Service) StopWorkers() {
	s.pool.Stop()
}

func (s *Service) SetGlobalEmergencyStop(orgID, userID, role string, active bool, reason string) {
	s.mu.Lock()
	s.globalEmergencyStop = active
	s.mu.Unlock()

	action := "EMERGENCY_STOP_DEACTIVATED"
	if active {
		action = "EMERGENCY_STOP_ACTIVATED"
	}
	s.recordAudit(orgID, userID, role, action, "organization", orgID, reason)
	s.notif.Dispatch(orgID, userID, notifications.ChannelInApp, action, "Global Emergency Stop Updated", reason)
	s.hub.Broadcast(orgID, "", "EMERGENCY_STOP", map[string]any{"active": active, "reason": reason})
}

func (s *Service) IsGlobalEmergencyStop() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.globalEmergencyStop
}

func (s *Service) PreviewOrder(ctx context.Context, orgID string, req MasterCommandRequest) ([]AccountPreview, error) {
	adapter, err := s.registry.Get(req.ExchangeCode)
	var refPrice decimal.Decimal
	if err == nil {
		if t, tErr := adapter.GetTicker(ctx, req.Symbol); tErr == nil {
			refPrice = t.LastPrice
		}
	}
	if refPrice.IsZero() {
		refPrice = decimal.NewFromFloat(94250.50)
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	targetSet := make(map[string]bool)
	for _, id := range req.TargetAccountIDs {
		targetSet[id] = true
	}

	previews := make([]AccountPreview, 0)
	for _, acct := range s.accounts {
		if acct.OrganizationID != orgID {
			continue
		}
		if len(targetSet) > 0 && !targetSet[acct.ID] {
			continue
		}
		qty := s.computeAccountQty(acct, req, refPrice)
		res := risk.Validate(
			risk.GlobalContext{
				GlobalEmergencyStop: s.globalEmergencyStop,
				ExchangePaused:      s.registry.IsPaused(req.ExchangeCode),
				ExchangeHealthy:     true,
			},
			s.toRiskAccountState(acct),
			acct.RiskLimits,
			risk.OrderCheckInput{
				ExchangeCode:   req.ExchangeCode,
				Symbol:         req.Symbol,
				MarketType:     req.MarketType,
				Side:           req.Side,
				Quantity:       qty,
				ReferencePrice: refPrice,
				LimitPrice:     req.LimitPrice,
				Leverage:       1,
			},
		)
		previews = append(previews, AccountPreview{
			AccountID:        acct.ID,
			ClientName:       acct.ClientName,
			ExchangeCode:     acct.ExchangeCode,
			Eligible:         res.Passed,
			FinalQuantity:    qty,
			AvailableBalance: acct.AvailableBalance,
			FailedChecks:     res.FailedChecks,
		})
	}
	return previews, nil
}

func (s *Service) ExecuteMasterOrder(ctx context.Context, orgID, userID, role string, req MasterCommandRequest) (*MasterCommandResponse, error) {
	// Idempotency check
	s.mu.RLock()
	if existing, ok := s.commands[orgID+":"+req.IdempotencyKey]; ok {
		s.mu.RUnlock()
		return existing, nil
	}
	s.mu.RUnlock()

	previews, err := s.PreviewOrder(ctx, orgID, req)
	if err != nil {
		return nil, err
	}

	masterID := uuid.NewString()
	cmdResp := &MasterCommandResponse{
		MasterTradeID: masterID,
		Status:        "DISPATCHED",
		TradingMode:   s.cfg.TradingMode,
		Jobs:          make([]execution.JobResult, 0, len(previews)),
		CreatedAt:     time.Now().UTC(),
	}

	s.mu.Lock()
	for _, p := range previews {
		if !p.Eligible {
			cmdResp.IneligibleCount++
			continue
		}
		cmdResp.EligibleCount++
		acct := s.accounts[p.AccountID]

		orderSide := req.Side
		reduceOnly := false
		if req.Side == "EXIT" {
			orderSide = "SELL"
			reduceOnly = true
		}

		jobID := uuid.NewString()
		job := execution.Job{
			ID:            jobID,
			MasterTradeID: masterID,
			ClientID:      acct.ClientID,
			ClientName:    acct.ClientName,
			AccountID:     acct.ID,
			ExchangeCode:  req.ExchangeCode,
			Symbol:        req.Symbol,
			MarketType:    req.MarketType,
			Side:          orderSide,
			OrderType:     req.OrderType,
			ReduceOnly:    reduceOnly,
			Quantity:      p.FinalQuantity,
			LimitPrice:    req.LimitPrice,
			ClientOrderID: "mc-" + jobID[:12],
			Credentials:   exchanges.Credentials{APIKey: acct.APIKeyMasked, APISecret: "demo-secret"},
			Status:        execution.StatusQUEUED,
		}

		initialRes := execution.JobResult{
			JobID:             jobID,
			MasterTradeID:     masterID,
			AccountID:         acct.ID,
			ClientName:        acct.ClientName,
			ExchangeCode:      req.ExchangeCode,
			Symbol:            req.Symbol,
			Side:              orderSide,
			RequestedQuantity: p.FinalQuantity,
			Status:            execution.StatusQUEUED,
		}
		s.executions[jobID] = &initialRes
		cmdResp.Jobs = append(cmdResp.Jobs, initialRes)
		s.pool.Enqueue(job)
	}
	s.commands[orgID+":"+req.IdempotencyKey] = cmdResp
	s.mu.Unlock()

	s.recordAudit(orgID, userID, role, "MASTER_ORDER_SUBMITTED", "master_trade_command", masterID,
		fmt.Sprintf("%s %s %s (%d eligible, %d ineligible)", req.Side, req.Quantity.String(), req.Symbol, cmdResp.EligibleCount, cmdResp.IneligibleCount))
	s.hub.Broadcast(orgID, "", "MASTER_TRADE_DISPATCHED", cmdResp)
	return cmdResp, nil
}

func (s *Service) handleJobResult(res execution.JobResult) {
	s.mu.Lock()
	s.executions[res.JobID] = &res
	acct, hasAcct := s.accounts[res.AccountID]
	orgID := "org-default"
	clientID := ""
	if hasAcct {
		orgID = acct.OrganizationID
		clientID = acct.ClientID
		if res.Status == execution.StatusFILLED || res.Status == execution.StatusPARTIALLY_FILLED {
			acct.TradesToday++
			bookKey := acct.ID + ":" + res.Symbol
			book, ok := s.books[bookKey]
			if !ok {
				book = &pnl.PositionBook{CostBasisMethod: pnl.CostBasisWeightedAverage}
				s.books[bookKey] = book
			}
			realized := book.ApplyFill(pnl.FillInput{
				Side:      res.Side,
				Quantity:  res.FilledQuantity,
				Price:     res.AvgFillPrice,
				FeeAmount: res.FeeAmount,
			})
			acct.DailyRealizedPnL = acct.DailyRealizedPnL.Add(realized).Sub(res.FeeAmount)

			posKey := acct.ID + ":" + res.Symbol + ":default"
			if book.Quantity.IsZero() {
				if pos, ok := s.positions[posKey]; ok {
					pos.Quantity = decimal.Zero
					pos.Status = "CLOSED"
					pos.RealizedPnL = book.RealizedPnL
					pos.TotalFees = book.TotalFees
				}
			} else {
				s.positions[posKey] = &ManagedPosition{
					ID:              posKey,
					OrganizationID:  acct.OrganizationID,
					AccountID:       acct.ID,
					ClientName:      acct.ClientName,
					ExchangeCode:    acct.ExchangeCode,
					StrategyGroupID: "default",
					Symbol:          res.Symbol,
					MarketType:      "FUTURES",
					Side:            "LONG",
					Quantity:        book.Quantity,
					AvgEntryPrice:   book.AvgEntryPrice,
					MarkPrice:       res.AvgFillPrice,
					UnrealizedPnL:   book.UnrealizedPnL(res.AvgFillPrice),
					RealizedPnL:     book.RealizedPnL,
					TotalFees:       book.TotalFees,
					Status:          "OPEN",
					OpenedAt:        time.Now().UTC(),
				}
			}
		}
	}

	s.latencyRecords = append([]LatencyRecord{{
		MasterTradeID:   res.MasterTradeID,
		JobID:           res.JobID,
		ClientName:      res.ClientName,
		ExchangeCode:    res.ExchangeCode,
		Symbol:          res.Symbol,
		WorkerLatencyMs: res.WorkerLatencyMs,
		APISubmissionMs: res.APISubmissionMs,
		RecordedAt:      time.Now().UTC(),
	}}, s.latencyRecords...)
	if len(s.latencyRecords) > 500 {
		s.latencyRecords = s.latencyRecords[:500]
	}
	s.mu.Unlock()

	s.hub.Broadcast(orgID, clientID, "EXECUTION_UPDATE", res)
	if res.Status == execution.StatusREJECTED || res.Status == execution.StatusRECONCILIATION_REQUIRED {
		s.notif.Dispatch(orgID, "", notifications.ChannelInApp, "EXECUTION_"+string(res.Status),
			fmt.Sprintf("%s %s %s", res.ClientName, res.Symbol, res.Status), res.ErrorMessage)
	}
}

func (s *Service) computeAccountQty(acct *ClientAccount, req MasterCommandRequest, refPrice decimal.Decimal) decimal.Decimal {
	if req.Side == "EXIT" {
		posKey := acct.ID + ":" + req.Symbol + ":default"
		if pos, ok := s.positions[posKey]; ok && pos.Status == "OPEN" {
			return pos.Quantity
		}
		return decimal.Zero
	}
	switch acct.SizingMode {
	case SizingFixed:
		if acct.FixedQuantity.GreaterThan(decimal.Zero) {
			return acct.FixedQuantity
		}
		return req.Quantity
	case SizingMultiplier:
		return req.Quantity.Mul(acct.MasterMultiplier)
	case SizingAllocation:
		if refPrice.GreaterThan(decimal.Zero) {
			allocUSDT := acct.AvailableBalance.Mul(acct.AllocationPct).Div(decimal.NewFromInt(100))
			return allocUSDT.Div(refPrice).Round(4)
		}
		return req.Quantity
	default:
		return req.Quantity
	}
}

func (s *Service) toRiskAccountState(a *ClientAccount) risk.AccountState {
	loss := decimal.Zero
	if a.DailyRealizedPnL.IsNegative() {
		loss = a.DailyRealizedPnL.Abs()
	}
	return risk.AccountState{
		AccountID:               a.ID,
		AccountEnabled:          a.AccountStatus == "ACTIVE",
		ConnectionHealthy:       a.ConnectionStatus == "CONNECTED",
		PermissionStatus:        a.PermissionStatus,
		WithdrawalDisabled:      a.WithdrawalDisabled,
		AutomatedTradingEnabled: a.AutomatedTrading,
		CopyBuy:                 a.CopyBuy,
		CopySell:                a.CopySell,
		CopyExit:                a.CopyExit,
		AllowSpot:               a.AllowSpot,
		AllowDerivatives:        a.AllowDerivatives,
		AvailableBalance:        a.AvailableBalance,
		CurrentOpenExposure:     a.OpenExposure,
		DailyRealizedLoss:       loss,
		TradesToday:             a.TradesToday,
	}
}

func (s *Service) recordAudit(orgID, userID, role, action, resType, resID, details string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.auditLogs = append([]AuditLogEntry{{
		ID:           uuid.NewString(),
		OrgID:        orgID,
		ActorUserID:  userID,
		ActorRole:    role,
		Action:       action,
		ResourceType: resType,
		ResourceID:   resID,
		Details:      details,
		CreatedAt:    time.Now().UTC(),
	}}, s.auditLogs...)
	if len(s.auditLogs) > 500 {
		s.auditLogs = s.auditLogs[:500]
	}
}

func (s *Service) ListAccounts(orgID, role, clientID string) []*ClientAccount {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*ClientAccount, 0)
	for _, a := range s.accounts {
		if a.OrganizationID != orgID {
			continue
		}
		if role == "client" && a.ClientID != clientID {
			continue
		}
		out = append(out, a)
	}
	return out
}

func (s *Service) ToggleAutomatedTrading(orgID, userID, role, clientID, accountID string, enabled bool) (*ClientAccount, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	acct, ok := s.accounts[accountID]
	if !ok || acct.OrganizationID != orgID {
		return nil, fmt.Errorf("account not found")
	}
	if role == "client" && acct.ClientID != clientID {
		return nil, fmt.Errorf("forbidden")
	}
	acct.AutomatedTrading = enabled
	s.auditLogs = append([]AuditLogEntry{{
		ID:           uuid.NewString(),
		OrgID:        orgID,
		ActorUserID:  userID,
		ActorRole:    role,
		Action:       "TOGGLE_AUTOMATED_TRADING",
		ResourceType: "client_account",
		ResourceID:   accountID,
		Details:      fmt.Sprintf("automated_trading_enabled=%v", enabled),
		CreatedAt:    time.Now().UTC(),
	}}, s.auditLogs...)
	return acct, nil
}

func (s *Service) ListExecutions(orgID, role, clientID string) []*execution.JobResult {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*execution.JobResult, 0, len(s.executions))
	for _, j := range s.executions {
		acct := s.accounts[j.AccountID]
		if acct == nil || acct.OrganizationID != orgID {
			continue
		}
		if role == "client" && acct.ClientID != clientID {
			continue
		}
		out = append(out, j)
	}
	return out
}

func (s *Service) ListPositions(orgID, role, clientID string) []*ManagedPosition {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*ManagedPosition, 0, len(s.positions))
	for _, p := range s.positions {
		if p.OrganizationID != orgID || p.Status != "OPEN" {
			continue
		}
		acct := s.accounts[p.AccountID]
		if role == "client" && (acct == nil || acct.ClientID != clientID) {
			continue
		}
		out = append(out, p)
	}
	return out
}

func (s *Service) ListAuditLogs(orgID string) []AuditLogEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]AuditLogEntry(nil), s.auditLogs...)
}

func (s *Service) ListLatency(orgID string) []LatencyRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]LatencyRecord(nil), s.latencyRecords...)
}

func (s *Service) seedDemoAccounts() {
	names := []string{
		"Aarav Mehta", "Priya Sharma", "Rohan Kapoor", "Ananya Iyer", "Vikram Desai",
		"Neha Patel", "Karan Malhotra", "Sneha Nair", "Arjun Reddy", "Divya Joshi",
	}
	for i, name := range names {
		id := fmt.Sprintf("acct-%02d", i+1)
		cid := fmt.Sprintf("client-%02d", i+1)
		autoEnabled := i != 7 // Client 8 has automated trading paused in demo
		connStatus := "CONNECTED"
		if i == 9 {
			connStatus = "DISCONNECTED" // Client 10 disconnected in demo
		}
		s.accounts[id] = &ClientAccount{
			ID:                 id,
			OrganizationID:     "org-default",
			ClientID:           cid,
			ClientName:         name,
			ExchangeCode:       "shark",
			AccountLabel:       fmt.Sprintf("Shark Futures #%02d", i+1),
			AccountStatus:      "ACTIVE",
			ConnectionStatus:   connStatus,
			APIKeyMasked:       fmt.Sprintf("shrk_****_%04d", 1000+i),
			PermissionStatus:   "READ_TRADE",
			WithdrawalDisabled: true,
			AutomatedTrading:   autoEnabled,
			CopyBuy:            true,
			CopySell:           true,
			CopyExit:           true,
			AllowSpot:          true,
			AllowDerivatives:   true,
			SizingMode:         SizingMultiplier,
			MasterMultiplier:   decimal.NewFromFloat(1.0),
			AvailableBalance:   decimal.NewFromFloat(float64(15000 + i*2500)),
			OpenExposure:       decimal.Zero,
			DailyRealizedPnL:   decimal.Zero,
			RiskLimits: risk.RiskLimits{
				RiskProtectionEnabled: true,
				MaxQtyPerTrade:        decimal.NewFromFloat(2.0),
				MaxOrderValueUSDT:     decimal.NewFromFloat(50000),
				MaxOpenExposureUSDT:   decimal.NewFromFloat(100000),
				MaxDailyLossUSDT:      decimal.NewFromFloat(2500),
				MaxOpenPositions:      10,
				MaxTradesPerDay:       50,
				MaxPriceDeviationPct:  decimal.NewFromFloat(2.5),
				MaxLeverage:           10,
				AllowedSymbols:        []string{"BTC/USDT", "ETH/USDT", "SOL/USDT", "BNB/USDT"},
				AllowedExchanges:      []string{"shark"},
				AllowedMarketTypes:    []string{"SPOT", "FUTURES"},
			},
			LastSyncAt: time.Now().UTC(),
		}
	}
}
