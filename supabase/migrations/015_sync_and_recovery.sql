ALTER TABLE balance_snapshots ADD COLUMN credential_revision integer;
ALTER TABLE balance_snapshots ENABLE ROW LEVEL SECURITY;
CREATE POLICY snapshot_tenant ON balance_snapshots FOR SELECT USING
 (organization_id=app_current_org_id() AND (app_is_org_operator(organization_id) OR app_owns_client_account(client_account_id)));
CREATE POLICY snapshot_operator_insert ON balance_snapshots FOR INSERT WITH CHECK
 (organization_id=app_current_org_id() AND app_is_org_operator(organization_id));
CREATE INDEX balance_snapshot_revision ON balance_snapshots(client_account_id,credential_revision,captured_at DESC);
ALTER TABLE master_detected_events ADD COLUMN received_at timestamptz, ADD COLUMN persisted_at timestamptz DEFAULT clock_timestamp();
ALTER TABLE execution_jobs ADD COLUMN master_connection_id uuid REFERENCES master_exchange_connections(id);
ALTER TABLE account_exchange_connections ADD COLUMN balance_available boolean NOT NULL DEFAULT false;
CREATE FUNCTION stop_pending_copy() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$
BEGIN
 UPDATE execution_jobs SET status='REJECTED',error_code='AUTHORIZATION_CHANGED',completed_at=clock_timestamp(),lease_expires_at=NULL,locked_by=NULL,locked_at=NULL
 WHERE organization_id=NEW.organization_id AND client_account_id=NEW.client_account_id AND submitted_at IS NULL AND status IN ('QUEUED','CLAIMED','FAILED');
 RETURN NEW;
END $$;
CREATE TRIGGER block_replaced_keys AFTER UPDATE OF is_active ON encrypted_exchange_credentials FOR EACH ROW
 WHEN(OLD.is_active AND NOT NEW.is_active) EXECUTE FUNCTION stop_pending_copy();

CREATE POLICY risk_owner_update ON account_risk_settings FOR UPDATE USING
 (app_owns_client_account(client_account_id)) WITH CHECK (app_owns_client_account(client_account_id));
CREATE POLICY audit_self_limits ON audit_logs FOR INSERT WITH CHECK
 (organization_id=app_current_org_id() AND actor_user_id=app_current_user_id() AND action='ACCOUNT_LIMITS_CHANGED');
