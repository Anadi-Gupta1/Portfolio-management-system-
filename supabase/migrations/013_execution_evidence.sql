ALTER TABLE execution_jobs ADD COLUMN dispatch_at timestamptz, ADD COLUMN fee_asset text;
-- A cumulative order acknowledgement is not an individual exchange trade ID.
CREATE TABLE execution_confirmations (
 sequence_id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 organization_id uuid NOT NULL, client_account_id uuid NOT NULL, job_id uuid NOT NULL,
 client_order_id text NOT NULL, exchange_order_id text NOT NULL,
 cumulative_quantity numeric NOT NULL, quantity numeric NOT NULL CHECK(quantity>0),
 price numeric NOT NULL CHECK(price>0), fee numeric NOT NULL, fee_asset text,
 signed_position numeric NOT NULL, average_entry numeric NOT NULL, realized numeric NOT NULL,
 observed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 UNIQUE(job_id,cumulative_quantity),
 FOREIGN KEY(organization_id,client_account_id,job_id,client_order_id)
 REFERENCES execution_jobs(organization_id,client_account_id,id,client_order_id)
);
CREATE INDEX confirmations_account ON execution_confirmations(organization_id,client_account_id,sequence_id DESC);
ALTER TABLE execution_confirmations ENABLE ROW LEVEL SECURITY;
CREATE POLICY confirmation_read ON execution_confirmations FOR SELECT USING
 (organization_id=app_current_org_id() AND (app_is_org_operator(organization_id) OR app_owns_client_account(client_account_id)));
REVOKE ALL ON execution_confirmations FROM PUBLIC;
CREATE FUNCTION record_confirmation() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path=pg_catalog,public AS $$
DECLARE
 delta numeric := NEW.filled_quantity-OLD.filled_quantity;
 px numeric;
 old_qty numeric;
 old_avg numeric;
 change_qty numeric;
 new_qty numeric;
 basis numeric;
 gain numeric:=0;
BEGIN
 IF delta=0 THEN RETURN NEW; END IF;
 IF delta<0 OR NEW.filled_quantity>NEW.requested_quantity OR NEW.status NOT IN ('FILLED','PARTIALLY_FILLED','CANCELLED')
  OR nullif(NEW.exchange_order_id,'') IS NULL OR (OLD.exchange_order_id IS NOT NULL AND OLD.exchange_order_id<>NEW.exchange_order_id)
 THEN RAISE EXCEPTION 'inconsistent cumulative execution'; END IF;
 PERFORM 1 FROM public.client_accounts WHERE id=NEW.client_account_id AND organization_id=NEW.organization_id AND exchange_id=NEW.exchange_id FOR UPDATE;
 IF NOT FOUND THEN RAISE EXCEPTION 'inconsistent account'; END IF;
 SELECT f.signed_position,f.average_entry INTO old_qty,old_avg FROM public.execution_confirmations f JOIN public.execution_jobs j ON j.id=f.job_id
 WHERE f.organization_id=NEW.organization_id AND f.client_account_id=NEW.client_account_id AND j.symbol=NEW.symbol AND j.exchange_id=NEW.exchange_id
 AND j.market_type=NEW.market_type AND j.trading_mode=NEW.trading_mode ORDER BY f.sequence_id DESC LIMIT 1;
 old_qty:=coalesce(old_qty,0); old_avg:=coalesce(old_avg,0);
 px:=(NEW.average_fill_price*NEW.filled_quantity-OLD.average_fill_price*OLD.filled_quantity)/delta;
 change_qty:=CASE WHEN NEW.side='BUY' THEN delta ELSE -delta END;
 new_qty:=old_qty+change_qty;
 IF old_qty*change_qty<0 THEN gain:=(px-old_avg)*sign(old_qty)*least(abs(old_qty),delta); END IF;
 basis:=CASE WHEN new_qty=0 THEN 0 WHEN old_qty*change_qty>=0 THEN (abs(old_qty)*old_avg+delta*px)/abs(new_qty)
 WHEN old_qty*new_qty<0 THEN px ELSE old_avg END;
 INSERT INTO public.execution_confirmations(organization_id,client_account_id,job_id,client_order_id,exchange_order_id,cumulative_quantity,
 quantity,price,fee,fee_asset,signed_position,average_entry,realized)
 VALUES(NEW.organization_id,NEW.client_account_id,NEW.id,NEW.client_order_id,NEW.exchange_order_id,NEW.filled_quantity,
 delta,px,NEW.fee_amount-OLD.fee_amount,NEW.fee_asset,new_qty,basis,gain);
 RETURN NEW;
END $$;
REVOKE ALL ON FUNCTION record_confirmation() FROM PUBLIC;
CREATE TRIGGER execution_confirmation AFTER UPDATE OF filled_quantity ON execution_jobs FOR EACH ROW EXECUTE FUNCTION record_confirmation();
