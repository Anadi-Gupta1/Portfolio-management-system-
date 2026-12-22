package trade

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

type SharkClientConnection struct {
	SharkConnection
	WalletBalance *string `json:"wallet_balance"`
	MarginBalance *string `json:"margin_balance"`
}

const clientWalletFields = sharkFields + `,wallet_balance::text,margin_balance::text`

func (c *SharkConnections) ClientStatus(ctx context.Context, a Scope, account string) (*SharkClientConnection, error) {
	if a.Mode != "paper" || a.Role != "master" && a.Role != "client" {
		return nil, ErrDenied
	}
	if !validRevision(account) {
		return nil, ErrInvalid
	}
	var info SharkClientConnection
	err := c.store.with(ctx, a, func(tx pgx.Tx) error {
		var id string
		if err := tx.QueryRow(ctx, `select id::text from desk.accounts where org_id=$1 and id=$2`,
			a.Org, account).Scan(&id); err != nil {
			return err
		}
		err := scanClientWallet(tx.QueryRow(ctx, `select `+clientWalletFields+`
			from desk.shark_client_wallets where org_id=$1 and account_id=$2`, a.Org, account), &info)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	if err != nil || info.Revision == "" {
		return nil, err
	}
	return &info, nil
}

func (c *SharkConnections) ConnectClient(ctx context.Context, a Scope, account string, input SharkConnectInput) (SharkClientConnection, error) {
	var info SharkClientConnection
	if a.Mode != "paper" || a.Role != "client" {
		return info, ErrDenied
	}
	if !sharkAsset.MatchString(input.MarginAsset) || !validCredential(input.APIKey) || !validCredential(input.APISecret) ||
		input.Revision != "" && !validRevision(input.Revision) {
		return info, ErrInvalid
	}
	current, err := c.ClientStatus(ctx, a, account)
	if err != nil {
		return info, err
	}
	if current == nil && input.Revision != "" || current != nil && current.Revision != input.Revision {
		return info, ErrSharkChanged
	}
	wallet, err := c.readWallet(ctx, input.APIKey, input.APISecret, input.MarginAsset)
	if err != nil {
		return info, err
	}
	revision := uuid.NewString()
	raw, err := json.Marshal(sharkCredentials{input.APIKey, input.APISecret})
	if err != nil {
		return info, err
	}
	defer clear(raw)
	sealed := c.cipher.Seal(nil, nil, raw, clientWalletBinding(a, account, revision, input.MarginAsset))
	err = c.store.with(ctx, a, func(tx pgx.Tx) error {
		balance, margin := walletAmount(wallet.WalletBalance), walletAmount(wallet.MarginBalance)
		var row pgx.Row
		if current == nil {
			row = tx.QueryRow(ctx, `insert into desk.shark_client_wallets(org_id,account_id,revision,margin_asset,wallet_balance,margin_balance)
				values($1,$2,$3,$4,$5::text::numeric,$6::text::numeric)
				on conflict do nothing returning `+clientWalletFields, a.Org, account, revision, input.MarginAsset, balance, margin)
		} else {
			row = tx.QueryRow(ctx, `update desk.shark_client_wallets set revision=$3,margin_asset=$4,
				wallet_balance=$5::text::numeric,margin_balance=$6::text::numeric,check_status='verified',
				verified_at=clock_timestamp(),checked_at=clock_timestamp()
				where org_id=$1 and account_id=$2 and revision=$7 returning `+clientWalletFields,
				a.Org, account, revision, input.MarginAsset, balance, margin, input.Revision)
		}
		if err := scanClientWallet(row, &info); err != nil {
			return sharkConflict(err)
		}
		if _, err := tx.Exec(ctx, `insert into desk.shark_client_credentials(org_id,account_id,sealed_credentials) values($1,$2,$3)
			on conflict(org_id,account_id) do update set sealed_credentials=excluded.sealed_credentials`, a.Org, account, sealed); err != nil {
			return err
		}
		return event(ctx, tx, a, "shark.client_wallet_verified", account, nil)
	})
	return info, err
}

func (c *SharkConnections) RecheckClient(ctx context.Context, a Scope, account, revision string) (SharkClientConnection, error) {
	var info SharkClientConnection
	if err := clientWalletWriteScope(a, account, revision); err != nil {
		return info, err
	}
	var sealed []byte
	err := c.store.with(ctx, a, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select w.margin_asset,w.checked_at,k.sealed_credentials
			from desk.shark_client_wallets w join desk.shark_client_credentials k using (org_id,account_id)
			where w.org_id=$1 and w.account_id=$2 and w.revision=$3`, a.Org, account, revision).
			Scan(&info.MarginAsset, &info.CheckedAt, &sealed)
	})
	if err != nil {
		return info, sharkConflict(err)
	}
	raw, err := c.cipher.Open(nil, nil, sealed, clientWalletBinding(a, account, revision, info.MarginAsset))
	if err != nil {
		return info, ErrSharkSealed
	}
	defer clear(raw)
	var credentials sharkCredentials
	if json.Unmarshal(raw, &credentials) != nil {
		return info, ErrSharkSealed
	}
	wallet, checkErr := c.readWallet(ctx, credentials.Key, credentials.Secret, info.MarginAsset)
	status := "verified"
	switch {
	case errors.Is(checkErr, ErrSharkRejected):
		status = "rejected"
	case checkErr != nil:
		status = "unavailable"
	}
	err = c.store.with(ctx, a, func(tx pgx.Tx) error {
		row := tx.QueryRow(ctx, `update desk.shark_client_wallets set check_status=$4,checked_at=clock_timestamp(),
			verified_at=case when $4='verified' then clock_timestamp() else verified_at end,
			wallet_balance=$5::text::numeric,margin_balance=$6::text::numeric
			where org_id=$1 and account_id=$2 and revision=$3 and checked_at=$7 returning `+clientWalletFields,
			a.Org, account, revision, status, walletAmount(wallet.WalletBalance), walletAmount(wallet.MarginBalance), info.CheckedAt)
		if err := scanClientWallet(row, &info); err != nil {
			return sharkConflict(err)
		}
		return event(ctx, tx, a, "shark.client_wallet_rechecked", account, map[string]any{"status": status})
	})
	return info, err
}

func (c *SharkConnections) DisconnectClient(ctx context.Context, a Scope, account, revision string) error {
	if err := clientWalletWriteScope(a, account, revision); err != nil {
		return err
	}
	return c.store.with(ctx, a, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `delete from desk.shark_client_wallets where org_id=$1 and account_id=$2 and revision=$3`,
			a.Org, account, revision)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrSharkChanged
		}
		return event(ctx, tx, a, "shark.client_wallet_disconnected", account, nil)
	})
}

func clientWalletWriteScope(a Scope, account, revision string) error {
	if a.Mode != "paper" || a.Role != "client" {
		return ErrDenied
	}
	if !validRevision(account) || !validRevision(revision) {
		return ErrInvalid
	}
	return nil
}

func clientWalletBinding(a Scope, account, revision, asset string) []byte {
	return []byte("northstar/shark-client/v1/" + a.Org + "/" + a.User + "/" + account + "/" + revision + "/" + asset)
}

func scanClientWallet(row pgx.Row, info *SharkClientConnection) error {
	return row.Scan(&info.Revision, &info.MarginAsset, &info.VerifiedAt, &info.CheckedAt, &info.CheckStatus, &info.WalletBalance, &info.MarginBalance)
}

func walletAmount(amount *decimal.Decimal) *string {
	if amount == nil {
		return nil
	}
	value := amount.String()
	return &value
}
