package trade

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

type paperResult struct {
	quantity decimal.Decimal
	outcome  string
}

type paperVenue interface {
	Simulate(Command, decimal.Decimal, decimal.Decimal, string) paperResult
}

type simulatedVenue struct{}

func (simulatedVenue) Simulate(c Command, qty, price decimal.Decimal, scenario string) paperResult {
	if c.OrderType == "LIMIT" {
		limit := decimal.RequireFromString(c.LimitPrice)
		if c.Side == "BUY" && price.GreaterThan(limit) || c.Side != "BUY" && price.LessThan(limit) {
			return paperResult{outcome: "cancelled"}
		}
	}
	if scenario == "partial" {
		filled := qty.Div(decimal.NewFromInt(2)).Truncate(6)
		if filled.IsPositive() {
			return paperResult{filled, "partial"}
		}
	}
	return paperResult{qty, "filled"}
}

var venues = map[string]paperVenue{"Atlas Paper": simulatedVenue{}, "Meridian Paper": simulatedVenue{}}

func (s *Store) Workers(ctx context.Context, count int, logger *slog.Logger) func() {
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	for i := 0; i < count; i++ {
		wg.Go(func() {
			timer := time.NewTimer(0)
			defer timer.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-timer.C:
				}
				err := s.cycle(ctx)
				if err != nil && ctx.Err() == nil {
					logger.Error("execution cycle failed", "error", err)
				}
				delay := 100 * time.Millisecond
				if err != nil {
					delay = time.Second
				}
				timer.Reset(delay)
			}
		})
	}
	return func() { cancel(); wg.Wait() }
}

func (s *Store) cycle(ctx context.Context) error {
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
		a := Scope{Org: id, Role: "worker"}
		if err = s.with(ctx, a, func(tx pgx.Tx) error { return process(ctx, tx, a) }); err != nil {
			return err
		}
	}
	return nil
}

type job struct {
	id, account, state string
	command            Command
	qty, mark          decimal.Decimal
}

func process(ctx context.Context, tx pgx.Tx, a Scope) error {
	if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock_shared(hashtextextended($1,701))`, a.Org); err != nil {
		return err
	}
	var j job
	err := tx.QueryRow(ctx, `select j.id::text,j.account_id::text,j.state,j.pair,j.strategy,j.side,j.order_type,j.sizing,
 j.requested::text,coalesce(j.limit_price::text,''),j.qty::text,j.reference_price::text
 from desk.accounts a
 cross join lateral (
  select * from desk.jobs w where w.org_id=a.org_id and w.account_id=a.id
  and w.state in ('QUEUED','ACCEPTED','UNKNOWN','PARTIALLY_FILLED','RECONCILIATION_REQUIRED')
  order by case when w.state='QUEUED' then 1 else 0 end,w.created_at,w.id limit 1
 ) j
 where a.org_id=$1 and j.run_after<=clock_timestamp() and j.state<>'RECONCILIATION_REQUIRED'
 order by j.run_after,j.created_at,j.id limit 1 for no key update of a skip locked`, a.Org).
		Scan(&j.id, &j.account, &j.state, &j.command.Pair, &j.command.Strategy, &j.command.Side, &j.command.OrderType, &j.command.Sizing,
			&j.command.Quantity, &j.command.LimitPrice, &j.qty, &j.mark)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if j.state == "QUEUED" {
		return submitPaper(ctx, tx, a, &j)
	}
	if j.state == "PARTIALLY_FILLED" {
		return transition(ctx, tx, a, &j, "CANCELLED", "Immediate-or-cancel remainder")
	}
	return reconcile(ctx, tx, a, &j)
}

func transition(ctx context.Context, tx pgx.Tx, a Scope, j *job, next, reason string) error {
	if !TransitionAllowed(j.state, next) {
		return errors.New("invalid execution state transition")
	}
	tag, err := tx.Exec(ctx, `update desk.jobs set state=$3,reason=$4,
 started_at=case when $3='VALIDATING' then clock_timestamp() else started_at end,
 submitted_at=case when $3='SUBMITTING' then clock_timestamp() else submitted_at end,
 acknowledged_at=case when $3='ACCEPTED' then clock_timestamp() else acknowledged_at end,
 finished_at=case when $3 in ('FILLED','REJECTED','CANCELLED','RECONCILIATION_REQUIRED') then clock_timestamp() else finished_at end,
 run_after=clock_timestamp()+case when $3 in ('UNKNOWN','ACCEPTED','PARTIALLY_FILLED') then interval '300 milliseconds' else interval '0' end
 where org_id=$1 and id=$2 and state=$5`, a.Org, j.id, next, reason, j.state)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errors.New("execution state changed")
	}
	j.state = next
	return event(ctx, tx, a, "execution."+next, j.account, map[string]any{"job_id": j.id, "reason": reason})
}

func submitPaper(ctx context.Context, tx pgx.Tx, a Scope, j *job) error {
	if err := transition(ctx, tx, a, j, "VALIDATING", ""); err != nil {
		return err
	}
	var stopped bool
	if err := tx.QueryRow(ctx, `select stopped from desk.organizations where id=$1`, a.Org).Scan(&stopped); err != nil {
		return err
	}
	if stopped {
		return transition(ctx, tx, a, j, "REJECTED", "Workspace emergency stop")
	}
	t, r, err := risk(ctx, tx, a.Org, j.account, j.command)
	if err != nil {
		return err
	}
	if t.Reason != "" {
		return transition(ctx, tx, a, j, "REJECTED", t.Reason)
	}
	if !t.Quantity.Equal(j.qty) {
		return transition(ctx, tx, a, j, "REJECTED", "Quantity changed since command acceptance. Preview again.")
	}
	if err = transition(ctx, tx, a, j, "SUBMITTING", ""); err != nil {
		return err
	}
	if r.scenario == "reject" {
		return transition(ctx, tx, a, j, "REJECTED", "Simulated venue rejection")
	}
	venue := venues[r.venue]
	if venue == nil {
		return errors.New("unsupported simulated venue")
	}
	result := venue.Simulate(j.command, j.qty, j.mark, r.scenario)
	_, err = tx.Exec(ctx, `insert into desk.venue_orders(org_id,job_id,account_id,qty,price,outcome,observed_at)
  values($1,$2,$3,$4::text::numeric,$5::text::numeric,$6,clock_timestamp())`, a.Org, j.id, j.account, result.quantity.String(), j.mark.String(), result.outcome)
	if err != nil {
		return err
	}
	if r.scenario == "timeout" {
		return transition(ctx, tx, a, j, "UNKNOWN", "Simulated acknowledgement timeout")
	}
	return transition(ctx, tx, a, j, "ACCEPTED", "")
}

func reconcile(ctx context.Context, tx pgx.Tx, a Scope, j *job) error {
	var qty, price decimal.Decimal
	var outcome string
	var observed time.Time
	err := tx.QueryRow(ctx, `select qty::text,price::text,outcome,observed_at from desk.venue_orders where org_id=$1 and job_id=$2`, a.Org, j.id).
		Scan(&qty, &price, &outcome, &observed)
	if errors.Is(err, pgx.ErrNoRows) {
		return transition(ctx, tx, a, j, "RECONCILIATION_REQUIRED", "Venue evidence unavailable")
	}
	if err != nil {
		return err
	}
	if outcome == "cancelled" {
		return transition(ctx, tx, a, j, "CANCELLED", "Limit price not reached")
	}
	p, err := position(ctx, tx, a.Org, j.account, j.command.Pair, j.command.Strategy)
	if err != nil {
		return err
	}
	if !qty.IsPositive() || qty.GreaterThan(j.qty) || j.command.Side != "BUY" && qty.GreaterThan(p.Qty) {
		return transition(ctx, tx, a, j, "RECONCILIATION_REQUIRED", "Fill quantity cannot reconcile against managed exposure")
	}
	p, delta, fee, realized := ApplyFill(p, j.command.Side, qty, price)
	tag, err := tx.Exec(ctx, `insert into desk.fills(org_id,job_id,account_id,sequence,qty,price,fee,realized,ts)
  values($1,$2,$3,1,$4::text::numeric,$5::text::numeric,$6::text::numeric,$7::text::numeric,$8) on conflict do nothing`,
		a.Org, j.id, j.account, qty.String(), price.String(), fee.String(), realized.String(), observed)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return transition(ctx, tx, a, j, "RECONCILIATION_REQUIRED", "Fill already posted")
	}
	_, err = tx.Exec(ctx, `insert into desk.positions(org_id,account_id,pair,strategy,qty,cost) values($1,$2,$3,$4,$5::text::numeric,$6::text::numeric)
 on conflict(org_id,account_id,pair,strategy) do update set qty=excluded.qty,cost=excluded.cost`,
		a.Org, j.account, j.command.Pair, j.command.Strategy, p.Qty.String(), p.Cost.String())
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `update desk.accounts set balance=balance+$3::text::numeric,updated_at=clock_timestamp() where org_id=$1 and id=$2`, a.Org, j.account, delta.String())
	if err != nil {
		return err
	}
	if outcome == "partial" {
		return transition(ctx, tx, a, j, "PARTIALLY_FILLED", "")
	}
	return transition(ctx, tx, a, j, "FILLED", "")
}
