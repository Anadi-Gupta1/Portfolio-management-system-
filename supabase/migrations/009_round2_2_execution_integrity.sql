-- ============================================================================
-- 009_round2_2_execution_integrity.sql
-- Round 2.2: Worker leases, execution_attempts audit trail, recoverable
-- master event retry tracking, and persistent emergency stop support.
-- ============================================================================

-- 1. Expand execution_jobs status allowlist to include CLAIMED and SUBMITTED
ALTER TABLE execution_jobs
    DROP CONSTRAINT IF EXISTS execution_jobs_status_check;
ALTER TABLE execution_jobs
    ADD CONSTRAINT execution_jobs_status_check CHECK (status IN (
        'CREATED', 'QUEUED', 'CLAIMED', 'PREFLIGHT_PASSED', 'SUBMITTING', 'SUBMITTED', 'ACCEPTED',
        'PARTIALLY_FILLED', 'FILLED', 'CANCEL_PENDING', 'CANCELLED',
        'REJECTED', 'UNKNOWN', 'RECONCILIATION_REQUIRED', 'FAILED'
    ));

-- 2. Add lease ownership & expiry columns to execution_jobs
ALTER TABLE execution_jobs
    ADD COLUMN IF NOT EXISTS lease_expires_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS claimed_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS master_event_id TEXT;

CREATE INDEX IF NOT EXISTS idx_execution_jobs_expired_lease
    ON execution_jobs (status, lease_expires_at)
    WHERE status IN ('CLAIMED', 'SUBMITTING');

-- 3. Extend durable execution_attempts table (created in 001_initial_schema.sql)
ALTER TABLE execution_attempts
    ADD COLUMN IF NOT EXISTS organization_id UUID REFERENCES organizations(id) ON DELETE CASCADE,
    ADD COLUMN IF NOT EXISTS client_account_id UUID REFERENCES client_accounts(id) ON DELETE CASCADE,
    ADD COLUMN IF NOT EXISTS master_event_id TEXT,
    ADD COLUMN IF NOT EXISTS client_order_id TEXT,
    ADD COLUMN IF NOT EXISTS request_payload JSONB NOT NULL DEFAULT '{}'::jsonb,
    ADD COLUMN IF NOT EXISTS submitted_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    ADD COLUMN IF NOT EXISTS exchange_order_id TEXT,
    ADD COLUMN IF NOT EXISTS exchange_response JSONB,
    ADD COLUMN IF NOT EXISTS reconciliation_status TEXT NOT NULL DEFAULT 'PENDING';

ALTER TABLE execution_attempts
    ALTER COLUMN worker_id SET DEFAULT 'worker',
    ALTER COLUMN outcome SET DEFAULT 'PENDING';

CREATE UNIQUE INDEX IF NOT EXISTS idx_execution_attempts_job_attempt
    ON execution_attempts (execution_job_id, attempt_number);

CREATE INDEX IF NOT EXISTS idx_execution_attempts_job_id
    ON execution_attempts (execution_job_id, attempt_number DESC);

ALTER TABLE execution_attempts ENABLE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS execution_attempts_operator_only ON execution_attempts;
CREATE POLICY execution_attempts_operator_only ON execution_attempts
    FOR ALL USING (app_is_org_operator(organization_id))
    WITH CHECK (app_is_org_operator(organization_id));

-- 4. Master event retry & backoff columns + recovery index (includes FAILED & cancellations)
ALTER TABLE master_detected_events
    ADD COLUMN IF NOT EXISTS retry_count INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS max_retries INTEGER NOT NULL DEFAULT 5,
    ADD COLUMN IF NOT EXISTS last_error TEXT,
    ADD COLUMN IF NOT EXISTS next_retry_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS permanent_failure BOOLEAN NOT NULL DEFAULT FALSE;

DROP INDEX IF EXISTS idx_master_detected_events_pending_dispatch;
CREATE INDEX IF NOT EXISTS idx_master_detected_events_pending_dispatch
    ON master_detected_events (dispatch_status, permanent_failure, next_retry_at, detected_at)
    WHERE dispatch_status IN ('PERSISTED', 'RETRY_PENDING', 'FAILED') AND permanent_failure = FALSE;
