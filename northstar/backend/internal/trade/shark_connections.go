package trade

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"northstar/internal/shark"
)

var (
	ErrSharkChanged     = errors.New("the Shark connection has changed")
	ErrSharkRejected    = errors.New("Shark rejected the wallet check")
	ErrSharkUnavailable = errors.New("Shark wallet verification is unavailable")
	ErrSharkSealed      = errors.New("saved Shark credentials could not be decrypted")
	sharkAsset          = regexp.MustCompile(`^[A-Z0-9]{2,12}$`)
)

type SharkConnection struct {
	Revision    string    `json:"revision"`
	MarginAsset string    `json:"margin_asset"`
	VerifiedAt  time.Time `json:"verified_at"`
	CheckedAt   time.Time `json:"checked_at"`
	CheckStatus string    `json:"check_status"`
}

type SharkConnectInput struct {
	Revision    string `json:"revision"`
	MarginAsset string `json:"margin_asset"`
	APIKey      string `json:"api_key"`
	APISecret   string `json:"api_secret"`
}

type sharkCredentials struct {
	Key    string
	Secret string
}

type WalletCheck func(ctx context.Context, key, secret, marginAsset string) (shark.Wallet, error)

type SharkConnections struct {
	store  *Store
	cipher cipher.AEAD
	check  WalletCheck
}

func NewSharkConnections(store *Store, encodedKey string, check WalletCheck) (*SharkConnections, error) {
	if encodedKey == "" {
		return nil, nil
	}
	key, err := base64.StdEncoding.Strict().DecodeString(encodedKey)
	if err != nil || len(key) != 32 {
		return nil, errors.New("SHARK_CONNECTION_KEY must be a base64-encoded 32-byte key")
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &SharkConnections{store: store, cipher: aead, check: check}, nil
}

const sharkFields = `revision::text,margin_asset,verified_at,checked_at,check_status`

func sharkScope(a Scope) error {
	if a.Mode != "paper" || a.Role != "master" {
		return ErrDenied
	}
	return nil
}

func (c *SharkConnections) Status(ctx context.Context, a Scope) (*SharkConnection, error) {
	if err := sharkScope(a); err != nil {
		return nil, err
	}
	var info SharkConnection
	err := c.store.with(ctx, a, func(tx pgx.Tx) error {
		return scanShark(tx.QueryRow(ctx, `select `+sharkFields+` from desk.shark_connections where org_id=$1`, a.Org), &info)
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &info, nil
}

func (c *SharkConnections) Connect(ctx context.Context, a Scope, input SharkConnectInput) (SharkConnection, error) {
	var info SharkConnection
	if err := sharkScope(a); err != nil {
		return info, err
	}
	if !sharkAsset.MatchString(input.MarginAsset) || !validCredential(input.APIKey) || !validCredential(input.APISecret) {
		return info, ErrInvalid
	}
	if input.Revision != "" && !validRevision(input.Revision) {
		return info, ErrInvalid
	}
	current, err := c.Status(ctx, a)
	if err != nil {
		return info, err
	}
	if current == nil && input.Revision != "" || current != nil && current.Revision != input.Revision {
		return info, ErrSharkChanged
	}
	if err = c.checkWallet(ctx, input.APIKey, input.APISecret, input.MarginAsset); err != nil {
		return info, err
	}
	revision := uuid.NewString()
	credentials, err := json.Marshal(sharkCredentials{input.APIKey, input.APISecret})
	if err != nil {
		return info, err
	}
	defer clear(credentials)
	sealed := c.cipher.Seal(nil, nil, credentials, sharkBinding(a.Org, revision, input.MarginAsset))
	err = c.store.with(ctx, a, func(tx pgx.Tx) error {
		var row pgx.Row
		if input.Revision == "" {
			row = tx.QueryRow(ctx, `insert into desk.shark_connections(org_id,revision,margin_asset,sealed_credentials)
     values($1,$2,$3,$4) on conflict do nothing returning `+sharkFields, a.Org, revision, input.MarginAsset, sealed)
		} else {
			row = tx.QueryRow(ctx, `update desk.shark_connections set revision=$2,margin_asset=$3,sealed_credentials=$4,
     verified_at=clock_timestamp(),checked_at=clock_timestamp(),check_status='verified'
     where org_id=$1 and revision=$5 returning `+sharkFields, a.Org, revision, input.MarginAsset, sealed, input.Revision)
		}
		if err := scanShark(row, &info); err != nil {
			return sharkConflict(err)
		}
		return event(ctx, tx, a, "shark.connection_verified", "", map[string]any{"margin_asset": info.MarginAsset, "replaced": current != nil})
	})
	return info, err
}

func (c *SharkConnections) Recheck(ctx context.Context, a Scope, revision string) (SharkConnection, error) {
	var info SharkConnection
	var sealed []byte
	if err := sharkScope(a); err != nil {
		return info, err
	}
	if !validRevision(revision) {
		return info, ErrInvalid
	}
	err := c.store.with(ctx, a, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `select `+sharkFields+`,sealed_credentials from desk.shark_connections
   where org_id=$1 and revision=$2`, a.Org, revision).
			Scan(&info.Revision, &info.MarginAsset, &info.VerifiedAt, &info.CheckedAt, &info.CheckStatus, &sealed)
	})
	if err != nil {
		return info, sharkConflict(err)
	}
	raw, err := c.cipher.Open(nil, nil, sealed, sharkBinding(a.Org, revision, info.MarginAsset))
	if err != nil {
		return info, ErrSharkSealed
	}
	defer clear(raw)
	var credentials sharkCredentials
	if json.Unmarshal(raw, &credentials) != nil {
		return info, ErrSharkSealed
	}
	checkErr := c.checkWallet(ctx, credentials.Key, credentials.Secret, info.MarginAsset)
	status := "verified"
	if errors.Is(checkErr, ErrSharkRejected) {
		status = "rejected"
	} else if checkErr != nil {
		status = "unavailable"
	}
	err = c.store.with(ctx, a, func(tx pgx.Tx) error {
		row := tx.QueryRow(ctx, `update desk.shark_connections set checked_at=clock_timestamp(),check_status=$3,
    verified_at=case when $3='verified' then clock_timestamp() else verified_at end
    where org_id=$1 and revision=$2 and checked_at=$4 returning `+sharkFields, a.Org, revision, status, info.CheckedAt)
		if err := scanShark(row, &info); err != nil {
			return sharkConflict(err)
		}
		return event(ctx, tx, a, "shark.connection_rechecked", "", map[string]any{"status": status})
	})
	return info, err
}

func (c *SharkConnections) Disconnect(ctx context.Context, a Scope, revision string) error {
	if err := sharkScope(a); err != nil {
		return err
	}
	if !validRevision(revision) {
		return ErrInvalid
	}
	return c.store.with(ctx, a, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `delete from desk.shark_connections where org_id=$1 and revision=$2`, a.Org, revision)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrSharkChanged
		}
		return event(ctx, tx, a, "shark.connection_disconnected", "", nil)
	})
}

func (c *SharkConnections) checkWallet(ctx context.Context, key, secret, asset string) error {
	_, err := c.readWallet(ctx, key, secret, asset)
	return err
}

func (c *SharkConnections) readWallet(ctx context.Context, key, secret, asset string) (shark.Wallet, error) {
	wallet, err := c.check(ctx, key, secret, asset)
	switch {
	case err == nil:
		return wallet, nil
	case errors.Is(err, shark.ErrWalletRejected):
		return shark.Wallet{}, ErrSharkRejected
	default:
		return shark.Wallet{}, ErrSharkUnavailable
	}
}

func sharkBinding(org, revision, asset string) []byte {
	return []byte("northstar/shark/v1/" + org + "/" + revision + "/" + asset)
}

func scanShark(row pgx.Row, info *SharkConnection) error {
	return row.Scan(&info.Revision, &info.MarginAsset, &info.VerifiedAt, &info.CheckedAt, &info.CheckStatus)
}

func sharkConflict(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrSharkChanged
	}
	return err
}

func validCredential(value string) bool {
	if len(value) < 1 || len(value) > 512 {
		return false
	}
	for _, r := range value {
		if r < 33 || r > 126 {
			return false
		}
	}
	return true
}

func validRevision(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id.String() == value
}
