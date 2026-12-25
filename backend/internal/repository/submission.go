package repository

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// BeginSubmission commits the attempt and the state transition together before
// network I/O. A crash after this commit always requires a status lookup.
func (r *PostgresRepository) BeginSubmission(ctx context.Context, j ClaimedExecutionJob, owner, mode string, revision int) error {
	return r.db.WithTenantTx(ctx, owner, j.OrganizationID, "master_trader", func(tx pgx.Tx) error {
		var account string
		if err := tx.QueryRow(ctx, `select id from client_accounts where id=$1 and organization_id=$2 for update`, j.ClientAccountID, j.OrganizationID).Scan(&account); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
  WITH intent AS (
   UPDATE execution_jobs j SET status='SUBMITTING',submitted_at=clock_timestamp(),submitted_quantity=requested_quantity
   FROM client_accounts a JOIN clients c ON c.id=a.client_id AND c.organization_id=a.organization_id
   JOIN organizations o ON o.id=a.organization_id
   JOIN account_permissions p ON p.client_account_id=a.id
   JOIN account_risk_settings r ON r.client_account_id=a.id
   JOIN exchanges e ON e.id=a.exchange_id
   JOIN account_exchange_connections x ON x.client_account_id=a.id AND x.exchange_id=e.id AND x.organization_id=o.id
   JOIN encrypted_exchange_credentials k ON k.client_account_id=a.id AND k.organization_id=o.id AND k.exchange_id=e.id
   WHERE j.id=$1 AND j.organization_id=$2 AND j.client_account_id=a.id AND j.organization_id=o.id AND j.exchange_id=e.id
   AND (e.code<>'delta_india' OR j.trading_mode<>'LIVE' OR (
   $9::numeric>0 AND (j.reduce_only OR j.requested_quantity*$9::numeric<=r.max_order_value_usdt)
   AND EXISTS(SELECT FROM master_detected_events m WHERE m.organization_id=j.organization_id
   AND m.master_connection_id=j.master_connection_id AND m.event_dedup_key=j.master_event_id
   AND m.detected_at BETWEEN clock_timestamp()-interval '30 seconds' AND clock_timestamp()
   AND abs($9::numeric-coalesce(nullif(m.avg_fill_price,0),m.limit_price))*100
    <=r.max_price_deviation_pct*coalesce(nullif(m.avg_fill_price,0),m.limit_price))))
   AND j.client_account_id=$8 AND j.status='CLAIMED'
   AND (c.user_id IS NULL OR EXISTS(SELECT FROM organization_members om JOIN profiles pr ON pr.id=om.user_id AND pr.is_active JOIN roles role ON role.id=om.role_id
    WHERE om.organization_id=o.id AND om.user_id=c.user_id AND om.is_active AND role.name='client'))
   AND EXISTS(SELECT FROM organization_members om JOIN profiles pr ON pr.id=om.user_id AND pr.is_active JOIN roles role ON role.id=om.role_id
    WHERE om.organization_id=o.id AND om.user_id=$7 AND om.is_active AND role.name IN ('master_trader','platform_admin'))
   AND (NOT j.reduce_only OR (
    NOT EXISTS(SELECT FROM execution_jobs other WHERE other.client_account_id=a.id AND other.symbol=j.symbol AND other.market_type=j.market_type AND other.id<>j.id AND other.submitted_at IS NOT NULL AND other.status NOT IN ('FILLED','REJECTED','CANCELLED'))
    AND (SELECT f.signed_position*CASE WHEN j.side='SELL' THEN 1 ELSE -1 END FROM execution_confirmations f JOIN execution_jobs prior ON prior.id=f.job_id
     WHERE f.client_account_id=a.id AND prior.market_type=j.market_type AND prior.trading_mode=j.trading_mode AND prior.symbol=j.symbol ORDER BY f.sequence_id DESC LIMIT 1)>=j.requested_quantity))
    AND j.lease_expires_at=$3 AND j.lease_expires_at>clock_timestamp() AND j.attempt_count=$4
   AND o.trading_mode=$5 AND j.trading_mode=$5 AND NOT o.global_emergency_stop
   AND (j.trading_mode<>'LIVE' OR o.live_trading_enabled)
   AND k.is_active AND k.revoked_at IS NULL AND k.key_version=$6
   AND (k.created_by=c.user_id OR EXISTS(SELECT FROM organization_members om JOIN profiles pr ON pr.id=om.user_id AND pr.is_active JOIN roles role ON role.id=om.role_id
    WHERE om.organization_id=o.id AND om.user_id=k.created_by AND om.is_active AND role.name='master_trader'))
   AND j.credential_revision=k.key_version AND x.verified_revision=k.key_version
   AND x.balance_available AND x.connection_status='CONNECTED' AND x.withdrawal_disabled_verified AND x.api_permission_status='READ_TRADE'
   AND x.last_successful_sync_at BETWEEN now()-interval '90 seconds' AND now()
   AND a.account_status='ACTIVE' AND c.status='ACTIVE' AND p.automated_trading_enabled AND NOT p.operator_paused
   AND p.client_consent_granted_at IS NOT NULL AND p.client_consent_revoked_at IS NULL
   AND CASE WHEN j.reduce_only THEN p.copy_master_exit WHEN j.side='BUY' THEN p.copy_master_buy ELSE p.copy_master_sell END
   AND CASE WHEN j.market_type='SPOT' THEN p.allow_spot_trading ELSE p.allow_derivatives_trading END
   AND r.allowed_symbols ? j.symbol AND r.allowed_exchanges ? e.code AND r.allowed_market_types ? j.market_type
   AND (j.reduce_only OR (j.requested_quantity<=r.max_qty_per_trade AND a.available_balance>0
    AND (j.limit_price IS NULL OR j.requested_quantity*j.limit_price<=r.max_order_value_usdt)))
   AND EXISTS(SELECT FROM master_exchange_connections m WHERE m.organization_id=o.id AND m.id=j.master_connection_id AND m.master_user_id=$7 AND m.is_active AND m.auto_copy_enabled AND m.connection_status='CONNECTED')
   RETURNING j.*
  )
  INSERT INTO execution_attempts(execution_job_id,organization_id,client_account_id,master_event_id,client_order_id,attempt_number,submitted_at,request_payload)
  SELECT id,organization_id,client_account_id,master_event_id,client_order_id,attempt_count,submitted_at,
  jsonb_build_object('symbol',symbol,'side',side,'quantity',requested_quantity,'reduceOnly',reduce_only,'price',limit_price,'type',order_type) || CASE WHEN $9::numeric>0 THEN jsonb_build_object('deltaLimitUSD',$9::numeric,'deltaIOC',order_type='MARKET') ELSE '{}'::jsonb END
  FROM intent`, j.ID, j.OrganizationID, j.LeaseExpiresAt, j.AttemptCount, mode, revision, owner, j.ClientAccountID, j.DeltaPrice.String())
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return fmt.Errorf("submission no longer eligible")
		}
		return nil
	})
}

// DeltaReference loads durable Shark evidence for a claimed job, including after
// restart. Do not substitute a later Shark ticker for a missing fill price.
func (r *PostgresRepository) DeltaReference(ctx context.Context, j ClaimedExecutionJob, owner string) (decimal.Decimal, decimal.Decimal, error) {
	var ref, tolerance decimal.Decimal
	err := r.db.WithTenantTx(ctx, owner, j.OrganizationID, "master_trader", func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT coalesce(nullif(m.avg_fill_price,0),m.limit_price),r.max_price_deviation_pct
 FROM execution_jobs j JOIN master_detected_events m ON m.organization_id=j.organization_id
 AND m.master_connection_id=j.master_connection_id AND m.event_dedup_key=j.master_event_id
 JOIN account_risk_settings r ON r.client_account_id=j.client_account_id
 WHERE j.id=$1 AND j.organization_id=$2 AND j.client_account_id=$3 AND j.status='CLAIMED'
 AND m.exchange_code='shark' AND m.market_type='FUTURES' AND j.market_type=m.market_type
 AND m.symbol=j.symbol||'T' AND m.side=j.side AND m.reduce_only=j.reduce_only
 AND m.detected_at BETWEEN now()-interval '30 seconds' AND now()`, j.ID, j.OrganizationID, j.ClientAccountID).Scan(&ref, &tolerance)
	})
	return ref, tolerance, err
}
