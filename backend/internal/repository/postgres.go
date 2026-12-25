package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"github.com/trading-platform/backend/internal/database"
	"github.com/trading-platform/backend/internal/listener"
	"github.com/trading-platform/backend/internal/security"
)

// PostgresRepository persists clients, client_accounts, AES-256-GCM encrypted credentials,
// master_exchange_connections, durable master_detected_events, master_order_copy_state,
// master_trade_commands, execution_jobs, latency_metrics, and audit_logs in PostgreSQL
// using transaction-scoped RLS context (WithTenantTx).
type PostgresRepository struct {
	db        *database.DB
	encryptor *security.EnvelopeEncryptor
}

func NewPostgresRepository(db *database.DB, encryptor *security.EnvelopeEncryptor) *PostgresRepository {
	return &PostgresRepository{
		db:        db,
		encryptor: encryptor,
	}
}

func (r *PostgresRepository) IsAvailable() bool {
	return r != nil && r.db != nil && r.db.Pool != nil
}

type CreateClientInput struct {
	OrgID            string
	ActorUserID      string
	ActorRole        string
	ClientCode       string
	DisplayName      string
	Email            string
	PhoneE164        string
	ExchangeCode     string
	AccountLabel     string
	SizingMode       string
	FixedQty         decimal.Decimal
	MasterMultiplier decimal.Decimal
	AllocationPct    decimal.Decimal
	MaxOrderValue    decimal.Decimal
	MaxDailyLoss     decimal.Decimal
	MaxQtyPerTrade   decimal.Decimal
	MaxLeverage      int
}

type CreatedAccountRecord struct {
	ClientID   string
	AccountID  string
	ExchangeID string
}

type HydratedClientAccount struct {
	ConsentGranted, OperatorPaused, BalanceAvailable bool
	ID                                               string
	OrganizationID                                   string
	ClientID                                         string
	ClientName                                       string
	ExchangeCode                                     string
	AccountLabel                                     string
	AccountStatus                                    string
	ConnectionStatus                                 string
	APIKeyMasked                                     string
	PermissionStatus                                 string
	WithdrawalDisabled                               bool
	AutomatedTrading                                 bool
	CopyBuy                                          bool
	CopySell                                         bool
	CopyExit                                         bool
	AllowSpot                                        bool
	AllowDerivatives                                 bool
	SizingMode                                       string
	FixedQuantity                                    decimal.Decimal
	MasterMultiplier                                 decimal.Decimal
	AllocationPct                                    decimal.Decimal
	AvailableBalance                                 decimal.Decimal
	MaxQtyPerTrade                                   decimal.Decimal
	MaxOrderValueUSDT                                decimal.Decimal
	MaxOpenExposureUSDT                              decimal.Decimal
	MaxDailyLossUSDT                                 decimal.Decimal
	MaxOpenPositions                                 int
	MaxTradesPerDay                                  int
	MaxPriceDeviationPct                             decimal.Decimal
	MaxLeverage                                      int
	AllowedSymbols                                   []string
	AllowedExchanges                                 []string
	AllowedMarketTypes                               []string
	RiskProtectionEnabled                            bool
	LastSyncAt                                       time.Time
}

type ActiveMasterBootstrap struct {
	ConnectionID       string
	OrganizationID     string
	MasterUserID       string
	ExchangeCode       string
	APIKeyMasked       string
	PermissionStatus   string
	WithdrawalDisabled bool
	ReplicationPolicy  string
	AutoCopyEnabled    bool
	LastSyncAt         *time.Time
	LastEventAt        *time.Time
}

func (r *PostgresRepository) CreateClientWithAccount(ctx context.Context, in CreateClientInput) (*CreatedAccountRecord, error) {
	if !r.IsAvailable() {
		return nil, fmt.Errorf("database repository not initialized")
	}

	var out CreatedAccountRecord
	err := r.db.WithTenantTx(ctx, in.ActorUserID, in.OrgID, in.ActorRole, func(tx pgx.Tx) error {
		var exchangeID string
		if err := tx.QueryRow(ctx, `SELECT id FROM exchanges WHERE code = $1`, in.ExchangeCode).Scan(&exchangeID); err != nil {
			return fmt.Errorf("exchange %q not found: %w", in.ExchangeCode, err)
		}

		clientID := uuid.NewString()
		_, err := tx.Exec(ctx,
			`INSERT INTO clients (id, organization_id, client_code, display_name, email, phone_e164, status,user_id)
			 VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), 'ACTIVE',(SELECT p.id FROM profiles p JOIN organization_members m ON m.user_id=p.id
 JOIN roles r ON r.id=m.role_id WHERE m.organization_id=$2 AND m.is_active AND p.is_active AND r.name='client' AND lower(p.email)=lower($5)))`,
			clientID, in.OrgID, in.ClientCode, in.DisplayName, in.Email, in.PhoneE164,
		)
		if err != nil {
			return fmt.Errorf("insert client: %w", err)
		}

		accountID := uuid.NewString()
		_, err = tx.Exec(ctx,
			`INSERT INTO client_accounts (id, organization_id, client_id, exchange_id, account_label, account_status)
			 VALUES ($1, $2, $3, $4, $5, 'ACTIVE')`,
			accountID, in.OrgID, clientID, exchangeID, in.AccountLabel,
		)
		if err != nil {
			return fmt.Errorf("insert client_account: %w", err)
		}

		_, err = tx.Exec(ctx,
			`INSERT INTO account_exchange_connections (organization_id, client_account_id, exchange_id, connection_status, api_permission_status, withdrawal_disabled_verified)
			 VALUES ($1, $2, $3, 'PENDING', 'UNVERIFIED', FALSE)`,
			in.OrgID, accountID, exchangeID,
		)
		if err != nil {
			return fmt.Errorf("insert connection: %w", err)
		}

		_, err = tx.Exec(ctx,
			`INSERT INTO account_permissions (client_account_id, automated_trading_enabled, copy_master_buy, copy_master_sell, copy_master_exit, allow_spot_trading, allow_derivatives_trading)
			 VALUES ($1, FALSE, TRUE, TRUE, TRUE, $3, $2)`,
			accountID, in.ExchangeCode != "binance", in.ExchangeCode != "delta_india",
		)
		if err != nil {
			return fmt.Errorf("insert permissions: %w", err)
		}

		_, err = tx.Exec(ctx,
			`INSERT INTO account_trading_settings (client_account_id, sizing_mode, fixed_quantity, master_multiplier, allocation_percentage)
			 VALUES ($1, $2, $3, $4, $5)`,
			accountID, in.SizingMode, in.FixedQty.String(), in.MasterMultiplier.String(), in.AllocationPct.String(),
		)
		if err != nil {
			return fmt.Errorf("insert trading settings: %w", err)
		}

		allowedExch, _ := json.Marshal([]string{in.ExchangeCode})
		_, err = tx.Exec(ctx,
			`INSERT INTO account_risk_settings (client_account_id, max_qty_per_trade, max_order_value_usdt, max_daily_loss_usdt, max_leverage, allowed_exchanges)
			 VALUES ($1, $2, $3, $4, $5, $6)`,
			accountID, in.MaxQtyPerTrade.String(), in.MaxOrderValue.String(), in.MaxDailyLoss.String(), in.MaxLeverage, allowedExch,
		)
		if err != nil {
			return fmt.Errorf("insert risk settings: %w", err)
		}
		if in.ExchangeCode == "delta_india" {
			if _, err = tx.Exec(ctx, `UPDATE account_risk_settings SET allowed_market_types='["FUTURES"]',allowed_symbols='["BTC/USD","ETH/USD","SOL/USD"]' WHERE client_account_id=$1`, accountID); err != nil {
				return err
			}
		}

		out = CreatedAccountRecord{ClientID: clientID, AccountID: accountID, ExchangeID: exchangeID}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ListActiveMasterConnections discovers active master connections at backend startup.
func (r *PostgresRepository) ListActiveMasterConnections(ctx context.Context, mode string) ([]ActiveMasterBootstrap, error) {
	if !r.IsAvailable() {
		return nil, nil
	}
	rows, err := r.db.Pool.Query(ctx, `SELECT m.* FROM app_list_active_master_connections() m JOIN organizations o ON o.id=m.organization_id WHERE o.trading_mode=$1`, mode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ActiveMasterBootstrap
	for rows.Next() {
		var m ActiveMasterBootstrap
		if err := rows.Scan(
			&m.ConnectionID, &m.OrganizationID, &m.MasterUserID, &m.ExchangeCode,
			&m.APIKeyMasked, &m.PermissionStatus, &m.WithdrawalDisabled,
			&m.ReplicationPolicy, &m.AutoCopyEnabled, &m.LastSyncAt, &m.LastEventAt,
		); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// LoadOrgClientAccounts restores all client accounts, permissions, sizing, and risk settings
// for a single organization inside a tenant-scoped RLS transaction.
func (r *PostgresRepository) LoadOrgClientAccounts(ctx context.Context, orgID, actorUserID, actorRole string) ([]HydratedClientAccount, error) {
	if !r.IsAvailable() {
		return nil, nil
	}
	var out []HydratedClientAccount
	err := r.db.WithTenantTx(ctx, actorUserID, orgID, actorRole, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT
				ca.id, ca.organization_id, ca.client_id, c.display_name, e.code,
				ca.account_label, ca.account_status, aec.connection_status,
				COALESCE(eec.api_key_masked, ''), aec.api_permission_status, aec.withdrawal_disabled_verified,
				(ap.automated_trading_enabled AND NOT ap.operator_paused AND ap.client_consent_granted_at IS NOT NULL AND ap.client_consent_revoked_at IS NULL),
 (ap.automated_trading_enabled AND ap.client_consent_granted_at IS NOT NULL AND ap.client_consent_revoked_at IS NULL),ap.operator_paused,aec.balance_available, ap.copy_master_buy, ap.copy_master_sell, ap.copy_master_exit,
				ap.allow_spot_trading, ap.allow_derivatives_trading,
				ats.sizing_mode, ats.fixed_quantity::text, ats.master_multiplier::text, ats.allocation_percentage::text,
				ca.available_balance::text,
				ars.risk_protection_enabled, ars.max_qty_per_trade::text, ars.max_order_value_usdt::text,
				ars.max_open_exposure_usdt::text, ars.max_daily_loss_usdt::text, ars.max_open_positions,
				ars.max_trades_per_day, ars.max_price_deviation_pct::text, ars.max_leverage,
				ars.allowed_symbols, ars.allowed_exchanges, ars.allowed_market_types,
				COALESCE(ca.last_sync_at, ca.updated_at)
			FROM client_accounts ca
			JOIN clients c ON c.id = ca.client_id
			JOIN exchanges e ON e.id = ca.exchange_id
			JOIN account_exchange_connections aec ON aec.client_account_id = ca.id
			JOIN account_permissions ap ON ap.client_account_id = ca.id
			JOIN account_trading_settings ats ON ats.client_account_id = ca.id
			JOIN account_risk_settings ars ON ars.client_account_id = ca.id
			LEFT JOIN encrypted_exchange_credentials eec ON eec.client_account_id = ca.id AND eec.is_active = TRUE
			WHERE ca.organization_id = $1
		`, orgID)
		if err != nil {
			return err
		}
		defer rows.Close()

		for rows.Next() {
			var h HydratedClientAccount
			var fixedStr, multStr, allocStr, availStr string
			var maxQtyStr, maxValStr, maxExpStr, maxLossStr, maxDevStr string
			var symsRaw, exchsRaw, mktsRaw []byte
			if err := rows.Scan(
				&h.ID, &h.OrganizationID, &h.ClientID, &h.ClientName, &h.ExchangeCode,
				&h.AccountLabel, &h.AccountStatus, &h.ConnectionStatus,
				&h.APIKeyMasked, &h.PermissionStatus, &h.WithdrawalDisabled,
				&h.AutomatedTrading, &h.ConsentGranted, &h.OperatorPaused, &h.BalanceAvailable, &h.CopyBuy, &h.CopySell, &h.CopyExit,
				&h.AllowSpot, &h.AllowDerivatives,
				&h.SizingMode, &fixedStr, &multStr, &allocStr,
				&availStr,
				&h.RiskProtectionEnabled, &maxQtyStr, &maxValStr,
				&maxExpStr, &maxLossStr, &h.MaxOpenPositions,
				&h.MaxTradesPerDay, &maxDevStr, &h.MaxLeverage,
				&symsRaw, &exchsRaw, &mktsRaw,
				&h.LastSyncAt,
			); err != nil {
				return err
			}
			h.FixedQuantity, _ = decimal.NewFromString(fixedStr)
			h.MasterMultiplier, _ = decimal.NewFromString(multStr)
			h.AllocationPct, _ = decimal.NewFromString(allocStr)
			h.AvailableBalance, _ = decimal.NewFromString(availStr)
			h.MaxQtyPerTrade, _ = decimal.NewFromString(maxQtyStr)
			h.MaxOrderValueUSDT, _ = decimal.NewFromString(maxValStr)
			h.MaxOpenExposureUSDT, _ = decimal.NewFromString(maxExpStr)
			h.MaxDailyLossUSDT, _ = decimal.NewFromString(maxLossStr)
			h.MaxPriceDeviationPct, _ = decimal.NewFromString(maxDevStr)
			_ = json.Unmarshal(symsRaw, &h.AllowedSymbols)
			_ = json.Unmarshal(exchsRaw, &h.AllowedExchanges)
			_ = json.Unmarshal(mktsRaw, &h.AllowedMarketTypes)
			out = append(out, h)
		}
		return rows.Err()
	})
	return out, err
}

func (r *PostgresRepository) SaveEncryptedCredentials(
	ctx context.Context,
	orgID, actorUserID, actorRole, accountID, exchangeCode string,
	payload security.CredentialPayload,
	permissionStatus string,
	withdrawalDisabled bool,
	availableBalance decimal.Decimal,
	rotateOnly bool,
) (maskedKey string, err error) {
	if !r.IsAvailable() || r.encryptor == nil {
		return "", fmt.Errorf("repository or encryptor unavailable")
	}

	maskedKey = security.MaskAPIKey(payload.APIKey)

	err = r.db.WithTenantTx(ctx, actorUserID, orgID, actorRole, func(tx pgx.Tx) error {
		var exchangeID string
		if err := tx.QueryRow(ctx, `SELECT id FROM exchanges WHERE code = $1`, exchangeCode).Scan(&exchangeID); err != nil {
			return err
		}

		var locked string
		if err := tx.QueryRow(ctx, `SELECT a.id FROM client_accounts a JOIN clients c ON c.id=a.client_id AND c.organization_id=a.organization_id
 WHERE a.id=$1 AND a.organization_id=$2 AND a.exchange_id=$3 AND ($5='master_trader' OR c.user_id=$4) AND c.status='ACTIVE' FOR UPDATE OF a`, accountID, orgID, exchangeID, actorUserID, actorRole).Scan(&locked); err != nil {
			return err
		}
		if rotateOnly {
			var active string
			if err := tx.QueryRow(ctx, `SELECT client_account_id FROM encrypted_exchange_credentials WHERE organization_id=$1 AND client_account_id=$2 AND is_active FOR UPDATE`, orgID, accountID).Scan(&active); err != nil {
				return err
			}
		}
		var nextVer int
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(MAX(key_version), 0) + 1 FROM encrypted_exchange_credentials WHERE client_account_id = $1`,
			accountID,
		).Scan(&nextVer); err != nil {
			return err
		}

		env, err := r.encryptor.EncryptBound(payload, binding(2, "client", orgID, accountID, actorUserID, exchangeID, nextVer))
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx,
			`UPDATE encrypted_exchange_credentials SET is_active = FALSE, revoked_at = NOW() WHERE client_account_id = $1 AND is_active = TRUE`,
			accountID,
		); err != nil {
			return err
		}
		_, err = tx.Exec(ctx,
			`INSERT INTO encrypted_exchange_credentials
			 (organization_id, client_account_id, exchange_id, api_key_masked, ciphertext_blob, encrypted_dek, nonce, key_version, is_active, created_by,envelope_format)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, TRUE, $9,2)`,
			orgID, accountID, exchangeID, maskedKey, env.Ciphertext, env.EncryptedDEK, env.Nonce, nextVer, actorUserID,
		)
		if err != nil {
			return fmt.Errorf("insert encrypted credentials: %w", err)
		}

		_, err = tx.Exec(ctx,
			`INSERT INTO credential_rotation_logs (client_account_id, old_key_version, new_key_version, rotated_by, reason)
			 VALUES ($1, NULLIF($2, 0), $3, $4, 'validated_api_connection')`,
			accountID, nextVer-1, nextVer, actorUserID,
		)
		if err != nil {
			return fmt.Errorf("insert credential rotation log: %w", err)
		}

		_, err = tx.Exec(ctx,
			`UPDATE account_exchange_connections
			 SET connection_status = 'CONNECTED',
			     balance_available=($2='READ_TRADE' AND $3),verified_revision=CASE WHEN $2='READ_TRADE' AND $3 THEN $4::int END, api_permission_status = $2,
			     withdrawal_disabled_verified = $3,
			     last_successful_sync_at = NOW(),
			     last_error_code = NULL,
			     last_error_message = NULL
			 WHERE client_account_id = $1`,
			accountID, permissionStatus, withdrawalDisabled, nextVer,
		)
		if err != nil {
			return fmt.Errorf("update connection status: %w", err)
		}

		_, err = tx.Exec(ctx,
			`UPDATE client_accounts SET available_balance = $2, last_sync_at = NOW() WHERE id = $1`,
			accountID, availableBalance.String(),
		)
		return err
	})
	return maskedKey, err
}

// LoadDecryptedCredentials retrieves and decrypts active credentials strictly server-side
// using the authenticated organization & operator context (tenant-isolated).
func (r *PostgresRepository) LoadDecryptedCredentials(ctx context.Context, orgID, actorUserID, actorRole, accountID string) (*security.CredentialPayload, string, error) {
	if !r.IsAvailable() || r.encryptor == nil {
		return nil, "", fmt.Errorf("repository or encryptor unavailable")
	}

	var format int
	var owner, exchange string
	var env security.EncryptedEnvelope
	var exchangeCode string
	err := r.db.WithTenantTx(ctx, actorUserID, orgID, actorRole, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`SELECT c.ciphertext_blob, c.encrypted_dek, c.nonce, c.key_version, e.code,c.envelope_format,coalesce(c.created_by::text,''),c.exchange_id
			 FROM encrypted_exchange_credentials c
			 JOIN exchanges e ON e.id = c.exchange_id
			 WHERE c.organization_id = $1 AND c.client_account_id = $2 AND c.is_active = TRUE
			 ORDER BY c.key_version DESC LIMIT 1`,
			orgID, accountID,
		).Scan(&env.Ciphertext, &env.EncryptedDEK, &env.Nonce, &env.KeyVersion, &exchangeCode, &format, &owner, &exchange)
	})
	if err != nil {
		return nil, "", err
	}
	payload, err := r.encryptor.DecryptBound(&env, binding(format, "client", orgID, accountID, owner, exchange, env.KeyVersion))
	if err != nil {
		return nil, "", err
	}
	payload.Revision = env.KeyVersion
	return payload, exchangeCode, nil
}

func (r *PostgresRepository) RevokeCredentials(ctx context.Context, orgID, actorUserID, actorRole, accountID string) error {
	if !r.IsAvailable() {
		return fmt.Errorf("database repository not initialized")
	}
	return r.db.WithTenantTx(ctx, actorUserID, orgID, actorRole, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			`UPDATE encrypted_exchange_credentials SET is_active = FALSE, revoked_at = NOW() WHERE organization_id = $1 AND client_account_id = $2 AND is_active = TRUE`,
			orgID, accountID,
		)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx,
			`UPDATE account_exchange_connections SET balance_available=false,verified_revision=NULL,connection_status = 'REVOKED', api_permission_status = 'UNVERIFIED', withdrawal_disabled_verified = FALSE WHERE organization_id = $1 AND client_account_id = $2`,
			orgID, accountID,
		)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx,
			`UPDATE account_permissions SET automated_trading_enabled = FALSE, client_consent_revoked_at = NOW() WHERE client_account_id = $1`,
			accountID,
		)
		return err
	})
}

func (r *PostgresRepository) RecordAuditLog(ctx context.Context, orgID, actorUserID, actorRole, action, resourceType, resourceID, details string) error {
	if !r.IsAvailable() {
		return nil
	}
	meta, _ := json.Marshal(map[string]string{"message": details})
	return r.db.WithTenantTx(ctx, actorUserID, orgID, actorRole, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO audit_logs (organization_id, actor_user_id, actor_role, action, resource_type, resource_id, details)
			 VALUES ($1, NULLIF($2, '')::uuid, $3, $4, $5, $6, $7)`,
			orgID, actorUserID, actorRole, action, resourceType, resourceID, meta,
		)
		return err
	})
}

func (r *PostgresRepository) PersistLatency(ctx context.Context, orgID, actorUserID, actorRole, masterTradeID, jobID, accountID, exchangeCode, symbol string, workerMs, apiMs int64) error {
	if !r.IsAvailable() {
		return nil
	}
	return r.db.WithTenantTx(ctx, actorUserID, orgID, actorRole, func(tx pgx.Tx) error {
		var exchID string
		if err := tx.QueryRow(ctx, `SELECT id FROM exchanges WHERE code = $1`, exchangeCode).Scan(&exchID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx,
			`INSERT INTO latency_metrics (organization_id, master_trade_id, execution_job_id, client_account_id, exchange_id, symbol, worker_processing_ms, api_submission_ms, recorded_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			orgID, masterTradeID, jobID, accountID, exchID, symbol, int(workerMs), int(apiMs), time.Now().UTC(),
		)
		return err
	})
}

func (r *PostgresRepository) SaveMasterConnection(
	ctx context.Context,
	orgID, masterUserID, actorRole, exchangeCode string,
	payload security.CredentialPayload,
	permStatus string,
	withdrawalDisabled bool,
	replicationPolicy string,
) (connID, maskedKey string, err error) {
	if !r.IsAvailable() || r.encryptor == nil {
		return "", "", fmt.Errorf("repository or encryptor unavailable")
	}
	maskedKey = security.MaskAPIKey(payload.APIKey)
	connID = uuid.NewString()

	err = r.db.WithTenantTx(ctx, masterUserID, orgID, actorRole, func(tx pgx.Tx) error {
		var exchangeID string
		if err := tx.QueryRow(ctx, `SELECT id FROM exchanges WHERE code = $1`, exchangeCode).Scan(&exchangeID); err != nil {
			return err
		}
		env, err := r.encryptor.EncryptBound(payload, binding(2, "master", orgID, connID, masterUserID, exchangeID, 1))
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx,
			`UPDATE master_exchange_connections SET is_active = FALSE, connection_status = 'REVOKED', revoked_at = NOW()
			 WHERE organization_id = $1 AND exchange_id = $2 AND is_active = TRUE`,
			orgID, exchangeID,
		); err != nil {
			return err
		}
		_, err = tx.Exec(ctx,
			`INSERT INTO master_exchange_connections
			 (id, organization_id, master_user_id, exchange_id, api_key_masked, ciphertext_blob, encrypted_dek, nonce,
			  connection_status, api_permission_status, withdrawal_disabled_verified, replication_policy, auto_copy_enabled, is_active, last_sync_at,envelope_format)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'CONNECTED', $9, $10, $11, TRUE, TRUE, NOW(),2)`,
			connID, orgID, masterUserID, exchangeID, maskedKey, env.Ciphertext, env.EncryptedDEK, env.Nonce,
			permStatus, withdrawalDisabled, replicationPolicy,
		)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx,
			`INSERT INTO master_listener_cursors (organization_id, master_connection_id, ws_status)
			 VALUES ($1, $2, 'DISCONNECTED')
			 ON CONFLICT (master_connection_id) DO NOTHING`,
			orgID, connID,
		)
		return err
	})
	return connID, maskedKey, err
}

func (r *PostgresRepository) LoadMasterCredentials(ctx context.Context, orgID, actorUserID, actorRole string) (*security.CredentialPayload, string, error) {
	if !r.IsAvailable() || r.encryptor == nil {
		return nil, "", fmt.Errorf("repository or encryptor unavailable")
	}
	var format int
	var owner, exchange string
	var env security.EncryptedEnvelope
	var connID string
	err := r.db.WithTenantTx(ctx, actorUserID, orgID, actorRole, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`SELECT id, ciphertext_blob, encrypted_dek, nonce, key_version,envelope_format,master_user_id,exchange_id
			 FROM master_exchange_connections
			 WHERE organization_id = $1 AND is_active = TRUE AND connection_status = 'CONNECTED'
			 ORDER BY created_at DESC LIMIT 1`,
			orgID,
		).Scan(&connID, &env.Ciphertext, &env.EncryptedDEK, &env.Nonce, &env.KeyVersion, &format, &owner, &exchange)
	})
	if err != nil {
		return nil, "", err
	}
	dec, err := r.encryptor.DecryptBound(&env, binding(format, "master", orgID, connID, owner, exchange, env.KeyVersion))
	return dec, connID, err
}

func (r *PostgresRepository) RevokeMasterConnection(ctx context.Context, orgID, actorUserID, actorRole string) error {
	if !r.IsAvailable() {
		return nil
	}
	return r.db.WithTenantTx(ctx, actorUserID, orgID, actorRole, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			`UPDATE master_exchange_connections SET is_active = FALSE, auto_copy_enabled = FALSE, connection_status = 'REVOKED', revoked_at = NOW()
			 WHERE organization_id = $1 AND is_active = TRUE`,
			orgID,
		)
		return err
	})
}

func (r *PostgresRepository) UpdateMasterCursor(ctx context.Context, orgID, connID, wsStatus, cursor string, reconnectInc int) error {
	if !r.IsAvailable() || connID == "" {
		return nil
	}
	var masterUserID string
	_ = r.db.Pool.QueryRow(ctx, `SELECT master_user_id FROM master_exchange_connections WHERE id = $1`, connID).Scan(&masterUserID)
	if masterUserID == "" {
		return nil
	}
	return r.db.WithTenantTx(ctx, masterUserID, orgID, "master_trader", func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			`UPDATE master_listener_cursors
			 SET ws_status = COALESCE(NULLIF($2, ''), ws_status),
			     last_event_cursor = COALESCE(NULLIF($3, ''), last_event_cursor),
			     reconnect_count = reconnect_count + $4,
			     last_heartbeat_at = NOW()
			 WHERE master_connection_id = $1`,
			connID, wsStatus, cursor, reconnectInc,
		)
		return err
	})
}

// ComputeDeltaAndPersistMasterEvent atomically checks uniqueness in master_detected_events,
// updates durable cumulative copy state in master_order_copy_state, and persists the event
// BEFORE any client order is dispatched or cursor advanced.
func (r *PostgresRepository) ComputeDeltaAndPersistMasterEvent(ctx context.Context, evt *listener.DetectedMasterEvent) (bool, error) {
	if !r.IsAvailable() {
		return false, fmt.Errorf("database repository not initialized")
	}
	var masterUserID string
	if err := r.db.Pool.QueryRow(ctx,
		`SELECT master_user_id FROM master_exchange_connections WHERE id = $1 AND organization_id = $2`,
		evt.MasterConnectionID, evt.OrganizationID,
	).Scan(&masterUserID); err != nil {
		return false, fmt.Errorf("lookup master connection owner: %w", err)
	}

	shouldDispatch := false
	err := r.db.WithTenantTx(ctx, masterUserID, evt.OrganizationID, "master_trader", func(tx pgx.Tx) error {
		var allowed bool
		if err := tx.QueryRow(ctx, `select m.auto_copy_enabled AND NOT o.global_emergency_stop from master_exchange_connections m join organizations o on o.id=m.organization_id where m.id=$1 and m.organization_id=$2 and m.is_active and m.connection_status='CONNECTED' for update of m`, evt.MasterConnectionID, evt.OrganizationID).Scan(&allowed); err != nil {
			return err
		}
		// 1. Check duplicate event_dedup_key
		var existingID string
		err := tx.QueryRow(ctx,
			`SELECT id FROM master_detected_events WHERE organization_id = $1 AND exchange_code = $2 AND event_dedup_key = $3`,
			evt.OrganizationID, evt.ExchangeCode, evt.DedupKey,
		).Scan(&existingID)
		if err != nil && err != pgx.ErrNoRows {
			return err
		}
		if err == nil && existingID != "" {
			shouldDispatch = false
			return nil
		}

		// 2. Lock or create per-order copy state row
		var prevCopiedStr string
		var acceptedDispatched bool
		err = tx.QueryRow(ctx,
			`SELECT copied_qty::text, accepted_dispatched
			 FROM master_order_copy_state
			 WHERE organization_id = $1 AND exchange_code = $2 AND exchange_order_id = $3
			 FOR UPDATE`,
			evt.OrganizationID, evt.ExchangeCode, evt.ExchangeOrderID,
		).Scan(&prevCopiedStr, &acceptedDispatched)

		prevCopied := decimal.Zero
		if err == pgx.ErrNoRows {
			var limitStr *string
			if evt.LimitPrice != nil {
				s := evt.LimitPrice.String()
				limitStr = &s
			}
			_, insErr := tx.Exec(ctx,
				`INSERT INTO master_order_copy_state
				 (organization_id, master_connection_id, exchange_code, exchange_order_id, symbol, market_type, side, order_type, limit_price, reduce_only, last_status, total_qty, cumulative_filled_qty, copied_qty, accepted_dispatched, copy_policy)
				 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9::numeric, $10, $11, $12::numeric, $13::numeric, 0, FALSE, $14)`,
				evt.OrganizationID, evt.MasterConnectionID, evt.ExchangeCode, evt.ExchangeOrderID,
				evt.Symbol, evt.MarketType, evt.Side, evt.OrderType, limitStr, evt.ReduceOnly,
				evt.OrderStatus, evt.TotalQty.String(), evt.FilledQty.String(), string(evt.CopyPolicy),
			)
			if insErr != nil {
				return insErr
			}
		} else if err != nil {
			return err
		} else {
			prevCopied, _ = decimal.NewFromString(prevCopiedStr)
		}

		evt.PreviousCopiedQty = prevCopied
		delta := decimal.Zero
		switch evt.OrderStatus {
		case "ACCEPTED":
			if evt.CopyPolicy == listener.PolicyOnAccept && !acceptedDispatched && evt.TotalQty.GreaterThan(prevCopied) {
				delta = evt.TotalQty.Sub(prevCopied)
				prevCopied = evt.TotalQty
				acceptedDispatched = true
				shouldDispatch = true
			}
		case "PARTIALLY_FILLED", "FILLED":
			if evt.FilledQty.GreaterThan(prevCopied) {
				delta = evt.FilledQty.Sub(prevCopied)
				prevCopied = evt.FilledQty
				shouldDispatch = true
			}
		case "CANCELLED":
			if evt.CopyPolicy == listener.PolicyOnAccept && prevCopied.GreaterThan(evt.FilledQty) {
				evt.CancelRemaining = true
			}
		}
		evt.DeltaCopyQty = delta
		dispatch := "PERSISTED"
		if evt.CancelRemaining {
			shouldDispatch = true
		} else if !allowed {
			dispatch = "SKIPPED_PAUSED"
			shouldDispatch = false
		} else if !shouldDispatch {
			dispatch = "OBSERVED"
		}

		_, err = tx.Exec(ctx,
			`UPDATE master_order_copy_state
			 SET last_status = $4,
			     cumulative_filled_qty = GREATEST(cumulative_filled_qty, $5::numeric),
			     copied_qty = $6::numeric,
			     accepted_dispatched = $7
			 WHERE organization_id = $1 AND exchange_code = $2 AND exchange_order_id = $3`,
			evt.OrganizationID, evt.ExchangeCode, evt.ExchangeOrderID,
			evt.OrderStatus, evt.FilledQty.String(), prevCopied.String(), acceptedDispatched,
		)
		if err != nil {
			return err
		}

		var limitStr *string
		if evt.LimitPrice != nil {
			s := evt.LimitPrice.String()
			limitStr = &s
		}
		_, err = tx.Exec(ctx,
			`INSERT INTO master_detected_events
			 (organization_id, master_connection_id, exchange_code, exchange_order_id, exchange_trade_id, event_dedup_key,
			  event_type, symbol, market_type, side, order_type, limit_price, reduce_only, order_status,
			  total_qty, filled_qty, previous_copied_qty, copied_delta_qty, avg_fill_price, copy_policy, dispatch_status, source_channel,received_at)
			 VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7, $8, $9, $10, $11, $12::numeric, $13, $14, $15::numeric, $16::numeric, $17::numeric, $18::numeric, $19::numeric, $20, $21, $22,$23)`,
			evt.OrganizationID, evt.MasterConnectionID, evt.ExchangeCode, evt.ExchangeOrderID, evt.ExchangeTradeID, evt.DedupKey,
			evt.EventType, evt.Symbol, evt.MarketType, evt.Side, evt.OrderType, limitStr, evt.ReduceOnly, evt.OrderStatus,
			evt.TotalQty.String(), evt.FilledQty.String(), evt.PreviousCopiedQty.String(), evt.DeltaCopyQty.String(), evt.AvgFillPrice.String(),
			string(evt.CopyPolicy), dispatch, evt.SourceChannel, evt.DetectedAt,
		)
		return err
	})
	return shouldDispatch, err
}

func (r *PostgresRepository) UpdateMasterEventDispatch(ctx context.Context, orgID, masterUserID, dedupKey, masterTradeID, dispatchStatus string, execRefs []string, lastErr string) error {
	if !r.IsAvailable() {
		return nil
	}
	refsJSON, _ := json.Marshal(execRefs)
	return r.db.WithTenantTx(ctx, masterUserID, orgID, "master_trader", func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			`UPDATE master_detected_events
			 SET replicated_master_trade_id = COALESCE(NULLIF($3, '')::uuid, replicated_master_trade_id),
			     dispatch_status = $4,
			     client_execution_refs = $5,
			     last_error = NULLIF($6, ''),
			     retry_count = CASE WHEN $4 IN ('FAILED', 'RETRY_PENDING') THEN retry_count + 1 ELSE retry_count END,
			     next_retry_at = CASE
			         WHEN $4 IN ('FAILED', 'RETRY_PENDING') THEN NOW() + (INTERVAL '5 seconds' * LEAST(16, POWER(2, retry_count)))
			         ELSE NULL
			     END,
			     permanent_failure = CASE
			         WHEN $4 IN ('FAILED', 'RETRY_PENDING') AND (retry_count + 1) >= max_retries THEN TRUE
			         ELSE FALSE
			     END
			 WHERE organization_id = $1 AND event_dedup_key = $2`,
			orgID, dedupKey, masterTradeID, dispatchStatus, refsJSON, lastErr,
		)
		return err
	})
}

type PersistedJobSpec struct {
	ExchangeCode, Symbol string
	JobID                string
	AccountID            string
	ClientOrderID        string
	Qty                  decimal.Decimal
	ReduceOnly           bool
	Status               string
}

func (r *PostgresRepository) PersistCopyCommandAndJobs(
	ctx context.Context,
	orgID, actorUserID, actorRole, masterTradeID, idempotencyKey, tradingMode, exchangeCode, marketType, symbol, side, orderType string,
	qty decimal.Decimal,
	limitPrice *decimal.Decimal,
	strategyGroupID string,
	jobs []PersistedJobSpec,
) (string, []PersistedJobSpec, error) {
	if !r.IsAvailable() {
		return masterTradeID, jobs, nil
	}
	authoritativeMasterID := masterTradeID
	outJobs := make([]PersistedJobSpec, 0, len(jobs))
	err := r.db.WithTenantTx(ctx, actorUserID, orgID, actorRole, func(tx pgx.Tx) error {
		var exchID string
		if err := tx.QueryRow(ctx, `SELECT id FROM exchanges WHERE code = $1`, exchangeCode).Scan(&exchID); err != nil {
			return err
		}
		var limitStr *string
		if limitPrice != nil {
			s := limitPrice.String()
			limitStr = &s
		}
		_, err := tx.Exec(ctx,
			`INSERT INTO master_trade_commands
			 (id, organization_id, master_user_id, idempotency_key, trading_mode, exchange_id, market_type, symbol, side, order_type, requested_quantity, limit_price, strategy_group_id, status, total_targets)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11::numeric, $12::numeric, $13, 'DISPATCHED', $14)
			 ON CONFLICT (organization_id, idempotency_key) DO NOTHING`,
			masterTradeID, orgID, actorUserID, idempotencyKey, tradingMode, exchID, marketType, symbol, side, orderType,
			qty.String(), limitStr, strategyGroupID, len(jobs),
		)
		if err != nil {
			return err
		}
		// Always read back authoritative master_trade_commands.id in case of replay conflict
		if err := tx.QueryRow(ctx,
			`SELECT id FROM master_trade_commands WHERE organization_id = $1 AND idempotency_key = $2`,
			orgID, idempotencyKey,
		).Scan(&authoritativeMasterID); err != nil {
			return err
		}

		for _, j := range jobs {
			if j.ExchangeCode == "" {
				j.ExchangeCode = exchangeCode
			}
			if j.Symbol == "" {
				j.Symbol = symbol
			}
			jobSide := side
			if jobSide == "EXIT" {
				jobSide = "SELL"
			}
			jobIdemp := idempotencyKey + ":" + j.AccountID
			_, err := tx.Exec(ctx,
				`INSERT INTO execution_jobs
				 (id, organization_id, master_trade_id, master_event_id, client_account_id, exchange_id, idempotency_key, client_order_id, trading_mode, market_type, symbol, side, order_type, reduce_only, requested_quantity, remaining_quantity, limit_price, status,credential_revision,master_connection_id)
				 VALUES ($1, $2, $3, $4, $5, (SELECT e.id FROM client_accounts ca JOIN exchanges e ON e.id=ca.exchange_id WHERE ca.id=$5 AND ca.organization_id=$2 AND e.code=$6), $7, $8, $9, $10, $11, $12, $13, $14, $15::numeric, $15::numeric, $16::numeric, 'QUEUED',(SELECT key_version FROM encrypted_exchange_credentials WHERE client_account_id=$5 AND is_active),(SELECT master_connection_id FROM master_detected_events WHERE organization_id=$2 AND event_dedup_key=$4 AND exchange_code='shark'))
				 ON CONFLICT (idempotency_key) DO NOTHING`,
				j.JobID, orgID, authoritativeMasterID, idempotencyKey, j.AccountID, j.ExchangeCode,
				jobIdemp, j.ClientOrderID, tradingMode, marketType, j.Symbol, jobSide, orderType, j.ReduceOnly, j.Qty.String(), limitStr,
			)
			if err != nil {
				return err
			}
			// Read back authoritative job identity & status so replays reuse existing jobID & clientOrderID
			var existing PersistedJobSpec
			var qtyStr string
			if err := tx.QueryRow(ctx,
				`SELECT id, client_account_id, client_order_id, requested_quantity::text, reduce_only, status
				 FROM execution_jobs WHERE idempotency_key = $1`,
				jobIdemp,
			).Scan(&existing.JobID, &existing.AccountID, &existing.ClientOrderID, &qtyStr, &existing.ReduceOnly, &existing.Status); err != nil {
				return err
			}
			existing.Qty, _ = decimal.NewFromString(qtyStr)
			outJobs = append(outJobs, existing)
		}
		return nil
	})
	return authoritativeMasterID, outJobs, err
}

// UpdateMasterAutomation persists auto_copy_enabled and replication_policy changes to PostgreSQL.
func (r *PostgresRepository) UpdateMasterAutomation(ctx context.Context, orgID, actorUserID, actorRole string, autoCopy bool, policy string) error {
	if !r.IsAvailable() {
		return nil
	}
	return r.db.WithTenantTx(ctx, actorUserID, orgID, actorRole, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE master_exchange_connections
			 SET auto_copy_enabled = $2,
			     replication_policy = COALESCE(NULLIF($3, ''), replication_policy)
			 WHERE organization_id = $1 AND is_active = TRUE`,
			orgID, autoCopy, policy,
		)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("no active master connection found for organization %s", orgID)
		}
		return nil
	})
}

// UpdateClientPermissionVerification persists operator-verified permission status and withdrawal restriction flag.
func (r *PostgresRepository) UpdateClientPermissionVerification(ctx context.Context, orgID, actorUserID, actorRole, accountID, permStatus string, withdrawalDisabled bool) error {
	if !r.IsAvailable() {
		return nil
	}
	return r.db.WithTenantTx(ctx, actorUserID, orgID, actorRole, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			`UPDATE account_exchange_connections
			 SET api_permission_status = $3,
			     withdrawal_disabled_verified = $4,
			     last_verified_at = NOW()
			 WHERE organization_id = $1 AND client_account_id = $2`,
			orgID, accountID, permStatus, withdrawalDisabled,
		)
		return err
	})
}

// UpsertMasterPosition persists normalized master position telemetry (newPosition / updatePosition / closePosition).
func (r *PostgresRepository) UpsertMasterPosition(ctx context.Context, pos listener.MasterPositionSnapshot) error {
	if !r.IsAvailable() || pos.MasterConnectionID == "" || pos.OrganizationID == "" {
		return nil
	}
	var masterUserID string
	_ = r.db.Pool.QueryRow(ctx, `SELECT master_user_id FROM master_exchange_connections WHERE id = $1`, pos.MasterConnectionID).Scan(&masterUserID)
	if masterUserID == "" {
		return nil
	}
	return r.db.WithTenantTx(ctx, masterUserID, pos.OrganizationID, "master_trader", func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO master_positions
			 (organization_id, master_connection_id, position_id, symbol, market_type, position_side, quantity, entry_price, mark_price, status)
			 VALUES ($1, $2, $3, $4, $5, $6, $7::numeric, $8::numeric, $9::numeric, $10)
			 ON CONFLICT (organization_id, master_connection_id, position_id)
			 DO UPDATE SET quantity = EXCLUDED.quantity,
			               entry_price = EXCLUDED.entry_price,
			               mark_price = EXCLUDED.mark_price,
			               status = EXCLUDED.status,
			               updated_at = NOW()`,
			pos.OrganizationID, pos.MasterConnectionID, pos.PositionID, pos.Symbol, pos.MarketType, pos.PositionSide,
			pos.Quantity.String(), pos.EntryPrice.String(), pos.MarkPrice.String(), pos.Status,
		)
		return err
	})
}

// ClaimedExecutionJob represents a row claimed from execution_jobs using FOR UPDATE SKIP LOCKED.
type ClaimedExecutionJob struct {
	DeltaPrice                            decimal.Decimal
	PreviousQty, PreviousAvg, PreviousFee decimal.Decimal
	CredentialRevision                    int
	ID                                    string
	OrganizationID                        string
	MasterTradeID                         string
	MasterEventID                         string
	ClientAccountID                       string
	ExchangeCode                          string
	ClientOrderID                         string
	ExchangeOrderID                       string
	Symbol                                string
	MarketType                            string
	Side                                  string
	OrderType                             string
	ReduceOnly                            bool
	RequestedQuantity                     decimal.Decimal
	LimitPrice                            *decimal.Decimal
	Status                                string
	AttemptCount                          int
	LeaseExpiresAt                        *time.Time
}

// ClaimQueuedExecutionJobs atomically claims QUEUED or retryable FAILED execution_jobs using
// SELECT ... FOR UPDATE SKIP LOCKED with a 30-second worker lease.
// RECONCILIATION_REQUIRED and expired CLAIMED/SUBMITTING jobs are NEVER claimed here for blind resubmission.
func (r *PostgresRepository) ClaimQueuedExecutionJobs(ctx context.Context, workerID, mode string, limit int) ([]ClaimedExecutionJob, error) {
	if !r.IsAvailable() {
		return nil, nil
	}
	if limit <= 0 {
		limit = 10
	}
	var claimed []ClaimedExecutionJob
	tx, err := r.db.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		WITH next_jobs AS (
			SELECT ej.id
			FROM execution_jobs ej
			WHERE ej.trading_mode=$3 AND ej.submitted_at IS NULL AND (ej.status = 'QUEUED' OR (ej.status='CLAIMED' AND ej.lease_expires_at<now())
			       OR (ej.status = 'FAILED'
			           AND ej.attempt_count < ej.max_attempts
			           AND (ej.next_retry_at IS NULL OR ej.next_retry_at <= NOW())))
			  AND (ej.lease_expires_at IS NULL OR ej.lease_expires_at < NOW())
			ORDER BY ej.queued_at ASC
			FOR UPDATE SKIP LOCKED
			LIMIT $1
		)
		UPDATE execution_jobs ej
		SET status = 'CLAIMED',
		    locked_by = $2,
		    locked_at = NOW(),
		    claimed_at = NOW(),
		    lease_expires_at = NOW() + INTERVAL '30 seconds',
		    attempt_count = ej.attempt_count + 1
		FROM next_jobs nj
		JOIN exchanges e ON TRUE
		WHERE ej.id = nj.id AND e.id = ej.exchange_id
		RETURNING ej.id, ej.organization_id, ej.master_trade_id, COALESCE(ej.master_event_id, ''), ej.client_account_id,
		          e.code, ej.client_order_id, COALESCE(ej.exchange_order_id, ''),
		          ej.symbol, ej.market_type, ej.side, ej.order_type, ej.reduce_only,
		          ej.requested_quantity::text, ej.limit_price::text, ej.status, ej.attempt_count, ej.lease_expires_at,ej.filled_quantity,ej.average_fill_price,ej.fee_amount,coalesce(ej.credential_revision,0)
	`, limit, workerID, mode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var j ClaimedExecutionJob
		var reqQtyStr string
		var limitPxStr *string
		if err := rows.Scan(
			&j.ID, &j.OrganizationID, &j.MasterTradeID, &j.MasterEventID, &j.ClientAccountID,
			&j.ExchangeCode, &j.ClientOrderID, &j.ExchangeOrderID,
			&j.Symbol, &j.MarketType, &j.Side, &j.OrderType, &j.ReduceOnly,
			&reqQtyStr, &limitPxStr, &j.Status, &j.AttemptCount, &j.LeaseExpiresAt, &j.PreviousQty, &j.PreviousAvg, &j.PreviousFee, &j.CredentialRevision,
		); err != nil {
			return nil, err
		}
		j.RequestedQuantity, _ = decimal.NewFromString(reqQtyStr)
		if limitPxStr != nil && *limitPxStr != "" {
			if d, dErr := decimal.NewFromString(*limitPxStr); dErr == nil {
				j.LimitPrice = &d
			}
		}
		claimed = append(claimed, j)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return claimed, nil
}

// ClaimExpiredOrReconcilableJobs claims jobs with expired CLAIMED/SUBMITTING leases or RECONCILIATION_REQUIRED
// status so they can be safely reconciled against the exchange (never blindly resubmitted).
func (r *PostgresRepository) ClaimExpiredOrReconcilableJobs(ctx context.Context, workerID, mode string, limit int) ([]ClaimedExecutionJob, error) {
	if !r.IsAvailable() {
		return nil, nil
	}
	if limit <= 0 {
		limit = 16
	}
	var out []ClaimedExecutionJob
	tx, err := r.db.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		WITH next_rec AS (
			SELECT ej.id
			FROM execution_jobs ej
			WHERE ej.trading_mode=$3 AND (ej.status IN ('SUBMITTING','SUBMITTED','ACCEPTED','PARTIALLY_FILLED','UNKNOWN','RECONCILIATION_REQUIRED')
 OR (ej.status IN ('CLAIMED','FAILED') AND ej.submitted_at IS NOT NULL)
 OR (ej.status='CANCEL_PENDING' AND ej.trading_mode='LIVE' AND ej.submitted_at IS NOT NULL
 AND ej.exchange_id=(SELECT id FROM exchanges WHERE code='delta_india')))
 AND (ej.next_retry_at IS NULL OR ej.next_retry_at<=now()) AND (ej.lease_expires_at IS NULL OR ej.lease_expires_at<now())
 ORDER BY ej.updated_at ASC
			FOR UPDATE SKIP LOCKED
			LIMIT $1
		)
		UPDATE execution_jobs ej
		SET status = 'RECONCILIATION_REQUIRED',
		    locked_by = $2,
		    locked_at = NOW(),
		    lease_expires_at = NOW() + INTERVAL '30 seconds',
		    reconciliation_status = 'IN_PROGRESS'
		FROM next_rec nr
		JOIN exchanges e ON TRUE
		WHERE ej.id = nr.id AND e.id = ej.exchange_id
		RETURNING ej.id, ej.organization_id, ej.master_trade_id, COALESCE(ej.master_event_id, ''), ej.client_account_id,
		          e.code, ej.client_order_id, COALESCE(ej.exchange_order_id, ''),
		          ej.symbol, ej.market_type, ej.side, ej.order_type, ej.reduce_only,
		          ej.requested_quantity::text, ej.limit_price::text, ej.status, ej.attempt_count, ej.lease_expires_at,ej.filled_quantity,ej.average_fill_price,ej.fee_amount,coalesce(ej.credential_revision,0)
	`, limit, workerID, mode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var j ClaimedExecutionJob
		var reqQtyStr string
		var limitPxStr *string
		if err := rows.Scan(
			&j.ID, &j.OrganizationID, &j.MasterTradeID, &j.MasterEventID, &j.ClientAccountID,
			&j.ExchangeCode, &j.ClientOrderID, &j.ExchangeOrderID,
			&j.Symbol, &j.MarketType, &j.Side, &j.OrderType, &j.ReduceOnly,
			&reqQtyStr, &limitPxStr, &j.Status, &j.AttemptCount, &j.LeaseExpiresAt, &j.PreviousQty, &j.PreviousAvg, &j.PreviousFee, &j.CredentialRevision,
		); err != nil {
			return nil, err
		}
		j.RequestedQuantity, _ = decimal.NewFromString(reqQtyStr)
		if limitPxStr != nil && *limitPxStr != "" {
			if d, dErr := decimal.NewFromString(*limitPxStr); dErr == nil {
				j.LimitPrice = &d
			}
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return out, nil
}

// RecordExecutionAttempt persists a durable execution_attempts row for audit & crash reconciliation.
func (r *PostgresRepository) RecordExecutionAttempt(
	ctx context.Context,
	orgID, actorUserID, jobID, accountID, masterEventID, clientOrderID string,
	attemptNum int,
	reqPayload map[string]any,
	submittedAt time.Time,
	exchangeOrderID string,
	exchResp map[string]any,
	errMsg, reconcileStatus string,
) error {
	if !r.IsAvailable() || jobID == "" {
		return nil
	}
	if actorUserID == "" {
		_ = r.db.Pool.QueryRow(ctx, `SELECT master_user_id FROM master_exchange_connections WHERE organization_id = $1 AND is_active = TRUE LIMIT 1`, orgID).Scan(&actorUserID)
	}
	if actorUserID == "" {
		return nil
	}
	reqJSON, _ := json.Marshal(reqPayload)
	respJSON, _ := json.Marshal(exchResp)
	return r.db.WithTenantTx(ctx, actorUserID, orgID, "master_trader", func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO execution_attempts
			(execution_job_id, organization_id, client_account_id, master_event_id, client_order_id, attempt_number,
			 request_payload, submitted_at, exchange_order_id, exchange_response, error_message, reconciliation_status)
			VALUES ($1, $2, $3, NULLIF($4, ''), $5, $6, $7, $8, NULLIF($9, ''), $10, NULLIF($11, ''), $12)
			ON CONFLICT (execution_job_id, attempt_number) DO UPDATE
			SET exchange_order_id = COALESCE(EXCLUDED.exchange_order_id, execution_attempts.exchange_order_id),
			    exchange_response = COALESCE(EXCLUDED.exchange_response, execution_attempts.exchange_response),
			    error_message = COALESCE(EXCLUDED.error_message, execution_attempts.error_message),
			    reconciliation_status = EXCLUDED.reconciliation_status
		`, jobID, orgID, accountID, masterEventID, clientOrderID, attemptNum, reqJSON, submittedAt, exchangeOrderID, respJSON, errMsg, reconcileStatus)
		return err
	})
}

// UpdateExecutionJobLifecycle persists the full execution_jobs lifecycle state to PostgreSQL.
func (r *PostgresRepository) UpdateExecutionJobLifecycle(
	ctx context.Context,
	orgID, actorUserID, jobID, status, exchangeOrderID string,
	filledQty, avgFillPrice, remainingQty, feeAmount decimal.Decimal,
	errCode, errMsg, reconciliationStatus string,
	ackAt, completedAt *time.Time, lease *time.Time, dispatch *time.Time, asset string,
) error {
	if !r.IsAvailable() || jobID == "" {
		return nil
	}
	if actorUserID == "" {
		_ = r.db.Pool.QueryRow(ctx, `SELECT master_user_id FROM master_exchange_connections WHERE organization_id = $1 AND is_active = TRUE LIMIT 1`, orgID).Scan(&actorUserID)
	}
	if actorUserID == "" {
		return fmt.Errorf("missing worker owner")
	}
	return r.db.WithTenantTx(ctx, actorUserID, orgID, "master_trader", func(tx pgx.Tx) error {
		var nextRetry *time.Time
		if status == "ACCEPTED" || status == "UNKNOWN" || status == "SUBMITTED" || status == "PARTIALLY_FILLED" || status == "FAILED" || status == "RECONCILIATION_REQUIRED" {
			t := time.Now().UTC().Add(5 * time.Second)
			nextRetry = &t
		}
		tag, err := tx.Exec(ctx,
			`UPDATE execution_jobs
			 SET status = $2, dispatch_at=coalesce(dispatch_at,$16), fee_asset=coalesce(nullif($17,''),fee_asset),
			     exchange_order_id = COALESCE(NULLIF($3, ''), exchange_order_id),
			     filled_quantity = CASE WHEN $2='RECONCILIATION_REQUIRED' THEN filled_quantity ELSE $4::numeric END,
			     average_fill_price = CASE WHEN $2='RECONCILIATION_REQUIRED' THEN average_fill_price ELSE $5::numeric END,
			     remaining_quantity = CASE WHEN $2='RECONCILIATION_REQUIRED' THEN remaining_quantity ELSE $6::numeric END,
			     fee_amount = CASE WHEN $2='RECONCILIATION_REQUIRED' THEN fee_amount ELSE $7::numeric END,
			     error_code = NULLIF($8, ''),
			     error_message = NULLIF($9, ''),
			     reconciliation_status = COALESCE(NULLIF($10, ''), reconciliation_status),
			     acknowledged_at = COALESCE($11, acknowledged_at),
			     filled_at = CASE WHEN $2 IN ('FILLED', 'PARTIALLY_FILLED') THEN COALESCE(filled_at,$12, NOW()) ELSE filled_at END,
			     completed_at = COALESCE($12, completed_at),
			     next_retry_at = $13,
			     locked_by = NULL,
			     locked_at = NULL,
			     lease_expires_at = NULL
			 WHERE id = $1 AND organization_id = $14 AND status NOT IN ('FILLED','CANCELLED','REJECTED')
 AND (($15::timestamptz IS NULL AND lease_expires_at IS NULL) OR (lease_expires_at=$15 AND lease_expires_at>clock_timestamp())) AND ($4::numeric>=filled_quantity OR $2='RECONCILIATION_REQUIRED')`,
			jobID, status, exchangeOrderID,
			filledQty.String(), avgFillPrice.String(), remainingQty.String(), feeAmount.String(),
			errCode, errMsg, reconciliationStatus, ackAt, completedAt, nextRetry, orgID, lease, dispatch, asset,
		)
		if err == nil && tag.RowsAffected() != 1 {
			return fmt.Errorf("stale execution update")
		}
		return err
	})
}

// ListPendingMasterEventsForRecovery returns persisted master events whose dispatch_status is
// PERSISTED, RETRY_PENDING, or recoverable FAILED (including cancellation events with zero delta).
func (r *PostgresRepository) ListPendingMasterEventsForRecovery(ctx context.Context, mode string) ([]listener.DetectedMasterEvent, error) {
	if !r.IsAvailable() {
		return nil, nil
	}
	rows, err := r.db.Pool.Query(ctx, `
		SELECT organization_id, master_connection_id, exchange_code, exchange_order_id,
		       COALESCE(exchange_trade_id, ''), event_dedup_key, event_type, symbol, market_type,
		       side, order_type, limit_price::text, reduce_only, order_status,
		       total_qty::text, filled_qty::text, previous_copied_qty::text, copied_delta_qty::text,
		       avg_fill_price::text, copy_policy, source_channel, detected_at
		FROM master_detected_events
		WHERE EXISTS(SELECT FROM organizations o JOIN master_exchange_connections m ON m.organization_id=o.id AND m.is_active WHERE o.trading_mode=$1 AND o.id=master_detected_events.organization_id AND m.id=master_detected_events.master_connection_id)
 AND dispatch_status IN ('PERSISTED', 'RETRY_PENDING', 'FAILED')
		  AND permanent_failure = FALSE
		  AND retry_count < max_retries
		  AND (next_retry_at IS NULL OR next_retry_at <= NOW())
		  AND (copied_delta_qty > 0 OR order_status = 'CANCELLED')
		ORDER BY detected_at ASC
		LIMIT 100
	`, mode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []listener.DetectedMasterEvent
	for rows.Next() {
		var ev listener.DetectedMasterEvent
		var limitStr *string
		var totStr, fillStr, prevStr, deltaStr, avgStr, policyStr string
		if err := rows.Scan(
			&ev.OrganizationID, &ev.MasterConnectionID, &ev.ExchangeCode, &ev.ExchangeOrderID,
			&ev.ExchangeTradeID, &ev.DedupKey, &ev.EventType, &ev.Symbol, &ev.MarketType,
			&ev.Side, &ev.OrderType, &limitStr, &ev.ReduceOnly, &ev.OrderStatus,
			&totStr, &fillStr, &prevStr, &deltaStr, &avgStr, &policyStr, &ev.SourceChannel, &ev.DetectedAt,
		); err != nil {
			return nil, err
		}
		ev.CancelRemaining = ev.OrderStatus == "CANCELLED" && policyStr == "ON_ACCEPT"
		ev.EventID = ev.DedupKey
		ev.TotalQty, _ = decimal.NewFromString(totStr)
		ev.FilledQty, _ = decimal.NewFromString(fillStr)
		ev.PreviousCopiedQty, _ = decimal.NewFromString(prevStr)
		ev.DeltaCopyQty, _ = decimal.NewFromString(deltaStr)
		ev.AvgFillPrice, _ = decimal.NewFromString(avgStr)
		ev.CopyPolicy = listener.ReplicationPolicy(policyStr)
		if limitStr != nil && *limitStr != "" {
			if d, dErr := decimal.NewFromString(*limitStr); dErr == nil {
				ev.LimitPrice = &d
			}
		}
		out = append(out, ev)
	}
	return out, rows.Err()
}

// ListCancellableJobsForMasterOrder finds outstanding client execution jobs for a given master order's strategy_group_id.
func (r *PostgresRepository) ListCancellableJobsForMasterOrder(ctx context.Context, orgID, actorUserID, strategyGroupID string) ([]ClaimedExecutionJob, error) {
	if !r.IsAvailable() {
		return nil, nil
	}
	var out []ClaimedExecutionJob
	err := r.db.WithTenantTx(ctx, actorUserID, orgID, "master_trader", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT ej.id, ej.organization_id, ej.master_trade_id, ej.client_account_id,
			       e.code, ej.client_order_id, COALESCE(ej.exchange_order_id, ''),
			       ej.symbol, ej.market_type, ej.side, ej.order_type, ej.reduce_only,
			       ej.requested_quantity::text, ej.limit_price::text, ej.status, ej.attempt_count
			FROM execution_jobs ej
			JOIN master_trade_commands mtc ON mtc.id = ej.master_trade_id
			JOIN exchanges e ON e.id = ej.exchange_id
			WHERE ej.organization_id = $1
			  AND mtc.strategy_group_id = $2
			  AND ej.status IN ('QUEUED', 'CLAIMED','FAILED','UNKNOWN','RECONCILIATION_REQUIRED','CANCEL_PENDING','PREFLIGHT_PASSED', 'SUBMITTING', 'SUBMITTED', 'ACCEPTED', 'PARTIALLY_FILLED')
		`, orgID, strategyGroupID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var j ClaimedExecutionJob
			var reqQtyStr string
			var limitPxStr *string
			if err := rows.Scan(
				&j.ID, &j.OrganizationID, &j.MasterTradeID, &j.ClientAccountID,
				&j.ExchangeCode, &j.ClientOrderID, &j.ExchangeOrderID,
				&j.Symbol, &j.MarketType, &j.Side, &j.OrderType, &j.ReduceOnly,
				&reqQtyStr, &limitPxStr, &j.Status, &j.AttemptCount,
			); err != nil {
				return err
			}
			j.RequestedQuantity, _ = decimal.NewFromString(reqQtyStr)
			out = append(out, j)
		}
		return rows.Err()
	})
	return out, err
}

// MarkJobCancellation persists cancellation request and acknowledgement timestamps/status.
func (r *PostgresRepository) MarkJobCancellation(ctx context.Context, orgID, actorUserID, jobID, status, errMsg string, acked bool) error {
	if !r.IsAvailable() || jobID == "" {
		return nil
	}
	return r.db.WithTenantTx(ctx, actorUserID, orgID, "master_trader", func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			UPDATE execution_jobs
			SET status = $2,
			    error_message = NULLIF($3, ''),
			    cancellation_requested_at = COALESCE(cancellation_requested_at, NOW()),
			    cancellation_ack_at = CASE WHEN $4 THEN NOW() ELSE cancellation_ack_at END,
			    completed_at = CASE WHEN $2 = 'CANCELLED' THEN NOW() ELSE completed_at END
			WHERE id = $1 AND organization_id = $5 AND status NOT IN ('FILLED','CANCELLED','REJECTED')
		`, jobID, status, errMsg, acked, orgID)
		return err
	})
}

// SetOrganizationEmergencyStop persists the workspace/organization emergency stop flag and audit event.
func (r *PostgresRepository) SetOrganizationEmergencyStop(ctx context.Context, orgID, actorUserID, actorRole string, active bool, reason string) error {
	if !r.IsAvailable() {
		return nil
	}
	return r.db.WithTenantTx(ctx, actorUserID, orgID, actorRole, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`UPDATE organizations SET global_emergency_stop = $2 WHERE id = $1`,
			orgID, active,
		); err != nil {
			return err
		}
		action := "DEACTIVATED"
		if active {
			action = "ACTIVATED"
		}
		_, err := tx.Exec(ctx,
			`INSERT INTO emergency_stop_events (organization_id, triggered_by, scope, action, reason)
			 VALUES ($1, $2, 'GLOBAL', $3, $4)`,
			orgID, actorUserID, action, reason,
		)
		return err
	})
}

// GetOrganizationEmergencyStop reads the persisted emergency stop state for an organization.
func (r *PostgresRepository) GetOrganizationEmergencyStop(ctx context.Context, orgID, actorUserID, actorRole string) (bool, error) {
	if !r.IsAvailable() {
		return false, nil
	}
	var active bool
	err := r.db.WithTenantTx(ctx, actorUserID, orgID, actorRole, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT global_emergency_stop FROM organizations WHERE id = $1`, orgID).Scan(&active)
	})
	return active, err
}

func (r *PostgresRepository) Participation(ctx context.Context, org, user, role, id string, enabled bool) (bool, error) {
	a, _, _, err := r.ChangeParticipation(ctx, org, user, role, id, enabled)
	return a, err
}
func (r *PostgresRepository) ChangeParticipation(ctx context.Context, org, user, role, id string, enabled bool) (bool, bool, bool, error) {
	var consent, paused bool
	var active bool
	err := r.db.WithTenantTx(ctx, user, org, role, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `UPDATE account_permissions p SET
 operator_paused=case when $3='client' then operator_paused else not $4 end,
 automated_trading_enabled=case when $3 IN ('client','master_trader') then $4 else automated_trading_enabled end,
 client_consent_granted_at=case when $3 IN ('client','master_trader') and $4 then coalesce(client_consent_granted_at, now()) else client_consent_granted_at end,
 client_consent_revoked_at=case when $3 NOT IN ('client','master_trader') then client_consent_revoked_at when $4 then null else now() end,
 updated_by=$5 FROM client_accounts a JOIN clients c ON c.id=a.client_id AND c.organization_id=a.organization_id
 WHERE p.client_account_id=a.id AND a.id=$1 AND a.organization_id=$2
 AND (($3='client' AND c.user_id=$5) OR ($3 IN ('master_trader','platform_admin') AND app_is_org_operator(a.organization_id)))
 RETURNING automated_trading_enabled AND NOT operator_paused AND client_consent_granted_at IS NOT NULL AND client_consent_revoked_at IS NULL,
 automated_trading_enabled AND client_consent_granted_at IS NOT NULL AND client_consent_revoked_at IS NULL,operator_paused`, id, org, role, enabled, user).Scan(&active, &consent, &paused)
	})
	return active, consent, paused, err
}

// ApproveClientKeyPermissions records explicit Master Admin attestation for an active
// encrypted client credential version (trading enabled, withdrawals disabled).
func (r *PostgresRepository) ApproveClientKeyPermissions(ctx context.Context, orgID, actorUserID, actorRole, accountID string) error {
	if !r.IsAvailable() {
		return fmt.Errorf("repository unavailable")
	}
	return r.db.WithTenantTx(ctx, actorUserID, orgID, actorRole, func(tx pgx.Tx) error {
		var keyVer int
		if err := tx.QueryRow(ctx,
			`SELECT key_version FROM encrypted_exchange_credentials
			 WHERE organization_id = $1 AND client_account_id = $2 AND is_active = TRUE AND revoked_at IS NULL
			 ORDER BY key_version DESC LIMIT 1`,
			orgID, accountID,
		).Scan(&keyVer); err != nil {
			return fmt.Errorf("no active encrypted credential found for this account")
		}
		tag, err := tx.Exec(ctx,
			`UPDATE account_exchange_connections
			 SET connection_status = 'CONNECTED',
			     api_permission_status = 'READ_TRADE',
			     withdrawal_disabled_verified = TRUE,
			     balance_available = TRUE,
			     verified_revision = $3,
			     last_successful_sync_at = NOW(),
			     last_error_code = NULL,
			     last_error_message = NULL
			 WHERE organization_id = $1 AND client_account_id = $2`,
			orgID, accountID, keyVer,
		)
		if err != nil || tag.RowsAffected() != 1 {
			return fmt.Errorf("could not update connection verification")
		}
		return nil
	})
}

func binding(format int, purpose, org, account, owner, exchange string, revision int) []byte {
	if format == 1 {
		return nil
	}
	b, _ := json.Marshal([]any{format, purpose, org, account, owner, exchange, revision})
	return b
}

func (r *PostgresRepository) SaveRefresh(ctx context.Context, org, owner, id string, revision int, status, permission string, safe bool, available, locked decimal.Decimal, known bool) error {
	return r.db.WithTenantTx(ctx, owner, org, "master_trader", func(tx pgx.Tx) error {
		var account string
		if err := tx.QueryRow(ctx, `select id from client_accounts where id=$1 and organization_id=$2 for update`, id, org).Scan(&account); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE account_exchange_connections x SET balance_available=$7,connection_status=$3,api_permission_status=$4,withdrawal_disabled_verified=$5,
 verified_revision=CASE WHEN $3='CONNECTED' AND $4='READ_TRADE' AND $5 THEN $6::int END,
 last_successful_sync_at=CASE WHEN $3='CONNECTED' THEN now() ELSE last_successful_sync_at END,
 last_error_code=CASE WHEN $3='ERROR' THEN 'SYNC_FAILED' END
 FROM encrypted_exchange_credentials k WHERE x.client_account_id=$1 AND x.organization_id=$2 AND k.client_account_id=x.client_account_id AND k.organization_id=x.organization_id AND k.exchange_id=x.exchange_id AND k.is_active AND k.key_version=$6`, id, org, status, permission, safe, revision, known)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return fmt.Errorf("credential revision changed")
		}
		if status == "CONNECTED" && known {
			if _, err := tx.Exec(ctx, `INSERT INTO balance_snapshots(organization_id,client_account_id,asset,available,locked,trading_mode,credential_revision)
 SELECT id,$1,CASE WHEN EXISTS(SELECT FROM client_accounts ca JOIN exchanges e ON e.id=ca.exchange_id WHERE ca.id=$1 AND e.code='delta_india') THEN 'USD' ELSE 'USDT' END,$3,$4,trading_mode,$5 FROM organizations WHERE id=$2`, id, org, available.String(), locked.String(), revision); err != nil {
				return err
			}
			_, err = tx.Exec(ctx, `update client_accounts set available_balance=$2,locked_balance=$3,last_sync_at=now() where id=$1`, id, available.String(), locked.String())
		}
		return err
	})
}

func (r *PostgresRepository) CancelUnsubmitted(ctx context.Context, org, owner, job string) (bool, error) {
	var cancelled bool
	err := r.db.WithTenantTx(ctx, owner, org, "master_trader", func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE execution_jobs SET status='CANCELLED',cancellation_requested_at=clock_timestamp(),completed_at=clock_timestamp(),locked_by=NULL,lease_expires_at=NULL
 WHERE id=$1 AND organization_id=$2 AND submitted_at IS NULL AND status IN ('QUEUED','CLAIMED','FAILED','PREFLIGHT_PASSED')`, job, org)
		cancelled = tag.RowsAffected() == 1
		return err
	})
	return cancelled, err
}
