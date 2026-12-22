-- ============================================================================
-- 002_rls_policies.sql
-- Row Level Security (RLS) & Multi-Tenant Isolation Policies
-- Works with both Supabase Auth JWTs (auth.uid()) and Go backend
-- transaction-scoped session variables (app.current_user_id, app.current_org_id, app.current_role).
-- ============================================================================

CREATE OR REPLACE FUNCTION app_current_user_id() RETURNS UUID AS $$
DECLARE
    val TEXT;
BEGIN
    val := NULLIF(current_setting('app.current_user_id', true), '');
    IF val IS NOT NULL THEN
        RETURN val::UUID;
    END IF;
    RETURN auth.uid();
EXCEPTION WHEN OTHERS THEN
    RETURN NULL;
END;
$$ LANGUAGE plpgsql STABLE SECURITY DEFINER;

CREATE OR REPLACE FUNCTION app_current_org_id() RETURNS UUID AS $$
DECLARE
    val TEXT;
BEGIN
    val := NULLIF(current_setting('app.current_org_id', true), '');
    IF val IS NOT NULL THEN
        RETURN val::UUID;
    END IF;
    RETURN NULL;
EXCEPTION WHEN OTHERS THEN
    RETURN NULL;
END;
$$ LANGUAGE plpgsql STABLE SECURITY DEFINER;

CREATE OR REPLACE FUNCTION app_current_role() RETURNS TEXT AS $$
DECLARE
    val TEXT;
BEGIN
    val := NULLIF(current_setting('app.current_role', true), '');
    IF val IS NOT NULL THEN
        RETURN val;
    END IF;
    RETURN NULL;
END;
$$ LANGUAGE plpgsql STABLE SECURITY DEFINER;

-- Helper: checks whether current user is master_trader or platform_admin in the given org
CREATE OR REPLACE FUNCTION app_is_org_operator(target_org_id UUID) RETURNS BOOLEAN AS $$
BEGIN
    RETURN EXISTS (
        SELECT 1
        FROM organization_members om
        JOIN roles r ON r.id = om.role_id
        WHERE om.organization_id = target_org_id
          AND om.user_id = app_current_user_id()
          AND om.is_active = TRUE
          AND r.name IN ('master_trader', 'platform_admin')
    );
END;
$$ LANGUAGE plpgsql STABLE SECURITY DEFINER;

-- Helper: checks whether current user owns the client_account
CREATE OR REPLACE FUNCTION app_owns_client_account(target_account_id UUID) RETURNS BOOLEAN AS $$
BEGIN
    RETURN EXISTS (
        SELECT 1
        FROM client_accounts ca
        JOIN clients c ON c.id = ca.client_id
        WHERE ca.id = target_account_id
          AND c.user_id = app_current_user_id()
    );
END;
$$ LANGUAGE plpgsql STABLE SECURITY DEFINER;

-- Enable RLS on all tenant-scoped tables
ALTER TABLE organizations ENABLE ROW LEVEL SECURITY;
ALTER TABLE profiles ENABLE ROW LEVEL SECURITY;
ALTER TABLE organization_members ENABLE ROW LEVEL SECURITY;
ALTER TABLE clients ENABLE ROW LEVEL SECURITY;
ALTER TABLE client_accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE account_exchange_connections ENABLE ROW LEVEL SECURITY;
ALTER TABLE account_permissions ENABLE ROW LEVEL SECURITY;
ALTER TABLE account_trading_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE account_risk_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE encrypted_exchange_credentials ENABLE ROW LEVEL SECURITY;
ALTER TABLE master_trade_commands ENABLE ROW LEVEL SECURITY;
ALTER TABLE execution_jobs ENABLE ROW LEVEL SECURITY;
ALTER TABLE exchange_orders ENABLE ROW LEVEL SECURITY;
ALTER TABLE trade_fills ENABLE ROW LEVEL SECURITY;
ALTER TABLE managed_positions ENABLE ROW LEVEL SECURITY;
ALTER TABLE pnl_ledger ENABLE ROW LEVEL SECURITY;
ALTER TABLE daily_pnl_snapshots ENABLE ROW LEVEL SECURITY;
ALTER TABLE latency_metrics ENABLE ROW LEVEL SECURITY;
ALTER TABLE reports ENABLE ROW LEVEL SECURITY;
ALTER TABLE notification_preferences ENABLE ROW LEVEL SECURITY;
ALTER TABLE notification_logs ENABLE ROW LEVEL SECURITY;
ALTER TABLE audit_logs ENABLE ROW LEVEL SECURITY;
ALTER TABLE outbox_events ENABLE ROW LEVEL SECURITY;

-- Profiles: users can view/update their own profile; operators can view org members
CREATE POLICY profiles_self_select ON profiles
    FOR SELECT USING (id = app_current_user_id());
CREATE POLICY profiles_self_update ON profiles
    FOR UPDATE USING (id = app_current_user_id());

-- Organizations: members can view their own organization
CREATE POLICY org_member_select ON organizations
    FOR SELECT USING (
        EXISTS (
            SELECT 1 FROM organization_members om
            WHERE om.organization_id = organizations.id
              AND om.user_id = app_current_user_id()
              AND om.is_active = TRUE
        )
    );

-- Clients: operators see org clients; clients see only their own client record
CREATE POLICY clients_isolation_select ON clients
    FOR SELECT USING (
        app_is_org_operator(organization_id)
        OR user_id = app_current_user_id()
    );

CREATE POLICY clients_operator_write ON clients
    FOR ALL USING (app_is_org_operator(organization_id))
    WITH CHECK (app_is_org_operator(organization_id));

-- Client Accounts: operators see org accounts; clients see only their own accounts
CREATE POLICY client_accounts_select ON client_accounts
    FOR SELECT USING (
        app_is_org_operator(organization_id)
        OR app_owns_client_account(id)
    );

CREATE POLICY client_accounts_operator_write ON client_accounts
    FOR ALL USING (app_is_org_operator(organization_id))
    WITH CHECK (app_is_org_operator(organization_id));

-- Account Permissions: clients can view & toggle their own automated trading consent
CREATE POLICY account_permissions_select ON account_permissions
    FOR SELECT USING (
        EXISTS (
            SELECT 1 FROM client_accounts ca
            WHERE ca.id = account_permissions.client_account_id
              AND (app_is_org_operator(ca.organization_id) OR app_owns_client_account(ca.id))
        )
    );

CREATE POLICY account_permissions_update ON account_permissions
    FOR UPDATE USING (
        EXISTS (
            SELECT 1 FROM client_accounts ca
            WHERE ca.id = account_permissions.client_account_id
              AND (app_is_org_operator(ca.organization_id) OR app_owns_client_account(ca.id))
        )
    );

-- Encrypted credentials: ONLY backend operators in org (never directly exposed to clients via PostgREST)
CREATE POLICY credentials_operator_only ON encrypted_exchange_credentials
    FOR ALL USING (app_is_org_operator(organization_id))
    WITH CHECK (app_is_org_operator(organization_id));

-- Execution Jobs, Orders, Fills, Positions, PnL Ledger: strict org + client account isolation
CREATE POLICY execution_jobs_select ON execution_jobs
    FOR SELECT USING (
        app_is_org_operator(organization_id)
        OR app_owns_client_account(client_account_id)
    );

CREATE POLICY exchange_orders_select ON exchange_orders
    FOR SELECT USING (
        app_is_org_operator(organization_id)
        OR app_owns_client_account(client_account_id)
    );

CREATE POLICY trade_fills_select ON trade_fills
    FOR SELECT USING (
        app_is_org_operator(organization_id)
        OR app_owns_client_account(client_account_id)
    );

CREATE POLICY managed_positions_select ON managed_positions
    FOR SELECT USING (
        app_is_org_operator(organization_id)
        OR app_owns_client_account(client_account_id)
    );

CREATE POLICY pnl_ledger_select ON pnl_ledger
    FOR SELECT USING (
        app_is_org_operator(organization_id)
        OR app_owns_client_account(client_account_id)
    );

CREATE POLICY daily_pnl_select ON daily_pnl_snapshots
    FOR SELECT USING (
        app_is_org_operator(organization_id)
        OR app_owns_client_account(client_account_id)
    );

-- Notifications & Preferences: user owns their own notifications
CREATE POLICY notif_prefs_self ON notification_preferences
    FOR ALL USING (user_id = app_current_user_id())
    WITH CHECK (user_id = app_current_user_id());

CREATE POLICY notif_logs_self_or_op ON notification_logs
    FOR SELECT USING (
        user_id = app_current_user_id()
        OR app_is_org_operator(organization_id)
    );

-- Audit logs: operators only
CREATE POLICY audit_logs_operator_select ON audit_logs
    FOR SELECT USING (app_is_org_operator(organization_id));
