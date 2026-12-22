package trade

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

type Delivery struct {
	Org      string
	Day      string `json:"report_day"`
	Channel  string `json:"channel"`
	Fills    int64  `json:"fills"`
	Realized string `json:"realized"`
	Fees     string `json:"fees"`
}

// ScheduleDaily creates one consolidated report per reporting day. Outbound
// channels are explicitly supplied for a single authorized paper workspace.
func (s *Store) ScheduleDaily(ctx context.Context, deliveryOrg string, channels []string) error {
	var orgs []string
	err := s.with(ctx, Scope{Role: "worker"}, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select id::text from desk.organizations where mode=$1 order by id`, s.mode)
		if err != nil {
			return err
		}
		orgs, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		return err
	}
	for _, id := range orgs {
		actor := Scope{Org: id, Role: "worker"}
		err = s.with(ctx, actor, func(tx pgx.Tx) error {
			var day string
			if err := tx.QueryRow(ctx, `select ((now() at time zone 'Asia/Kolkata')::date-1)::text`).Scan(&day); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `insert into desk.report_runs(org_id,report_day,fills,realized,fees)
     select $1,$2::text::date,count(*),coalesce(sum(realized),0),coalesce(sum(fee),0)
     from desk.fills where org_id=$1 and ts >= ($2::text::date::timestamp at time zone 'Asia/Kolkata')
       and ts < (($2::text::date+1)::timestamp at time zone 'Asia/Kolkata')
     on conflict do nothing`, id, day)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 1 {
				if err = event(ctx, tx, actor, "report.ready", "", map[string]any{"report_day": day}); err != nil {
					return err
				}
			}
			if id != deliveryOrg || s.mode != "paper" {
				return nil
			}
			for _, channel := range channels {
				_, err = tx.Exec(ctx, `insert into desk.deliveries(org_id,report_day,channel) values($1,$2::text::date,$3) on conflict do nothing`, id, day, channel)
				if err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) ReserveDelivery(ctx context.Context, org string, channels []string) (Delivery, error) {
	if s.mode != "paper" {
		return Delivery{}, ErrDenied
	}
	d := Delivery{Org: org}
	err := s.with(ctx, Scope{Org: org, Role: "worker"}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update desk.deliveries set status='UNKNOWN',updated_at=clock_timestamp()
    where org_id=$1 and status='SENDING' and updated_at<clock_timestamp()-interval '2 minutes'`, org)
		if err != nil {
			return err
		}
		return tx.QueryRow(ctx, `with claimed as (
    select org_id,report_day,channel from desk.deliveries where org_id=$1 and status='QUEUED' and channel=any($2::text[])
    order by report_day,channel limit 1 for update skip locked
   ), started as (
    update desk.deliveries d set status='SENDING',updated_at=clock_timestamp() from claimed c
    where (d.org_id,d.report_day,d.channel)=(c.org_id,c.report_day,c.channel) returning d.org_id,d.report_day,d.channel
   ) select s.report_day::text,s.channel,r.fills,r.realized::text,r.fees::text from started s join desk.report_runs r using(org_id,report_day)`,
			org, channels).Scan(&d.Day, &d.Channel, &d.Fills, &d.Realized, &d.Fees)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Delivery{}, nil
	}
	return d, err
}

func (s *Store) FinishDelivery(ctx context.Context, d Delivery, status, providerID string) error {
	if s.mode != "paper" {
		return ErrDenied
	}
	return s.with(ctx, Scope{Org: d.Org, Role: "worker"}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `update desk.deliveries set status=$4,provider_id=nullif($5,''),updated_at=clock_timestamp()
    where org_id=$1 and report_day=$2::text::date and channel=$3 and status='SENDING'`, d.Org, d.Day, d.Channel, status, providerID)
		return err
	})
}
