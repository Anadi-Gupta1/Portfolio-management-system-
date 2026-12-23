package repository

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

type Limits struct {
	Quantity    decimal.Decimal `json:"quantity"`
	Value       decimal.Decimal `json:"value"`
	Loss        decimal.Decimal `json:"loss"`
	Leverage    int             `json:"leverage"`
	Buy         bool            `json:"buy"`
	Sell        bool            `json:"sell"`
	Exit        bool            `json:"exit"`
	Spot        bool            `json:"spot"`
	Derivatives bool            `json:"derivatives"`
}

// Operators can only tighten limits and remove permissions. Restoring a
// permission or raising a ceiling requires the current account owner.
func (r *PostgresRepository) SetLimits(ctx context.Context, org, user, role, id string, l Limits) error {
	if !r.IsAvailable() || l.Leverage < 1 || l.Leverage > 100 {
		return fmt.Errorf("invalid limits")
	}
	for _, amount := range []decimal.Decimal{l.Quantity, l.Value, l.Loss} {
		if !amount.IsPositive() || amount.Exponent() < -10 || amount.Exponent() > 17 {
			return fmt.Errorf("invalid amount")
		}
	}
	return r.db.WithTenantTx(ctx, user, org, role, func(tx pgx.Tx) error {
		var owner bool
		err := tx.QueryRow(ctx, `select coalesce(c.user_id=$3 AND $4='client',false) from client_accounts a join clients c on a.client_id=c.id AND a.organization_id=c.organization_id
 WHERE a.id=$1 AND a.organization_id=$2 AND c.status='ACTIVE' AND ((c.user_id=$3 AND $4='client') OR ($4 IN ('master_trader','platform_admin') AND app_is_org_operator(a.organization_id))) FOR UPDATE OF a`, id, org, user, role).Scan(&owner)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE account_risk_settings SET max_qty_per_trade=$2,max_order_value_usdt=$3,max_daily_loss_usdt=$4,max_leverage=$5,risk_protection_enabled=true
 WHERE client_account_id=$1 AND ($6 OR (max_qty_per_trade>=$2 AND max_order_value_usdt>=$3 AND max_daily_loss_usdt>=$4 AND max_leverage>=$5))`, id, l.Quantity.String(), l.Value.String(), l.Loss.String(), l.Leverage, owner)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return fmt.Errorf("client ceiling exceeded")
		}
		tag, err = tx.Exec(ctx, `UPDATE account_permissions SET copy_master_buy=$2,copy_master_sell=$3,copy_master_exit=$4,allow_spot_trading=$5,allow_derivatives_trading=$6,updated_by=$8
 WHERE client_account_id=$1 AND ($7 OR ((copy_master_buy OR NOT $2) AND (copy_master_sell OR NOT $3) AND (copy_master_exit OR NOT $4) AND (allow_spot_trading OR NOT $5) AND (allow_derivatives_trading OR NOT $6)))`, id, l.Buy, l.Sell, l.Exit, l.Spot, l.Derivatives, owner, user)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return fmt.Errorf("client permission required")
		}
		_, err = tx.Exec(ctx, `insert into audit_logs(organization_id,actor_user_id,actor_role,action,resource_type,resource_id,details) values($1,$2,$3,'ACCOUNT_LIMITS_CHANGED','client_account',$4,$5)`, org, user, role, id, l)
		return err
	})
}
