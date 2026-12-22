package trade

import (
	"context"
	"encoding/json"
	"time"

	"github.com/jackc/pgx/v5"
)

func (s *Store) BatchTiming(ctx context.Context, a Scope, id string) (json.RawMessage, error) {
	if a.Role != "master" {
		return nil, ErrDenied
	}
	if !validRevision(id) {
		return nil, ErrInvalid
	}
	var data json.RawMessage
	err := s.with(ctx, a, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select jsonb_build_object(
			'created_at',c.created_at,'targets',count(*),
			'submitted',count(j.submitted_at),'first_submitted_at',min(j.submitted_at),
			'last_submitted_at',max(j.submitted_at),
			'first_dispatch_ms',round(extract(epoch from min(j.submitted_at)-c.created_at)*1000,2),
			'distribution_ms',case when count(j.submitted_at)>1 then
				round(extract(epoch from max(j.submitted_at)-min(j.submitted_at))*1000,2) end,
			'needs_review',count(*) filter(where j.state in ('UNKNOWN','RECONCILIATION_REQUIRED')),
			'rejected',count(*) filter(where j.state in ('REJECTED','FAILED'))
		) from desk.commands c join desk.jobs j on (j.org_id,j.cmd_id)=(c.org_id,c.id)
		where c.org_id=$1 and c.id=$2 group by c.created_at`, a.Org, id).Scan(&data)
	})
	return data, err
}

func (s *Store) FillReport(ctx context.Context, a Scope, from, to time.Time, account string) (json.RawMessage, error) {
	if a.Role != "master" && a.Role != "client" {
		return nil, ErrDenied
	}
	if !from.Before(to) || to.Sub(from) > 31*24*time.Hour || (account != "" && !validRevision(account)) {
		return nil, ErrInvalid
	}
	var data json.RawMessage
	err := s.with(ctx, a, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `with ledger as (
			select f.account_id,a.name,j.pair,date_trunc('hour',f.ts,'UTC') as hour,f.realized,f.fee
			from desk.fills f join desk.jobs j on (f.org_id,f.job_id)=(j.org_id,j.id)
			join desk.accounts a on (f.org_id,f.account_id)=(a.org_id,a.id)
			where f.org_id=$1 and f.ts >= $2 and f.ts < $3
				and ($4::uuid is null or f.account_id=$4)
		), grouped as (
			select case when grouping(account_id)=0 then 'client' when grouping(pair)=0 then 'market'
				when grouping(hour)=0 then 'hour' else 'total' end as dimension,
				account_id,name,pair,hour,count(*) as fills,
				coalesce(sum(realized) filter(where realized>0),0)::text as gains,
				coalesce(sum(realized) filter(where realized<0),0)::text as losses,
				coalesce(sum(realized),0)::text as realized,coalesce(sum(fee),0)::text as fees
			from ledger group by grouping sets ((),(account_id,name),(pair),(hour))
		) select jsonb_agg(to_jsonb(grouped) order by dimension,name,account_id,pair,hour) from grouped`,
			a.Org, from, to, nullableAccount(account)).Scan(&data)
	})
	return data, err
}

func nullableAccount(account string) any {
	if account == "" {
		return nil
	}
	return account
}

func (s *Store) LatencyProfile(ctx context.Context, a Scope) (json.RawMessage, error) {
	if a.Role != "master" && a.Role != "client" {
		return nil, ErrDenied
	}
	var data json.RawMessage
	err := s.with(ctx, a, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `with attempts as (
			select j.cmd_id,j.side,j.created_at,j.started_at,j.submitted_at,j.acknowledged_at,
				(select min(f.ts) from desk.fills f where (f.org_id,f.job_id)=(j.org_id,j.id)) first_fill
			from desk.jobs j where j.org_id=$1 and j.created_at >= now()-interval '24 hours'
		), batches as (
			select max(submitted_at)-min(submitted_at) elapsed from attempts
			where submitted_at is not null and $2='master' group by cmd_id having count(*)>1
		), measurements as (
			select m.metric,round(extract(epoch from m.elapsed)*1000,2) as ms
			from attempts cross join lateral (values
				('queue',started_at-created_at),('ack',acknowledged_at-submitted_at),
				('fill',first_fill-submitted_at),
				('exit',case when side='EXIT' then first_fill-created_at end)
			) m(metric,elapsed) where m.elapsed >= interval '0'
			union all select 'distribution',round(extract(epoch from elapsed)*1000,2) from batches
		), profiles as (
			select labels.metric,count(ms) samples,round(avg(ms),2) mean,
				percentile_disc(array(select n/100.0 from generate_series(1,100) n order by n))
					within group(order by ms) filter(where ms is not null) as percentiles
			from (values ('queue'),('ack'),('fill'),('exit'),('distribution')) labels(metric)
			left join measurements using(metric)
			where labels.metric<>'distribution' or $2='master'
			group by labels.metric
		) select jsonb_agg(to_jsonb(profiles)) from profiles`, a.Org, a.Role).Scan(&data)
	})
	return data, err
}
