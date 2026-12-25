package repository

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/trading-platform/backend/internal/database"
)

type ReportOptions struct{ Group, Period, Symbol, Account, Master string }

func (o ReportOptions) Valid() bool {
	switch o.Group {
	case "", "client", "coin", "master":
	default:
		return false
	}
	switch o.Period {
	case "", "hour", "day", "week", "month":
		return true
	}
	return false
}

type Summary struct {
	Period        string `json:"period"`
	Master        string `json:"master_trade_id"`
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
	return GroupedReport(ctx, db, org, user, role, client, mode, from, to, ReportOptions{})
}

func GroupedReport(ctx context.Context, db *database.DB, org, user, role, client, mode string, from, to time.Time, o ReportOptions) ([]Summary, error) {
	if !o.Valid() {
		return nil, errors.New("invalid grouping")
	}
	out := []Summary{}
	err := db.WithTenantTx(ctx, user, org, role, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select case when $8 in ('coin','master') then '' else a.id::text end,
 case when $8 in ('coin','master') then 'All selected accounts' else c.display_name end,j.symbol,j.market_type,coalesce(f.fee_asset,'UNKNOWN'),
 sum(f.quantity)::text,sum(f.fee)::text,sum(f.realized)::text,count(*),
 case when $9='' then '' else to_char(date_trunc($9,f.observed_at at time zone 'UTC'),'YYYY-MM-DD HH24:MI') end,
 case when $8='master' then j.master_trade_id::text else '' end
 from execution_confirmations f join execution_jobs j on j.id=f.job_id and j.organization_id=f.organization_id
 join client_accounts a on a.id=f.client_account_id and a.organization_id=f.organization_id
 join clients c on c.id=a.client_id and c.organization_id=a.organization_id
 where f.organization_id=$1 and j.trading_mode=$2 and f.observed_at>=$3 and f.observed_at<$4
 and ($5 in ('master_trader','platform_admin') or ($5='client' and c.id::text=$6 and c.user_id=$7))
 and ($10='' or upper(j.symbol)=upper($10)) and ($11='' or a.id::text=$11)
 and ($12='' or j.master_trade_id::text=$12)
 group by 1,2,3,4,5,10,11 order by 10 desc,11,2,1,3,4,5`, org, mode, from, to, role, client, user, o.Group, o.Period, o.Symbol, o.Account, o.Master)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a Summary
			if err := rows.Scan(&a.Account, &a.Name, &a.Symbol, &a.Market, &a.Asset, &a.Quantity, &a.Fees, &a.Gross, &a.Confirmations, &a.Period, &a.Master); err != nil {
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
 (sum(CASE WHEN f.fee_asset=split_part(j.symbol,'/',2) THEN f.fee ELSE 0 END) OVER book)::text,f.observed_at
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
