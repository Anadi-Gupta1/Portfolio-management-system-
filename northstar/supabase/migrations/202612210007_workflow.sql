create index jobs_org_created_at on desk.jobs(org_id,created_at);
create index fills_org_ts on desk.fills(org_id,ts);

-- Share wallet status with the workspace master. Only the account owner can
-- read or change the encrypted credentials.
create table desk.shark_client_wallets (
  org_id uuid not null,
  account_id uuid not null,
  revision uuid not null,
  margin_asset text not null check (margin_asset ~ '^[A-Z0-9]{2,12}$'),
  verified_at timestamptz not null default clock_timestamp(),
  checked_at timestamptz not null default clock_timestamp(),
  check_status text not null default 'verified' check (check_status in ('verified','rejected','unavailable')),
  wallet_balance numeric,
  margin_balance numeric,
  primary key (org_id,account_id),
  foreign key (org_id,account_id) references desk.accounts on delete cascade,
  check (check_status = 'verified' or (wallet_balance is null and margin_balance is null))
);

create table desk.shark_client_credentials (
  org_id uuid not null,
  account_id uuid not null,
  sealed_credentials bytea not null,
  primary key (org_id,account_id),
  foreign key (org_id,account_id) references desk.shark_client_wallets on delete cascade
);

create function desk.owns_shark_client_account(target uuid) returns boolean
language sql stable set search_path = pg_catalog
as $$
  select current_setting('desk.mode',true)='paper' and desk.actor_role()='client'
    and exists(select from desk.accounts a where a.org_id=desk.tenant()
      and a.id=target and a.owner_id=desk.actor())
$$;
revoke all on function desk.owns_shark_client_account(uuid) from public;
grant execute on function desk.owns_shark_client_account(uuid) to desk_app;

alter table desk.shark_client_wallets enable row level security;
create policy client_wallet_read on desk.shark_client_wallets for select to desk_app using (
  org_id=desk.tenant() and current_setting('desk.mode',true)='paper'
  and (desk.actor_role()='master' or desk.owns_shark_client_account(account_id))
);
create policy client_wallet_owner on desk.shark_client_wallets to desk_app
  using (org_id=desk.tenant() and desk.owns_shark_client_account(account_id));
alter table desk.shark_client_credentials enable row level security;
create policy client_credentials_owner on desk.shark_client_credentials to desk_app
  using (org_id=desk.tenant() and desk.owns_shark_client_account(account_id));
grant select,insert,update,delete on desk.shark_client_wallets,desk.shark_client_credentials to desk_app;
