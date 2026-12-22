-- ============================================================================
-- 003_indexes_and_functions.sql
-- Performance Indexes, Updated-At Triggers, and Immutable Financial Ledger Guards
-- ============================================================================

CREATE OR REPLACE FUNCTION update_updated_at_column()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

-- Attach updated_at triggers
CREATE TRIGGER trg_organizations_updated_at BEFORE UPDATE ON organizations FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TRIGGER trg_profiles_updated_at BEFORE UPDATE ON profiles FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TRIGGER trg_clients_updated_at BEFORE UPDATE ON clients FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TRIGGER trg_client_accounts_updated_at BEFORE UPDATE ON client_accounts FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TRIGGER trg_account_conn_updated_at BEFORE UPDATE ON account_exchange_connections FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TRIGGER trg_account_perms_updated_at BEFORE UPDATE ON account_permissions FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TRIGGER trg_account_trading_updated_at BEFORE UPDATE ON account_trading_settings FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TRIGGER trg_account_risk_updated_at BEFORE UPDATE ON account_risk_settings FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TRIGGER trg_master_cmds_updated_at BEFORE UPDATE ON master_trade_commands FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TRIGGER trg_exec_jobs_updated_at BEFORE UPDATE ON execution_jobs FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TRIGGER trg_exchange_orders_updated_at BEFORE UPDATE ON exchange_orders FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TRIGGER trg_managed_positions_updated_at BEFORE UPDATE ON managed_positions FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- Prevent silent mutation or deletion of immutable financial records
CREATE OR REPLACE FUNCTION prevent_financial_record_mutation()
RETURNS TRIGGER AS $$
BEGIN
    RAISE EXCEPTION 'Financial ledger records (%) are immutable and cannot be modified or deleted', TG_TABLE_NAME;
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER trg_trade_fills_immutable
    BEFORE UPDATE OR DELETE ON trade_fills
    FOR EACH ROW EXECUTE FUNCTION prevent_financial_record_mutation();

CREATE TRIGGER trg_pnl_ledger_immutable
    BEFORE UPDATE OR DELETE ON pnl_ledger
    FOR EACH ROW EXECUTE FUNCTION prevent_financial_record_mutation();

-- High-value operational indexes
CREATE INDEX idx_clients_org_status ON clients (organization_id, status);
CREATE INDEX idx_client_accounts_org_client ON client_accounts (organization_id, client_id);
CREATE INDEX idx_client_accounts_exchange ON client_accounts (exchange_id, account_status);

-- Durable queue polling index (used by FOR UPDATE SKIP LOCKED workers)
CREATE INDEX idx_execution_jobs_queue_poll
    ON execution_jobs (status, next_retry_at, queued_at)
    WHERE status IN ('QUEUED', 'PREFLIGHT_PASSED', 'RECONCILIATION_REQUIRED');

CREATE INDEX idx_execution_jobs_master_trade ON execution_jobs (master_trade_id, status);
CREATE INDEX idx_execution_jobs_account_created ON execution_jobs (client_account_id, created_at DESC);

CREATE INDEX idx_exchange_orders_account_status ON exchange_orders (client_account_id, status, created_at DESC);
CREATE INDEX idx_trade_fills_account_executed ON trade_fills (client_account_id, executed_at DESC);
CREATE INDEX idx_managed_positions_open ON managed_positions (organization_id, status, symbol) WHERE status = 'OPEN';
CREATE INDEX idx_managed_positions_account_group ON managed_positions (client_account_id, strategy_group_id, status);

CREATE INDEX idx_pnl_ledger_account_occurred ON pnl_ledger (client_account_id, occurred_at DESC);
CREATE INDEX idx_latency_metrics_org_recorded ON latency_metrics (organization_id, recorded_at DESC);
CREATE INDEX idx_audit_logs_org_created ON audit_logs (organization_id, created_at DESC);
CREATE INDEX idx_outbox_unpublished ON outbox_events (created_at) WHERE published_at IS NULL;
CREATE INDEX idx_notif_logs_user_unread ON notification_logs (user_id, created_at DESC) WHERE read_at IS NULL;
