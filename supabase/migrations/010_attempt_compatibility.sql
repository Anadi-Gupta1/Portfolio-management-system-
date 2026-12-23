ALTER TABLE execution_attempts
 ADD COLUMN IF NOT EXISTS client_account_id uuid REFERENCES client_accounts(id),
 ADD COLUMN IF NOT EXISTS master_event_id text,
 ADD COLUMN IF NOT EXISTS client_order_id text,
 ADD COLUMN IF NOT EXISTS request_payload jsonb NOT NULL DEFAULT '{}',
 ADD COLUMN IF NOT EXISTS submitted_at timestamptz,
 ADD COLUMN IF NOT EXISTS exchange_order_id text,
 ADD COLUMN IF NOT EXISTS exchange_response jsonb,
 ADD COLUMN IF NOT EXISTS reconciliation_status text NOT NULL DEFAULT 'PENDING';
DO $$
BEGIN
 IF EXISTS (SELECT FROM information_schema.columns WHERE table_schema='public' AND table_name='execution_attempts' AND column_name='worker_id') THEN
  ALTER TABLE execution_attempts ALTER COLUMN worker_id SET DEFAULT 'api', ALTER COLUMN outcome SET DEFAULT 'PENDING';
  UPDATE execution_attempts SET request_payload=request_payload_sanitized,exchange_response=response_payload_sanitized,
    reconciliation_status=outcome WHERE client_order_id IS NULL;
 END IF;
END $$;
UPDATE execution_attempts a SET client_account_id=j.client_account_id,client_order_id=j.client_order_id,
 master_event_id=j.master_event_id FROM execution_jobs j
 WHERE a.execution_job_id=j.id AND a.organization_id=j.organization_id AND a.client_order_id IS NULL;
ALTER TABLE execution_attempts ALTER COLUMN organization_id SET NOT NULL,
 ALTER COLUMN client_account_id SET NOT NULL, ALTER COLUMN client_order_id SET NOT NULL;
CREATE UNIQUE INDEX attempts_identity ON execution_attempts(execution_job_id,attempt_number);
ALTER TABLE execution_jobs ADD UNIQUE(organization_id,client_account_id,id,client_order_id);
ALTER TABLE execution_attempts ADD FOREIGN KEY(organization_id,client_account_id,execution_job_id,client_order_id)
 REFERENCES execution_jobs(organization_id,client_account_id,id,client_order_id);
