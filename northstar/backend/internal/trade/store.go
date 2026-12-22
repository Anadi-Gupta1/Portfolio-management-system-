package trade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

const DemoOrg = "00000000-0000-4000-8000-000000000001"
const DemoMaster = "00000000-0000-4000-8000-000000000002"
const DemoClient = "00000000-0000-4000-8000-000000000003"

type Store struct {
	db   *pgxpool.Pool
	mode string
}

func Open(ctx context.Context, dsn, mode string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	cfg.MaxConns = 18
	cfg.ConnConfig.RuntimeParams["timezone"] = "UTC"
	cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		_, err := c.Exec(ctx, `set role desk_app`)
		return err
	}
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if err = db.Ping(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db, mode: mode}, nil
}

func (s *Store) Close()                         { s.db.Close() }
func (s *Store) Ping(ctx context.Context) error { return s.db.Ping(ctx) }

func (s *Store) with(ctx context.Context, a Scope, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `select set_config('desk.org',$1,true), set_config('desk.user',$2,true),
   set_config('desk.role',$3,true),set_config('desk.mode',$4,true),set_config('statement_timeout','5000',true)`, a.Org, a.User, a.Role, s.mode)
		if err != nil {
			return err
		}
		return fn(tx)
	})
}

func (s *Store) Memberships(ctx context.Context, user string) ([]Scope, error) {
	scopes := []Scope{}
	err := s.with(ctx, Scope{User: user}, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select org_id::text,role from desk.memberships order by org_id`)
		if err != nil {
			return err
		}
		memberships, err := pgx.CollectRows(rows, pgx.RowToStructByPos[struct{ Org, Role string }])
		if err != nil {
			return err
		}
		for _, m := range memberships {
			_, err := tx.Exec(ctx, `select set_config('desk.org',$1,true)`, m.Org)
			if err != nil {
				return err
			}
			a := Scope{Org: m.Org, Role: m.Role, User: user}
			err = tx.QueryRow(ctx, `select name,mode from desk.organizations where id=$1`, m.Org).Scan(&a.Name, &a.Mode)
			if err != nil {
				return err
			}
			if a.Mode == s.mode {
				scopes = append(scopes, a)
			}
		}
		return nil
	})
	return scopes, err
}

type Target struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Venue     string          `json:"venue"`
	Quantity  decimal.Decimal `json:"quantity"`
	Estimated decimal.Decimal `json:"estimated"`
	Reason    string          `json:"reason"`
}

type accountRisk struct {
	name, venue, scenario                                                        string
	authorized, connected, enabled, buy, sell, exit, stopped                     bool
	balance, maxQty, maxValue, maxExposure, maxDailyLoss, multiplier, allocation decimal.Decimal
	maxDailyTrades, maxPositions                                                 int
}

func position(ctx context.Context, tx pgx.Tx, org, id, pair, strategy string) (Position, error) {
	var p Position
	err := tx.QueryRow(ctx, `select qty::text,cost::text from desk.positions where org_id=$1 and account_id=$2 and pair=$3 and strategy=$4`, org, id, pair, strategy).Scan(&p.Qty, &p.Cost)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, nil
	}
	return p, err
}

func risk(ctx context.Context, tx pgx.Tx, org, id string, c Command) (Target, accountRisk, error) {
	t := Target{ID: id}
	var a accountRisk
	err := tx.QueryRow(ctx, `select a.name,a.venue,a.scenario,a.authorized,a.connected,a.enabled,a.copy_buy,a.copy_sell,a.copy_exit,
 coalesce(v.stopped,false),a.balance::text,a.max_qty::text,a.max_notional::text,a.max_exposure::text,a.max_daily_loss::text,
 a.multiplier::text,a.allocation::text,a.max_daily_trades,a.max_positions
 from desk.accounts a left join desk.venue_stops v on v.org_id=a.org_id and v.venue=a.venue where a.org_id=$1 and a.id=$2`, org, id).
		Scan(&a.name, &a.venue, &a.scenario, &a.authorized, &a.connected, &a.enabled, &a.buy, &a.sell, &a.exit,
			&a.stopped, &a.balance, &a.maxQty, &a.maxValue, &a.maxExposure, &a.maxDailyLoss, &a.multiplier, &a.allocation, &a.maxDailyTrades, &a.maxPositions)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, a, ErrMissing
	}
	if err != nil {
		return t, a, err
	}
	t.Name, t.Venue = a.name, a.venue
	p, err := position(ctx, tx, org, id, c.Pair, c.Strategy)
	if err != nil {
		return t, a, err
	}
	mark := reference[c.Pair]
	qty := decimal.RequireFromString(c.Quantity)
	switch {
	case c.Side == "EXIT":
		qty = p.Qty
	case c.Sizing == "multiplier":
		qty = qty.Mul(a.multiplier).Truncate(6)
	case c.Sizing == "allocation":
		qty = a.balance.Mul(a.allocation).DivRound(decimal.NewFromInt(100).Mul(mark).Mul(decimal.NewFromInt(1).Add(feeRate)), 24).Truncate(6)
	}
	t.Quantity, t.Estimated = qty, qty.Mul(mark).Round(12)
	var daily, exposure decimal.Decimal
	var today, open int
	err = tx.QueryRow(ctx, `select count(distinct job_id),coalesce(sum(realized),0)::text from desk.fills
 where org_id=$1 and account_id=$2 and ts>=date_trunc('day',now(),'Asia/Kolkata')`, org, id).Scan(&today, &daily)
	if err != nil {
		return t, a, err
	}
	err = tx.QueryRow(ctx, `select count(*),coalesce(sum(greatest(cost,qty*case pair when 'BTC/USDT' then $3::text::numeric
 when 'ETH/USDT' then $4::text::numeric else $5::text::numeric end)),0)::text from desk.positions where org_id=$1 and account_id=$2 and qty>0`,
		org, id, reference["BTC/USDT"].String(), reference["ETH/USDT"].String(), reference["SOL/USDT"].String()).Scan(&open, &exposure)
	if err != nil {
		return t, a, err
	}
	switch {
	case !a.authorized:
		t.Reason = "Client consent required"
	case !a.connected:
		t.Reason = "Exchange disconnected"
	case !a.enabled:
		t.Reason = "Account paused"
	case a.stopped:
		t.Reason = "Venue stopped"
	case c.Side == "BUY" && !a.buy || c.Side == "SELL" && !a.sell || c.Side == "EXIT" && !a.exit:
		t.Reason = "Instruction disabled"
	case !qty.IsPositive():
		t.Reason = "No eligible quantity"
	case c.Side != "BUY" && qty.GreaterThan(p.Qty):
		t.Reason = "Insufficient managed position"
	case qty.GreaterThan(a.maxQty):
		t.Reason = "Maximum order quantity"
	case t.Estimated.GreaterThan(a.maxValue):
		t.Reason = "Maximum order value"
	case t.Estimated.LessThan(decimal.NewFromInt(5)):
		t.Reason = "Minimum 5 USDT order value"
	case c.Side == "BUY" && daily.LessThanOrEqual(a.maxDailyLoss.Neg()):
		t.Reason = "Daily loss limit"
	case c.Side == "BUY" && today >= a.maxDailyTrades:
		t.Reason = "Daily trade limit"
	case c.Side == "BUY" && p.Qty.IsZero() && open >= a.maxPositions:
		t.Reason = "Maximum open positions"
	case c.Side == "BUY" && exposure.Add(t.Estimated).GreaterThan(a.maxExposure):
		t.Reason = "Maximum exposure"
	case c.Side == "BUY" && t.Estimated.Mul(decimal.NewFromInt(1).Add(feeRate)).GreaterThan(a.balance):
		t.Reason = "Insufficient quote balance"
	}
	if c.OrderType == "LIMIT" && t.Reason == "" {
		limit := decimal.RequireFromString(c.LimitPrice)
		if limit.Sub(mark).Abs().GreaterThan(mark.Mul(decimal.RequireFromString("0.10"))) {
			t.Reason = "Limit price exceeds 10% deviation"
		}
	}
	return t, a, nil
}

func targets(ctx context.Context, tx pgx.Tx, a Scope, c Command) ([]Target, error) {
	var stopped bool
	if err := tx.QueryRow(ctx, `select stopped from desk.organizations where id=$1`, a.Org).Scan(&stopped); err != nil {
		return nil, err
	}
	result := make([]Target, 0, len(c.Accounts))
	for _, id := range c.Accounts {
		target, _, err := risk(ctx, tx, a.Org, id, c)
		if err != nil {
			return nil, err
		}
		if stopped {
			target.Reason = "Workspace emergency stop"
		}
		result = append(result, target)
	}
	return result, nil
}

func (s *Store) Preview(ctx context.Context, a Scope, c Command) ([]Target, error) {
	if a.Role != "master" {
		return nil, ErrDenied
	}
	c, err := c.validate()
	if err != nil {
		return nil, err
	}
	var result []Target
	err = s.with(ctx, a, func(tx pgx.Tx) error {
		result, err = targets(ctx, tx, a, c)
		return err
	})
	return result, err
}

func (s *Store) Submit(ctx context.Context, a Scope, c Command, key string, expected []Target) (string, error) {
	if a.Role != "master" {
		return "", ErrDenied
	}
	c, err := c.validate()
	if err != nil {
		return "", err
	}
	if _, err = uuid.Parse(key); err != nil {
		return "", ErrInvalid
	}
	body, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	var id string
	err = s.with(ctx, a, func(tx pgx.Tx) error {
		var stopped bool
		// Serialize command acceptance against emergency-stop writes.
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock_shared(hashtextextended($1,701))`, a.Org); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `select stopped from desk.organizations where id=$1`, a.Org).Scan(&stopped); err != nil {
			return err
		}
		err := tx.QueryRow(ctx, `insert into desk.commands(org_id,created_by,idem_key,request) values ($1,$2,$3,$4::jsonb)
   on conflict (org_id,created_by,idem_key) do nothing returning id::text`, a.Org, a.User, key, string(body)).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			var same bool
			err = tx.QueryRow(ctx, `select id::text,request=$4::jsonb from desk.commands where org_id=$1 and created_by=$2 and idem_key=$3`, a.Org, a.User, key, string(body)).Scan(&id, &same)
			if err != nil {
				return err
			}
			if !same {
				return ErrConflict
			}
			return nil
		}
		if err != nil {
			return err
		}
		if stopped {
			return ErrStopped
		}
		ts, err := targets(ctx, tx, a, c)
		if err != nil {
			return err
		}
		if len(expected) != len(ts) {
			return ErrPreviewChanged
		}
		for i, target := range ts {
			if target.ID != expected[i].ID || target.Reason != expected[i].Reason || !target.Quantity.Equal(expected[i].Quantity) {
				return ErrPreviewChanged
			}
		}

		var limit any
		if c.LimitPrice != "" {
			limit = c.LimitPrice
		}
		for _, t := range ts {
			state := "QUEUED"
			if t.Reason != "" {
				state = "REJECTED"
			}
			_, err = tx.Exec(ctx, `insert into desk.jobs(org_id,cmd_id,account_id,pair,strategy,side,order_type,sizing,requested,qty,limit_price,reference_price,state,reason)
   values($1,$2,$3,$4,$5,$6,$7,$8,$9::text::numeric,$10::text::numeric,$11::text::numeric,$12::text::numeric,$13,$14)`,
				a.Org, id, t.ID, c.Pair, c.Strategy, c.Side, c.OrderType, c.Sizing, c.Quantity, t.Quantity.String(), limit, reference[c.Pair].String(), state, t.Reason)
			if err != nil {
				return err
			}
		}
		return event(ctx, tx, a, "command.created", "", map[string]any{"command_id": id, "targets": len(ts)})
	})
	return id, err
}

func event(ctx context.Context, tx pgx.Tx, a Scope, kind, account string, details map[string]any) error {
	data, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `insert into desk.events(org_id,account_id,actor_id,kind,details)
 values($1,nullif($2,'')::uuid,nullif($3,'')::uuid,$4,$5::jsonb)`, a.Org, account, a.User, kind, string(data))
	if err != nil {
		return fmt.Errorf("persist event %s: %w", kind, err)
	}
	return nil
}
