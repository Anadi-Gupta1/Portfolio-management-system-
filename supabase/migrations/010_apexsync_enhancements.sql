-- ============================================================================
-- 010_apexsync_enhancements.sql
-- Incremental schema extensions for AAL2/client authorization, AAD credential
-- revisions, account sync & permission evidence, T0-T13 latency analytics,
-- notification delivery tracking, risk decision history, and report snapshots.
-- ============================================================================

-- 1. Client-controlled authorization & synchronization state on client_accounts
ALTER TABLE client_accounts
    ADD COLUMN IF NOT EXISTS owner_user_id UUID REFERENCES profiles(id),
    ADD COLUMN IF NOT EXISTS copy_authorized BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS authorization_granted_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS authorization_revoked_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS sync_status TEXT NOT NULL DEFAULT 'DISCONNECTED' CHECK (sync_status IN (
        'CONNECTED', 'DISCONNECTED', 'SYNCING', 'READY', 'STALE',
        'INVALID_CREDENTIALS', 'INSUFFICIENT_BALANCE', 'PERMISSION_REQUIRED',
        'TRADING_DISABLED', 'AUTHORIZATION_REVOKED', 'EXCHANGE_UNAVAILABLE'
    )),
    ADD COLUMN IF NOT EXISTS last_sync_error TEXT,
    ADD COLUMN IF NOT EXISTS locked_balance NUMERIC(28, 10) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS margin_balance NUMERIC(28, 10) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS available_margin NUMERIC(28, 10) NOT NULL DEFAULT 0;

-- 2. Credential lifecycle & AAD context metadata on encrypted_exchange_credentials
ALTER TABLE encrypted_exchange_credentials
    ADD COLUMN IF NOT EXISTS owner_user_id UUID REFERENCES profiles(id),
    ADD COLUMN IF NOT EXISTS credential_revision INTEGER NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS credential_purpose TEXT NOT NULL DEFAULT 'CLIENT_TRADING',
    ADD COLUMN IF NOT EXISTS encryption_format_version INTEGER NOT NULL DEFAULT 2,
    ADD COLUMN IF NOT EXISTS rotated_from_id UUID REFERENCES encrypted_exchange_credentials(id);

-- 3. Explicit permission evidence on account_exchange_connections
ALTER TABLE account_exchange_connections
    ADD COLUMN IF NOT EXISTS permission_evidence_status TEXT NOT NULL DEFAULT 'UNVERIFIED'
        CHECK (permission_evidence_status IN ('VERIFIED', 'UNVERIFIED', 'REJECTED', 'EXPIRED', 'UNSUPPORTED')),
    ADD COLUMN IF NOT EXISTS verification_source TEXT NOT NULL DEFAULT 'NONE',
    ADD COLUMN IF NOT EXISTS verification_credential_revision INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS exchange_classification TEXT,
    ADD COLUMN IF NOT EXISTS spot_verified BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS futures_verified BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS last_verified_at TIMESTAMPTZ;

-- 4. Risk enhancements on account_risk_settings
ALTER TABLE account_risk_settings
    ADD COLUMN IF NOT EXISTS min_available_balance_usdt NUMERIC(28, 10) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS max_sync_age_seconds INTEGER NOT NULL DEFAULT 300,
    ADD COLUMN IF NOT EXISTS max_slippage_pct NUMERIC(10, 4) NOT NULL DEFAULT 2.5;

-- 5. T0-T13 latency timestamps & breakdown on latency_metrics
ALTER TABLE latency_metrics
    ADD COLUMN IF NOT EXISTS t0_exchange_event_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS t1_received_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS t2_normalized_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS t3_persisted_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS t4_instruction_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS t5_queued_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS t6_claimed_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS t7_risk_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS t8_submit_start_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS t9_ack_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS t10_first_fill_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS t11_final_fill_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS t12_reconciled_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS t13_broadcast_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS queue_latency_ms INTEGER,
    ADD COLUMN IF NOT EXISTS risk_latency_ms INTEGER,
    ADD COLUMN IF NOT EXISTS first_fill_latency_ms INTEGER,
    ADD COLUMN IF NOT EXISTS final_fill_latency_ms INTEGER,
    ADD COLUMN IF NOT EXISTS end_to_end_latency_ms INTEGER,
    ADD COLUMN IF NOT EXISTS order_type TEXT,
    ADD COLUMN IF NOT EXISTS is_exit BOOLEAN NOT NULL DEFAULT FALSE;

CREATE INDEX IF NOT EXISTS idx_latency_metrics_org_recorded
    ON latency_metrics (organization_id, recorded_at DESC);

-- 6. Persistent notification deliveries
CREATE TABLE IF NOT EXISTS notification_deliveries (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    user_id UUID REFERENCES profiles(id),
    dedup_key TEXT NOT NULL,
    channel TEXT NOT NULL CHECK (channel IN ('IN_APP', 'EMAIL', 'WHATSAPP')),
    event_type TEXT NOT NULL,
    recipient TEXT NOT NULL DEFAULT '',
    title TEXT NOT NULL,
    body TEXT NOT NULL,
    delivery_status TEXT NOT NULL DEFAULT 'QUEUED' CHECK (delivery_status IN (
        'QUEUED', 'PROVIDER_ACCEPTED', 'DELIVERED', 'FAILED', 'RETRY_PENDING', 'DELIVERY_UNKNOWN'
    )),
    provider_message_id TEXT,
    retry_count INTEGER NOT NULL DEFAULT 0,
    error_message TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (organization_id, dedup_key, channel)
);

ALTER TABLE notification_deliveries ENABLE ROW LEVEL SECURITY;

CREATE POLICY notification_deliveries_org_policy ON notification_deliveries
    FOR ALL USING (app_is_org_operator(organization_id))
    WITH CHECK (app_is_org_operator(organization_id));

-- 7. Risk decision audit history
CREATE TABLE IF NOT EXISTS risk_decision_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    client_account_id UUID NOT NULL REFERENCES client_accounts(id) ON DELETE CASCADE,
    master_trade_id UUID REFERENCES master_trade_commands(id) ON DELETE SET NULL,
    symbol TEXT NOT NULL,
    side TEXT NOT NULL,
    passed BOOLEAN NOT NULL,
    failed_checks JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE risk_decision_logs ENABLE ROW LEVEL SECURITY;

CREATE POLICY risk_decision_logs_operator_only ON risk_decision_logs
    FOR ALL USING (app_is_org_operator(organization_id))
    WITH CHECK (app_is_org_operator(organization_id));

-- 8. Financial report snapshots
CREATE TABLE IF NOT EXISTS financial_report_snapshots (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    report_day DATE NOT NULL,
    timezone TEXT NOT NULL DEFAULT 'Asia/Kolkata',
    total_fills INTEGER NOT NULL DEFAULT 0,
    gross_profit NUMERIC(28, 10) NOT NULL DEFAULT 0,
    gross_loss NUMERIC(28, 10) NOT NULL DEFAULT 0,
    net_realized_pnl NUMERIC(28, 10) NOT NULL DEFAULT 0,
    total_fees NUMERIC(28, 10) NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (organization_id, report_day, timezone)
);

ALTER TABLE financial_report_snapshots ENABLE ROW LEVEL SECURITY;

CREATE POLICY financial_report_snapshots_operator_only ON financial_report_snapshots
    FOR ALL USING (app_is_org_operator(organization_id))
    WITH CHECK (app_is_org_operator(organization_id));
