-- ============================================================================
-- 005_master_connections_and_listener.sql
-- Dedicated Master Exchange Connection, Durable Listener Cursor, and
-- Deduplicated Master Trade Event Ledger (separate from client_accounts).
-- ============================================================================

CREATE TABLE master_exchange_connections (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    master_user_id UUID NOT NULL REFERENCES profiles(id),
    exchange_id UUID NOT NULL REFERENCES exchanges(id),
    api_key_masked TEXT NOT NULL,
    ciphertext_blob BYTEA NOT NULL,
    encrypted_dek BYTEA NOT NULL,
    nonce BYTEA NOT NULL,
    key_version INTEGER NOT NULL DEFAULT 1,
    connection_status TEXT NOT NULL DEFAULT 'PENDING' CHECK (connection_status IN ('PENDING', 'CONNECTED', 'ERROR', 'REVOKED')),
    api_permission_status TEXT NOT NULL DEFAULT 'UNVERIFIED' CHECK (api_permission_status IN ('READ_ONLY', 'READ_TRADE', 'WITHDRAWAL_ENABLED_REJECTED', 'INVALID', 'UNVERIFIED')),
    withdrawal_disabled_verified BOOLEAN NOT NULL DEFAULT FALSE,
    replication_policy TEXT NOT NULL DEFAULT 'ON_FILL' CHECK (replication_policy IN ('ON_FILL', 'ON_ACCEPT')),
    auto_copy_enabled BOOLEAN NOT NULL DEFAULT TRUE,
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    last_sync_at TIMESTAMPTZ,
    last_event_at TIMESTAMPTZ,
    last_error_message TEXT,
    revoked_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX idx_master_conn_active_org
    ON master_exchange_connections (organization_id, exchange_id)
    WHERE is_active = TRUE;

CREATE TABLE master_listener_cursors (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    master_connection_id UUID NOT NULL REFERENCES master_exchange_connections(id) ON DELETE CASCADE,
    ws_status TEXT NOT NULL DEFAULT 'DISCONNECTED' CHECK (ws_status IN ('CONNECTED', 'CONNECTING', 'RECONNECTING', 'REST_FALLBACK', 'DISCONNECTED')),
    last_event_cursor TEXT,
    last_order_updated_at TIMESTAMPTZ,
    reconnect_count INTEGER NOT NULL DEFAULT 0,
    last_heartbeat_at TIMESTAMPTZ,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (master_connection_id)
);

CREATE TABLE master_detected_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    master_connection_id UUID NOT NULL REFERENCES master_exchange_connections(id) ON DELETE CASCADE,
    exchange_code TEXT NOT NULL,
    exchange_order_id TEXT NOT NULL,
    exchange_trade_id TEXT,
    event_dedup_key TEXT NOT NULL,
    symbol TEXT NOT NULL,
    market_type TEXT NOT NULL CHECK (market_type IN ('SPOT', 'FUTURES')),
    side TEXT NOT NULL CHECK (side IN ('BUY', 'SELL')),
    order_type TEXT NOT NULL CHECK (order_type IN ('MARKET', 'LIMIT')),
    reduce_only BOOLEAN NOT NULL DEFAULT FALSE,
    order_status TEXT NOT NULL,
    total_qty NUMERIC(28, 10) NOT NULL DEFAULT 0,
    filled_qty NUMERIC(28, 10) NOT NULL DEFAULT 0,
    copied_delta_qty NUMERIC(28, 10) NOT NULL DEFAULT 0,
    avg_fill_price NUMERIC(28, 10) NOT NULL DEFAULT 0,
    source_channel TEXT NOT NULL CHECK (source_channel IN ('SOCKET_IO', 'WEBSOCKET', 'REST_RECONCILIATION')),
    replicated_master_trade_id UUID REFERENCES master_trade_commands(id),
    detected_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (organization_id, exchange_code, event_dedup_key)
);

ALTER TABLE master_exchange_connections ENABLE ROW LEVEL SECURITY;
ALTER TABLE master_listener_cursors ENABLE ROW LEVEL SECURITY;
ALTER TABLE master_detected_events ENABLE ROW LEVEL SECURITY;

CREATE POLICY master_conn_operator_only ON master_exchange_connections
    FOR ALL USING (app_is_org_operator(organization_id))
    WITH CHECK (app_is_org_operator(organization_id));

CREATE POLICY master_cursor_operator_only ON master_listener_cursors
    FOR ALL USING (app_is_org_operator(organization_id))
    WITH CHECK (app_is_org_operator(organization_id));

CREATE POLICY master_events_operator_only ON master_detected_events
    FOR ALL USING (app_is_org_operator(organization_id))
    WITH CHECK (app_is_org_operator(organization_id));

CREATE TRIGGER trg_master_conn_updated_at BEFORE UPDATE ON master_exchange_connections FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TRIGGER trg_master_cursor_updated_at BEFORE UPDATE ON master_listener_cursors FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
