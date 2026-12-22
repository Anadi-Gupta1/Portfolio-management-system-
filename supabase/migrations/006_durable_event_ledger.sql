-- ============================================================================
-- 006_durable_event_ledger.sql
-- Durable per-order copy tracking, full event audit fields, and safe idempotency
-- across restarts, duplicate Socket.IO frames, and REST reconciliation sweeps.
-- ============================================================================

ALTER TABLE master_detected_events
    ADD COLUMN IF NOT EXISTS event_type TEXT NOT NULL DEFAULT 'unknown',
    ADD COLUMN IF NOT EXISTS limit_price NUMERIC(28, 10),
    ADD COLUMN IF NOT EXISTS previous_copied_qty NUMERIC(28, 10) NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS copy_policy TEXT NOT NULL DEFAULT 'ON_FILL',
    ADD COLUMN IF NOT EXISTS dispatch_status TEXT NOT NULL DEFAULT 'PENDING',
    ADD COLUMN IF NOT EXISTS client_execution_refs JSONB NOT NULL DEFAULT '[]'::jsonb;

-- Authoritative durable state per master exchange order so partial fills,
-- ON_ACCEPT vs ON_FILL policies, cancellations, and restarts never double-copy.
CREATE TABLE IF NOT EXISTS master_order_copy_state (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    organization_id UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    master_connection_id UUID NOT NULL REFERENCES master_exchange_connections(id) ON DELETE CASCADE,
    exchange_code TEXT NOT NULL,
    exchange_order_id TEXT NOT NULL,
    symbol TEXT NOT NULL,
    market_type TEXT NOT NULL CHECK (market_type IN ('SPOT', 'FUTURES')),
    side TEXT NOT NULL CHECK (side IN ('BUY', 'SELL')),
    order_type TEXT NOT NULL CHECK (order_type IN ('MARKET', 'LIMIT')),
    limit_price NUMERIC(28, 10),
    reduce_only BOOLEAN NOT NULL DEFAULT FALSE,
    last_status TEXT NOT NULL,
    total_qty NUMERIC(28, 10) NOT NULL DEFAULT 0,
    cumulative_filled_qty NUMERIC(28, 10) NOT NULL DEFAULT 0,
    copied_qty NUMERIC(28, 10) NOT NULL DEFAULT 0,
    accepted_dispatched BOOLEAN NOT NULL DEFAULT FALSE,
    copy_policy TEXT NOT NULL DEFAULT 'ON_FILL',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (organization_id, exchange_code, exchange_order_id)
);

ALTER TABLE master_order_copy_state ENABLE ROW LEVEL SECURITY;

CREATE POLICY master_order_copy_state_operator_only ON master_order_copy_state
    FOR ALL USING (app_is_org_operator(organization_id))
    WITH CHECK (app_is_org_operator(organization_id));

CREATE TRIGGER trg_master_order_copy_state_updated_at
    BEFORE UPDATE ON master_order_copy_state
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
