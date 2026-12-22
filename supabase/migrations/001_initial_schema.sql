-- ============================================================================
-- 001_initial_schema.sql
-- Multi-Client Automated Crypto Trading Platform — Core PostgreSQL Schema
-- All monetary/quantity fields use NUMERIC(28, 10) (never floating-point).
-- All timestamps use TIMESTAMPTZ in UTC.
-- ============================================================================

CREATE EXTENSION IF NOT EXISTS pgcrypto;

-- ----------------------------------------------------------------------------
-- 1. Authentication, Organizations, Roles & Permissions
-- ----------------------------------------------------------------------------

CREATE TABLE organizations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL,
    slug TEXT NOT NULL UNIQUE,
    default_timezone TEXT NOT NULL DEFAULT 'Asia/Kolkata',
    trading_mode TEXT NOT NULL DEFAULT 'DEMO' CHECK (trading_mode IN ('DEMO', 'PAPER', 'LIVE')),
    live_trading_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    global_emergency_stop BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE roles (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name TEXT NOT NULL UNIQUE CHECK (name IN ('master_trader', 'client', 'platform_admin')),
    description TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE permissions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    code TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE role_permissions (
    role_id UUID NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
    permission_id UUID NOT NULL REFERENCES permissions(id) ON DELETE CASCADE,
    PRIMARY KEY (role_id, permission_id)
);

CREATE TABLE profiles (
    id UUID PRIMARY KEY, -- matches Supabase auth.users.id
    email TEXT NOT NULL UNIQUE,
    full_name TEXT NOT NULL,
    phone_e164 TEXT,
    mfa_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    timezone TEXT NOT NULL DEFAULT 'Asia/Kolkata',
    theme_preference TEXT NOT NULL DEFAULT 'dark' CHECK (theme_preference IN ('dark', 'light', 'system')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE organization_members (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    role_id UUID NOT NULL REFERENCES roles(id),
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (organization_id, user_id)
);

CREATE TABLE sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    token_jti TEXT NOT NULL UNIQUE,
    ip_address INET,
    user_agent TEXT,
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE user_security_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID REFERENCES profiles(id) ON DELETE SET NULL,
    organization_id UUID REFERENCES organizations(id) ON DELETE SET NULL,
    event_type TEXT NOT NULL,
    severity TEXT NOT NULL CHECK (severity IN ('info', 'warning', 'critical')),
    ip_address INET,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- ----------------------------------------------------------------------------
-- 2. Exchange Management & Capabilities
-- ----------------------------------------------------------------------------

CREATE TABLE exchanges (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    code TEXT NOT NULL UNIQUE, -- 'shark', 'binance', 'bybit', 'okx'
    name TEXT NOT NULL,
    base_rest_url TEXT NOT NULL,
    base_ws_url TEXT,
    docs_url TEXT NOT NULL,
    adapter_status TEXT NOT NULL DEFAULT 'VERIFIED' CHECK (adapter_status IN ('VERIFIED', 'PREPARED_UNVERIFIED', 'DISABLED')),
    is_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    is_paused BOOLEAN NOT NULL DEFAULT FALSE,
    rate_limit_rps INTEGER NOT NULL DEFAULT 10,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE exchange_capabilities (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    exchange_id UUID NOT NULL REFERENCES exchanges(id) ON DELETE CASCADE,
    supports_spot BOOLEAN NOT NULL DEFAULT FALSE,
    supports_futures BOOLEAN NOT NULL DEFAULT FALSE,
    supports_margin BOOLEAN NOT NULL DEFAULT FALSE,
    supports_market_orders BOOLEAN NOT NULL DEFAULT TRUE,
    supports_limit_orders BOOLEAN NOT NULL DEFAULT TRUE,
    supports_reduce_only BOOLEAN NOT NULL DEFAULT FALSE,
    supports_client_order_id BOOLEAN NOT NULL DEFAULT FALSE,
    supports_private_ws BOOLEAN NOT NULL DEFAULT FALSE,
    supports_funding_history BOOLEAN NOT NULL DEFAULT FALSE,
    notes TEXT,
    verified_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (exchange_id)
);

CREATE TABLE exchange_symbols (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    exchange_id UUID NOT NULL REFERENCES exchanges(id) ON DELETE CASCADE,
    symbol TEXT NOT NULL, -- e.g. BTC/USDT
    native_symbol TEXT NOT NULL, -- e.g. BTCUSDT
    market_type TEXT NOT NULL CHECK (market_type IN ('SPOT', 'FUTURES')),
    base_asset TEXT NOT NULL,
    quote_asset TEXT NOT NULL,
    min_qty NUMERIC(28, 10) NOT NULL DEFAULT 0.0001,
    max_qty NUMERIC(28, 10) NOT NULL DEFAULT 1000000,
    step_size NUMERIC(28, 10) NOT NULL DEFAULT 0.0001,
    tick_size NUMERIC(28, 10) NOT NULL DEFAULT 0.01,
    min_notional NUMERIC(28, 10) NOT NULL DEFAULT 5,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (exchange_id, symbol, market_type)
);

CREATE TABLE exchange_sync_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    exchange_id UUID NOT NULL REFERENCES exchanges(id) ON DELETE CASCADE,
    sync_type TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('SUCCESS', 'FAILED')),
    latency_ms INTEGER,
    error_message TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- ----------------------------------------------------------------------------
-- 3. Client & Account Management
-- ----------------------------------------------------------------------------

CREATE TABLE clients (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id UUID REFERENCES profiles(id) ON DELETE SET NULL,
    client_code TEXT NOT NULL,
    display_name TEXT NOT NULL,
    email TEXT NOT NULL,
    phone_e164 TEXT,
    status TEXT NOT NULL DEFAULT 'ACTIVE' CHECK (status IN ('ACTIVE', 'PAUSED', 'SUSPENDED', 'OFFBOARDED')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (organization_id, client_code)
);

CREATE TABLE client_accounts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    client_id UUID NOT NULL REFERENCES clients(id) ON DELETE CASCADE,
    exchange_id UUID NOT NULL REFERENCES exchanges(id),
    account_label TEXT NOT NULL,
    external_account_ref TEXT,
    account_status TEXT NOT NULL DEFAULT 'ACTIVE' CHECK (account_status IN ('ACTIVE', 'PAUSED', 'DISCONNECTED', 'REVOKED')),
    available_balance NUMERIC(28, 10) NOT NULL DEFAULT 0,
    locked_balance NUMERIC(28, 10) NOT NULL DEFAULT 0,
    balance_currency TEXT NOT NULL DEFAULT 'USDT',
    last_sync_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE account_exchange_connections (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    exchange_id UUID NOT NULL REFERENCES exchanges(id),
    connection_status TEXT NOT NULL DEFAULT 'PENDING' CHECK (connection_status IN ('CONNECTED', 'DISCONNECTED', 'ERROR', 'PENDING', 'REVOKED')),
    api_permission_status TEXT NOT NULL DEFAULT 'UNVERIFIED' CHECK (api_permission_status IN ('READ_TRADE', 'READ_ONLY', 'WITHDRAWAL_ENABLED_REJECTED', 'INVALID', 'UNVERIFIED')),
    withdrawal_disabled_verified BOOLEAN NOT NULL DEFAULT FALSE,
    last_successful_sync_at TIMESTAMPTZ,
    last_error_code TEXT,
    last_error_message TEXT,
    rate_limit_remaining INTEGER,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (client_account_id)
);

CREATE TABLE account_permissions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    automated_trading_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    copy_master_buy BOOLEAN NOT NULL DEFAULT TRUE,
    copy_master_sell BOOLEAN NOT NULL DEFAULT TRUE,
    copy_master_exit BOOLEAN NOT NULL DEFAULT TRUE,
    allow_spot_trading BOOLEAN NOT NULL DEFAULT TRUE,
    allow_derivatives_trading BOOLEAN NOT NULL DEFAULT FALSE,
    enable_notifications BOOLEAN NOT NULL DEFAULT TRUE,
    client_consent_granted_at TIMESTAMPTZ,
    client_consent_revoked_at TIMESTAMPTZ,
    updated_by UUID REFERENCES profiles(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (client_account_id)
);

CREATE TABLE account_trading_settings (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    sizing_mode TEXT NOT NULL DEFAULT 'FIXED_QUANTITY' CHECK (sizing_mode IN ('FIXED_QUANTITY', 'MASTER_MULTIPLIER', 'ALLOCATION_PERCENTAGE')),
    fixed_quantity NUMERIC(28, 10) NOT NULL DEFAULT 0,
    master_multiplier NUMERIC(18, 6) NOT NULL DEFAULT 1,
    allocation_percentage NUMERIC(7, 4) NOT NULL DEFAULT 0,
    default_leverage INTEGER NOT NULL DEFAULT 1 CHECK (default_leverage >= 1 AND default_leverage <= 100),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (client_account_id)
);

CREATE TABLE account_risk_settings (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    risk_protection_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    max_qty_per_trade NUMERIC(28, 10) NOT NULL DEFAULT 1.0,
    max_order_value_usdt NUMERIC(28, 10) NOT NULL DEFAULT 10000.0,
    max_open_exposure_usdt NUMERIC(28, 10) NOT NULL DEFAULT 50000.0,
    max_daily_loss_usdt NUMERIC(28, 10) NOT NULL DEFAULT 2000.0,
    max_open_positions INTEGER NOT NULL DEFAULT 10,
    max_trades_per_day INTEGER NOT NULL DEFAULT 50,
    max_price_deviation_pct NUMERIC(7, 4) NOT NULL DEFAULT 2.0,
    max_slippage_pct NUMERIC(7, 4) NOT NULL DEFAULT 1.0,
    max_leverage INTEGER NOT NULL DEFAULT 5,
    daily_trading_allocation_usdt NUMERIC(28, 10) NOT NULL DEFAULT 25000.0,
    allowed_symbols JSONB NOT NULL DEFAULT '["BTC/USDT","ETH/USDT","SOL/USDT"]'::jsonb,
    allowed_exchanges JSONB NOT NULL DEFAULT '["shark"]'::jsonb,
    allowed_market_types JSONB NOT NULL DEFAULT '["SPOT","FUTURES"]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (client_account_id)
);

CREATE TABLE account_status_history (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    previous_status TEXT,
    new_status TEXT NOT NULL,
    reason TEXT,
    changed_by UUID REFERENCES profiles(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- ----------------------------------------------------------------------------
-- 4. Encrypted Exchange Credentials (AES-256-GCM Envelope Encryption)
-- ----------------------------------------------------------------------------

CREATE TABLE encrypted_exchange_credentials (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    exchange_id UUID NOT NULL REFERENCES exchanges(id),
    api_key_masked TEXT NOT NULL, -- e.g. "shrk_****_9a2f"
    ciphertext_blob BYTEA NOT NULL, -- AES-256-GCM encrypted JSON {api_key, api_secret, passphrase}
    encrypted_dek BYTEA NOT NULL, -- Data Encryption Key wrapped by KEK/KMS
    nonce BYTEA NOT NULL,
    key_version INTEGER NOT NULL DEFAULT 1,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    revoked_at TIMESTAMPTZ,
    created_by UUID REFERENCES profiles(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (client_account_id, key_version)
);

CREATE TABLE credential_rotation_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    old_key_version INTEGER,
    new_key_version INTEGER NOT NULL,
    rotated_by UUID REFERENCES profiles(id),
    reason TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- ----------------------------------------------------------------------------
-- 5. Trading Management & Durable Execution Queue
-- ----------------------------------------------------------------------------

CREATE TABLE master_trade_commands (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    master_user_id UUID NOT NULL REFERENCES profiles(id),
    idempotency_key TEXT NOT NULL,
    trading_mode TEXT NOT NULL CHECK (trading_mode IN ('DEMO', 'PAPER', 'LIVE')),
    exchange_id UUID NOT NULL REFERENCES exchanges(id),
    market_type TEXT NOT NULL CHECK (market_type IN ('SPOT', 'FUTURES')),
    symbol TEXT NOT NULL,
    side TEXT NOT NULL CHECK (side IN ('BUY', 'SELL', 'EXIT')),
    order_type TEXT NOT NULL CHECK (order_type IN ('MARKET', 'LIMIT')),
    requested_quantity NUMERIC(28, 10) NOT NULL CHECK (requested_quantity >= 0),
    limit_price NUMERIC(28, 10),
    execution_strategy TEXT NOT NULL DEFAULT 'PARALLEL_IMMEDIATE',
    strategy_group_id TEXT,
    status TEXT NOT NULL DEFAULT 'CREATED' CHECK (status IN ('CREATED', 'DISPATCHED', 'COMPLETED', 'PARTIAL', 'FAILED', 'CANCELLED')),
    total_targets INTEGER NOT NULL DEFAULT 0,
    submitted_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    click_to_command_ms INTEGER,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (organization_id, idempotency_key)
);

CREATE TABLE master_trade_targets (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    master_trade_id UUID NOT NULL REFERENCES master_trade_commands(id) ON DELETE CASCADE,
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    eligible BOOLEAN NOT NULL,
    ineligible_reason TEXT,
    computed_quantity NUMERIC(28, 10) NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (master_trade_id, client_account_id)
);

CREATE TABLE execution_jobs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    master_trade_id UUID NOT NULL REFERENCES master_trade_commands(id) ON DELETE CASCADE,
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    exchange_id UUID NOT NULL REFERENCES exchanges(id),
    idempotency_key TEXT NOT NULL UNIQUE,
    client_order_id TEXT NOT NULL UNIQUE,
    trading_mode TEXT NOT NULL CHECK (trading_mode IN ('DEMO', 'PAPER', 'LIVE')),
    market_type TEXT NOT NULL CHECK (market_type IN ('SPOT', 'FUTURES')),
    symbol TEXT NOT NULL,
    side TEXT NOT NULL CHECK (side IN ('BUY', 'SELL')),
    order_type TEXT NOT NULL CHECK (order_type IN ('MARKET', 'LIMIT')),
    reduce_only BOOLEAN NOT NULL DEFAULT FALSE,
    requested_quantity NUMERIC(28, 10) NOT NULL CHECK (requested_quantity > 0),
    limit_price NUMERIC(28, 10),
    submitted_quantity NUMERIC(28, 10) NOT NULL DEFAULT 0,
    filled_quantity NUMERIC(28, 10) NOT NULL DEFAULT 0,
    average_fill_price NUMERIC(28, 10) NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'CREATED' CHECK (status IN (
        'CREATED', 'QUEUED', 'PREFLIGHT_PASSED', 'SUBMITTING', 'ACCEPTED',
        'PARTIALLY_FILLED', 'FILLED', 'CANCEL_PENDING', 'CANCELLED',
        'REJECTED', 'UNKNOWN', 'RECONCILIATION_REQUIRED', 'FAILED'
    )),
    attempt_count INTEGER NOT NULL DEFAULT 0,
    max_attempts INTEGER NOT NULL DEFAULT 3,
    next_retry_at TIMESTAMPTZ,
    locked_by TEXT,
    locked_at TIMESTAMPTZ,
    error_code TEXT,
    error_message TEXT,
    queued_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    submitted_at TIMESTAMPTZ,
    acknowledged_at TIMESTAMPTZ,
    filled_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE execution_attempts (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    execution_job_id UUID NOT NULL REFERENCES execution_jobs(id) ON DELETE CASCADE,
    attempt_number INTEGER NOT NULL,
    worker_id TEXT NOT NULL,
    request_payload_sanitized JSONB NOT NULL DEFAULT '{}'::jsonb,
    response_status_code INTEGER,
    response_payload_sanitized JSONB NOT NULL DEFAULT '{}'::jsonb,
    api_submission_ms INTEGER,
    outcome TEXT NOT NULL,
    error_code TEXT,
    error_message TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE exchange_orders (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    execution_job_id UUID NOT NULL REFERENCES execution_jobs(id) ON DELETE CASCADE,
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    exchange_id UUID NOT NULL REFERENCES exchanges(id),
    exchange_order_id TEXT NOT NULL,
    client_order_id TEXT NOT NULL,
    symbol TEXT NOT NULL,
    market_type TEXT NOT NULL CHECK (market_type IN ('SPOT', 'FUTURES')),
    side TEXT NOT NULL CHECK (side IN ('BUY', 'SELL')),
    order_type TEXT NOT NULL CHECK (order_type IN ('MARKET', 'LIMIT')),
    status TEXT NOT NULL,
    requested_qty NUMERIC(28, 10) NOT NULL,
    filled_qty NUMERIC(28, 10) NOT NULL DEFAULT 0,
    avg_fill_price NUMERIC(28, 10) NOT NULL DEFAULT 0,
    trading_mode TEXT NOT NULL CHECK (trading_mode IN ('DEMO', 'PAPER', 'LIVE')),
    exchange_created_at TIMESTAMPTZ,
    exchange_updated_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (exchange_id, exchange_order_id, trading_mode)
);

-- Immutable fill records
CREATE TABLE trade_fills (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    execution_job_id UUID NOT NULL REFERENCES execution_jobs(id) ON DELETE CASCADE,
    exchange_order_id UUID NOT NULL REFERENCES exchange_orders(id) ON DELETE CASCADE,
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    exchange_id UUID NOT NULL REFERENCES exchanges(id),
    exchange_trade_id TEXT NOT NULL,
    symbol TEXT NOT NULL,
    side TEXT NOT NULL CHECK (side IN ('BUY', 'SELL')),
    fill_quantity NUMERIC(28, 10) NOT NULL CHECK (fill_quantity > 0),
    fill_price NUMERIC(28, 10) NOT NULL CHECK (fill_price >= 0),
    fee_amount NUMERIC(28, 10) NOT NULL DEFAULT 0,
    fee_currency TEXT NOT NULL DEFAULT 'USDT',
    trading_mode TEXT NOT NULL CHECK (trading_mode IN ('DEMO', 'PAPER', 'LIVE')),
    executed_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (exchange_id, exchange_trade_id, trading_mode)
);

CREATE TABLE managed_positions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    exchange_id UUID NOT NULL REFERENCES exchanges(id),
    strategy_group_id TEXT NOT NULL DEFAULT 'default',
    symbol TEXT NOT NULL,
    market_type TEXT NOT NULL CHECK (market_type IN ('SPOT', 'FUTURES')),
    side TEXT NOT NULL CHECK (side IN ('LONG', 'SHORT')),
    quantity NUMERIC(28, 10) NOT NULL DEFAULT 0 CHECK (quantity >= 0),
    average_entry_price NUMERIC(28, 10) NOT NULL DEFAULT 0,
    mark_price NUMERIC(28, 10) NOT NULL DEFAULT 0,
    unrealized_pnl NUMERIC(28, 10) NOT NULL DEFAULT 0,
    realized_pnl NUMERIC(28, 10) NOT NULL DEFAULT 0,
    total_fees NUMERIC(28, 10) NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'OPEN' CHECK (status IN ('OPEN', 'CLOSING', 'CLOSED')),
    trading_mode TEXT NOT NULL CHECK (trading_mode IN ('DEMO', 'PAPER', 'LIVE')),
    opened_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    closed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE position_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    managed_position_id UUID NOT NULL REFERENCES managed_positions(id) ON DELETE CASCADE,
    event_type TEXT NOT NULL,
    quantity_delta NUMERIC(28, 10) NOT NULL,
    price NUMERIC(28, 10) NOT NULL,
    execution_job_id UUID REFERENCES execution_jobs(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE execution_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    execution_job_id UUID NOT NULL REFERENCES execution_jobs(id) ON DELETE CASCADE,
    from_status TEXT,
    to_status TEXT NOT NULL,
    reason TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE reconciliation_records (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    execution_job_id UUID REFERENCES execution_jobs(id),
    reconciliation_type TEXT NOT NULL CHECK (reconciliation_type IN ('ORDER_STATUS', 'POSITION_QTY', 'BALANCE')),
    expected_value NUMERIC(28, 10),
    actual_value NUMERIC(28, 10),
    status TEXT NOT NULL CHECK (status IN ('MATCHED', 'MISMATCH_RESOLVED', 'MISMATCH_OPEN')),
    details JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- ----------------------------------------------------------------------------
-- 6. Risk Management & Emergency Stops
-- ----------------------------------------------------------------------------

CREATE TABLE risk_rules (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    rule_name TEXT NOT NULL,
    scope TEXT NOT NULL CHECK (scope IN ('GLOBAL', 'EXCHANGE', 'ACCOUNT')),
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    config JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE risk_validation_results (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    master_trade_id UUID NOT NULL REFERENCES master_trade_commands(id) ON DELETE CASCADE,
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    passed BOOLEAN NOT NULL,
    failed_checks JSONB NOT NULL DEFAULT '[]'::jsonb,
    checked_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE risk_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    client_account_id UUID REFERENCES client_accounts(id) ON DELETE SET NULL,
    event_type TEXT NOT NULL,
    severity TEXT NOT NULL CHECK (severity IN ('INFO', 'WARNING', 'CRITICAL')),
    description TEXT NOT NULL,
    metadata JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE emergency_stop_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    scope TEXT NOT NULL CHECK (scope IN ('GLOBAL', 'EXCHANGE', 'ACCOUNT')),
    target_id UUID,
    action TEXT NOT NULL CHECK (action IN ('ACTIVATED', 'DEACTIVATED')),
    reason TEXT NOT NULL,
    triggered_by UUID NOT NULL REFERENCES profiles(id),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- ----------------------------------------------------------------------------
-- 7. Financial Data & Immutable P&L Ledger
-- ----------------------------------------------------------------------------

CREATE TABLE balance_snapshots (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    asset TEXT NOT NULL,
    available NUMERIC(28, 10) NOT NULL,
    locked NUMERIC(28, 10) NOT NULL DEFAULT 0,
    trading_mode TEXT NOT NULL CHECK (trading_mode IN ('DEMO', 'PAPER', 'LIVE')),
    captured_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE deposits (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    asset TEXT NOT NULL,
    amount NUMERIC(28, 10) NOT NULL CHECK (amount > 0),
    tx_ref TEXT,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE withdrawals (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    asset TEXT NOT NULL,
    amount NUMERIC(28, 10) NOT NULL CHECK (amount > 0),
    tx_ref TEXT,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE trading_fees (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    trade_fill_id UUID NOT NULL REFERENCES trade_fills(id) ON DELETE CASCADE,
    fee_asset TEXT NOT NULL,
    fee_amount NUMERIC(28, 10) NOT NULL,
    fee_usdt_equivalent NUMERIC(28, 10) NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE funding_payments (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    exchange_id UUID NOT NULL REFERENCES exchanges(id),
    symbol TEXT NOT NULL,
    amount_usdt NUMERIC(28, 10) NOT NULL,
    funding_rate NUMERIC(18, 10) NOT NULL DEFAULT 0,
    paid_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Immutable ledger: append-only, never updated or deleted
CREATE TABLE pnl_ledger (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    exchange_id UUID NOT NULL REFERENCES exchanges(id),
    symbol TEXT NOT NULL,
    entry_type TEXT NOT NULL CHECK (entry_type IN ('REALIZED_PNL', 'TRADING_FEE', 'FUNDING_FEE', 'ADJUSTMENT')),
    amount_usdt NUMERIC(28, 10) NOT NULL,
    reference_fill_id UUID REFERENCES trade_fills(id),
    cost_basis_method TEXT NOT NULL DEFAULT 'WEIGHTED_AVERAGE',
    trading_mode TEXT NOT NULL CHECK (trading_mode IN ('DEMO', 'PAPER', 'LIVE')),
    occurred_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE daily_pnl_snapshots (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    snapshot_date DATE NOT NULL,
    timezone TEXT NOT NULL DEFAULT 'Asia/Kolkata',
    realized_pnl_usdt NUMERIC(28, 10) NOT NULL DEFAULT 0,
    unrealized_pnl_usdt NUMERIC(28, 10) NOT NULL DEFAULT 0,
    total_fees_usdt NUMERIC(28, 10) NOT NULL DEFAULT 0,
    funding_fees_usdt NUMERIC(28, 10) NOT NULL DEFAULT 0,
    net_pnl_usdt NUMERIC(28, 10) NOT NULL DEFAULT 0,
    total_trades INTEGER NOT NULL DEFAULT 0,
    winning_trades INTEGER NOT NULL DEFAULT 0,
    trading_mode TEXT NOT NULL CHECK (trading_mode IN ('DEMO', 'PAPER', 'LIVE')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (client_account_id, snapshot_date, trading_mode)
);

-- ----------------------------------------------------------------------------
-- 8. Latency Analytics, Reports, Notifications & Audit
-- ----------------------------------------------------------------------------

CREATE TABLE latency_metrics (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    master_trade_id UUID NOT NULL REFERENCES master_trade_commands(id) ON DELETE CASCADE,
    execution_job_id UUID NOT NULL REFERENCES execution_jobs(id) ON DELETE CASCADE,
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    exchange_id UUID NOT NULL REFERENCES exchanges(id),
    symbol TEXT NOT NULL,
    click_to_command_ms INTEGER,
    trade_creation_ms INTEGER,
    distribution_ms INTEGER,
    worker_processing_ms INTEGER,
    api_submission_ms INTEGER,
    exchange_ack_ms INTEGER,
    actual_fill_ms INTEGER,
    exit_ms INTEGER,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE reports (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    report_type TEXT NOT NULL,
    report_date DATE NOT NULL,
    timezone TEXT NOT NULL DEFAULT 'Asia/Kolkata',
    format TEXT NOT NULL CHECK (format IN ('CSV', 'PDF', 'JSON')),
    filters JSONB NOT NULL DEFAULT '{}'::jsonb,
    generated_by UUID REFERENCES profiles(id),
    file_name TEXT NOT NULL,
    row_count INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE report_jobs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    report_type TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'QUEUED' CHECK (status IN ('QUEUED', 'PROCESSING', 'COMPLETED', 'FAILED')),
    requested_by UUID REFERENCES profiles(id),
    error_message TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at TIMESTAMPTZ
);

CREATE TABLE notification_preferences (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id UUID NOT NULL REFERENCES profiles(id) ON DELETE CASCADE,
    event_type TEXT NOT NULL,
    in_app_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    email_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    whatsapp_enabled BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, event_type)
);

CREATE TABLE notification_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id UUID REFERENCES profiles(id) ON DELETE SET NULL,
    channel TEXT NOT NULL CHECK (channel IN ('IN_APP', 'EMAIL', 'WHATSAPP')),
    event_type TEXT NOT NULL,
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    delivery_status TEXT NOT NULL DEFAULT 'QUEUED' CHECK (delivery_status IN ('QUEUED', 'SENT', 'DELIVERED', 'FAILED', 'RETRY_PENDING')),
    provider_message_id TEXT,
    attempt_count INTEGER NOT NULL DEFAULT 0,
    error_message TEXT,
    read_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE audit_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    actor_user_id UUID REFERENCES profiles(id) ON DELETE SET NULL,
    actor_role TEXT,
    action TEXT NOT NULL,
    resource_type TEXT NOT NULL,
    resource_id TEXT,
    ip_address INET,
    request_id TEXT,
    details JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE application_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID REFERENCES organizations(id) ON DELETE CASCADE,
    event_name TEXT NOT NULL,
    level TEXT NOT NULL CHECK (level IN ('DEBUG', 'INFO', 'WARN', 'ERROR')),
    payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE system_health_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    component TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('HEALTHY', 'DEGRADED', 'DOWN')),
    latency_ms INTEGER,
    details JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE integration_errors (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID REFERENCES organizations(id) ON DELETE CASCADE,
    exchange_id UUID REFERENCES exchanges(id),
    error_uid TEXT NOT NULL UNIQUE,
    operation TEXT NOT NULL,
    error_code TEXT,
    sanitized_message TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE outbox_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    aggregate_type TEXT NOT NULL,
    aggregate_id UUID NOT NULL,
    event_type TEXT NOT NULL,
    payload JSONB NOT NULL,
    published_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
