package trade

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
)

var reportZones = []string{"Asia/Kolkata", "UTC", "America/New_York", "Europe/London", "Asia/Singapore"}

type Preferences struct {
	Timezone string `json:"report_timezone"`
	InApp    bool   `json:"in_app"`
}

type PreferencesPatch struct {
	Timezone *string `json:"report_timezone"`
	InApp    *bool   `json:"in_app"`
}

func (s *Store) Preferences(ctx context.Context, a Scope) (Preferences, error) {
	value := Preferences{"Asia/Kolkata", true}
	err := s.with(ctx, a, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `select report_timezone,in_app from desk.preferences where org_id=$1 and user_id=$2`, a.Org, a.User).Scan(&value.Timezone, &value.InApp)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	return value, err
}

func (s *Store) UpdatePreferences(ctx context.Context, a Scope, patch PreferencesPatch) error {
	if patch.Timezone == nil && patch.InApp == nil || patch.Timezone != nil && !slices.Contains(reportZones, *patch.Timezone) {
		return ErrInvalid
	}
	return s.with(ctx, a, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `insert into desk.preferences(org_id,user_id,report_timezone,in_app)
  values($1,$2,coalesce($3::text,'Asia/Kolkata'),coalesce($4::boolean,true))
  on conflict (org_id,user_id) do update set report_timezone=coalesce($3::text,desk.preferences.report_timezone),
    in_app=coalesce($4::boolean,desk.preferences.in_app)`, a.Org, a.User, patch.Timezone, patch.InApp)
		return err
	})
}
