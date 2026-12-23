-- ============================================================================
-- 011_live_trading_fixes.sql
-- Least-privilege SECURITY DEFINER job-claiming functions for RLS-enabled DBs
-- and helper indexes for open managed_positions restoration.
-- ============================================================================

CREATE OR REPLACE FUNCTION app_claim_queued_execution_jobs(p_worker_id TEXT, p_limit INT DEFAULT 64)
RETURNS TABLE (
    id UUID,
    organization_id UUID,
    master_trade_id UUID,
    master_event_id TEXT,
    client_account_id UUID,
    exchange_code TEXT,
    client_order_id TEXT,
    exchange_order_id TEXT,
    symbol TEXT,
    market_type TEXT,
    side TEXT,
    order_type TEXT,
    reduce_only BOOLEAN,
    requested_quantity TEXT,
    limit_price TEXT,
    status TEXT,
    attempt_count INT,
    lease_expires_at TIMESTAMPTZ
) AS $$
BEGIN
    RETURN QUERY
    WITH next_jobs AS (
        SELECT ej.id
        FROM execution_jobs ej
        WHERE (ej.status = 'QUEUED'
               OR (ej.status = 'FAILED'
                   AND ej.attempt_count < ej.max_attempts
                   AND (ej.next_retry_at IS NULL OR ej.next_retry_at <= NOW())))
          AND (ej.lease_expires_at IS NULL OR ej.lease_expires_at < NOW())
        ORDER BY ej.queued_at ASC
        FOR UPDATE SKIP LOCKED
        LIMIT p_limit
    ),
    updated AS (
        UPDATE execution_jobs ej
        SET status = 'CLAIMED',
            locked_by = p_worker_id,
            locked_at = NOW(),
            claimed_at = NOW(),
            lease_expires_at = NOW() + INTERVAL '30 seconds',
            attempt_count = ej.attempt_count + 1,
            submitted_at = COALESCE(ej.submitted_at, NOW())
        FROM next_jobs nj
        WHERE ej.id = nj.id
        RETURNING ej.*
    )
    SELECT u.id, u.organization_id, u.master_trade_id, COALESCE(u.master_event_id, ''),
           u.client_account_id, e.code, u.client_order_id, COALESCE(u.exchange_order_id, ''),
           u.symbol, u.market_type, u.side, u.order_type, u.reduce_only,
           u.requested_quantity::text, u.limit_price::text, u.status, u.attempt_count, u.lease_expires_at
    FROM updated u
    JOIN exchanges e ON e.id = u.exchange_id;
END;
$$ LANGUAGE plpgsql SECURITY DEFINER;

CREATE OR REPLACE FUNCTION app_claim_reconcilable_execution_jobs(p_worker_id TEXT, p_limit INT DEFAULT 16)
RETURNS TABLE (
    id UUID,
    organization_id UUID,
    master_trade_id UUID,
    master_event_id TEXT,
    client_account_id UUID,
    exchange_code TEXT,
    client_order_id TEXT,
    exchange_order_id TEXT,
    symbol TEXT,
    market_type TEXT,
    side TEXT,
    order_type TEXT,
    reduce_only BOOLEAN,
    requested_quantity TEXT,
    limit_price TEXT,
    status TEXT,
    attempt_count INT,
    lease_expires_at TIMESTAMPTZ
) AS $$
BEGIN
    RETURN QUERY
    WITH next_rec AS (
        SELECT ej.id
        FROM execution_jobs ej
        WHERE (ej.status IN ('CLAIMED', 'SUBMITTING') AND ej.lease_expires_at IS NOT NULL AND ej.lease_expires_at < NOW())
           OR (ej.status = 'RECONCILIATION_REQUIRED'
               AND (ej.next_retry_at IS NULL OR ej.next_retry_at <= NOW())
               AND (ej.lease_expires_at IS NULL OR ej.lease_expires_at < NOW()))
        ORDER BY ej.updated_at ASC
        FOR UPDATE SKIP LOCKED
        LIMIT p_limit
    ),
    updated AS (
        UPDATE execution_jobs ej
        SET status = 'RECONCILIATION_REQUIRED',
            locked_by = p_worker_id,
            locked_at = NOW(),
            lease_expires_at = NOW() + INTERVAL '30 seconds',
            reconciliation_status = 'IN_PROGRESS'
        FROM next_rec nr
        WHERE ej.id = nr.id
        RETURNING ej.*
    )
    SELECT u.id, u.organization_id, u.master_trade_id, COALESCE(u.master_event_id, ''),
           u.client_account_id, e.code, u.client_order_id, COALESCE(u.exchange_order_id, ''),
           u.symbol, u.market_type, u.side, u.order_type, u.reduce_only,
           u.requested_quantity::text, u.limit_price::text, u.status, u.attempt_count, u.lease_expires_at
    FROM updated u
    JOIN exchanges e ON e.id = u.exchange_id;
END;
$$ LANGUAGE plpgsql SECURITY DEFINER;
