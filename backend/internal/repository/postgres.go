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
	ID                       string
	OrganizationID           string
	ClientID                 string
	ClientName               string
	ExchangeCode             string
	AccountLabel             string
	AccountStatus            string
	ConnectionStatus         string
	SyncStatus               string
	APIKeyMasked             string
	CredentialRevision       int
	PermissionStatus         string
	PermissionEvidenceStatus string
	VerificationSource       string
	WithdrawalDisabled       bool
	CopyAuthorized           bool
	AutomatedTrading         bool
	CopyBuy                  bool
	CopySell                 bool
	CopyExit                 bool
	AllowSpot                bool
	AllowDerivatives         bool
	SizingMode               string
	FixedQuantity            decimal.Decimal
	MasterMultiplier         decimal.Decimal
	AllocationPct            decimal.Decimal
	AvailableBalance         decimal.Decimal
	LockedBalance            decimal.Decimal
	MaxQtyPerTrade           decimal.Decimal
	MaxOrderValueUSDT        decimal.Decimal
	MaxOpenExposureUSDT      decimal.Decimal
	MaxDailyLossUSDT         decimal.Decimal
	MinAvailableBalanceUSDT  decimal.Decimal
	MaxSyncAgeSeconds        int
	MaxSlippagePct           decimal.Decimal
	MaxOpenPositions         int
	MaxTradesPerDay          int
	MaxPriceDeviationPct     decimal.Decimal
	MaxLeverage              int
	AllowedSymbols           []string
	AllowedExchanges         []string
	AllowedMarketTypes       []string
	RiskProtectionEnabled    bool
	LastSyncAt               time.Time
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
			`INSERT INTO clients (id, organization_id, client_code, display_name, email, phone_e164, status)
			 VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), 'ACTIVE')`,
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
			 VALUES ($1, FALSE, TRUE, TRUE, TRUE, TRUE, $2)`,
			accountID, in.ExchangeCode != "binance",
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

		out = CreatedAccountRecord{ClientID: clientID, AccountID: accountID, ExchangeID: exchangeID}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// ListActiveMasterConnections discovers active master connections at backend startup.
func (r *PostgresRepository) ListActiveMasterConnections(ctx context.Context) ([]ActiveMasterBootstrap, error) {
	if !r.IsAvailable() {
		return nil, nil
	}
	rows, err := r.db.Pool.Query(ctx, `SELECT * FROM app_list_active_master_connections()`)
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
				ca.account_label, ca.account_status, aec.connection_status, ca.sync_status,
				COALESCE(eec.api_key_masked, ''), COALESCE(eec.credential_revision, 1),
				aec.api_permission_status, aec.permission_evidence_status, aec.verification_source,
				aec.withdrawal_disabled_verified, ca.copy_authorized,
				ap.automated_trading_enabled, ap.copy_master_buy, ap.copy_master_sell, ap.copy_master_exit,
				ap.allow_spot_trading, ap.allow_derivatives_trading,
				ats.sizing_mode, ats.fixed_quantity::text, ats.master_multiplier::text, ats.allocation_percentage::text,
				ca.available_balance::text, ca.locked_balance::text,
				ars.risk_protection_enabled, ars.max_qty_per_trade::text, ars.max_order_value_usdt::text,
				ars.max_open_exposure_usdt::text, ars.max_daily_loss_usdt::text,
				ars.min_available_balance_usdt::text, ars.max_sync_age_seconds, ars.max_slippage_pct::text,
				ars.max_open_positions, ars.max_trades_per_day, ars.max_price_deviation_pct::text, ars.max_leverage,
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
			var fixedStr, multStr, allocStr, availStr, lockedStr string
			var maxQtyStr, maxValStr, maxExpStr, maxLossStr, minBalStr, maxSlipStr, maxDevStr string
			var symsRaw, exchsRaw, mktsRaw []byte
			if err := rows.Scan(
				&h.ID, &h.OrganizationID, &h.ClientID, &h.ClientName, &h.ExchangeCode,
				&h.AccountLabel, &h.AccountStatus, &h.ConnectionStatus, &h.SyncStatus,
				&h.APIKeyMasked, &h.CredentialRevision,
				&h.PermissionStatus, &h.PermissionEvidenceStatus, &h.VerificationSource,
				&h.WithdrawalDisabled, &h.CopyAuthorized,
				&h.AutomatedTrading, &h.CopyBuy, &h.CopySell, &h.CopyExit,
				&h.AllowSpot, &h.AllowDerivatives,
				&h.SizingMode, &fixedStr, &multStr, &allocStr,
				&availStr, &lockedStr,
				&h.RiskProtectionEnabled, &maxQtyStr, &maxValStr,
				&maxExpStr, &maxLossStr,
				&minBalStr, &h.MaxSyncAgeSeconds, &maxSlipStr,
				&h.MaxOpenPositions, &h.MaxTradesPerDay, &maxDevStr, &h.MaxLeverage,
				&symsRaw, &exchsRaw, &mktsRaw,
				&h.LastSyncAt,
			); err != nil {
				return err
			}
			h.FixedQuantity, _ = decimal.NewFromString(fixedStr)
			h.MasterMultiplier, _ = decimal.NewFromString(multStr)
			h.AllocationPct, _ = decimal.NewFromString(allocStr)
			h.AvailableBalance, _ = decimal.NewFromString(availStr)
			h.LockedBalance, _ = decimal.NewFromString(lockedStr)
			h.MaxQtyPerTrade, _ = decimal.NewFromString(maxQtyStr)
			h.MaxOrderValueUSDT, _ = decimal.NewFromString(maxValStr)
			h.MaxOpenExposureUSDT, _ = decimal.NewFromString(maxExpStr)
			h.MaxDailyLossUSDT, _ = decimal.NewFromString(maxLossStr)
			h.MinAvailableBalanceUSDT, _ = decimal.NewFromString(minBalStr)
			h.MaxSlippagePct, _ = decimal.NewFromString(maxSlipStr)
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

		var nextVer int
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(MAX(key_version), 0) + 1 FROM encrypted_exchange_credentials WHERE client_account_id = $1`,
			accountID,
		).Scan(&nextVer); err != nil {
			return err
		}

		credCtx := security.CredentialContext{
			OrganizationID: orgID,
			AccountID:      accountID,
			OwnerUserID:    actorUserID,
			ExchangeCode:   exchangeCode,
			Revision:       nextVer,
			Purpose:        "CLIENT_TRADING",
			FormatVersion:  2,
		}
		env, encErr := r.encryptor.EncryptWithContext(payload, credCtx)
		if encErr != nil {
			return fmt.Errorf("encrypt credentials with AAD context: %w", encErr)
		}

		_, _ = tx.Exec(ctx,
			`UPDATE encrypted_exchange_credentials SET is_active = FALSE, revoked_at = NOW() WHERE client_account_id = $1 AND is_active = TRUE`,
			accountID,
		)

		_, err := tx.Exec(ctx,
			`INSERT INTO encrypted_exchange_credentials
			 (organization_id, client_account_id, exchange_id, api_key_masked, ciphertext_blob, encrypted_dek, nonce, key_version, credential_revision, credential_purpose, encryption_format_version, owner_user_id, is_active, created_by)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8, 'CLIENT_TRADING', 2, $9, TRUE, $9)`,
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
			     api_permission_status = $2,
			     withdrawal_disabled_verified = $3,
			     last_successful_sync_at = NOW(),
			     last_error_code = NULL,
			     last_error_message = NULL
			 WHERE client_account_id = $1`,
			accountID, permissionStatus, withdrawalDisabled,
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

	var env security.EncryptedEnvelope
	var exchangeCode, ownerUserID, purpose string
	err := r.db.WithTenantTx(ctx, actorUserID, orgID, actorRole, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`SELECT c.ciphertext_blob, c.encrypted_dek, c.nonce, c.key_version,
			        COALESCE(c.encryption_format_version, 1), COALESCE(c.credential_revision, c.key_version),
			        COALESCE(c.owner_user_id::text, c.created_by::text, ''), COALESCE(c.credential_purpose, 'CLIENT_TRADING'),
			        e.code
			 FROM encrypted_exchange_credentials c
			 JOIN exchanges e ON e.id = c.exchange_id
			 WHERE c.organization_id = $1 AND c.client_account_id = $2 AND c.is_active = TRUE
			 ORDER BY c.key_version DESC LIMIT 1`,
			orgID, accountID,
		).Scan(&env.Ciphertext, &env.EncryptedDEK, &env.Nonce, &env.KeyVersion,
			&env.FormatVersion, &env.Revision, &ownerUserID, &purpose, &exchangeCode)
	})
	if err != nil {
		return nil, "", err
	}
	payload, err := r.encryptor.DecryptWithContext(&env, security.CredentialContext{
		OrganizationID: orgID,
		AccountID:      accountID,
		OwnerUserID:    ownerUserID,
		ExchangeCode:   exchangeCode,
		Revision:       env.Revision,
		Purpose:        purpose,
		FormatVersion:  env.FormatVersion,
	})
	if err != nil {
		return nil, "", err
	}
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
			`UPDATE account_exchange_connections SET connection_status = 'REVOKED', api_permission_status = 'UNVERIFIED', withdrawal_disabled_verified = FALSE WHERE organization_id = $1 AND client_account_id = $2`,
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
	env, err := r.encryptor.Encrypt(payload)
	if err != nil {
		return "", "", fmt.Errorf("encrypt master credentials: %w", err)
	}
	maskedKey = security.MaskAPIKey(payload.APIKey)
	connID = uuid.NewString()

	err = r.db.WithTenantTx(ctx, masterUserID, orgID, actorRole, func(tx pgx.Tx) error {
		var exchangeID string
		if err := tx.QueryRow(ctx, `SELECT id FROM exchanges WHERE code = $1`, exchangeCode).Scan(&exchangeID); err != nil {
			return err
		}
		_, _ = tx.Exec(ctx,
			`UPDATE master_exchange_connections SET is_active = FALSE, connection_status = 'REVOKED', revoked_at = NOW()
			 WHERE organization_id = $1 AND exchange_id = $2 AND is_active = TRUE`,
			orgID, exchangeID,
		)
		_, err := tx.Exec(ctx,
			`INSERT INTO master_exchange_connections
			 (id, organization_id, master_user_id, exchange_id, api_key_masked, ciphertext_blob, encrypted_dek, nonce,
			  connection_status, api_permission_status, withdrawal_disabled_verified, replication_policy, auto_copy_enabled, is_active, last_sync_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'CONNECTED', $9, $10, $11, TRUE, TRUE, NOW())`,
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
	var env security.EncryptedEnvelope
	var connID string
	err := r.db.WithTenantTx(ctx, actorUserID, orgID, actorRole, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx,
			`SELECT id, ciphertext_blob, encrypted_dek, nonce, key_version
			 FROM master_exchange_connections
			 WHERE organization_id = $1 AND is_active = TRUE AND connection_status = 'CONNECTED'
			 ORDER BY created_at DESC LIMIT 1`,
			orgID,
		).Scan(&connID, &env.Ciphertext, &env.EncryptedDEK, &env.Nonce, &env.KeyVersion)
	})
	if err != nil {
		return nil, "", err
	}
	dec, err := r.encryptor.Decrypt(&env)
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
		// 1. Check duplicate event_dedup_key
		var existingID string
		err := tx.QueryRow(ctx,
			`SELECT id FROM master_detected_events WHERE organization_id = $1 AND exchange_code = $2 AND event_dedup_key = $3`,
			evt.OrganizationID, evt.ExchangeCode, evt.DedupKey,
		).Scan(&existingID)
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
			  total_qty, filled_qty, previous_copied_qty, copied_delta_qty, avg_fill_price, copy_policy, dispatch_status, source_channel)
			 VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7, $8, $9, $10, $11, $12::numeric, $13, $14, $15::numeric, $16::numeric, $17::numeric, $18::numeric, $19::numeric, $20, $21, $22)`,
			evt.OrganizationID, evt.MasterConnectionID, evt.ExchangeCode, evt.ExchangeOrderID, evt.ExchangeTradeID, evt.DedupKey,
			evt.EventType, evt.Symbol, evt.MarketType, evt.Side, evt.OrderType, limitStr, evt.ReduceOnly, evt.OrderStatus,
			evt.TotalQty.String(), evt.FilledQty.String(), evt.PreviousCopiedQty.String(), evt.DeltaCopyQty.String(), evt.AvgFillPrice.String(),
			string(evt.CopyPolicy), "PERSISTED", evt.SourceChannel,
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
	JobID         string
	AccountID     string
	ClientOrderID string
	Qty           decimal.Decimal
	ReduceOnly    bool
	Status        string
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
			jobSide := side
			if jobSide == "EXIT" {
				jobSide = "SELL"
			}
			jobIdemp := idempotencyKey + ":" + j.AccountID
			_, err := tx.Exec(ctx,
				`INSERT INTO execution_jobs
				 (id, organization_id, master_trade_id, master_event_id, client_account_id, exchange_id, idempotency_key, client_order_id, trading_mode, market_type, symbol, side, order_type, reduce_only, requested_quantity, remaining_quantity, limit_price, status)
				 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15::numeric, $15::numeric, $16::numeric, 'QUEUED')
				 ON CONFLICT (idempotency_key) DO NOTHING`,
				j.JobID, orgID, authoritativeMasterID, idempotencyKey, j.AccountID, exchID,
				jobIdemp, j.ClientOrderID, tradingMode, marketType, symbol, jobSide, orderType, j.ReduceOnly, j.Qty.String(), limitStr,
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
	ID                string
	OrganizationID    string
	MasterTradeID     string
	MasterEventID     string
	ClientAccountID   string
	ExchangeCode      string
	ClientOrderID     string
	ExchangeOrderID   string
	Symbol            string
	MarketType        string
	Side              string
	OrderType         string
	ReduceOnly        bool
	RequestedQuantity decimal.Decimal
	LimitPrice        *decimal.Decimal
	Status            string
	AttemptCount      int
	LeaseExpiresAt    *time.Time
}

// ClaimQueuedExecutionJobs atomically claims QUEUED or retryable FAILED execution_jobs using
// SELECT ... FOR UPDATE SKIP LOCKED with a 30-second worker lease.
// RECONCILIATION_REQUIRED and expired CLAIMED/SUBMITTING jobs are NEVER claimed here for blind resubmission.
func (r *PostgresRepository) ClaimQueuedExecutionJobs(ctx context.Context, workerID string, limit int) ([]ClaimedExecutionJob, error) {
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

	rows, err := tx.Query(ctx,
		`SELECT id, organization_id, master_trade_id, master_event_id, client_account_id,
		        exchange_code, client_order_id, exchange_order_id,
		        symbol, market_type, side, order_type, reduce_only,
		        requested_quantity, limit_price, status, attempt_count, lease_expires_at
		 FROM app_claim_queued_execution_jobs($1, $2)`,
		workerID, limit,
	)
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
			&reqQtyStr, &limitPxStr, &j.Status, &j.AttemptCount, &j.LeaseExpiresAt,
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
func (r *PostgresRepository) ClaimExpiredOrReconcilableJobs(ctx context.Context, workerID string, limit int) ([]ClaimedExecutionJob, error) {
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

	rows, err := tx.Query(ctx,
		`SELECT id, organization_id, master_trade_id, master_event_id, client_account_id,
		        exchange_code, client_order_id, exchange_order_id,
		        symbol, market_type, side, order_type, reduce_only,
		        requested_quantity, limit_price, status, attempt_count, lease_expires_at
		 FROM app_claim_reconcilable_execution_jobs($1, $2)`,
		workerID, limit,
	)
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
			&reqQtyStr, &limitPxStr, &j.Status, &j.AttemptCount, &j.LeaseExpiresAt,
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
			 worker_id, outcome, request_payload, submitted_at, exchange_order_id, exchange_response, error_message, reconciliation_status)
			VALUES ($1, $2, $3, NULLIF($4, ''), $5, $6, 'worker', $12, $7, $8, NULLIF($9, ''), $10, NULLIF($11, ''), $12)
			ON CONFLICT (execution_job_id, attempt_number) DO UPDATE
			SET exchange_order_id = COALESCE(EXCLUDED.exchange_order_id, execution_attempts.exchange_order_id),
			    exchange_response = COALESCE(EXCLUDED.exchange_response, execution_attempts.exchange_response),
			    error_message = COALESCE(EXCLUDED.error_message, execution_attempts.error_message),
			    reconciliation_status = EXCLUDED.reconciliation_status,
			    outcome = EXCLUDED.outcome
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
	ackAt, completedAt *time.Time,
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
	return r.db.WithTenantTx(ctx, actorUserID, orgID, "master_trader", func(tx pgx.Tx) error {
		var nextRetry *time.Time
		if status == "FAILED" || status == "RECONCILIATION_REQUIRED" {
			t := time.Now().UTC().Add(5 * time.Second)
			nextRetry = &t
		}
		_, err := tx.Exec(ctx,
			`UPDATE execution_jobs
			 SET status = $2,
			     exchange_order_id = COALESCE(NULLIF($3, ''), exchange_order_id),
			     filled_quantity = $4::numeric,
			     average_fill_price = $5::numeric,
			     remaining_quantity = $6::numeric,
			     fee_amount = $7::numeric,
			     error_code = NULLIF($8, ''),
			     error_message = NULLIF($9, ''),
			     reconciliation_status = COALESCE(NULLIF($10, ''), reconciliation_status),
			     acknowledged_at = COALESCE($11, acknowledged_at),
			     filled_at = CASE WHEN $2 IN ('FILLED', 'PARTIALLY_FILLED') THEN COALESCE($12, NOW()) ELSE filled_at END,
			     completed_at = COALESCE($12, completed_at),
			     next_retry_at = $13,
			     locked_by = NULL,
			     locked_at = NULL,
			     lease_expires_at = NULL
			 WHERE id = $1 AND organization_id = $14`,
			jobID, status, exchangeOrderID,
			filledQty.String(), avgFillPrice.String(), remainingQty.String(), feeAmount.String(),
			errCode, errMsg, reconciliationStatus, ackAt, completedAt, nextRetry, orgID,
		)
		return err
	})
}

// ListPendingMasterEventsForRecovery returns persisted master events whose dispatch_status is
// PERSISTED, RETRY_PENDING, or recoverable FAILED (including cancellation events with zero delta).
func (r *PostgresRepository) ListPendingMasterEventsForRecovery(ctx context.Context) ([]listener.DetectedMasterEvent, error) {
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
		WHERE dispatch_status IN ('PERSISTED', 'RETRY_PENDING', 'FAILED')
		  AND permanent_failure = FALSE
		  AND retry_count < max_retries
		  AND (next_retry_at IS NULL OR next_retry_at <= NOW())
		  AND (copied_delta_qty > 0 OR order_status = 'CANCELLED')
		ORDER BY detected_at ASC
		LIMIT 100
	`)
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
			  AND ej.status IN ('QUEUED', 'CLAIMED', 'PREFLIGHT_PASSED', 'SUBMITTING', 'SUBMITTED', 'ACCEPTED', 'PARTIALLY_FILLED')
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
			WHERE id = $1 AND organization_id = $5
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

// PersistAutomatedTrading persists automated_trading_enabled and sync_status to PostgreSQL.
func (r *PostgresRepository) PersistAutomatedTrading(ctx context.Context, orgID, actorUserID, actorRole, accountID string, enabled bool, syncStatus string) error {
	if !r.IsAvailable() {
		return nil
	}
	return r.db.WithTenantTx(ctx, actorUserID, orgID, actorRole, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx,
			`UPDATE account_permissions SET automated_trading_enabled = $2 WHERE client_account_id = $1`,
			accountID, enabled,
		); err != nil {
			return err
		}
		_, err := tx.Exec(ctx,
			`UPDATE client_accounts SET sync_status = $3 WHERE id = $1 AND organization_id = $2`,
			accountID, orgID, syncStatus,
		)
		return err
	})
}

// PersistClientAuthorization persists client copy_authorized, sync_status, and revocation/grant timestamps.
func (r *PostgresRepository) PersistClientAuthorization(ctx context.Context, orgID, actorUserID, actorRole, accountID string, authorized bool, syncStatus string) error {
	if !r.IsAvailable() {
		return nil
	}
	return r.db.WithTenantTx(ctx, actorUserID, orgID, actorRole, func(tx pgx.Tx) error {
		if !authorized {
			_, _ = tx.Exec(ctx, `UPDATE account_permissions SET automated_trading_enabled = FALSE WHERE client_account_id = $1`, accountID)
		}
		_, err := tx.Exec(ctx,
			`UPDATE client_accounts
			 SET copy_authorized = $3,
			     sync_status = $4,
			     authorization_granted_at = CASE WHEN $3 THEN NOW() ELSE authorization_granted_at END,
			     authorization_revoked_at = CASE WHEN NOT $3 THEN NOW() ELSE NULL END
			 WHERE id = $1 AND organization_id = $2`,
			accountID, orgID, authorized, syncStatus,
		)
		return err
	})
}

type RiskLimitsUpdate struct {
	RiskProtectionEnabled   bool
	MaxQtyPerTrade          decimal.Decimal
	MaxOrderValueUSDT       decimal.Decimal
	MaxDailyLossUSDT        decimal.Decimal
	MinAvailableBalanceUSDT decimal.Decimal
	MaxSyncAgeSeconds       int
	MaxLeverage             int
	AutomatedTrading        *bool
	CopyBuy                 *bool
	CopySell                *bool
	CopyExit                *bool
	AllowSpot               *bool
	AllowDerivatives        *bool
}

// UpdateAccountRiskLimits persists account risk & permission updates to PostgreSQL.
func (r *PostgresRepository) UpdateAccountRiskLimits(ctx context.Context, orgID, actorUserID, actorRole, accountID string, in RiskLimitsUpdate) error {
	if !r.IsAvailable() {
		return nil
	}
	return r.db.WithTenantTx(ctx, actorUserID, orgID, actorRole, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			`UPDATE account_risk_settings
			 SET risk_protection_enabled = $2,
			     max_qty_per_trade = $3::numeric,
			     max_order_value_usdt = $4::numeric,
			     max_daily_loss_usdt = $5::numeric,
			     min_available_balance_usdt = $6::numeric,
			     max_sync_age_seconds = $7,
			     max_leverage = $8
			 WHERE client_account_id = $1`,
			accountID, in.RiskProtectionEnabled,
			in.MaxQtyPerTrade.String(), in.MaxOrderValueUSDT.String(), in.MaxDailyLossUSDT.String(),
			in.MinAvailableBalanceUSDT.String(), in.MaxSyncAgeSeconds, in.MaxLeverage,
		)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx,
			`UPDATE account_permissions
			 SET automated_trading_enabled = COALESCE($2, automated_trading_enabled),
			     copy_master_buy = COALESCE($3, copy_master_buy),
			     copy_master_sell = COALESCE($4, copy_master_sell),
			     copy_master_exit = COALESCE($5, copy_master_exit),
			     allow_spot_trading = COALESCE($6, allow_spot_trading),
			     allow_derivatives_trading = COALESCE($7, allow_derivatives_trading)
			 WHERE client_account_id = $1`,
			accountID, in.AutomatedTrading, in.CopyBuy, in.CopySell, in.CopyExit, in.AllowSpot, in.AllowDerivatives,
		)
		return err
	})
}

type HydratedManagedPosition struct {
	ID              string
	OrganizationID  string
	AccountID       string
	ClientName      string
	ExchangeCode    string
	StrategyGroupID string
	Symbol          string
	MarketType      string
	Side            string
	Quantity        decimal.Decimal
	AvgEntryPrice   decimal.Decimal
	MarkPrice       decimal.Decimal
	UnrealizedPnL   decimal.Decimal
	RealizedPnL     decimal.Decimal
	TotalFees       decimal.Decimal
	Status          string
	OpenedAt        time.Time
}

// LoadOrgOpenPositions restores open managed_positions from PostgreSQL on startup so EXIT sizing works after restarts.
func (r *PostgresRepository) LoadOrgOpenPositions(ctx context.Context, orgID, actorUserID, actorRole string) ([]HydratedManagedPosition, error) {
	if !r.IsAvailable() {
		return nil, nil
	}
	var out []HydratedManagedPosition
	err := r.db.WithTenantTx(ctx, actorUserID, orgID, actorRole, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT mp.id, mp.organization_id, mp.client_account_id, c.display_name, e.code,
			       COALESCE(mp.strategy_group_id, 'default'), mp.symbol, mp.market_type, mp.side,
			       mp.quantity::text, mp.avg_entry_price::text, mp.mark_price::text,
			       mp.unrealized_pnl::text, mp.realized_pnl::text, mp.total_fees::text,
			       mp.status, mp.opened_at
			FROM managed_positions mp
			JOIN client_accounts ca ON ca.id = mp.client_account_id
			JOIN clients c ON c.id = ca.client_id
			JOIN exchanges e ON e.id = ca.exchange_id
			WHERE mp.organization_id = $1 AND mp.status = 'OPEN' AND mp.quantity > 0
		`, orgID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var p HydratedManagedPosition
			var qtyStr, entryStr, markStr, unrlStr, realStr, feeStr string
			if err := rows.Scan(
				&p.ID, &p.OrganizationID, &p.AccountID, &p.ClientName, &p.ExchangeCode,
				&p.StrategyGroupID, &p.Symbol, &p.MarketType, &p.Side,
				&qtyStr, &entryStr, &markStr, &unrlStr, &realStr, &feeStr,
				&p.Status, &p.OpenedAt,
			); err != nil {
				return err
			}
			p.Quantity, _ = decimal.NewFromString(qtyStr)
			p.AvgEntryPrice, _ = decimal.NewFromString(entryStr)
			p.MarkPrice, _ = decimal.NewFromString(markStr)
			p.UnrealizedPnL, _ = decimal.NewFromString(unrlStr)
			p.RealizedPnL, _ = decimal.NewFromString(realStr)
			p.TotalFees, _ = decimal.NewFromString(feeStr)
			out = append(out, p)
		}
		return rows.Err()
	})
	return out, err
}
