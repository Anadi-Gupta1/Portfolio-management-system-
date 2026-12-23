ALTER TABLE encrypted_exchange_credentials ADD COLUMN envelope_format smallint NOT NULL DEFAULT 1 CHECK(envelope_format IN (1,2));
ALTER TABLE master_exchange_connections ADD COLUMN envelope_format smallint NOT NULL DEFAULT 1 CHECK(envelope_format IN (1,2));
ALTER TABLE account_exchange_connections ADD COLUMN verified_revision integer;
ALTER TABLE execution_jobs ADD COLUMN credential_revision integer;
CREATE UNIQUE INDEX one_active_account_key ON encrypted_exchange_credentials(client_account_id) WHERE is_active;
