package trade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

const accountFields = `id,name,venue,owner_id,authorized,connected,enabled,copy_buy,copy_sell,copy_exit,
 balance::text as balance,max_qty::text as max_qty,max_notional::text as max_notional,max_exposure::text as max_exposure,
 max_daily_loss::text as max_daily_loss,max_daily_trades,max_positions,multiplier::text as multiplier,allocation::text as allocation,updated_at,
 (select w.check_status from desk.shark_client_wallets w where (w.org_id,w.account_id)=(accounts.org_id,accounts.id)) as shark_wallet_status`
const jobFields = `j.id,j.cmd_id,j.account_id,a.name,a.venue,j.pair,j.strategy,j.side,j.order_type,
 j.requested::text as requested,j.qty::text as quantity,
 (case when j.submitted_at is not null then j.qty end)::text as submitted_quantity,
 j.state,j.reason,j.created_at,j.started_at,j.submitted_at,j.acknowledged_at,j.finished_at,
 case when j.acknowledged_at is not null then round(extract(epoch from j.acknowledged_at-j.submitted_at)*1000,2) end as submission_ms,
 case when j.started_at is not null then round(extract(epoch from j.started_at-j.created_at)*1000,2) end as queue_ms,
 case when f.ts is not null then round(extract(epoch from f.ts-j.submitted_at)*1000,2) end as fill_ms,
 coalesce(f.qty,0)::text as filled_quantity,f.price::text as fill_price,f.ts as filled_at,
 coalesce(f.fee,0)::text as fee,coalesce(f.realized,0)::text as realized`

var readQueries = map[string]string{
	"deliveries": `select report_day,channel,status,updated_at from desk.deliveries where org_id=$1 and $2='' order by report_day desc,channel limit 200 offset $3`,
	"daily":      `select report_day,fills,realized::text as realized,fees::text as fees,generated_at from desk.report_runs where org_id=$1 and $2='' order by report_day desc limit 200 offset $3`,

	"accounts": `select ` + accountFields + ` from desk.accounts where org_id=$1 and ($2='' or id::text=$2) order by name,id limit 200 offset $3`,
	"executions": `select ` + jobFields + ` from desk.jobs j join desk.accounts a on (a.org_id,a.id)=(j.org_id,j.account_id)
  left join desk.fills f on (f.org_id,f.job_id)=(j.org_id,j.id)
  where j.org_id=$1 and ($2='' or j.cmd_id::text=$2 or j.id::text=$2 or a.id::text=$2)
  order by j.created_at desc,j.id desc limit 200 offset $3`,
	"orders": `select ` + jobFields + ` from desk.jobs j join desk.accounts a on (a.org_id,a.id)=(j.org_id,j.account_id)
  left join desk.fills f on (f.org_id,f.job_id)=(j.org_id,j.id)
  where j.org_id=$1 and j.submitted_at is not null and ($2='' or a.id::text=$2 or j.id::text=$2)
  order by j.created_at desc,j.id desc limit 200 offset $3`,
	"positions": `select p.account_id,a.name,a.venue,p.pair,p.strategy,p.qty::text as quantity,p.cost::text as cost_basis,
  (p.cost/p.qty)::numeric(30,8)::text as average_entry,m.price::text as mark_price,
  (p.qty*m.price-p.cost)::numeric(30,8)::text as unrealized
  from desk.positions p join desk.accounts a on (a.org_id,a.id)=(p.org_id,p.account_id)
  join (values ('BTC/USDT',68420::numeric),('ETH/USDT',3480::numeric),('SOL/USDT',148::numeric)) m(pair,price) on m.pair=p.pair
  where p.org_id=$1 and p.qty>0 and ($2='' or a.id::text=$2)
  order by a.name,p.pair,p.strategy limit 200 offset $3`,
	"notifications": `select e.id::text,e.kind,e.details,e.ts,a.name from desk.events e left join desk.accounts a on (a.org_id,a.id)=(e.org_id,e.account_id)
  where e.org_id=$1 and coalesce((select in_app from desk.preferences),true)
  and e.kind in ('execution.FILLED','execution.PARTIALLY_FILLED','execution.REJECTED','execution.UNKNOWN','execution.RECONCILIATION_REQUIRED','risk.stop','report.ready','shark.client_wallet_verified','shark.client_wallet_rechecked','shark.client_wallet_disconnected')
  and ($2='' or e.account_id::text=$2) order by e.id desc limit 200 offset $3`,
	"audit": `select id::text,kind,details,ts,account_id,actor_id from desk.events
  where org_id=$1 and ($2='' or account_id::text=$2) order by id desc limit 200 offset $3`,
	"fills": `select f.job_id,j.account_id,a.name,a.venue,j.pair,j.strategy,j.side,f.qty::text as quantity,f.price::text as fill_price,
  f.fee::text as fee,f.realized::text as realized,f.ts as filled_at from desk.fills f
  join desk.jobs j on (j.org_id,j.id)=(f.org_id,f.job_id) join desk.accounts a on (a.org_id,a.id)=(j.org_id,j.account_id)
  where f.org_id=$1 and ($2='' or f.account_id::text=$2)
  order by f.ts desc,f.job_id desc limit 200 offset $3`,
}

func (s *Store) Read(ctx context.Context, a Scope, resource, filter string, offset int) (json.RawMessage, error) {
	query, ok := readQueries[resource]
	if !ok {
		return nil, ErrMissing
	}
	if a.Role == "admin" || (resource == "audit" || resource == "deliveries" || resource == "daily") && a.Role != "master" {
		return nil, ErrDenied
	}
	if filter != "" {
		if _, err := uuid.Parse(filter); err != nil {
			return nil, ErrInvalid
		}
	}
	if offset < 0 || offset > 10000 {
		return nil, ErrInvalid
	}
	var data json.RawMessage
	err := s.with(ctx, a, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select coalesce(jsonb_agg(to_jsonb(r)),'[]') from (`+query+`) r`, a.Org, filter, offset).Scan(&data)
	})
	return data, err
}

func (s *Store) Summary(ctx context.Context, a Scope) (json.RawMessage, error) {
	if a.Role == "admin" {
		return nil, ErrDenied
	}
	var data json.RawMessage
	err := s.with(ctx, a, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `with
 pref as (select coalesce((select report_timezone from desk.preferences),'Asia/Kolkata') as report_timezone),
 ac as (select count(*) total,count(*) filter(where connected) connected,
 count(*) filter(where enabled and connected and authorized) active,coalesce(sum(balance),0)::text balance
 from desk.accounts where org_id=$1),
 pnl as (select coalesce(sum(realized),0)::text realized,coalesce(sum(fee),0)::text fees,
 count(*) fills,count(*) filter(where ts>=date_trunc('day',now(),(select report_timezone from pref))) fills_today,
 count(*) filter(where realized>0) wins,count(*) filter(where realized<0) losses
 from desk.fills where org_id=$1),
 exposure as(select count(*) positions,coalesce(sum(qty*m.price-cost),0)::text unrealized,
 coalesce(sum(qty*m.price),0)::text exposure from desk.positions p
 join (values ('BTC/USDT',68420::numeric),('ETH/USDT',3480::numeric),('SOL/USDT',148::numeric)) m(pair,price) on m.pair=p.pair
 where org_id=$1 and qty>0),
 job as(select count(*) executions,count(*) filter(where state='FILLED') successful,
 count(*) filter(where state in ('FAILED','REJECTED','RECONCILIATION_REQUIRED')) failed,
 count(*) filter(where coalesce(f.qty,0)>0 and f.qty<j.qty) partial,
 count(*) filter(where state in ('QUEUED','ACCEPTED','UNKNOWN','PARTIALLY_FILLED')) pending,
 round(avg(extract(epoch from j.acknowledged_at-j.submitted_at)*1000),2) submission_ms,
 round(avg(extract(epoch from f.ts-j.submitted_at)*1000),2) fill_ms
 from desk.jobs j left join desk.fills f on (f.org_id,f.job_id)=(j.org_id,j.id) where j.org_id=$1),
 report_fills as (select (ts at time zone (select report_timezone from pref))::date as day,realized,fee
  from desk.fills where org_id=$1 and ts>=now()-interval '30 days'),
 daily as (select coalesce(jsonb_agg(d order by day),'[]') series from (
  select day,sum(realized)::text realized,sum(fee)::text fees,count(*) fills from report_fills group by 1) d),
 monthly as (select coalesce(jsonb_agg(m order by month),'[]') months from (
  select to_char(day,'YYYY-MM') as month,sum(realized)::text realized,sum(fee)::text fees,count(*) fills from report_fills group by 1) m),
 venues as(select coalesce(jsonb_object_agg(venue,stopped),'{}') venue_stops from desk.venue_stops where org_id=$1)
 select to_jsonb(ac)||to_jsonb(pnl)||to_jsonb(exp_rows)||to_jsonb(job)||to_jsonb(daily)||to_jsonb(monthly)||to_jsonb(pref)||to_jsonb(venues)||
 jsonb_build_object('stopped',(select stopped from desk.organizations where id=$1))
 from ac,pnl,exposure exp_rows,job,daily,monthly,pref,venues`, a.Org).Scan(&data)
	})
	return data, err
}

func (s *Store) Sequence(ctx context.Context, a Scope) (string, error) {
	var seq string
	err := s.with(ctx, a, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select coalesce(max(id),0)::text || '-' || count(*)::text from desk.events where org_id=$1`, a.Org).Scan(&seq)
	})
	return seq, err
}

type AccountInput struct {
	Name  string `json:"name"`
	Venue string `json:"venue"`
	Owner string `json:"owner_id"`
}

func (s *Store) AddAccount(ctx context.Context, a Scope, in AccountInput) (string, error) {
	if a.Role != "master" {
		return "", ErrDenied
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len([]rune(in.Name)) > 80 || venues[in.Venue] == nil {
		return "", ErrInvalid
	}
	if in.Owner != "" {
		if _, err := uuid.Parse(in.Owner); err != nil {
			return "", ErrInvalid
		}
	} else if s.mode != "demo" {
		return "", ErrInvalid
	}
	var id string
	err := s.with(ctx, a, func(tx pgx.Tx) error {
		if in.Owner != "" {
			var valid bool
			if err := tx.QueryRow(ctx, `select exists(select from desk.memberships where org_id=$1 and user_id=$2 and role='client')`, a.Org, in.Owner).Scan(&valid); err != nil {
				return err
			}
			if !valid {
				return ErrInvalid
			}
		}
		if err := tx.QueryRow(ctx, `insert into desk.accounts(org_id,name,venue,owner_id) values($1,$2,$3,nullif($4,'')::uuid) returning id::text`,
			a.Org, in.Name, in.Venue, in.Owner).Scan(&id); err != nil {
			return err
		}
		return event(ctx, tx, a, "account.created", id, nil)
	})
	return id, err
}

type AccountPatch struct {
	Enabled        *bool   `json:"enabled"`
	Connected      *bool   `json:"connected"`
	Authorized     *bool   `json:"authorized"`
	CopyBuy        *bool   `json:"copy_buy"`
	CopySell       *bool   `json:"copy_sell"`
	CopyExit       *bool   `json:"copy_exit"`
	MaxQty         *string `json:"max_qty"`
	MaxNotional    *string `json:"max_notional"`
	MaxExposure    *string `json:"max_exposure"`
	MaxDailyLoss   *string `json:"max_daily_loss"`
	MaxDailyTrades *int    `json:"max_daily_trades"`
	MaxPositions   *int    `json:"max_positions"`
	Multiplier     *string `json:"multiplier"`
	Allocation     *string `json:"allocation"`
}

func (s *Store) ChangeAccount(ctx context.Context, a Scope, id string, patch AccountPatch) error {
	if a.Role != "master" && a.Role != "client" {
		return ErrDenied
	}
	if _, err := uuid.Parse(id); err != nil {
		return ErrInvalid
	}
	var changes []string
	args := []any{a.Org, id}
	add := func(key string, value any, cast string) {
		args = append(args, value)
		changes = append(changes, fmt.Sprintf("%s=$%d%s", key, len(args), cast))
	}
	for _, f := range []struct {
		name    string
		value   *bool
		allowed bool
	}{
		{"enabled", patch.Enabled, true}, {"connected", patch.Connected, a.Role == "client" || s.mode == "demo"},
		{"authorized", patch.Authorized, a.Role == "client"}, {"copy_buy", patch.CopyBuy, a.Role == "master"},
		{"copy_sell", patch.CopySell, a.Role == "master"}, {"copy_exit", patch.CopyExit, a.Role == "master"},
	} {
		if f.value == nil {
			continue
		}
		if !f.allowed {
			return ErrDenied
		}
		add(f.name, *f.value, "")
	}
	for _, f := range []struct {
		name  string
		value *string
	}{
		{"max_qty", patch.MaxQty}, {"max_notional", patch.MaxNotional}, {"max_exposure", patch.MaxExposure},
		{"max_daily_loss", patch.MaxDailyLoss}, {"multiplier", patch.Multiplier}, {"allocation", patch.Allocation},
	} {
		if f.value == nil {
			continue
		}
		if a.Role != "master" {
			return ErrDenied
		}
		n, err := amount(*f.value, 6)
		if err != nil || f.name == "allocation" && n.GreaterThan(decimal.NewFromInt(100)) {
			return ErrInvalid
		}
		add(f.name, n.String(), "::text::numeric")
	}
	for _, f := range []struct {
		name  string
		value *int
	}{{"max_daily_trades", patch.MaxDailyTrades}, {"max_positions", patch.MaxPositions}} {
		if f.value == nil {
			continue
		}
		if a.Role != "master" {
			return ErrDenied
		}
		if *f.value < 1 || *f.value > 10000 {
			return ErrInvalid
		}
		add(f.name, *f.value, "")
	}
	if len(changes) == 0 {
		return ErrInvalid
	}
	return s.with(ctx, a, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `update desk.accounts set `+strings.Join(changes, ",")+`,updated_at=clock_timestamp() where org_id=$1 and id=$2`, args...)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrMissing
		}
		payload, err := json.Marshal(patch)
		if err != nil {
			return err
		}
		return event(ctx, tx, a, "account.updated", id, map[string]any{"patch": json.RawMessage(payload)})
	})
}

func (s *Store) Stop(ctx context.Context, a Scope, venue string, stop bool) error {
	if a.Role != "master" {
		return ErrDenied
	}
	if venue != "" && venues[venue] == nil {
		return ErrInvalid
	}
	return s.with(ctx, a, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended($1,701))`, a.Org); err != nil {
			return err
		}
		var err error
		if venue == "" {
			_, err = tx.Exec(ctx, `update desk.organizations set stopped=$2 where id=$1`, a.Org, stop)
		} else {
			_, err = tx.Exec(ctx, `insert into desk.venue_stops(org_id,venue,stopped) values($1,$2,$3)
   on conflict(org_id,venue) do update set stopped=excluded.stopped`, a.Org, venue, stop)
		}
		if err != nil {
			return err
		}
		if stop {
			if venue == "" && a.Mode == "paper" {
				if _, err = tx.Exec(ctx, `update desk.shark_live_settings set enabled=false,revision=gen_random_uuid(),
                   updated_at=clock_timestamp() where org_id=$1 and enabled`, a.Org); err != nil {
					return err
				}
			}
			reason := "Workspace emergency stop"
			if venue != "" {
				reason = "Venue stopped"
			}
			_, err = tx.Exec(ctx, `with stopped as (
      update desk.jobs j set state='REJECTED',reason=$3,finished_at=clock_timestamp()
      where j.org_id=$1 and j.state='QUEUED' and ($2='' or exists (
        select from desk.accounts a where a.org_id=j.org_id and a.id=j.account_id and a.venue=$2
      )) returning j.id,j.account_id
    )
    insert into desk.events(org_id,account_id,actor_id,kind,details)
    select $1,account_id,$4,'execution.REJECTED',jsonb_build_object('job_id',id,'reason',$3::text) from stopped`, a.Org, venue, reason, a.User)
			if err != nil {
				return err
			}
		}
		return event(ctx, tx, a, "risk.stop", "", map[string]any{"venue": venue, "stopped": stop})
	})
}

func IsMissing(err error) bool { return errors.Is(err, ErrMissing) || errors.Is(err, pgx.ErrNoRows) }
