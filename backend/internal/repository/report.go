package repository

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/trading-platform/backend/internal/database"
)

type Summary struct {
	Account       string `json:"account"`
	Name          string `json:"name"`
	Symbol        string `json:"symbol"`
	Market        string `json:"market"`
	Asset         string `json:"fee_asset"`
	Quantity      string `json:"volume"`
	Fees          string `json:"fees"`
	Gross         string `json:"gross"`
	Confirmations int    `json:"confirmations"`
}

// Report groups immutable confirmation deltas by instrument and fee asset.
// Use observation time consistently even if the exchange omitted a timestamp.
func Report(ctx context.Context, db *database.DB, org, user, role, client, mode string, from, to time.Time) ([]Summary, error) {
	out := []Summary{}
	err := db.WithTenantTx(ctx, user, org, role, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select a.id,c.display_name,j.symbol,j.market_type,coalesce(f.fee_asset,'UNKNOWN'),
 sum(f.quantity)::text,sum(f.fee)::text,sum(f.realized)::text,count(*)
 from execution_confirmations f join execution_jobs j on j.id=f.job_id and j.organization_id=f.organization_id
 join client_accounts a on a.id=f.client_account_id and a.organization_id=f.organization_id
 join clients c on c.id=a.client_id and c.organization_id=a.organization_id
 where f.organization_id=$1 and j.trading_mode=$2 and f.observed_at>=$3 and f.observed_at<$4
 and ($5 in ('master_trader','platform_admin') or ($5='client' and c.id::text=$6 and c.user_id=$7))
 group by 1,2,3,4,5 order by 2,1,3,4,5`, org, mode, from, to, role, client, user)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a Summary
			if err := rows.Scan(&a.Account, &a.Name, &a.Symbol, &a.Market, &a.Asset, &a.Quantity, &a.Fees, &a.Gross, &a.Confirmations); err != nil {
				return err
			}
			out = append(out, a)
		}
		return rows.Err()
	})
	return out, err
}

// LatestBooks is the persisted net exposure of the copy strategy. Manual
// exchange exposure must never be added to this quantity.
type RestoredBook struct {
	Account, Market, Symbol, Quantity, Basis, Price, Gain, Fees string
	Observed                                                    time.Time
}

func (r *PostgresRepository) LatestBooks(ctx context.Context, org, owner, mode string) ([]RestoredBook, error) {
	var out []RestoredBook
	err := r.db.WithTenantTx(ctx, owner, org, "master_trader", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT DISTINCT ON (f.client_account_id,j.market_type,j.symbol) f.client_account_id,j.market_type,j.symbol,
 f.signed_position::text,f.average_entry::text,f.price::text,(sum(f.realized) OVER book)::text,
 (sum(CASE WHEN f.fee_asset='USDT' THEN f.fee ELSE 0 END) OVER book)::text,f.observed_at
 FROM execution_confirmations f JOIN execution_jobs j ON j.id=f.job_id WHERE f.organization_id=$1 AND j.trading_mode=$2
 WINDOW book AS (PARTITION BY f.client_account_id,j.market_type,j.symbol)
 ORDER BY f.client_account_id,j.market_type,j.symbol,f.sequence_id DESC`, org, mode)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v RestoredBook
			if err := rows.Scan(&v.Account, &v.Market, &v.Symbol, &v.Quantity, &v.Basis, &v.Price, &v.Gain, &v.Fees, &v.Observed); err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return out, err
}
