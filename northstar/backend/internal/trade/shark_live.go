package trade

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
	"northstar/internal/shark"
)

var (
	ErrLiveDisabled   = errors.New("live orders are disabled")
	ErrLiveUnresolved = errors.New("reconcile the unresolved Shark attempt first")
	ErrLiveBounds     = errors.New("order exceeds the configured contract or maximum quantity")
	ErrLiveNotReady   = errors.New("verify the Shark connection before enabling live trading")
	liveSymbol        = regexp.MustCompile(`^[A-Z0-9]{3,24}$`)
	liveDecimal       = regexp.MustCompile(`^[0-9]{1,18}(\.[0-9]{1,18})?$`)
)

type LiveVenue interface {
	Place(context.Context, shark.Order) (shark.Receipt, error)
	Lookup(context.Context, string) (shark.OrderStatus, error)
}

type liveVenueFactory func(key, secret string) (LiveVenue, error)

type SharkLive struct {
	connections *SharkConnections
	venue       liveVenueFactory
}

func NewSharkLive(connections *SharkConnections, factory liveVenueFactory) *SharkLive {
	if connections == nil {
		return nil
	}
	return &SharkLive{connections: connections, venue: factory}
}

type LiveSettings struct {
	Revision           string          `json:"revision"`
	ConnectionRevision string          `json:"connection_revision"`
	Symbol             string          `json:"symbol"`
	MaxQuantity        decimal.Decimal `json:"max_quantity"`
	Enabled            bool            `json:"enabled"`
}

type LiveStatus struct {
	Settings   *LiveSettings    `json:"settings"`
	Connection *SharkConnection `json:"connection"`
	Ready      bool             `json:"ready"`
	Stopped    bool             `json:"stopped"`
	Unresolved bool             `json:"unresolved"`
}

type EnableLiveInput struct {
	SettingsRevision   string `json:"settings_revision"`
	ConnectionRevision string `json:"connection_revision"`
	Symbol             string `json:"symbol"`
	MaxQuantity        string `json:"max_quantity"`
	Confirm            bool   `json:"confirm"`
}

type LiveOrderInput struct {
	RequestID        string `json:"request_id"`
	SettingsRevision string `json:"settings_revision"`
	Symbol           string `json:"symbol"`
	Side             string `json:"side"`
	Quantity         string `json:"quantity"`
	LimitPrice       string `json:"limit_price"`
	ReduceOnly       bool   `json:"reduce_only"`
	Confirm          bool   `json:"confirm"`
}

type LiveOrder struct {
	ID                 string             `json:"request_id"`
	SettingsRevision   string             `json:"settings_revision"`
	ConnectionRevision string             `json:"connection_revision"`
	Terms              shark.Order        `json:"order"`
	State              string             `json:"state"`
	CreatedAt          time.Time          `json:"created_at"`
	ExchangeID         *string            `json:"exchange_id"`
	ExchangeStatus     *shark.OrderStatus `json:"exchange_status"`
}

const liveOrderFields = `request_id::text,settings_revision::text,connection_revision::text,order_body,state,created_at,exchange_id,exchange_status`

func scanLiveOrder(row pgx.Row, v *LiveOrder) error {
	return row.Scan(&v.ID, &v.SettingsRevision, &v.ConnectionRevision, &v.Terms, &v.State, &v.CreatedAt, &v.ExchangeID, &v.ExchangeStatus)
}

func (l *SharkLive) Status(ctx context.Context, a Scope) (LiveStatus, error) {
	var result LiveStatus
	if err := sharkScope(a); err != nil {
		return result, err
	}
	c := l.connections
	connection, err := c.Status(ctx, a)
	if err != nil {
		return result, err
	}
	result.Connection = connection
	err = c.store.with(ctx, a, func(tx pgx.Tx) error {
		result.Settings, err = readLiveSettings(ctx, tx, a.Org)
		if err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, `select stopped from desk.organizations where id=$1`, a.Org).Scan(&result.Stopped); err != nil {
			return err
		}
		result.Unresolved, err = liveUnresolved(ctx, tx, a.Org)
		return err
	})
	result.Ready = result.Settings != nil && result.Settings.Enabled && connection != nil &&
		connection.Revision == result.Settings.ConnectionRevision && connection.CheckStatus == "verified" && !result.Stopped && !result.Unresolved
	return result, err
}

func readLiveSettings(ctx context.Context, tx pgx.Tx, org string) (*LiveSettings, error) {
	var settings LiveSettings
	err := tx.QueryRow(ctx, `select revision::text,connection_revision::text,symbol,max_quantity::text,enabled
   from desk.shark_live_settings where org_id=$1`, org).
		Scan(&settings.Revision, &settings.ConnectionRevision, &settings.Symbol, &settings.MaxQuantity, &settings.Enabled)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &settings, nil
}

func liveUnresolved(ctx context.Context, tx pgx.Tx, org string) (bool, error) {
	var found bool
	err := tx.QueryRow(ctx, `select exists(select from desk.shark_live_orders where org_id=$1 and state in ('pending','unknown'))`, org).Scan(&found)
	return found, err
}

func liveLock(ctx context.Context, tx pgx.Tx, org string) error {
	_, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended($1,702))`, org)
	return err
}

func exactLiveNumber(s string) (decimal.Decimal, error) {
	if !liveDecimal.MatchString(s) {
		return decimal.Zero, ErrInvalid
	}
	value, err := decimal.NewFromString(s)
	if err != nil || !value.IsPositive() {
		return decimal.Zero, ErrInvalid
	}
	return value, nil
}

func (l *SharkLive) Enable(ctx context.Context, a Scope, input EnableLiveInput) error {
	if err := sharkScope(a); err != nil {
		return err
	}
	if !input.Confirm || !validRevision(input.ConnectionRevision) || !liveSymbol.MatchString(input.Symbol) ||
		(input.SettingsRevision != "" && !validRevision(input.SettingsRevision)) {
		return ErrInvalid
	}
	max, err := exactLiveNumber(input.MaxQuantity)
	if err != nil {
		return err
	}
	c := l.connections
	checked, err := c.Recheck(ctx, a, input.ConnectionRevision)
	if err != nil {
		return err
	}
	if checked.CheckStatus != "verified" {
		return ErrLiveNotReady
	}
	return c.store.with(ctx, a, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock_shared(hashtextextended($1,701))`, a.Org); err != nil {
			return err
		}
		var stopped bool
		if err := tx.QueryRow(ctx, `select stopped from desk.organizations where id=$1`, a.Org).Scan(&stopped); err != nil {
			return err
		}
		if stopped {
			return ErrStopped
		}
		if err := liveLock(ctx, tx, a.Org); err != nil {
			return err
		}
		settings, err := readLiveSettings(ctx, tx, a.Org)
		if err != nil {
			return err
		}
		if (settings == nil && input.SettingsRevision != "") || (settings != nil && settings.Revision != input.SettingsRevision) {
			return ErrSharkChanged
		}
		unresolved, err := liveUnresolved(ctx, tx, a.Org)
		if err != nil {
			return err
		}
		if unresolved {
			return ErrLiveUnresolved
		}
		var revision string
		err = tx.QueryRow(ctx, `select revision::text from desk.shark_connections where org_id=$1 and check_status='verified' for share`, a.Org).Scan(&revision)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && revision != checked.Revision {
			return ErrSharkChanged
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `insert into desk.shark_live_settings(org_id,connection_revision,symbol,max_quantity,enabled)
    values($1,$2,$3,$4::text::numeric,true) on conflict(org_id) do update set revision=gen_random_uuid(),
    connection_revision=excluded.connection_revision,symbol=excluded.symbol,max_quantity=excluded.max_quantity,
    enabled=true,updated_at=clock_timestamp()`, a.Org, revision, input.Symbol, max.String())
		if err != nil {
			return err
		}
		return event(ctx, tx, a, "shark.live_enabled", "", map[string]any{"symbol": input.Symbol, "max_quantity": max.String()})
	})
}

func (l *SharkLive) Disable(ctx context.Context, a Scope) error {
	if err := sharkScope(a); err != nil {
		return err
	}
	return l.connections.store.with(ctx, a, func(tx pgx.Tx) error {
		if err := liveLock(ctx, tx, a.Org); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `update desk.shark_live_settings set enabled=false,revision=gen_random_uuid(),updated_at=clock_timestamp() where org_id=$1`, a.Org)
		if err != nil {
			return err
		}
		return event(ctx, tx, a, "shark.live_disabled", "", nil)
	})
}

func (l *SharkLive) Orders(ctx context.Context, a Scope) ([]LiveOrder, error) {
	if err := sharkScope(a); err != nil {
		return nil, err
	}
	result := make([]LiveOrder, 0)
	err := l.connections.store.with(ctx, a, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select `+liveOrderFields+` from desk.shark_live_orders where org_id=$1
    order by (state in ('pending','unknown')) desc,created_at desc limit 50`, a.Org)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var order LiveOrder
			if err = scanLiveOrder(rows, &order); err != nil {
				return err
			}
			result = append(result, order)
		}
		return rows.Err()
	})
	return result, err
}

func (l *SharkLive) Submit(ctx context.Context, a Scope, in LiveOrderInput) (LiveOrder, error) {
	var record LiveOrder
	if err := sharkScope(a); err != nil {
		return record, err
	}
	if !in.Confirm || !validRevision(in.RequestID) || !validRevision(in.SettingsRevision) {
		return record, ErrInvalid
	}
	quantity, err := exactLiveNumber(in.Quantity)
	if err != nil {
		return record, err
	}
	price, err := exactLiveNumber(in.LimitPrice)
	if err != nil {
		return record, err
	}
	order := shark.Order{Symbol: in.Symbol, Side: in.Side, Kind: "LIMIT", Quantity: quantity, LimitPrice: price, ReduceOnly: in.ReduceOnly}
	reserved := false
	err = l.connections.store.with(ctx, a, func(tx pgx.Tx) error {
		if err := liveLock(ctx, tx, a.Org); err != nil {
			return err
		}
		err := scanLiveOrder(tx.QueryRow(ctx, `select `+liveOrderFields+` from desk.shark_live_orders
    where org_id=$1 and request_id=$2`, a.Org, in.RequestID), &record)
		if err == nil {
			if record.SettingsRevision != in.SettingsRevision || record.Terms.Symbol != order.Symbol || record.Terms.Side != order.Side ||
				!record.Terms.Quantity.Equal(quantity) || !record.Terms.LimitPrice.Equal(price) || record.Terms.ReduceOnly != order.ReduceOnly {
				return ErrConflict
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		settings, asset, err := activeLive(ctx, tx, a.Org, in.SettingsRevision)
		if err != nil {
			return err
		}
		if settings.Symbol != order.Symbol || quantity.GreaterThan(settings.MaxQuantity) {
			return ErrLiveBounds
		}
		order.MarginAsset = asset
		if order.Validate() != nil {
			return ErrInvalid
		}
		unresolved, err := liveUnresolved(ctx, tx, a.Org)
		if err != nil {
			return err
		}
		if unresolved {
			return ErrLiveUnresolved
		}
		if err = scanLiveOrder(tx.QueryRow(ctx, `insert into desk.shark_live_orders
    (org_id,request_id,settings_revision,connection_revision,user_id,order_body,state) values($1,$2,$3,$4,$5,$6,'pending')
     returning `+liveOrderFields, a.Org, in.RequestID, in.SettingsRevision, settings.ConnectionRevision, a.User, order), &record); err != nil {
			return err
		}
		reserved = true
		return event(ctx, tx, a, "shark.live_order_reserved", "", map[string]any{"request_id": in.RequestID, "symbol": in.Symbol})
	})
	if err != nil || !reserved {
		return record, err
	}
	return l.dispatch(ctx, a, record)
}

func activeLive(ctx context.Context, tx pgx.Tx, org, revision string) (*LiveSettings, string, error) {
	settings, err := readLiveSettings(ctx, tx, org)
	if err != nil {
		return nil, "", err
	}
	if settings == nil || !settings.Enabled || settings.Revision != revision {
		return nil, "", ErrLiveDisabled
	}
	var asset string
	err = tx.QueryRow(ctx, `select sc.margin_asset from desk.shark_connections sc
   join desk.organizations o on o.id=sc.org_id
   where sc.org_id=$1 and sc.revision=$2 and sc.check_status='verified' and not o.stopped
   for share of sc`, org, settings.ConnectionRevision).Scan(&asset)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", ErrLiveDisabled
	}
	return settings, asset, err
}

func (l *SharkLive) dispatch(request context.Context, a Scope, record LiveOrder) (LiveOrder, error) {
	// Preserve the exchange result even if the browser has stopped waiting.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(request), 15*time.Second)
	defer cancel()
	err := l.connections.store.with(ctx, a, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock_shared(hashtextextended($1,701))`, a.Org); err != nil {
			return err
		}
		if err := liveLock(ctx, tx, a.Org); err != nil {
			return err
		}
		var state string
		if err := tx.QueryRow(ctx, `select state from desk.shark_live_orders where org_id=$1 and request_id=$2`, a.Org, record.ID).Scan(&state); err != nil {
			return err
		}
		if state != "pending" {
			return ErrLiveUnresolved
		}
		record.State = "not_sent"
		_, _, err := activeLive(ctx, tx, a.Org, record.SettingsRevision)
		if err != nil && !errors.Is(err, ErrLiveDisabled) {
			return err
		}
		if err == nil && request.Err() == nil {
			venue, err := l.exchange(ctx, tx, a.Org, record.ConnectionRevision, record.Terms.MarginAsset)
			if err != nil {
				if !errors.Is(err, ErrSharkSealed) && !errors.Is(err, ErrSharkChanged) {
					return err
				}
			} else {
				receipt, placeErr := venue.Place(request, record.Terms)
				record.State = "unknown"
				if placeErr == nil && receipt.ClientOrderID != "" {
					record.State = "acknowledged"
					record.ExchangeID = &receipt.ClientOrderID
				}
			}
		}
		_, err = tx.Exec(ctx, `update desk.shark_live_orders set state=$3,exchange_id=$4,updated_at=clock_timestamp()
    where org_id=$1 and request_id=$2`, a.Org, record.ID, record.State, record.ExchangeID)
		if err != nil {
			return err
		}
		return event(ctx, tx, a, "shark.live_order_"+record.State, "", map[string]any{"request_id": record.ID})
	})
	return record, err
}

func (l *SharkLive) exchange(ctx context.Context, tx pgx.Tx, org, revision, asset string) (LiveVenue, error) {
	var data []byte
	err := tx.QueryRow(ctx, `select sealed_credentials from desk.shark_connections where org_id=$1 and revision=$2 and margin_asset=$3 for share`, org, revision, asset).Scan(&data)
	if err != nil {
		return nil, sharkConflict(err)
	}
	c := l.connections
	raw, err := c.cipher.Open(nil, nil, data, sharkBinding(org, revision, asset))
	if err != nil {
		return nil, ErrSharkSealed
	}
	defer clear(raw)
	var keys sharkCredentials
	if json.Unmarshal(raw, &keys) != nil {
		return nil, ErrSharkSealed
	}
	return l.venue(keys.Key, keys.Secret)
}

func (l *SharkLive) Refresh(ctx context.Context, a Scope, id string) (LiveOrder, error) {
	var record LiveOrder
	if err := sharkScope(a); err != nil {
		return record, err
	}
	if !validRevision(id) {
		return record, ErrInvalid
	}
	err := l.connections.store.with(ctx, a, func(tx pgx.Tx) error {
		if err := scanLiveOrder(tx.QueryRow(ctx, `select `+liveOrderFields+` from desk.shark_live_orders where org_id=$1 and request_id=$2`, a.Org, id), &record); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrMissing
			}
			return err
		}
		if record.ExchangeID == nil {
			return ErrLiveUnresolved
		}
		client, err := l.exchange(ctx, tx, a.Org, record.ConnectionRevision, record.Terms.MarginAsset)
		if err != nil {
			return err
		}
		status, err := client.Lookup(ctx, *record.ExchangeID)
		if err != nil || status.ClientOrderID != *record.ExchangeID || status.Symbol != record.Terms.Symbol || status.Side != record.Terms.Side {
			return ErrSharkUnavailable
		}
		_, err = tx.Exec(ctx, `update desk.shark_live_orders set exchange_status=$3,updated_at=clock_timestamp()
    where org_id=$1 and request_id=$2`, a.Org, id, status)
		if err == nil {
			record.ExchangeStatus = &status
		}
		return err
	})
	return record, err
}

func (l *SharkLive) Reviewed(ctx context.Context, a Scope, id string, confirm bool) error {
	if err := sharkScope(a); err != nil {
		return err
	}
	if !confirm || !validRevision(id) {
		return ErrInvalid
	}
	return l.connections.store.with(ctx, a, func(tx pgx.Tx) error {
		if err := liveLock(ctx, tx, a.Org); err != nil {
			return err
		}
		row, err := tx.Exec(ctx, `update desk.shark_live_orders set state='reviewed',updated_at=clock_timestamp()
    where org_id=$1 and request_id=$2 and (state='unknown' or state='pending' and created_at<now()-interval '30 seconds')`, a.Org, id)
		if err != nil {
			return err
		}
		if row.RowsAffected() != 1 {
			return ErrLiveUnresolved
		}
		return event(ctx, tx, a, "shark.live_operator_review", "", map[string]any{"request_id": id})
	})
}
