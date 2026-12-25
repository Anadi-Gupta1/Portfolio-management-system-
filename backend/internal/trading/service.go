package trading

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	"github.com/trading-platform/backend/internal/config"
	"github.com/trading-platform/backend/internal/exchanges"
	"github.com/trading-platform/backend/internal/execution"
	"github.com/trading-platform/backend/internal/listener"
	"github.com/trading-platform/backend/internal/notifications"
	"github.com/trading-platform/backend/internal/pnl"
	"github.com/trading-platform/backend/internal/repository"
	"github.com/trading-platform/backend/internal/risk"
	"github.com/trading-platform/backend/internal/security"
	"github.com/trading-platform/backend/internal/websocket"
)

type SizingMode string

const (
	SizingFixed      SizingMode = "FIXED_QUANTITY"
	SizingMultiplier SizingMode = "MASTER_MULTIPLIER"
	SizingAllocation SizingMode = "ALLOCATION_PERCENTAGE"
)

type ClientAccount struct {
	SyncState          string          `json:"sync_state,omitempty"`
	ConsentGranted     bool            `json:"consent_granted"`
	OperatorPaused     bool            `json:"operator_paused"`
	BalanceAvailable   bool            `json:"balance_available"`
	ID                 string          `json:"id"`
	OrganizationID     string          `json:"organization_id"`
	ClientID           string          `json:"client_id"`
	ClientName         string          `json:"client_name"`
	ExchangeCode       string          `json:"exchange_code"`
	AccountLabel       string          `json:"account_label"`
	AccountStatus      string          `json:"account_status"`
	ConnectionStatus   string          `json:"connection_status"`
	APIKeyMasked       string          `json:"api_key_masked"`
	PermissionStatus   string          `json:"permission_status"`
	WithdrawalDisabled bool            `json:"withdrawal_disabled"`
	AutomatedTrading   bool            `json:"automated_trading_enabled"`
	CopyBuy            bool            `json:"copy_master_buy"`
	CopySell           bool            `json:"copy_master_sell"`
	CopyExit           bool            `json:"copy_master_exit"`
	AllowSpot          bool            `json:"allow_spot_trading"`
	AllowDerivatives   bool            `json:"allow_derivatives_trading"`
	SizingMode         SizingMode      `json:"sizing_mode"`
	FixedQuantity      decimal.Decimal `json:"fixed_quantity"`
	MasterMultiplier   decimal.Decimal `json:"master_multiplier"`
	AllocationPct      decimal.Decimal `json:"allocation_percentage"`
	AvailableBalance   decimal.Decimal `json:"available_balance"`
	OpenExposure       decimal.Decimal `json:"open_exposure"`
	DailyRealizedPnL   decimal.Decimal `json:"daily_realized_pnl"`
	TradesToday        int             `json:"trades_today"`
	RiskLimits         risk.RiskLimits `json:"risk_limits"`
	LastSyncAt         time.Time       `json:"last_sync_at"`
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
	ReduceOnly       bool             `json:"reduce_only"`
	Quantity         decimal.Decimal  `json:"quantity"`
	LimitPrice       *decimal.Decimal `json:"limit_price"`
	StrategyGroupID  string           `json:"strategy_group_id"`
	TargetAccountIDs []string         `json:"target_account_ids"`
}

type AccountPreview struct {
	AccountID        string          `json:"account_id"`
	ClientName       string          `json:"client_name"`
	ExchangeCode     string          `json:"exchange_code"`
	Eligible         bool            `json:"eligible"`
	FinalQuantity    decimal.Decimal `json:"final_quantity"`
	AvailableBalance decimal.Decimal `json:"available_balance"`
	FailedChecks     []string        `json:"failed_checks,omitempty"`
}

type MasterCommandResponse struct {
	MasterTradeID   string                `json:"master_trade_id"`
	Status          string                `json:"status"`
	TradingMode     config.TradingMode    `json:"trading_mode"`
	EligibleCount   int                   `json:"eligible_count"`
	IneligibleCount int                   `json:"ineligible_count"`
	Jobs            []execution.JobResult `json:"jobs"`
	CreatedAt       time.Time             `json:"created_at"`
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

type MasterConnectionState struct {
	OrganizationID     string                     `json:"organization_id"`
	MasterUserID       string                     `json:"master_user_id,omitempty"`
	ConnectionID       string                     `json:"connection_id,omitempty"`
	ExchangeCode       string                     `json:"exchange_code"`
	ConnectionStatus   string                     `json:"connection_status"` // DISCONNECTED | CONNECTED | ERROR | REVOKED
	APIKeyMasked       string                     `json:"api_key_masked"`
	PermissionStatus   string                     `json:"permission_status"`
	WithdrawalDisabled bool                       `json:"withdrawal_disabled"`
	ReplicationPolicy  listener.ReplicationPolicy `json:"replication_policy"`
	AutoCopyEnabled    bool                       `json:"auto_copy_enabled"`
	LastSyncAt         *time.Time                 `json:"last_sync_at,omitempty"`
	LastEventAt        *time.Time                 `json:"last_event_at,omitempty"`
	LastError          string                     `json:"last_error,omitempty"`
	Listener           listener.ListenerStatus    `json:"listener"`
}

type MasterDetectedRecord struct {
	listener.DetectedMasterEvent
	MasterTradeID   string `json:"master_trade_id,omitempty"`
	EligibleCount   int    `json:"eligible_count"`
	IneligibleCount int    `json:"ineligible_count"`
	CopyStatus      string `json:"copy_status"` // DETECTED_ONLY | DISPATCHED | CANCELLED_PROPAGATED | SKIPPED_EMERGENCY_STOP | SKIPPED_AUTO_COPY_OFF | FAILED
}

type Service struct {
	refreshing          sync.Map
	refreshSlots        chan struct{}
	wakeQueue           chan struct{}
	slots               chan struct{}
	mu                  sync.RWMutex
	cfg                 *config.Config
	logger              *slog.Logger
	registry            *exchanges.Registry
	hub                 *websocket.Hub
	notif               *notifications.Service
	repo                *repository.PostgresRepository
	encryptor           *security.EnvelopeEncryptor
	listenerMgr         *listener.ListenerManager
	sharkDirect         *exchanges.SharkAdapter
	pool                *execution.WorkerPool
	globalEmergencyStop bool
	orgEmergencyStop    map[string]bool
	masterStates        map[string]MasterConnectionState
	masterCreds         map[string]*exchanges.Credentials
	masterOwners        map[string]string
	masterEvents        []MasterDetectedRecord
	masterPositions     map[string]listener.MasterPositionSnapshot
	strategyGroupJobs   map[string][]string // orgID + ":" + strategyGroupID -> []jobID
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
	s := &Service{wakeQueue: make(chan struct{}, 1), slots: make(chan struct{}, max(1, min(cfg.WorkerPoolSize, 512))),
		cfg:               cfg,
		logger:            logger,
		registry:          registry,
		hub:               hub,
		notif:             notif,
		pool:              nil,
		orgEmergencyStop:  make(map[string]bool),
		masterStates:      make(map[string]MasterConnectionState),
		masterCreds:       make(map[string]*exchanges.Credentials),
		refreshSlots:      make(chan struct{}, 8),
		masterOwners:      make(map[string]string),
		masterEvents:      make([]MasterDetectedRecord, 0, 128),
		masterPositions:   make(map[string]listener.MasterPositionSnapshot),
		strategyGroupJobs: make(map[string][]string),
		accounts:          make(map[string]*ClientAccount),
		positions:         make(map[string]*ManagedPosition),
		commands:          make(map[string]*MasterCommandResponse),
		executions:        make(map[string]*execution.JobResult),
		auditLogs:         make([]AuditLogEntry, 0, 256),
		latencyRecords:    make([]LatencyRecord, 0, 256),
		books:             make(map[string]*pnl.PositionBook),
	}

	s.sharkDirect = exchanges.NewSharkAdapter(cfg.SharkBaseURL, cfg.SharkTimeout)
	s.listenerMgr = listener.NewListenerManager(s.sharkDirect, cfg.SharkWSURL, logger, s.HandleDetectedMasterEvent)
	s.listenerMgr.SetPositionHandler(s.HandleMasterPositionUpdate)
	s.pool = execution.NewWorkerPool(
		registry,
		logger,
		cfg.WorkerPoolSize,
		cfg.MaxConcurrencyPerExch,
		cfg.ExecutionTimeout,
		s.handleJobResult,
	)
	s.pool.SetAttemptRecorder(s.recordExecutionAttempt)

	if cfg.GetTradingMode() == config.ModeDemo {
		s.seedDemoAccounts()
	}
	return s
}

func (s *Service) SetListenerManager(mgr *listener.ListenerManager) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.listenerMgr = mgr
}

func (s *Service) HandleMasterPositionUpdate(ctx context.Context, pos listener.MasterPositionSnapshot) {
	s.mu.Lock()
	key := pos.OrganizationID + ":" + pos.PositionID
	s.masterPositions[key] = pos
	s.mu.Unlock()
	if s.repo != nil && s.repo.IsAvailable() {
		_ = s.repo.UpsertMasterPosition(ctx, pos)
	}
	if s.hub != nil && pos.OrganizationID != "" {
		s.hub.Broadcast(pos.OrganizationID, "", "MASTER_POSITION_UPDATED", pos)
	}
}

func (s *Service) ListMasterPositions(orgID string) []listener.MasterPositionSnapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]listener.MasterPositionSnapshot, 0)
	for _, p := range s.masterPositions {
		if p.OrganizationID == orgID {
			out = append(out, p)
		}
	}
	return out
}

// SetSharkAdapterForTesting overrides the direct SharkAdapter used for master credential checks.
func (s *Service) SetSharkAdapterForTesting(a *exchanges.SharkAdapter) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sharkDirect = a
}

// RestoreFromDatabase loads active master connections and client accounts from PostgreSQL at startup,
// verifies master credentials against SharkExchange, and restarts the listener only after validation succeeds.
func (s *Service) RestoreFromDatabase(ctx context.Context) error {
	if s.repo == nil || !s.repo.IsAvailable() {
		return nil
	}
	activeMasters, err := s.repo.ListActiveMasterConnections(ctx, string(s.cfg.GetTradingMode()))
	if err != nil {
		return fmt.Errorf("list active master connections: %w", err)
	}
	for _, m := range activeMasters {
		if emerg, eErr := s.repo.GetOrganizationEmergencyStop(ctx, m.OrganizationID, m.MasterUserID, "master_trader"); eErr == nil {
			s.mu.Lock()
			s.orgEmergencyStop[m.OrganizationID] = emerg
			s.mu.Unlock()
		}
		hydrated, err := s.repo.LoadOrgClientAccounts(ctx, m.OrganizationID, m.MasterUserID, "master_trader")
		if err != nil {
			s.logger.Warn("restore_client_accounts_failed", "org_id", m.OrganizationID, "error", err)
		} else {
			s.mu.Lock()
			for _, h := range hydrated {
				s.accounts[h.ID] = &ClientAccount{
					ID:                 h.ID,
					OrganizationID:     h.OrganizationID,
					ClientID:           h.ClientID,
					ClientName:         h.ClientName,
					ExchangeCode:       h.ExchangeCode,
					AccountLabel:       h.AccountLabel,
					AccountStatus:      h.AccountStatus,
					ConnectionStatus:   h.ConnectionStatus,
					APIKeyMasked:       h.APIKeyMasked,
					PermissionStatus:   h.PermissionStatus,
					WithdrawalDisabled: h.WithdrawalDisabled,
					AutomatedTrading:   h.AutomatedTrading, ConsentGranted: h.ConsentGranted, OperatorPaused: h.OperatorPaused, BalanceAvailable: h.BalanceAvailable,
					CopyBuy:          h.CopyBuy,
					CopySell:         h.CopySell,
					CopyExit:         h.CopyExit,
					AllowSpot:        h.AllowSpot,
					AllowDerivatives: h.AllowDerivatives,
					SizingMode:       SizingMode(h.SizingMode),
					FixedQuantity:    h.FixedQuantity,
					MasterMultiplier: h.MasterMultiplier,
					AllocationPct:    h.AllocationPct,
					AvailableBalance: h.AvailableBalance,
					RiskLimits: risk.RiskLimits{
						RiskProtectionEnabled: h.RiskProtectionEnabled,
						MaxQtyPerTrade:        h.MaxQtyPerTrade,
						MaxOrderValueUSDT:     h.MaxOrderValueUSDT,
						MaxOpenExposureUSDT:   h.MaxOpenExposureUSDT,
						MaxDailyLossUSDT:      h.MaxDailyLossUSDT,
						MaxOpenPositions:      h.MaxOpenPositions,
						MaxTradesPerDay:       h.MaxTradesPerDay,
						MaxPriceDeviationPct:  h.MaxPriceDeviationPct,
						MaxLeverage:           h.MaxLeverage,
						AllowedSymbols:        h.AllowedSymbols,
						AllowedExchanges:      h.AllowedExchanges,
						AllowedMarketTypes:    h.AllowedMarketTypes,
					},
					LastSyncAt: h.LastSyncAt,
				}
			}
			s.mu.Unlock()
		}

		books, err := s.repo.LatestBooks(ctx, m.OrganizationID, m.MasterUserID, string(s.cfg.GetTradingMode()))
		if err != nil {
			return fmt.Errorf("restore confirmed books: %w", err)
		}
		s.mu.Lock()
		for _, row := range books {
			a := s.accounts[row.Account]
			if a == nil {
				continue
			}
			key := row.Account + ":" + row.Market + ":" + row.Symbol
			b := &pnl.PositionBook{Quantity: decimal.RequireFromString(row.Quantity), AvgEntryPrice: decimal.RequireFromString(row.Basis), RealizedPnL: decimal.RequireFromString(row.Gain), TotalFees: decimal.RequireFromString(row.Fees), CostBasisMethod: pnl.CostBasisWeightedAverage}
			s.books[key] = b
			if b.Quantity.IsZero() {
				continue
			}
			mark := decimal.RequireFromString(row.Price)
			pos := key + ":default"
			s.positions[pos] = &ManagedPosition{ID: pos, OrganizationID: m.OrganizationID, AccountID: a.ID, ClientName: a.ClientName, ExchangeCode: a.ExchangeCode, StrategyGroupID: "default", Symbol: row.Symbol, MarketType: row.Market, Side: map[bool]string{true: "SHORT", false: "LONG"}[b.Quantity.IsNegative()], Quantity: b.Quantity.Abs(), AvgEntryPrice: b.AvgEntryPrice, MarkPrice: mark, UnrealizedPnL: b.UnrealizedPnL(mark), RealizedPnL: b.RealizedPnL, TotalFees: b.TotalFees, Status: "OPEN", OpenedAt: row.Observed}
		}
		s.mu.Unlock()
		dec, _, err := s.repo.LoadMasterCredentials(ctx, m.OrganizationID, m.MasterUserID, "master_trader")
		if err != nil {
			s.logger.Warn("restore_master_credentials_failed", "org_id", m.OrganizationID, "error", err)
			continue
		}
		creds := exchanges.Credentials{APIKey: dec.APIKey, APISecret: dec.APISecret, Passphrase: dec.Passphrase}
		permStatus, wdDisabled, valErr := s.sharkDirect.ValidateMasterReadCredentials(ctx, creds)
		st := MasterConnectionState{
			OrganizationID:     m.OrganizationID,
			MasterUserID:       m.MasterUserID,
			ConnectionID:       m.ConnectionID,
			ExchangeCode:       m.ExchangeCode,
			ConnectionStatus:   "CONNECTED",
			APIKeyMasked:       m.APIKeyMasked,
			PermissionStatus:   permStatus,
			WithdrawalDisabled: wdDisabled,
			ReplicationPolicy:  listener.ReplicationPolicy(m.ReplicationPolicy),
			AutoCopyEnabled:    m.AutoCopyEnabled,
			LastSyncAt:         m.LastSyncAt,
			LastEventAt:        m.LastEventAt,
		}
		if valErr != nil {
			st.ConnectionStatus = "ERROR"
			st.LastError = "Master validation failed"
			s.mu.Lock()
			s.masterStates[m.OrganizationID] = st
			s.masterOwners[m.OrganizationID] = m.MasterUserID
			s.mu.Unlock()
			s.logger.Warn("restored_master_credentials_validation_failed", "org_id", m.OrganizationID, "error", valErr)
			continue
		}

		s.mu.Lock()
		s.masterStates[m.OrganizationID] = st
		s.masterCreds[m.OrganizationID] = &creds
		s.masterOwners[m.OrganizationID] = m.MasterUserID
		mgr := s.listenerMgr
		s.mu.Unlock()

		if mgr != nil && m.AutoCopyEnabled {
			mgr.StartListener(ctx, m.OrganizationID, m.ConnectionID, creds, listener.ReplicationPolicy(m.ReplicationPolicy))
		}
	}

	// Recover persisted master events that crashed before client dispatch
	s.recoverPendingMasterEvents(ctx)
	return nil
}

func (s *Service) recoverPendingMasterEvents(ctx context.Context) {
	if s.repo == nil || !s.repo.IsAvailable() {
		return
	}
	pending, err := s.repo.ListPendingMasterEventsForRecovery(ctx, string(s.cfg.GetTradingMode()))
	if err != nil {
		s.logger.Warn("recover_pending_master_events_failed", "error", err)
		return
	}
	for _, ev := range pending {
		s.logger.Info("recovering_undispatched_master_event", "org_id", ev.OrganizationID, "dedup_key", ev.DedupKey)
		s.HandleDetectedMasterEvent(ctx, ev)
	}
}

type ConnectMasterRequest struct {
	ExchangeCode      string                     `json:"exchange_code" binding:"required,oneof=shark"`
	APIKey            string                     `json:"api_key" binding:"required"`
	APISecret         string                     `json:"api_secret" binding:"required"`
	ReplicationPolicy listener.ReplicationPolicy `json:"replication_policy"`
}

// ConnectMasterExchange validates the Master's SharkExchange credentials against the
// official SharkExchange read-only API, encrypts & persists them separately from client
// credentials, and starts the private Socket.IO + REST Master Trade Listener.
func (s *Service) ConnectMasterExchange(ctx context.Context, orgID, userID, role string, req ConnectMasterRequest) (*MasterConnectionState, error) {
	if s.cfg.GetTradingMode() == config.ModeDemo {
		return nil, fmt.Errorf("demo does not connect exchange accounts")
	}
	if orgID == "" || userID == "" {
		return nil, fmt.Errorf("authenticated organization and user context required")
	}
	creds := exchanges.Credentials{APIKey: req.APIKey, APISecret: req.APISecret}
	permStatus, wdDisabled, err := s.sharkDirect.ValidateMasterReadCredentials(ctx, creds)
	if err != nil {
		s.mu.Lock()
		st := s.masterStates[orgID]
		st.OrganizationID = orgID
		st.ExchangeCode = "shark"
		st.ConnectionStatus = "ERROR"
		st.LastError = "Master validation failed"
		s.masterStates[orgID] = st
		s.mu.Unlock()
		s.recordAudit(orgID, userID, role, "MASTER_API_VALIDATION_FAILED", "master_exchange_connection", orgID, "Master validation failed")
		return nil, fmt.Errorf("SharkExchange Master API authentication failed: %w", err)
	}

	policy := req.ReplicationPolicy
	if policy != listener.PolicyOnAccept && policy != listener.PolicyOnFill {
		policy = listener.PolicyOnFill
	}

	masked := security.MaskAPIKey(req.APIKey)
	connID := uuid.NewString()
	if s.repo != nil && s.repo.IsAvailable() {
		savedID, savedMask, err := s.repo.SaveMasterConnection(
			ctx, orgID, userID, role, "shark",
			security.CredentialPayload{APIKey: req.APIKey, APISecret: req.APISecret},
			permStatus, wdDisabled, string(policy),
		)
		if err != nil {
			return nil, fmt.Errorf("persist encrypted master credentials: %w", err)
		}
		connID = savedID
		masked = savedMask
	} else if s.encryptor != nil {
		if _, err := s.encryptor.Encrypt(security.CredentialPayload{APIKey: req.APIKey, APISecret: req.APISecret}); err != nil {
			return nil, fmt.Errorf("encrypt master credentials: %w", err)
		}
	}

	now := time.Now().UTC()
	s.mu.Lock()
	s.masterCreds[orgID] = &creds
	s.masterOwners[orgID] = userID
	s.masterStates[orgID] = MasterConnectionState{
		OrganizationID:     orgID,
		MasterUserID:       userID,
		ConnectionID:       connID,
		ExchangeCode:       "shark",
		ConnectionStatus:   "CONNECTED",
		APIKeyMasked:       masked,
		PermissionStatus:   permStatus,
		WithdrawalDisabled: wdDisabled,
		ReplicationPolicy:  policy,
		AutoCopyEnabled:    true,
		LastSyncAt:         &now,
	}
	mgr := s.listenerMgr
	s.mu.Unlock()

	if mgr != nil {
		mgr.StartListener(context.Background(), orgID, connID, creds, policy)
	}

	s.recordAudit(orgID, userID, role, "MASTER_API_CONNECTED", "master_exchange_connection", connID,
		fmt.Sprintf("exchange=shark masked=%s perm=%s policy=%s", masked, permStatus, policy))
	st := s.GetMasterStatus(orgID)
	s.hub.Broadcast(orgID, "", "MASTER_CONNECTION_UPDATED", st)
	return &st, nil
}

func (s *Service) TestMasterConnection(ctx context.Context, orgID, userID, role string) (*MasterConnectionState, error) {
	s.mu.RLock()
	creds := s.masterCreds[orgID]
	s.mu.RUnlock()

	if creds == nil && s.repo != nil && s.repo.IsAvailable() {
		dec, _, err := s.repo.LoadMasterCredentials(ctx, orgID, userID, role)
		if err == nil && dec != nil {
			creds = &exchanges.Credentials{APIKey: dec.APIKey, APISecret: dec.APISecret}
		}
	}
	if creds == nil {
		return nil, fmt.Errorf("no active Master SharkExchange API credentials connected for organization")
	}

	permStatus, _, err := s.sharkDirect.ValidateMasterReadCredentials(ctx, *creds)
	now := time.Now().UTC()
	s.mu.Lock()
	st := s.masterStates[orgID]
	st.OrganizationID = orgID
	if err != nil {
		st.ConnectionStatus = "ERROR"
		st.LastError = "Master validation failed"
		s.masterStates[orgID] = st
		s.mu.Unlock()
		return nil, err
	}
	st.ConnectionStatus = "CONNECTED"
	st.PermissionStatus = permStatus
	st.LastSyncAt = &now
	st.LastError = ""
	s.masterStates[orgID] = st
	s.mu.Unlock()

	out := s.GetMasterStatus(orgID)
	return &out, nil
}

func (s *Service) RevokeMasterExchange(ctx context.Context, orgID, userID, role string) (*MasterConnectionState, error) {
	s.mu.Lock()
	mgr := s.listenerMgr
	delete(s.masterCreds, orgID)
	st := s.masterStates[orgID]
	st.OrganizationID = orgID
	st.ConnectionStatus = "REVOKED"
	st.APIKeyMasked = ""
	st.PermissionStatus = "UNVERIFIED"
	st.AutoCopyEnabled = false
	s.masterStates[orgID] = st
	s.mu.Unlock()

	if mgr != nil {
		mgr.StopOrgListeners(orgID)
	}
	if s.repo != nil && s.repo.IsAvailable() {
		if err := s.repo.RevokeMasterConnection(ctx, orgID, userID, role); err != nil {
			return nil, err
		}
	}
	s.recordAudit(orgID, userID, role, "MASTER_API_REVOKED", "master_exchange_connection", orgID, "Master SharkExchange API revoked and listener stopped")
	out := s.GetMasterStatus(orgID)
	s.hub.Broadcast(orgID, "", "MASTER_CONNECTION_UPDATED", out)
	return &out, nil
}

func (s *Service) GetMasterStatus(orgID string) MasterConnectionState {
	s.mu.RLock()
	st, ok := s.masterStates[orgID]
	if !ok {
		st = MasterConnectionState{
			OrganizationID:    orgID,
			ExchangeCode:      "shark",
			ConnectionStatus:  "DISCONNECTED",
			PermissionStatus:  "UNVERIFIED",
			ReplicationPolicy: listener.PolicyOnFill,
			AutoCopyEnabled:   true,
			Listener:          listener.ListenerStatus{WSStatus: "DISCONNECTED", Protocol: "socket.io-v4"},
		}
	}
	mgr := s.listenerMgr
	s.mu.RUnlock()
	if mgr != nil && st.ConnectionStatus == "CONNECTED" {
		if ls, ok := mgr.GetOrgStatus(orgID); ok {
			st.Listener = ls
		}
	}
	return st
}

// SetMasterAutomation persists auto_copy_enabled and replication_policy to PostgreSQL FIRST,
// and only updates in-memory state and active listeners after DB persistence succeeds.
func (s *Service) SetMasterAutomation(ctx context.Context, orgID, userID, role string, autoCopy bool, policy listener.ReplicationPolicy) (MasterConnectionState, error) {
	var validPolicy string
	if policy == listener.PolicyOnAccept || policy == listener.PolicyOnFill {
		validPolicy = string(policy)
	}
	if s.repo != nil && s.repo.IsAvailable() {
		if err := s.repo.UpdateMasterAutomation(ctx, orgID, userID, role, autoCopy, validPolicy); err != nil {
			return s.GetMasterStatus(orgID), fmt.Errorf("persist master automation: %w", err)
		}
	}

	s.mu.Lock()
	st := s.masterStates[orgID]
	st.OrganizationID = orgID
	st.AutoCopyEnabled = autoCopy
	if validPolicy != "" {
		st.ReplicationPolicy = policy
	}
	s.masterStates[orgID] = st
	mgr := s.listenerMgr
	s.mu.Unlock()

	if mgr != nil && validPolicy != "" {
		mgr.SetOrgPolicy(orgID, policy)
	}
	s.recordAudit(orgID, userID, role, "MASTER_AUTOMATION_UPDATED", "master_exchange_connection", orgID,
		fmt.Sprintf("auto_copy=%v policy=%s", autoCopy, policy))
	return s.GetMasterStatus(orgID), nil
}

func (s *Service) TriggerMasterReconcile(ctx context.Context, orgID string) (int, error) {
	s.mu.RLock()
	mgr := s.listenerMgr
	s.mu.RUnlock()
	if mgr == nil {
		return 0, fmt.Errorf("listener manager not initialized")
	}
	return mgr.ReconcileOrg(ctx, orgID)
}

func (s *Service) ListMasterEvents(orgID string) []MasterDetectedRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]MasterDetectedRecord, 0)
	for _, ev := range s.masterEvents {
		if ev.OrganizationID == orgID {
			out = append(out, ev)
		}
	}
	return out
}

// HandleDetectedMasterEvent is invoked automatically by SharkMasterListener.
// It uses the explicit OrganizationID carried by the event and resolves the owning
// MasterUserID (never hardcoded org-default or master-listener/system).
func (s *Service) HandleDetectedMasterEvent(ctx context.Context, evt listener.DetectedMasterEvent) {
	orgID := evt.OrganizationID
	if orgID == "" {
		s.logger.Error("master_event_missing_org_context", "order_id", evt.ExchangeOrderID)
		return
	}

	now := time.Now().UTC()
	s.mu.Lock()
	st := s.masterStates[orgID]
	st.OrganizationID = orgID
	st.LastEventAt = &now
	s.masterStates[orgID] = st
	masterUserID := s.masterOwners[orgID]
	if masterUserID == "" {
		masterUserID = st.MasterUserID
	}
	autoCopy := st.AutoCopyEnabled
	if s.repo != nil && s.repo.IsAvailable() && (st.ConnectionID != evt.MasterConnectionID || st.ConnectionStatus != "CONNECTED") {
		s.mu.Unlock()
		return
	}
	emergStop := s.globalEmergencyStop || s.orgEmergencyStop[orgID]
	s.mu.Unlock()

	rec := MasterDetectedRecord{
		DetectedMasterEvent: evt,
		CopyStatus:          "DETECTED_ONLY",
	}

	// Cancellation & risk-reducing cleanup MUST run even when Auto-Copy is OFF or Emergency Stop is active
	if evt.CancelRemaining {
		allCancelled, cancelledCount, err := s.propagateMasterCancellation(ctx, orgID, masterUserID, evt)
		if err != nil || !allCancelled {
			rec.CopyStatus = "CANCELLATION_PARTIAL_OR_FAILED"
			errStr := ""
			if err != nil {
				errStr = err.Error()
			}
			if s.repo != nil && s.repo.IsAvailable() {
				_ = s.repo.UpdateMasterEventDispatch(ctx, orgID, masterUserID, evt.DedupKey, "", "RETRY_PENDING", nil, errStr)
			}
			s.recordAudit(orgID, masterUserID, "master_trader", "MASTER_CANCEL_PROPAGATION_FAILED", "master_order", evt.ExchangeOrderID,
				fmt.Sprintf("Cancelled %d client orders for master %s on %s; err=%v", cancelledCount, evt.ExchangeOrderID, evt.Symbol, err))
		} else {
			rec.CopyStatus = "CANCELLED_PROPAGATED"
			if s.repo != nil && s.repo.IsAvailable() {
				_ = s.repo.UpdateMasterEventDispatch(ctx, orgID, masterUserID, evt.DedupKey, "", "CANCELLED_PROPAGATED", nil, "")
			}
			s.recordAudit(orgID, masterUserID, "master_trader", "MASTER_CANCEL_PROPAGATED", "master_order", evt.ExchangeOrderID,
				fmt.Sprintf("Master cancelled order %s on %s; cancelled %d outstanding client orders", evt.ExchangeOrderID, evt.Symbol, cancelledCount))
		}
		s.appendMasterEvent(orgID, rec)
		return
	}

	if emergStop {
		rec.CopyStatus = "SKIPPED_EMERGENCY_STOP"
		if s.repo != nil && s.repo.IsAvailable() {
			_ = s.repo.UpdateMasterEventDispatch(ctx, orgID, masterUserID, evt.DedupKey, "", rec.CopyStatus, nil, "")
		}
		s.appendMasterEvent(orgID, rec)
		return
	}
	if !autoCopy {
		rec.CopyStatus = "SKIPPED_AUTO_COPY_OFF"
		if s.repo != nil && s.repo.IsAvailable() {
			_ = s.repo.UpdateMasterEventDispatch(ctx, orgID, masterUserID, evt.DedupKey, "", rec.CopyStatus, nil, "")
		}
		s.appendMasterEvent(orgID, rec)
		return
	}
	if evt.DeltaCopyQty.LessThanOrEqual(decimal.Zero) || evt.ExchangeCode != "shark" || evt.DedupKey == "" || evt.ExchangeOrderID == "" {
		s.appendMasterEvent(orgID, rec)
		return
	}
	if masterUserID == "" && s.repo != nil && s.repo.IsAvailable() {
		s.logger.Error("master_event_missing_owner_context", "org_id", orgID, "order_id", evt.ExchangeOrderID)
		rec.CopyStatus = "FAILED"
		s.appendMasterEvent(orgID, rec)
		return
	}

	// Preserve actual Side (BUY or SELL) and ReduceOnly flag separately — never convert every SELL into EXIT.
	cmdReq := MasterCommandRequest{
		IdempotencyKey:  evt.DedupKey,
		ExchangeCode:    evt.ExchangeCode,
		MarketType:      evt.MarketType,
		Symbol:          evt.Symbol,
		Side:            evt.Side,
		OrderType:       evt.OrderType,
		ReduceOnly:      evt.ReduceOnly,
		Quantity:        evt.DeltaCopyQty,
		LimitPrice:      evt.LimitPrice,
		StrategyGroupID: "master-copy-" + evt.ExchangeOrderID,
	}

	resp, err := s.dispatchCopyExecution(ctx, orgID, masterUserID, "master_trader", cmdReq, evt.AvgFillPrice)
	if err != nil {
		rec.CopyStatus = "FAILED"
		s.logger.Error("master_copy_dispatch_failed", "org_id", orgID, "order_id", evt.ExchangeOrderID, "error", err)
		if s.repo != nil && s.repo.IsAvailable() {
			_ = s.repo.UpdateMasterEventDispatch(ctx, orgID, masterUserID, evt.DedupKey, "", "FAILED", nil, err.Error())
		}
	} else {
		rec.MasterTradeID = resp.MasterTradeID
		rec.EligibleCount = resp.EligibleCount
		rec.IneligibleCount = resp.IneligibleCount
		rec.CopyStatus = "DISPATCHED"
		if s.repo != nil && s.repo.IsAvailable() {
			refs := make([]string, 0, len(resp.Jobs))
			for _, j := range resp.Jobs {
				refs = append(refs, j.JobID)
			}
			_ = s.repo.UpdateMasterEventDispatch(ctx, orgID, masterUserID, evt.DedupKey, resp.MasterTradeID, "DISPATCHED", refs, "")
		}
	}
	s.appendMasterEvent(orgID, rec)
}

func (s *Service) appendMasterEvent(orgID string, rec MasterDetectedRecord) {
	s.mu.Lock()
	s.masterEvents = append([]MasterDetectedRecord{rec}, s.masterEvents...)
	if len(s.masterEvents) > 300 {
		s.masterEvents = s.masterEvents[:300]
	}
	s.mu.Unlock()
	s.hub.Broadcast(orgID, "", "MASTER_EVENT_DETECTED", rec)
}

func (s *Service) SetPersistence(repo *repository.PostgresRepository, encryptor *security.EnvelopeEncryptor) {
	s.mu.Lock()
	s.repo = repo
	s.encryptor = encryptor
	mgr := s.listenerMgr
	s.mu.Unlock()
	if mgr != nil && repo != nil {
		mgr.SetDurableStore(repo)
	}
}

type AddClientRequest struct {
	ClientCode       string          `json:"client_code" binding:"required"`
	DisplayName      string          `json:"display_name" binding:"required"`
	Email            string          `json:"email" binding:"required,email"`
	PhoneE164        string          `json:"phone_e164"`
	ExchangeCode     string          `json:"exchange_code" binding:"required,oneof=shark binance bybit okx delta_india"`
	AccountLabel     string          `json:"account_label" binding:"required"`
	SizingMode       SizingMode      `json:"sizing_mode"`
	FixedQuantity    decimal.Decimal `json:"fixed_quantity"`
	MasterMultiplier decimal.Decimal `json:"master_multiplier"`
	AllocationPct    decimal.Decimal `json:"allocation_percentage"`
	MaxQtyPerTrade   decimal.Decimal `json:"max_qty_per_trade"`
	MaxOrderValue    decimal.Decimal `json:"max_order_value_usdt"`
	MaxDailyLoss     decimal.Decimal `json:"max_daily_loss_usdt"`
	MaxLeverage      int             `json:"max_leverage"`
}

func (s *Service) CreateClient(ctx context.Context, orgID, actorUserID, actorRole string, req AddClientRequest) (*ClientAccount, error) {
	sizing := req.SizingMode
	if sizing == "" {
		sizing = SizingMultiplier
	}
	mult := req.MasterMultiplier
	if mult.IsZero() {
		mult = decimal.NewFromInt(1)
	}
	maxQty := req.MaxQtyPerTrade
	if maxQty.IsZero() {
		maxQty = decimal.NewFromInt(1)
	}
	maxOrderVal := req.MaxOrderValue
	if maxOrderVal.IsZero() {
		maxOrderVal = decimal.NewFromInt(10000)
	}
	maxLoss := req.MaxDailyLoss
	if maxLoss.IsZero() {
		maxLoss = decimal.NewFromInt(2000)
	}
	maxLev := req.MaxLeverage
	if maxLev <= 0 {
		maxLev = 5
	}

	clientID := uuid.NewString()
	accountID := uuid.NewString()

	if s.repo != nil && s.repo.IsAvailable() {
		rec, err := s.repo.CreateClientWithAccount(ctx, repository.CreateClientInput{
			OrgID:            orgID,
			ActorUserID:      actorUserID,
			ActorRole:        actorRole,
			ClientCode:       req.ClientCode,
			DisplayName:      req.DisplayName,
			Email:            req.Email,
			PhoneE164:        req.PhoneE164,
			ExchangeCode:     req.ExchangeCode,
			AccountLabel:     req.AccountLabel,
			SizingMode:       string(sizing),
			FixedQty:         req.FixedQuantity,
			MasterMultiplier: mult,
			AllocationPct:    req.AllocationPct,
			MaxQtyPerTrade:   maxQty,
			MaxOrderValue:    maxOrderVal,
			MaxDailyLoss:     maxLoss,
			MaxLeverage:      maxLev,
		})
		if err != nil {
			return nil, err
		}
		clientID = rec.ClientID
		accountID = rec.AccountID
	}

	acct := &ClientAccount{
		ID:                 accountID,
		OrganizationID:     orgID,
		ClientID:           clientID,
		ClientName:         req.DisplayName,
		ExchangeCode:       req.ExchangeCode,
		AccountLabel:       req.AccountLabel,
		AccountStatus:      "ACTIVE",
		ConnectionStatus:   "PENDING",
		PermissionStatus:   "UNVERIFIED",
		WithdrawalDisabled: false,
		AutomatedTrading:   false, // Disabled until API connection is genuinely verified
		CopyBuy:            true,
		CopySell:           true,
		CopyExit:           true,
		AllowSpot:          req.ExchangeCode != exchanges.DeltaIndia,
		AllowDerivatives:   req.ExchangeCode != "binance",
		SizingMode:         sizing,
		FixedQuantity:      req.FixedQuantity,
		MasterMultiplier:   mult,
		AllocationPct:      req.AllocationPct,
		AvailableBalance:   decimal.Zero,
		OpenExposure:       decimal.Zero,
		DailyRealizedPnL:   decimal.Zero,
		RiskLimits: risk.RiskLimits{
			RiskProtectionEnabled: true,
			MaxQtyPerTrade:        maxQty,
			MaxOrderValueUSDT:     maxOrderVal,
			MaxOpenExposureUSDT:   maxOrderVal.Mul(decimal.NewFromInt(5)),
			MaxDailyLossUSDT:      maxLoss,
			MaxOpenPositions:      10,
			MaxTradesPerDay:       50,
			MaxPriceDeviationPct:  decimal.NewFromFloat(2.5),
			MaxLeverage:           maxLev,
			AllowedSymbols:        []string{"BTC/USDT", "ETH/USDT", "SOL/USDT", "BNB/USDT"},
			AllowedExchanges:      []string{req.ExchangeCode},
			AllowedMarketTypes:    []string{"SPOT", "FUTURES"},
		},
		LastSyncAt: time.Now().UTC(),
	}

	if req.ExchangeCode == exchanges.DeltaIndia {
		acct.RiskLimits.AllowedSymbols = []string{"BTC/USD", "ETH/USD", "SOL/USD"}
		acct.RiskLimits.AllowedMarketTypes = []string{"FUTURES"}
	}
	s.mu.Lock()
	s.accounts[accountID] = acct
	s.mu.Unlock()

	s.recordAudit(orgID, actorUserID, actorRole, "CLIENT_CREATED", "client_account", accountID,
		fmt.Sprintf("Created client %s (%s) on %s — awaiting API validation", req.DisplayName, req.ClientCode, req.ExchangeCode))
	return acct, nil
}

type ConnectAPIRequest struct {
	Rotate       bool   `json:"-"`
	ExchangeCode string `json:"exchange_code" binding:"required"`
	APIKey       string `json:"api_key" binding:"required"`
	APISecret    string `json:"api_secret" binding:"required"`
	Passphrase   string `json:"passphrase"`
}

// ConnectClientAPI genuinely authenticates credentials against the account's matching
// exchange adapter, rejects keys with withdrawal permissions enabled, encrypts via AES-256-GCM,
// and only then marks the account CONNECTED.
func (s *Service) ConnectClientAPI(ctx context.Context, orgID, actorUserID, actorRole, accountID string, req ConnectAPIRequest) (*ClientAccount, error) {
	if req.Rotate && ((actorRole != "client" && actorRole != "master_trader") || s.repo == nil || !s.repo.IsAvailable()) {
		return nil, fmt.Errorf("rotation requires a master admin or client owner and persistent storage")
	}
	s.mu.RLock()
	acct, ok := s.accounts[accountID]
	s.mu.RUnlock()
	if !ok || acct.OrganizationID != orgID {
		return nil, fmt.Errorf("account not found")
	}
	if acct.ExchangeCode != req.ExchangeCode {
		return nil, fmt.Errorf("exchange mismatch: account belongs to %s, cannot send credentials to %s", acct.ExchangeCode, req.ExchangeCode)
	}

	adapter, err := s.registry.Get(acct.ExchangeCode)
	if err != nil {
		return nil, fmt.Errorf("exchange adapter %s unavailable: %w", acct.ExchangeCode, err)
	}

	creds := exchanges.Credentials{
		APIKey:     req.APIKey,
		APISecret:  req.APISecret,
		Passphrase: req.Passphrase,
	}

	permStatus, withdrawalDisabled, err := adapter.ValidateCredentials(ctx, creds)
	if err != nil {
		s.recordAudit(orgID, actorUserID, actorRole, "API_VALIDATION_FAILED", "client_account", accountID,
			fmt.Sprintf("exchange=%s perm=%s", acct.ExchangeCode, permStatus))
		return nil, fmt.Errorf("exchange credential validation failed (%s): %w", permStatus, err)
	}
	if permStatus == "WITHDRAWAL_ENABLED_REJECTED" || (!withdrawalDisabled && permStatus != "UNKNOWN") {
		return nil, fmt.Errorf("security policy violation: withdrawal permissions must be disabled")
	}

	balances, err := adapter.GetBalances(ctx, creds)
	if err != nil {
		return nil, fmt.Errorf("credential authenticated but balance retrieval failed: %w", err)
	}
	settlementBalance := decimal.Zero
	foundBalance := false
	for _, b := range balances {
		if b.Asset == exchanges.SettlementAsset(acct.ExchangeCode) {
			foundBalance = true
			if b.Unavailable || b.Available.IsNegative() {
				permStatus = "UNVERIFIED"
				withdrawalDisabled = false
			}
			settlementBalance = b.Available
			break
		}
	}

	if !foundBalance || permStatus == "UNKNOWN" {
		permStatus = "UNVERIFIED"
	}
	masked := security.MaskAPIKey(req.APIKey)
	if s.repo != nil && s.repo.IsAvailable() {
		savedMask, err := s.repo.SaveEncryptedCredentials(
			ctx, orgID, actorUserID, actorRole, accountID, acct.ExchangeCode,
			security.CredentialPayload{
				APIKey:     req.APIKey,
				APISecret:  req.APISecret,
				Passphrase: req.Passphrase,
			},
			permStatus, withdrawalDisabled, settlementBalance, req.Rotate,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to persist encrypted credentials: %w", err)
		}
		masked = savedMask
	} else if s.encryptor != nil {
		// Verify encryption succeeds even when DB is not attached (e.g. dev mode)
		if _, err := s.encryptor.Encrypt(security.CredentialPayload{
			APIKey:     req.APIKey,
			APISecret:  req.APISecret,
			Passphrase: req.Passphrase,
		}); err != nil {
			return nil, fmt.Errorf("credential encryption failed: %w", err)
		}
	}

	s.mu.Lock()
	acct.ConnectionStatus = "CONNECTED"
	acct.APIKeyMasked = masked
	acct.PermissionStatus = permStatus
	acct.WithdrawalDisabled = withdrawalDisabled
	if permStatus != "READ_TRADE" || !withdrawalDisabled {
		acct.AutomatedTrading = false
	}
	acct.BalanceAvailable = permStatus == "READ_TRADE" && withdrawalDisabled
	acct.AvailableBalance = settlementBalance
	acct.LastSyncAt = time.Now().UTC()
	snapshot := *acct
	s.mu.Unlock()

	s.recordAudit(orgID, actorUserID, actorRole, "API_CONNECTED_AND_ENCRYPTED", "client_account", accountID,
		fmt.Sprintf("exchange=%s masked=%s perm=%s wd_disabled=%v", acct.ExchangeCode, masked, permStatus, withdrawalDisabled))
	return &snapshot, nil
}

// ApproveClientPermissions allows Master Admin to attest READ_TRADE + withdrawals disabled
// on an already-saved encrypted client credential version (admin-operated workflow).
func (s *Service) ApproveClientPermissions(ctx context.Context, orgID, actorUserID, actorRole, accountID string) (*ClientAccount, error) {
	if actorRole != "master_trader" {
		return nil, fmt.Errorf("master_trader role required")
	}
	s.mu.RLock()
	acct, ok := s.accounts[accountID]
	s.mu.RUnlock()
	if !ok || acct.OrganizationID != orgID {
		return nil, fmt.Errorf("account not found")
	}
	if s.repo != nil && s.repo.IsAvailable() {
		if err := s.repo.ApproveClientKeyPermissions(ctx, orgID, actorUserID, actorRole, accountID); err != nil {
			return nil, err
		}
	}
	s.mu.Lock()
	acct.ConnectionStatus = "CONNECTED"
	acct.PermissionStatus = "READ_TRADE"
	acct.WithdrawalDisabled = true
	acct.BalanceAvailable = true
	acct.LastSyncAt = time.Now().UTC()
	snapshot := *acct
	s.mu.Unlock()
	s.recordAudit(orgID, actorUserID, actorRole, "OPERATOR_PERMISSIONS_APPROVED", "client_account", accountID,
		fmt.Sprintf("exchange=%s master_admin_attested READ_TRADE and withdrawals_disabled", acct.ExchangeCode))
	return &snapshot, nil
}

// VerifyClientPermissions records an explicit, auditable operator verification of a client's
// exchange trading and withdrawal-restriction permissions when the exchange API does not expose them.
func (s *Service) VerifyClientPermissions(ctx context.Context, orgID, actorUserID, actorRole, accountID, permStatus string, withdrawalDisabled bool) (*ClientAccount, error) {
	if s.cfg.GetTradingMode() == config.ModeLive || s.repo != nil && s.repo.IsAvailable() {
		return nil, fmt.Errorf("live permission evidence must come from the exchange")
	}
	if actorRole != "master_trader" && actorRole != "platform_admin" {
		return nil, fmt.Errorf("operator role required to verify client permissions")
	}
	if permStatus != "READ_TRADE" && permStatus != "READ_ONLY" && permStatus != "UNKNOWN" && permStatus != "WITHDRAWAL_ENABLED_REJECTED" {
		return nil, fmt.Errorf("invalid permission status: %s", permStatus)
	}
	s.mu.RLock()
	acct, ok := s.accounts[accountID]
	s.mu.RUnlock()
	if !ok || acct.OrganizationID != orgID {
		return nil, fmt.Errorf("account not found")
	}
	if s.repo != nil && s.repo.IsAvailable() {
		if err := s.repo.UpdateClientPermissionVerification(ctx, orgID, actorUserID, actorRole, accountID, permStatus, withdrawalDisabled); err != nil {
			return nil, fmt.Errorf("persist permission verification: %w", err)
		}
	}
	s.mu.Lock()
	acct.PermissionStatus = permStatus
	acct.WithdrawalDisabled = withdrawalDisabled
	if permStatus != "READ_TRADE" || !withdrawalDisabled {
		acct.AutomatedTrading = false
	}
	s.mu.Unlock()
	s.recordAudit(orgID, actorUserID, actorRole, "CLIENT_PERMISSIONS_VERIFIED", "client_account", accountID,
		fmt.Sprintf("perm=%s wd_disabled=%v", permStatus, withdrawalDisabled))
	return acct, nil
}

func (s *Service) RevokeClientAPI(ctx context.Context, orgID, actorUserID, actorRole, clientID, accountID string) error {
	s.mu.Lock()
	acct, ok := s.accounts[accountID]
	if !ok || acct.OrganizationID != orgID {
		s.mu.Unlock()
		return fmt.Errorf("account not found")
	}
	if actorRole == "client" && acct.ClientID != clientID {
		s.mu.Unlock()
		return fmt.Errorf("forbidden")
	}
	acct.ConsentGranted = false
	acct.BalanceAvailable = false
	acct.ConnectionStatus = "REVOKED"
	acct.AutomatedTrading = false
	acct.APIKeyMasked = ""
	acct.PermissionStatus = "UNVERIFIED"
	acct.WithdrawalDisabled = false
	s.mu.Unlock()

	if s.repo != nil && s.repo.IsAvailable() {
		if err := s.repo.RevokeCredentials(ctx, orgID, actorUserID, actorRole, accountID); err != nil {
			return err
		}
	}
	s.recordAudit(orgID, actorUserID, actorRole, "API_CREDENTIALS_REVOKED", "client_account", accountID,
		"Client API access revoked and automated trading disabled")
	return nil
}

func (s *Service) StartWorkers(ctx context.Context) {
	s.pool.Start(ctx)
	go s.runDurableJobRecoveryLoop(ctx)
	go s.refreshAccounts(ctx)
}

func (s *Service) recordExecutionAttempt(rec execution.AttemptRecord) {
	if s.repo == nil || !s.repo.IsAvailable() || rec.ExecutionJobID == "" {
		return
	}
	s.mu.RLock()
	owner := s.masterOwners[rec.OrganizationID]
	s.mu.RUnlock()
	_ = s.repo.RecordExecutionAttempt(
		context.Background(),
		rec.OrganizationID,
		owner,
		rec.ExecutionJobID,
		rec.ClientAccountID,
		rec.MasterEventID,
		rec.ClientOrderID,
		rec.AttemptNumber,
		rec.RequestPayload,
		rec.SubmittedAt,
		rec.ExchangeOrderID,
		rec.ExchangeResponse,
		rec.ErrorMessage,
		rec.ReconciliationStatus,
	)
}

// Signals only accelerate the existing queue. PostgreSQL remains authoritative
// if another API instance takes the claim or the process loses the signal.
func (s *Service) wake() {
	select {
	case s.wakeQueue <- struct{}{}:
	default:
	}
}
func (s *Service) runDurableJobRecoveryLoop(ctx context.Context) {
	if !s.repo.IsAvailable() {
		return
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	workerID := "worker-" + uuid.NewString()
	mode := string(s.cfg.GetTradingMode())
	s.wake()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.wakeQueue:
		}
		free := cap(s.slots) - len(s.slots)
		if free <= 0 {
			continue
		}
		rec, err := s.repo.ClaimExpiredOrReconcilableJobs(ctx, workerID, mode, max(1, free/2))
		if err != nil {
			s.logger.Warn("claim_reconcilable_jobs_failed")
		}
		for _, j := range rec {
			s.slots <- struct{}{}
			s.enqueueClaimedJob(ctx, j, execution.StatusRECONCILIATION_REQUIRED)
		}
		free = cap(s.slots) - len(s.slots)
		if free == 0 {
			continue
		}
		jobs, err := s.repo.ClaimQueuedExecutionJobs(ctx, workerID, mode, free)
		if err != nil {
			s.logger.Warn("claim_execution_jobs_failed")
			continue
		}
		for _, j := range jobs {
			s.slots <- struct{}{}
			s.enqueueClaimedJob(ctx, j, execution.StatusCLAIMED)
		}
	}
}

func (s *Service) enqueueClaimedJob(ctx context.Context, j repository.ClaimedExecutionJob, targetStatus execution.Status) {
	done := func() { <-s.slots; s.wake() }
	s.mu.RLock()
	acct := s.accounts[j.ClientAccountID]
	owner := s.masterOwners[j.OrganizationID]
	s.mu.RUnlock()
	if acct == nil || acct.OrganizationID != j.OrganizationID || owner == "" {
		defer done()
		_ = s.repo.UpdateExecutionJobLifecycle(ctx, j.OrganizationID, owner, j.ID, string(execution.StatusRECONCILIATION_REQUIRED),
			j.ExchangeOrderID, decimal.Zero, decimal.Zero, j.RequestedQuantity, decimal.Zero,
			"CLIENT_ACCOUNT_MISSING", "Client account not found during worker dispatch", "REQUIRED", nil, nil, j.LeaseExpiresAt, nil, "")
		return
	}
	var creds exchanges.Credentials
	var protection *exchanges.DeltaProtection
	if j.ExchangeCode == exchanges.DeltaIndia && s.cfg.GetTradingMode() == config.ModeLive {
		protection = &exchanges.DeltaProtection{}
	}
	ok := s.pool.Enqueue(execution.Job{
		DeltaProtection: protection,
		OnDone:          done,
		Resolve: func(ctx context.Context) (exchanges.Credentials, error) {
			dec, code, err := s.repo.LoadDecryptedCredentials(ctx, j.OrganizationID, owner, "master_trader", j.ClientAccountID)
			if err != nil || code != j.ExchangeCode || dec.Revision != j.CredentialRevision {
				return exchanges.Credentials{}, fmt.Errorf("credential revision unavailable")
			}
			creds = exchanges.Credentials{APIKey: dec.APIKey, APISecret: dec.APISecret, Passphrase: dec.Passphrase}
			return creds, nil
		},
		BeforeSubmit: func(ctx context.Context) error {
			if (protection != nil && !s.cfg.IsDeltaIndiaLiveEnabled()) || s.registry.IsPaused(j.ExchangeCode) || s.IsOrgEmergencyStop(j.OrganizationID) || (s.cfg.GetTradingMode() == config.ModeLive && !s.cfg.IsLiveTradingEnabled()) {
				return fmt.Errorf("stopped")
			}
			if s.cfg.GetTradingMode() == config.ModeLive {
				adapter, err := s.registry.Get(j.ExchangeCode)
				if err != nil {
					return err
				}
				if !adapter.Capabilities().SupportsClientOrderID {
					return fmt.Errorf("unverified submission identity")
				}
				if j.ReduceOnly {
					positions, err := adapter.GetPositions(ctx, creds, j.Symbol)
					if err != nil || !matchesReduction(j, positions) {
						return fmt.Errorf("position drift")
					}
				}
				if protection != nil {
					preparer, ok := adapter.(*exchanges.DeltaIndiaAdapter)
					if !ok {
						return fmt.Errorf("Delta preflight unavailable")
					}
					ref, tolerance, err := s.repo.DeltaReference(ctx, j, owner)
					if err != nil {
						return err
					}
					*protection, err = preparer.PrepareDelta(ctx, creds, exchanges.OrderRequest{
						Symbol: j.Symbol, Side: j.Side, MarketType: j.MarketType,
						OrderType: j.OrderType, Quantity: j.RequestedQuantity, Price: j.LimitPrice,
						ReduceOnly: j.ReduceOnly, ClientOrderID: j.ClientOrderID,
					}, ref, tolerance)
					if err != nil {
						return err
					}
					j.DeltaPrice = protection.Price
				}
			}
			return s.repo.BeginSubmission(ctx, j, owner, string(s.cfg.GetTradingMode()), j.CredentialRevision)
		},
		PreviousQty: j.PreviousQty, PreviousAvg: j.PreviousAvg, PreviousFee: j.PreviousFee, ID: j.ID,
		OrganizationID:  j.OrganizationID,
		MasterTradeID:   j.MasterTradeID,
		MasterEventID:   j.MasterEventID,
		ClientID:        acct.ClientID,
		ClientName:      acct.ClientName,
		AccountID:       acct.ID,
		ExchangeCode:    j.ExchangeCode,
		Symbol:          j.Symbol,
		MarketType:      j.MarketType,
		Side:            j.Side,
		OrderType:       j.OrderType,
		ReduceOnly:      j.ReduceOnly,
		Quantity:        j.RequestedQuantity,
		LimitPrice:      j.LimitPrice,
		ClientOrderID:   j.ClientOrderID,
		ExchangeOrderID: j.ExchangeOrderID,
		AttemptNumber:   j.AttemptCount,
		LeaseExpiresAt:  j.LeaseExpiresAt,

		Status: targetStatus,
	})
	if !ok {
		defer done()
		// Explicit enqueue failure handling: release lease and mark FAILED so it is retried safely
		_ = s.repo.UpdateExecutionJobLifecycle(ctx, j.OrganizationID, owner, j.ID, string(execution.StatusFAILED),
			j.ExchangeOrderID, decimal.Zero, decimal.Zero, j.RequestedQuantity, decimal.Zero,
			"WORKER_QUEUE_FULL", "Worker pool queue full; scheduled for retry", "NONE", nil, nil, j.LeaseExpiresAt, nil, "")
	}
}

// propagateMasterCancellation cancels all outstanding client exchange orders associated with a master order.
func (s *Service) propagateMasterCancellation(ctx context.Context, orgID, masterUserID string, evt listener.DetectedMasterEvent) (allCancelled bool, cancelledCount int, firstErr error) {
	strategyGroupID := "master-copy-" + evt.ExchangeOrderID

	type cancelTarget struct {
		JobID           string
		AccountID       string
		ExchangeCode    string
		Symbol          string
		ExchangeOrderID string
		ClientOrderID   string
		Status          execution.Status
	}
	var targets []cancelTarget

	if s.repo != nil && s.repo.IsAvailable() {
		dbJobs, err := s.repo.ListCancellableJobsForMasterOrder(ctx, orgID, masterUserID, strategyGroupID)
		if err != nil {
			return false, 0, err
		}
		for _, j := range dbJobs {
			targets = append(targets, cancelTarget{
				JobID:           j.ID,
				AccountID:       j.ClientAccountID,
				ExchangeCode:    j.ExchangeCode,
				Symbol:          j.Symbol,
				ExchangeOrderID: j.ExchangeOrderID,
				ClientOrderID:   j.ClientOrderID,
				Status:          execution.Status(j.Status),
			})
		}
	} else {
		s.mu.RLock()
		jobIDs := append([]string(nil), s.strategyGroupJobs[orgID+":"+strategyGroupID]...)
		for _, jid := range jobIDs {
			if jr, ok := s.executions[jid]; ok {
				targets = append(targets, cancelTarget{
					JobID:           jr.JobID,
					AccountID:       jr.AccountID,
					ExchangeCode:    jr.ExchangeCode,
					Symbol:          jr.Symbol,
					ExchangeOrderID: jr.ExchangeOrderID,
					Status:          jr.Status,
				})
			}
		}
		s.mu.RUnlock()
	}

	if len(targets) == 0 {
		return true, 0, nil
	}

	allCancelled = true
	for _, tgt := range targets {
		if s.repo != nil && s.repo.IsAvailable() {
			cancelled, err := s.repo.CancelUnsubmitted(ctx, orgID, masterUserID, tgt.JobID)
			if err != nil {
				return false, cancelledCount, err
			}
			if cancelled {
				s.mu.Lock()
				if jr := s.executions[tgt.JobID]; jr != nil {
					jr.Status = execution.StatusCANCELLED
				}
				s.mu.Unlock()
				cancelledCount++
				continue
			}
		}
		if tgt.Status == execution.StatusFILLED || tgt.Status == execution.StatusCANCELLED || tgt.Status == execution.StatusREJECTED {
			continue
		}
		adapter, err := s.registry.Get(tgt.ExchangeCode)
		if err != nil {
			allCancelled = false
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		s.mu.RLock()
		acct := s.accounts[tgt.AccountID]
		s.mu.RUnlock()
		if acct == nil || acct.OrganizationID != orgID || acct.ExchangeCode != tgt.ExchangeCode {
			allCancelled = false
			errMsg := fmt.Sprintf("client account %s missing during cancellation", tgt.AccountID)
			if firstErr == nil {
				firstErr = fmt.Errorf("%s", errMsg)
			}
			if s.repo != nil && s.repo.IsAvailable() {
				_ = s.repo.MarkJobCancellation(ctx, orgID, masterUserID, tgt.JobID, string(execution.StatusRECONCILIATION_REQUIRED), errMsg, false)
			}
			s.mu.Lock()
			if jr, ok := s.executions[tgt.JobID]; ok {
				jr.Status = execution.StatusRECONCILIATION_REQUIRED
				jr.ErrorCode = "CLIENT_ACCOUNT_MISSING"
				jr.ErrorMessage = errMsg
			}
			s.mu.Unlock()
			continue
		}

		var creds exchanges.Credentials
		if s.repo != nil && s.repo.IsAvailable() {
			dec, code, credErr := s.repo.LoadDecryptedCredentials(ctx, orgID, masterUserID, "master_trader", acct.ID)
			if credErr == nil && code != acct.ExchangeCode {
				credErr = fmt.Errorf("credential exchange mismatch")
			}
			if credErr != nil {
				allCancelled = false
				if firstErr == nil {
					firstErr = credErr
				}
				_ = s.repo.MarkJobCancellation(ctx, orgID, masterUserID, tgt.JobID, string(execution.StatusRECONCILIATION_REQUIRED), credErr.Error(), false)
				continue
			}
			creds = exchanges.Credentials{APIKey: dec.APIKey, APISecret: dec.APISecret, Passphrase: dec.Passphrase}
		} else {
			creds = exchanges.Credentials{APIKey: acct.APIKeyMasked, APISecret: "demo-secret"}
		}

		exchOrdID := tgt.ExchangeOrderID
		deltaLive := tgt.ExchangeCode == exchanges.DeltaIndia && s.cfg.GetTradingMode() == config.ModeLive
		if (exchOrdID == "" || deltaLive) && tgt.ClientOrderID != "" {
			stResp, stErr := adapter.GetOrderStatus(ctx, creds, tgt.Symbol, exchOrdID, tgt.ClientOrderID)
			if stErr != nil {
				// Failed order-status lookup must NEVER mean local cancellation; mark RECONCILIATION_REQUIRED
				allCancelled = false
				if firstErr == nil {
					firstErr = stErr
				}
				if s.repo != nil && s.repo.IsAvailable() {
					_ = s.repo.MarkJobCancellation(ctx, orgID, masterUserID, tgt.JobID, string(execution.StatusRECONCILIATION_REQUIRED), "order status lookup failed: "+stErr.Error(), false)
				}
				s.mu.Lock()
				if jr, ok := s.executions[tgt.JobID]; ok {
					jr.Status = execution.StatusRECONCILIATION_REQUIRED
					jr.ErrorCode = "CANCEL_STATUS_LOOKUP_FAILED"
					jr.ErrorMessage = stErr.Error()
				}
				s.mu.Unlock()
				continue
			}
			if stResp != nil {
				if deltaLive && (stResp.Status == "CANCELLED" || stResp.Status == "FILLED") {
					if err := s.repo.MarkJobCancellation(ctx, orgID, masterUserID, tgt.JobID, string(execution.StatusRECONCILIATION_REQUIRED), "confirm final Delta fills", stResp.Status == "CANCELLED"); err != nil {
						return false, cancelledCount, err
					}
					if stResp.Status == "CANCELLED" {
						cancelledCount++
					} else {
						allCancelled = false
					}
					continue
				}
				exchOrdID = stResp.ExchangeOrderID
				if stResp.Status == "FILLED" {
					// Already filled on exchange; preserve filled state rather than cancelling
					if s.repo != nil && s.repo.IsAvailable() {
						now := time.Now().UTC()
						_ = s.repo.UpdateExecutionJobLifecycle(ctx, orgID, masterUserID, tgt.JobID, string(execution.StatusFILLED),
							exchOrdID, stResp.FilledQty, stResp.AvgFillPrice, decimal.Zero, stResp.FeeAmount,
							"", "", "RECONCILED_FILLED", &now, &now, nil, nil, stResp.FeeAsset)
					}
					continue
				}
				if stResp.Status == "CANCELLED" {
					if s.repo != nil && s.repo.IsAvailable() {
						_ = s.repo.MarkJobCancellation(ctx, orgID, masterUserID, tgt.JobID, string(execution.StatusCANCELLED), "", true)
					}
					cancelledCount++
					continue
				}
			}
		}

		if s.repo != nil && s.repo.IsAvailable() {
			_ = s.repo.MarkJobCancellation(ctx, orgID, masterUserID, tgt.JobID, string(execution.StatusCANCEL_PENDING), "", false)
		}

		if exchOrdID == "" || (deltaLive && tgt.ClientOrderID == "") {
			allCancelled = false
			if firstErr == nil {
				firstErr = fmt.Errorf("cancellation awaits order identity")
			}
			if s.repo != nil && s.repo.IsAvailable() {
				_ = s.repo.MarkJobCancellation(ctx, orgID, masterUserID, tgt.JobID, string(execution.StatusRECONCILIATION_REQUIRED), "missing exchange identity", false)
			}
			continue
		}
		if err := adapter.CancelOrder(ctx, creds, tgt.Symbol, exchOrdID); err != nil {
			allCancelled = false
			if firstErr == nil {
				firstErr = err
			}
			if s.repo != nil && s.repo.IsAvailable() {
				_ = s.repo.MarkJobCancellation(ctx, orgID, masterUserID, tgt.JobID, string(execution.StatusRECONCILIATION_REQUIRED), err.Error(), false)
			}
			continue
		}

		if deltaLive {
			// An acknowledged cancel can include fills since the last poll.
			if err := s.repo.MarkJobCancellation(ctx, orgID, masterUserID, tgt.JobID, string(execution.StatusRECONCILIATION_REQUIRED), "confirm final Delta fills", true); err != nil {
				return false, cancelledCount, err
			}
			cancelledCount++
			continue
		}
		if s.repo != nil && s.repo.IsAvailable() {
			_ = s.repo.MarkJobCancellation(ctx, orgID, masterUserID, tgt.JobID, string(execution.StatusCANCELLED), "", true)
		}
		s.mu.Lock()
		if jr, ok := s.executions[tgt.JobID]; ok {
			jr.Status = execution.StatusCANCELLED
		}
		s.mu.Unlock()
		cancelledCount++
	}
	return allCancelled, cancelledCount, firstErr
}

func (s *Service) StopWorkers() {
	s.pool.Stop()
}

func (s *Service) SetGlobalEmergencyStop(orgID, userID, role string, active bool, reason string) error {
	if s.repo != nil && s.repo.IsAvailable() && orgID != "" {
		if err := s.repo.SetOrganizationEmergencyStop(context.Background(), orgID, userID, role, active, reason); err != nil {
			if active {
				s.mu.Lock()
				s.orgEmergencyStop[orgID] = true
				s.mu.Unlock()
			}
			return fmt.Errorf("emergency stop persistence failed")
		}
	}
	s.mu.Lock()
	if orgID == "" {
		s.globalEmergencyStop = active
	}
	if orgID != "" {
		s.orgEmergencyStop[orgID] = active
	}
	s.mu.Unlock()

	action := "EMERGENCY_STOP_DEACTIVATED"
	if active {
		action = "EMERGENCY_STOP_ACTIVATED"
	}
	s.recordAudit(orgID, userID, role, action, "organization", orgID, reason)
	s.notif.Dispatch(orgID, userID, notifications.ChannelInApp, action, "Global Emergency Stop Updated", reason)
	s.hub.Broadcast(orgID, "", "EMERGENCY_STOP", map[string]any{"active": active, "reason": reason})
	return nil
}

func (s *Service) IsGlobalEmergencyStop() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.globalEmergencyStop
}

func (s *Service) IsOrgEmergencyStop(orgID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.globalEmergencyStop || s.orgEmergencyStop[orgID]
}

func (s *Service) dispatchCopyExecution(ctx context.Context, orgID, userID, role string, req MasterCommandRequest, refPrice decimal.Decimal) (*MasterCommandResponse, error) {
	if req.ExchangeCode != "shark" {
		return nil, fmt.Errorf("v1 copy-trading supports SharkExchange only")
	}

	s.mu.RLock()
	if existing, ok := s.commands[orgID+":"+req.IdempotencyKey]; ok {
		s.mu.RUnlock()
		return existing, nil
	}
	s.mu.RUnlock()

	if refPrice.IsZero() {
		if adapter, err := s.registry.Get("shark"); err == nil {
			if t, tErr := adapter.GetTicker(ctx, req.Symbol); tErr == nil {
				refPrice = t.LastPrice
			}
		}
	}

	s.mu.RLock()
	accts := make([]*ClientAccount, 0, len(s.accounts))
	for _, a := range s.accounts {
		if a.OrganizationID == orgID {
			snapshot := *a
			accts = append(accts, &snapshot)
		}
	}
	s.mu.RUnlock()

	masterID := uuid.NewSHA1(uuid.NameSpaceOID, []byte("cmd:"+orgID+":"+req.IdempotencyKey)).String()
	cmdResp := &MasterCommandResponse{
		MasterTradeID: masterID,
		Status:        "DISPATCHED",
		TradingMode:   s.cfg.GetTradingMode(),
		Jobs:          make([]execution.JobResult, 0, len(accts)),
		CreatedAt:     time.Now().UTC(),
	}

	for _, acct := range accts {
		target := req
		switch acct.ExchangeCode {
		case "shark":
		case exchanges.DeltaIndia:
			// The worker checks the actual Delta quote against the durable Shark event.
			symbol, ok := exchanges.DeltaTarget(target.Symbol, req.MarketType)
			if !ok || (s.cfg.GetTradingMode() == config.ModeLive && !s.cfg.IsDeltaIndiaLiveEnabled()) {
				s.recordAudit(orgID, userID, role, "RISK_BLOCKED", "client_account", acct.ID, "Delta India disabled or unsupported futures contract")
				cmdResp.IneligibleCount++
				continue
			}
			target.Symbol = symbol
		default:
			cmdResp.IneligibleCount++
			continue
		}
		qty := s.computeAccountQty(acct, target, refPrice)
		if req.ReduceOnly {
			s.mu.RLock()
			pos := s.positions[acct.ID+":"+req.MarketType+":"+target.Symbol+":default"]
			if pos == nil || pos.Status != "OPEN" || (req.Side == "BUY") != (pos.Side == "SHORT") {
				qty = decimal.Zero
			} else {
				qty = decimal.Min(qty, pos.Quantity)
			}
			s.mu.RUnlock()
		}
		if acct.ExchangeCode == exchanges.DeltaIndia {
			if _, err := exchanges.DeltaContracts(target.Symbol, target.OrderType, qty, target.LimitPrice); err != nil {
				s.recordAudit(orgID, userID, role, "RISK_BLOCKED", "client_account", acct.ID, "Invalid Delta contract size or price tick")
				cmdResp.IneligibleCount++
				continue
			}
		}
		res := risk.Validate(
			risk.GlobalContext{
				GlobalEmergencyStop: s.IsOrgEmergencyStop(orgID),
				ExchangePaused:      s.registry.IsPaused(acct.ExchangeCode),
				ExchangeHealthy:     true,
			},
			s.toRiskAccountState(acct),
			acct.RiskLimits,
			risk.OrderCheckInput{
				ExchangeCode:   acct.ExchangeCode,
				Symbol:         target.Symbol,
				MarketType:     req.MarketType,
				Side:           req.Side,
				OrderType:      req.OrderType,
				ReduceOnly:     req.ReduceOnly,
				Quantity:       qty,
				ReferencePrice: refPrice,
				LimitPrice:     req.LimitPrice,
				Leverage:       1,
			},
		)
		if !res.Passed {
			s.recordAudit(orgID, userID, role, "RISK_BLOCKED", "client_account", acct.ID, fmt.Sprint(res.FailedChecks))
			cmdResp.IneligibleCount++
			continue
		}

		// The durable worker resolves credentials only after claiming a job.
		if s.cfg.GetTradingMode() == config.ModeLive && (s.repo == nil || !s.repo.IsAvailable()) {
			cmdResp.IneligibleCount++
			continue
		}
		cmdResp.EligibleCount++
		orderSide := req.Side

		if req.Side == "EXIT" {
			orderSide = "SELL"
		}

		jobID := uuid.NewSHA1(uuid.NameSpaceOID, []byte("job:"+orgID+":"+req.IdempotencyKey+":"+acct.ID)).String()
		initialRes := execution.JobResult{
			JobID:             jobID,
			MasterTradeID:     masterID,
			AccountID:         acct.ID,
			ClientName:        acct.ClientName,
			ExchangeCode:      acct.ExchangeCode,
			Symbol:            target.Symbol,
			Side:              orderSide,
			RequestedQuantity: qty,
			Status:            execution.StatusQUEUED,
		}
		s.mu.Lock()
		s.executions[jobID] = &initialRes
		s.mu.Unlock()
		cmdResp.Jobs = append(cmdResp.Jobs, initialRes)
	}

	if s.repo != nil && s.repo.IsAvailable() && len(cmdResp.Jobs) > 0 {
		persistJobs := make([]repository.PersistedJobSpec, 0, len(cmdResp.Jobs))
		for _, j := range cmdResp.Jobs {
			persistJobs = append(persistJobs, repository.PersistedJobSpec{
				ExchangeCode:  j.ExchangeCode,
				Symbol:        j.Symbol,
				JobID:         j.JobID,
				AccountID:     j.AccountID,
				ClientOrderID: copyOrderID(j.ExchangeCode, j.JobID),
				Qty:           j.RequestedQuantity,
				ReduceOnly:    req.ReduceOnly || req.Side == "EXIT",
			})
		}
		authMasterID, authJobs, err := s.repo.PersistCopyCommandAndJobs(
			ctx, orgID, userID, role, masterID, req.IdempotencyKey, string(s.cfg.GetTradingMode()),
			req.ExchangeCode, req.MarketType, req.Symbol, req.Side, req.OrderType,
			req.Quantity, req.LimitPrice, req.StrategyGroupID, persistJobs,
		)
		if err != nil {
			return nil, fmt.Errorf("persist copy command & jobs: %w", err)
		}
		s.wake()
		cmdResp.MasterTradeID = authMasterID
		for i, aj := range authJobs {
			if i < len(cmdResp.Jobs) {
				cmdResp.Jobs[i].JobID = aj.JobID
				cmdResp.Jobs[i].MasterTradeID = authMasterID
				cmdResp.Jobs[i].Status = execution.Status(aj.Status)
			}
		}
		// PostgreSQL is the single authoritative execution queue: runDurableJobRecoveryLoop
		// claims QUEUED rows via FOR UPDATE SKIP LOCKED and dispatches them once.
	} else {
		// Non-DB / in-memory mode: enqueue directly with explicit failure handling
		for i := range cmdResp.Jobs {
			j := &cmdResp.Jobs[i]
			acct := s.accounts[j.AccountID]
			if acct == nil {
				j.Status = execution.StatusFAILED
				j.ErrorCode = "CLIENT_ACCOUNT_MISSING"
				j.ErrorMessage = "Client account not found before enqueue"
				continue
			}
			creds := exchanges.Credentials{APIKey: acct.APIKeyMasked, APISecret: "demo-secret"}
			enqueued := s.pool.Enqueue(execution.Job{
				ID:             j.JobID,
				OrganizationID: orgID,
				MasterTradeID:  masterID,
				MasterEventID:  req.IdempotencyKey,
				ClientID:       acct.ClientID,
				ClientName:     acct.ClientName,
				AccountID:      acct.ID,
				ExchangeCode:   j.ExchangeCode,
				Symbol:         j.Symbol,
				MarketType:     req.MarketType,
				Side:           j.Side,
				OrderType:      req.OrderType,
				ReduceOnly:     req.ReduceOnly || req.Side == "EXIT",
				Quantity:       j.RequestedQuantity,
				LimitPrice:     req.LimitPrice,
				ClientOrderID:  copyOrderID(j.ExchangeCode, j.JobID),
				Credentials:    creds,
				Status:         execution.StatusQUEUED,
			})
			if !enqueued {
				j.Status = execution.StatusFAILED
				j.ErrorCode = "WORKER_QUEUE_FULL"
				j.ErrorMessage = "In-memory worker queue full"
				s.logger.Error("worker_enqueue_failed", "job_id", j.JobID, "account_id", j.AccountID)
			}
		}
	}

	s.mu.Lock()
	s.commands[orgID+":"+req.IdempotencyKey] = cmdResp
	if req.StrategyGroupID != "" {
		sgKey := orgID + ":" + req.StrategyGroupID
		for i := range cmdResp.Jobs {
			jr := cmdResp.Jobs[i]
			if prev := s.executions[jr.JobID]; prev == nil || prev.Status == execution.StatusQUEUED {
				s.executions[jr.JobID] = &jr
			}
			s.strategyGroupJobs[sgKey] = append(s.strategyGroupJobs[sgKey], jr.JobID)
		}
	}
	s.mu.Unlock()

	s.recordAudit(orgID, userID, role, "COPY_TRADE_DISPATCHED", "master_trade_command", masterID,
		fmt.Sprintf("%s %s %s (%d eligible, %d ineligible)", req.Side, req.Quantity.String(), req.Symbol, cmdResp.EligibleCount, cmdResp.IneligibleCount))
	s.hub.Broadcast(orgID, "", "MASTER_TRADE_DISPATCHED", cmdResp)
	return cmdResp, nil
}

func (s *Service) handleJobResult(res execution.JobResult) {
	s.mu.RLock()
	acct, hasAcct := s.accounts[res.AccountID]
	orgID := ""
	clientID := ""
	masterOwner := ""
	if hasAcct {
		orgID = acct.OrganizationID
		clientID = acct.ClientID
		masterOwner = s.masterOwners[orgID]

	}
	s.mu.RUnlock()
	if !hasAcct {
		return
	}
	if s.repo != nil && s.repo.IsAvailable() && orgID != "" {
		remaining := res.RequestedQuantity.Sub(res.FilledQuantity)
		if remaining.IsNegative() {
			remaining = decimal.Zero
		}
		var completedAt *time.Time
		if res.Status == execution.StatusFILLED || res.Status == execution.StatusCANCELLED || res.Status == execution.StatusREJECTED {
			now := time.Now().UTC()
			completedAt = &now
		}
		reconcileSt := "NONE"
		if res.Status == execution.StatusRECONCILIATION_REQUIRED {
			reconcileSt = "REQUIRED"
		}
		if err := s.repo.UpdateExecutionJobLifecycle(
			context.Background(), orgID, masterOwner, res.JobID, string(res.Status),
			res.ExchangeOrderID, res.FilledQuantity, res.AvgFillPrice, remaining, res.FeeAmount,
			res.ErrorCode, res.ErrorMessage, reconcileSt, res.AckAt, completedAt, res.Lease, res.DispatchedAt, res.FeeAsset,
		); err != nil {
			s.logger.Error("execution_result_not_committed", "job_id", res.JobID)
			return
		}
		if masterOwner != "" {
			_ = s.repo.PersistLatency(context.Background(), orgID, masterOwner, "master_trader",
				res.MasterTradeID, res.JobID, res.AccountID, res.ExchangeCode, res.Symbol, res.WorkerLatencyMs, res.APISubmissionMs)
		}
	}

	s.mu.Lock()
	previous := s.executions[res.JobID]
	oldQty, oldValue, oldFee := res.PreviousQty, res.PreviousQty.Mul(res.PreviousAvg), res.PreviousFee
	if previous != nil && previous.FilledQuantity.GreaterThanOrEqual(oldQty) {
		if previous.Status == execution.StatusFILLED || previous.Status == execution.StatusCANCELLED {
			s.mu.Unlock()
			return
		}
		oldQty = previous.FilledQuantity
		oldValue = oldQty.Mul(previous.AvgFillPrice)
		oldFee = previous.FeeAmount
		if res.DispatchedAt == nil {
			res.DispatchedAt = previous.DispatchedAt
			res.APISubmissionMs = previous.APISubmissionMs
		}
		if res.Status == execution.StatusRECONCILIATION_REQUIRED {
			res.FilledQuantity = oldQty
			res.AvgFillPrice = previous.AvgFillPrice
			res.FeeAmount = oldFee
		}
	}
	delta := res.FilledQuantity.Sub(oldQty)
	if delta.IsNegative() {
		s.mu.Unlock()
		return
	}
	snapshot := res
	s.executions[res.JobID] = &snapshot
	if delta.IsPositive() && res.AvgFillPrice.IsPositive() {
		px := res.FilledQuantity.Mul(res.AvgFillPrice).Sub(oldValue).Div(delta)
		fee := res.FeeAmount.Sub(oldFee)
		if res.FeeAsset != exchanges.SettlementAsset(acct.ExchangeCode) {
			fee = decimal.Zero
		}
		if res.Status == execution.StatusFILLED || res.Status == execution.StatusPARTIALLY_FILLED || res.Status == execution.StatusCANCELLED {
			if oldQty.IsZero() {
				acct.TradesToday++
			}
			bookKey := acct.ID + ":" + res.MarketType + ":" + res.Symbol
			book, ok := s.books[bookKey]
			if !ok {
				book = &pnl.PositionBook{CostBasisMethod: pnl.CostBasisWeightedAverage}
				s.books[bookKey] = book
			}
			realized := book.ApplyFill(pnl.FillInput{
				Side:      res.Side,
				Quantity:  delta,
				Price:     px,
				FeeAmount: fee,
			})
			acct.DailyRealizedPnL = acct.DailyRealizedPnL.Add(realized).Sub(fee)

			posKey := acct.ID + ":" + res.MarketType + ":" + res.Symbol + ":default"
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
					MarketType:      res.MarketType,
					Side:            map[bool]string{true: "SHORT", false: "LONG"}[book.Quantity.IsNegative()],
					Quantity:        book.Quantity.Abs(),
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

	if orgID != "" {
		s.hub.Broadcast(orgID, clientID, "EXECUTION_UPDATE", res)
		if res.Status == execution.StatusREJECTED || res.Status == execution.StatusRECONCILIATION_REQUIRED {
			s.notif.Dispatch(orgID, "", notifications.ChannelInApp, "EXECUTION_"+string(res.Status),
				fmt.Sprintf("%s %s %s", res.ClientName, res.Symbol, res.Status), res.ErrorMessage)
		}
	}
}

func (s *Service) computeAccountQty(acct *ClientAccount, req MasterCommandRequest, refPrice decimal.Decimal) decimal.Decimal {
	if req.Side == "EXIT" {
		s.mu.RLock()
		defer s.mu.RUnlock()
		posKey := acct.ID + ":" + req.MarketType + ":" + req.Symbol + ":default"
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
	if s.repo != nil && s.repo.IsAvailable() && userID != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := s.repo.RecordAuditLog(ctx, orgID, userID, role, action, resType, resID, details); err != nil {
			s.logger.Warn("audit_write_failed", "action", action)
		}
	}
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
		copy := *a
		_, busy := s.refreshing.Load(a.ID)
		copy.SyncState = syncState(copy, busy, time.Now())
		out = append(out, &copy)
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
	if s.repo != nil && s.repo.IsAvailable() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		active, consent, paused, err := s.repo.ChangeParticipation(ctx, orgID, userID, role, accountID, enabled)
		if err != nil {
			return nil, fmt.Errorf("could not save participation")
		}
		acct.ConsentGranted = consent
		acct.OperatorPaused = paused
		enabled = active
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
		copy := *j
		out = append(out, &copy)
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
		copy := *p
		out = append(out, &copy)
	}
	return out
}

func (s *Service) ListAuditLogs(orgID string) []AuditLogEntry {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]AuditLogEntry, 0)
	for _, a := range s.auditLogs {
		if a.OrgID == orgID {
			out = append(out, a)
		}
	}
	return out
}

func (s *Service) ListLatency(orgID string) []LatencyRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]LatencyRecord, 0)
	for _, l := range s.latencyRecords {
		if e := s.executions[l.JobID]; e != nil && s.accounts[e.AccountID] != nil && s.accounts[e.AccountID].OrganizationID == orgID {
			// Scope via account lookup when available
			out = append(out, l)
		}
	}
	return out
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

func matchesReduction(j repository.ClaimedExecutionJob, positions []exchanges.Position) bool {
	if j.MarketType != "FUTURES" || !j.RequestedQuantity.IsPositive() {
		return false
	}
	matches := 0
	for _, pos := range positions {
		if pos.Symbol != j.Symbol || pos.MarketType != j.MarketType {
			continue
		}
		if pos.PositionID == "" || pos.Quantity.LessThan(j.RequestedQuantity) || !(pos.Side == "LONG" && j.Side == "SELL" || pos.Side == "SHORT" && j.Side == "BUY") {
			return false
		}
		matches++
	}
	return matches == 1
}

func (s *Service) SetLimits(ctx context.Context, org, user, role, client, id string, l repository.Limits) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.accounts[id]
	if a == nil || a.OrganizationID != org || (role == "client" && a.ClientID != client) {
		return fmt.Errorf("account unavailable")
	}
	if err := s.repo.SetLimits(ctx, org, user, role, id, l); err != nil {
		return err
	}
	a.RiskLimits.MaxQtyPerTrade = l.Quantity
	a.RiskLimits.MaxOrderValueUSDT = l.Value
	a.RiskLimits.MaxDailyLossUSDT = l.Loss
	a.RiskLimits.MaxLeverage = l.Leverage
	a.RiskLimits.RiskProtectionEnabled = true
	a.CopyBuy, a.CopySell, a.CopyExit, a.AllowSpot, a.AllowDerivatives = l.Buy, l.Sell, l.Exit, l.Spot, l.Derivatives
	return nil
}

func copyOrderID(exchange, id string) string {
	if exchange == exchanges.DeltaIndia {
		return strings.ReplaceAll(id, "-", "")
	}
	return "mc-" + id[:12]
}
