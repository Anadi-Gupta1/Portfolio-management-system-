-- ============================================================================
-- 007_startup_bootstrap_and_rls_fixes.sql
-- Startup restoration helper & RLS policies for master_order_copy_state,
-- latency_metrics, and execution_jobs.
-- ============================================================================

-- Returns active master connections at process startup so the Go backend can
-- restore each org's listener inside a proper tenant-scoped WithTenantTx using
-- the real master_user_id (never bypassing runtime RLS).
CREATE OR REPLACE FUNCTION app_list_active_master_connections()
RETURNS TABLE (
    connection_id UUID,
    organization_id UUID,
    master_user_id UUID,
    exchange_code TEXT,
    api_key_masked TEXT,
    api_permission_status TEXT,
    withdrawal_disabled_verified BOOLEAN,
    replication_policy TEXT,
    auto_copy_enabled BOOLEAN,
    last_sync_at TIMESTAMPTZ,
    last_event_at TIMESTAMPTZ
) AS $$
BEGIN
    RETURN QUERY
    SELECT
        mec.id,
        mec.organization_id,
        mec.master_user_id,
        e.code,
        mec.api_key_masked,
        mec.api_permission_status,
        mec.withdrawal_disabled_verified,
        mec.replication_policy,
        mec.auto_copy_enabled,
        mec.last_sync_at,
        mec.last_event_at
    FROM master_exchange_connections mec
    JOIN exchanges e ON e.id = mec.exchange_id
    WHERE mec.is_active = TRUE
      AND mec.connection_status = 'CONNECTED';
END;
$$ LANGUAGE plpgsql STABLE SECURITY DEFINER;

-- Ensure operators can write master_trade_commands, execution_jobs, latency_metrics, and audit_logs
CREATE POLICY master_cmds_operator_all ON master_trade_commands
    FOR ALL USING (app_is_org_operator(organization_id))
    WITH CHECK (app_is_org_operator(organization_id));

CREATE POLICY execution_jobs_operator_write ON execution_jobs
    FOR ALL USING (app_is_org_operator(organization_id))
    WITH CHECK (app_is_org_operator(organization_id));

CREATE POLICY latency_metrics_operator_all ON latency_metrics
    FOR ALL USING (app_is_org_operator(organization_id))
    WITH CHECK (app_is_org_operator(organization_id));

CREATE POLICY audit_logs_operator_insert ON audit_logs
    FOR INSERT WITH CHECK (app_is_org_operator(organization_id));
