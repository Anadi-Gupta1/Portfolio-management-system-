begin;
create table desk.shark_connections (
  org_id uuid primary key references desk.organizations on delete cascade,
  revision uuid not null default gen_random_uuid(),
  margin_asset text not null check (margin_asset ~ '^[A-Z0-9]{2,12}$'),
  sealed_credentials bytea not null check (octet_length(sealed_credentials) between 29 and 8192),
  verified_at timestamptz not null default clock_timestamp(),
  checked_at timestamptz not null default clock_timestamp(),
  check_status text not null default 'verified' check (check_status in ('verified','rejected','unavailable'))
);

alter table desk.shark_connections enable row level security;
create policy shark_connection_master on desk.shark_connections to desk_app
  using (
    org_id=desk.tenant() and desk.actor_role()='master' and current_setting('desk.mode',true)='paper'
    and exists (select from desk.organizations o where o.id=shark_connections.org_id and o.mode='paper')
    and exists (
      select from desk.memberships m
      where m.org_id=shark_connections.org_id and m.user_id=desk.actor() and m.role='master'
    )
  );
grant select,insert,update,delete on desk.shark_connections to desk_app;
commit;
