-- ============================================================================
-- 008_round2_1_reliability.sql
-- Round 2.1: Source channel alignment, UNKNOWN permission status, durable
-- outbox/dispatch recovery indexes, complete execution lifecycle columns, and
-- master position persistence.
-- ============================================================================

-- 1. Align source_channel allowlist with SOCKET_IO, WEBSOCKET, REST_RECONCILIATION
ALTER TABLE master_detected_events
    DROP CONSTRAINT IF EXISTS master_detected_events_source_channel_check;
ALTER TABLE master_detected_events
    ADD CONSTRAINT master_detected_events_source_channel_check
    CHECK (source_channel IN ('SOCKET_IO', 'WEBSOCKET', 'REST_RECONCILIATION'));

-- 2. Allow UNKNOWN permission status when exchange does not expose trade/withdrawal metadata
ALTER TABLE account_exchange_connections
    DROP CONSTRAINT IF EXISTS account_exchange_connections_api_permission_status_check;
ALTER TABLE account_exchange_connections
    ADD CONSTRAINT account_exchange_connections_api_permission_status_check
    CHECK (api_permission_status IN ('READ_TRADE', 'READ_ONLY', 'WITHDRAWAL_ENABLED_REJECTED', 'INVALID', 'UNVERIFIED', 'UNKNOWN'));

ALTER TABLE master_exchange_connections
    DROP CONSTRAINT IF EXISTS master_exchange_connections_api_permission_status_check;
ALTER TABLE master_exchange_connections
    ADD CONSTRAINT master_exchange_connections_api_permission_status_check
    CHECK (api_permission_status IN ('READ_ONLY', 'READ_TRADE', 'WITHDRAWAL_ENABLED_REJECTED', 'INVALID', 'UNVERIFIED', 'UNKNOWN'));

-- 3. Complete execution_jobs lifecycle & cancellation columns
ALTER TABLE execution_jobs
    ADD COLUMN IF NOT EXISTS exchange_order_id TEXT,
    ADD COLUMN IF NOT EXISTS remaining_quantity NUMERIC(28, 10) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS fee_amount NUMERIC(28, 10) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS cancellation_requested_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS cancellation_ack_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS completed_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS reconciliation_status TEXT NOT NULL DEFAULT 'NONE';

-- 4. Index for durable FOR UPDATE SKIP LOCKED job claiming and crash recovery
CREATE INDEX IF NOT EXISTS idx_execution_jobs_claimable
    ON execution_jobs (status, next_retry_at, locked_at)
    WHERE status IN ('QUEUED', 'FAILED', 'RECONCILIATION_REQUIRED');

CREATE INDEX IF NOT EXISTS idx_master_detected_events_pending_dispatch
    ON master_detected_events (dispatch_status, detected_at)
    WHERE dispatch_status IN ('PERSISTED', 'RETRY_PENDING');

-- 5. Master position telemetry table (newPosition / updatePosition / closePosition)
CREATE TABLE IF NOT EXISTS master_positions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    master_connection_id UUID NOT NULL REFERENCES master_exchange_connections(id) ON DELETE CASCADE,
    position_id TEXT NOT NULL,
    symbol TEXT NOT NULL,
    market_type TEXT NOT NULL CHECK (market_type IN ('SPOT', 'FUTURES')),
    position_side TEXT NOT NULL CHECK (position_side IN ('LONG', 'SHORT')),
    quantity NUMERIC(28, 10) NOT NULL DEFAULT 0,
    entry_price NUMERIC(28, 10) NOT NULL DEFAULT 0,
    mark_price NUMERIC(28, 10) NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'OPEN' CHECK (status IN ('OPEN', 'CLOSED')),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (organization_id, master_connection_id, position_id)
);

ALTER TABLE master_positions ENABLE ROW LEVEL SECURITY;

CREATE POLICY master_positions_operator_only ON master_positions
    FOR ALL USING (app_is_org_operator(organization_id))
    WITH CHECK (app_is_org_operator(organization_id));

CREATE TRIGGER trg_master_positions_updated_at
    BEFORE UPDATE ON master_positions
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
