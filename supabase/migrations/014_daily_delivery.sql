ALTER TABLE notification_logs DROP CONSTRAINT notification_logs_delivery_status_check;
ALTER TABLE notification_logs ADD CHECK(delivery_status IN ('QUEUED','SENT','DELIVERED','FAILED','RETRY_PENDING','DELIVERY_UNKNOWN','PROVIDER_ACCEPTED'));
ALTER TABLE notification_logs ADD COLUMN report_day date, ADD COLUMN report_mode text, ADD COLUMN recipient_role text;
CREATE UNIQUE INDEX report_delivery_once ON notification_logs(organization_id,user_id,channel,report_day,report_mode) WHERE report_day IS NOT NULL;
ALTER TABLE notification_preferences DROP CONSTRAINT notification_preferences_user_id_event_type_key;
ALTER TABLE notification_preferences ADD UNIQUE(organization_id,user_id,event_type);
ALTER TABLE notification_preferences ADD COLUMN approved_email text, ADD COLUMN approved_phone text;
DO $$
DECLARE browser text;
BEGIN
 FOR browser IN SELECT rolname FROM pg_roles WHERE rolname IN ('anon','authenticated') LOOP
 EXECUTE format('REVOKE ALL ON notification_preferences,notification_logs,execution_confirmations FROM %I',browser);
 END LOOP;
END $$;
