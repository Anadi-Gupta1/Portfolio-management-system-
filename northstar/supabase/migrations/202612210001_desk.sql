begin;
create schema desk;
revoke all on schema desk from public;
do $$ begin
  if not exists (select from pg_roles where rolname = 'desk_app') then
    create role desk_app nologin nobypassrls;
  end if;
end $$;
grant usage on schema desk to desk_app;

create table desk.organizations (
  id uuid primary key default gen_random_uuid(),
  name text not null,
  mode text not null check (mode in ('demo','paper')),
  stopped boolean not null default false
);
create table desk.memberships (
  org_id uuid not null references desk.organizations,
  user_id uuid not null,
  role text not null check (role in ('master','client','admin')),
  primary key (org_id,user_id)
);
create table desk.accounts (
  org_id uuid not null references desk.organizations,
  id uuid not null default gen_random_uuid(),
  owner_id uuid,
  name text not null check (length(name) between 1 and 80),
  venue text not null check (venue in ('Atlas Paper','Meridian Paper')),
  authorized boolean not null default false,
  connected boolean not null default true,
  enabled boolean not null default true,
  copy_buy boolean not null default true,
  copy_sell boolean not null default true,
  copy_exit boolean not null default true,
  balance numeric(30,12) not null default 25000 check (balance >= 0),
  max_qty numeric(30,12) not null default 2 check (max_qty > 0),
  max_notional numeric(30,12) not null default 10000 check (max_notional > 0),
  max_exposure numeric(30,12) not null default 20000 check (max_exposure > 0),
  max_daily_loss numeric(30,12) not null default 1000 check (max_daily_loss > 0),
  max_daily_trades integer not null default 100 check (max_daily_trades > 0),
  max_positions integer not null default 8 check (max_positions > 0),
  multiplier numeric(20,8) not null default 1 check (multiplier > 0),
  allocation numeric(20,8) not null default 5 check (allocation > 0 and allocation <= 100),
  scenario text not null default 'normal' check (scenario in ('normal','partial','reject','timeout')),
  updated_at timestamptz not null default now(),
  primary key (org_id,id),
  foreign key (org_id,owner_id) references desk.memberships
);
create index accounts_owner on desk.accounts(org_id,owner_id);

create table desk.commands (
  org_id uuid not null references desk.organizations,
  id uuid not null default gen_random_uuid(),
  created_by uuid not null,
  idem_key uuid not null,
  request jsonb not null,
  created_at timestamptz not null default clock_timestamp(),
  primary key (org_id,id),
  unique (org_id,created_by,idem_key),
  foreign key (org_id,created_by) references desk.memberships
);
create table desk.jobs (
  org_id uuid not null,
  id uuid not null default gen_random_uuid(),
  cmd_id uuid not null,
  account_id uuid not null,
  pair text not null check (pair in ('BTC/USDT','ETH/USDT','SOL/USDT')),
  strategy text not null,
  side text not null check (side in ('BUY','SELL','EXIT')),
  order_type text not null check (order_type in ('MARKET','LIMIT')),
  sizing text not null check (sizing in ('fixed','multiplier','allocation')),
  requested numeric(30,12) not null check (requested >= 0),
  qty numeric(30,12) not null check (qty >= 0),
  limit_price numeric(30,12),
  reference_price numeric(30,12) not null check (reference_price > 0),
  state text not null check (state in ('QUEUED','VALIDATING','SUBMITTING','ACCEPTED','PARTIALLY_FILLED','FILLED','REJECTED','FAILED','UNKNOWN','RECONCILIATION_REQUIRED','CANCELLED')),
  reason text not null default '',
  created_at timestamptz not null default clock_timestamp(),
  started_at timestamptz,
  submitted_at timestamptz,
  acknowledged_at timestamptz,
  finished_at timestamptz,
  run_after timestamptz not null default clock_timestamp(),
  primary key (org_id,id),
  unique (org_id,cmd_id,account_id),
  unique (org_id,id,account_id),
  foreign key (org_id,cmd_id) references desk.commands,
  foreign key (org_id,account_id) references desk.accounts
);
create index jobs_ready on desk.jobs(org_id,run_after,created_at)
  where state in ('QUEUED','ACCEPTED','UNKNOWN','PARTIALLY_FILLED');
create index jobs_account on desk.jobs(org_id,account_id,created_at,id);
create table desk.venue_orders (
  org_id uuid not null,
  job_id uuid not null,
  account_id uuid not null,
  qty numeric(30,12) not null check (qty >= 0),
  price numeric(30,12) not null check (price > 0),
  outcome text not null check (outcome in ('filled','partial','cancelled')),
  observed_at timestamptz not null,
  primary key (org_id,job_id),
  foreign key (org_id,job_id,account_id) references desk.jobs (org_id,id,account_id)
);
create table desk.positions (
  org_id uuid not null,
  account_id uuid not null,
  pair text not null,
  strategy text not null,
  qty numeric(30,12) not null check (qty >= 0),
  cost numeric(30,12) not null check (cost >= 0 and (qty > 0 or cost = 0)),
  primary key (org_id,account_id,pair,strategy),
  foreign key (org_id,account_id) references desk.accounts
);
create table desk.fills (
  org_id uuid not null,
  job_id uuid not null,
  account_id uuid not null,
  sequence smallint not null,
  qty numeric(30,12) not null check (qty > 0),
  price numeric(30,12) not null check (price > 0),
  fee numeric(30,12) not null check (fee >= 0),
  realized numeric(30,12) not null,
  ts timestamptz not null,
  primary key (org_id,job_id,sequence),
  foreign key (org_id,job_id,account_id) references desk.jobs (org_id,id,account_id)
);
create index fills_account_time on desk.fills(org_id,account_id,ts);
create table desk.events (
  id bigint generated always as identity primary key,
  org_id uuid not null references desk.organizations,
  account_id uuid,
  actor_id uuid,
  kind text not null,
  details jsonb not null default '{}',
  ts timestamptz not null default clock_timestamp(),
  foreign key (org_id,account_id) references desk.accounts
);
create index events_org_sequence on desk.events(org_id,id desc);
create table desk.venue_stops (
  org_id uuid not null references desk.organizations,
  venue text not null check (venue in ('Atlas Paper','Meridian Paper')),
  stopped boolean not null,
  primary key(org_id,venue)
);

create function desk.tenant() returns uuid language sql stable
  as $$ select nullif(current_setting('desk.org',true),'')::uuid $$;
create function desk.actor() returns uuid language sql stable
  as $$ select nullif(current_setting('desk.user',true),'')::uuid $$;
create function desk.actor_role() returns text language sql stable
  as $$ select current_setting('desk.role',true) $$;
create function desk.operates() returns boolean language sql stable
  as $$ select desk.actor_role() in ('worker','master') $$;

alter table desk.organizations enable row level security;
create policy organization_scope on desk.organizations for select to desk_app
  using (id=desk.tenant() or (desk.actor_role()='worker' and mode=current_setting('desk.mode',true)));
create policy organization_update on desk.organizations for update to desk_app
  using (id=desk.tenant() and desk.actor_role()='master');
alter table desk.memberships enable row level security;
create policy membership_lookup on desk.memberships for select to desk_app
  using (user_id=desk.actor() or (org_id=desk.tenant() and desk.actor_role()='master'));
alter table desk.accounts enable row level security;
create policy accounts_read on desk.accounts for select to desk_app
  using (org_id=desk.tenant() and (desk.operates() or owner_id=desk.actor()));
create policy accounts_insert on desk.accounts for insert to desk_app
  with check (org_id=desk.tenant() and desk.actor_role()='master' and not authorized);
create policy accounts_update on desk.accounts for update to desk_app
  using (org_id=desk.tenant() and (desk.operates() or owner_id=desk.actor()));
alter table desk.commands enable row level security;
create policy command_operator on desk.commands to desk_app
  using (org_id=desk.tenant() and desk.operates())
  with check (org_id=desk.tenant() and desk.actor_role()='master' and created_by=desk.actor());

-- Accounts RLS scopes the child rows to the requesting client.
do $$ declare tbl text; begin
  foreach tbl in array array['jobs','positions','fills','events','venue_orders','venue_stops'] loop
    execute format('alter table desk.%I enable row level security',tbl);
    if tbl in ('venue_stops','venue_orders') then
      execute format('create policy scoped_read on desk.%I for select to desk_app using (org_id=desk.tenant() and desk.operates())',tbl);
    else
      execute format('create policy scoped_read on desk.%I for select to desk_app using (
        org_id=desk.tenant() and (desk.operates() or exists (
          select from desk.accounts a where a.org_id=%I.org_id and a.id=%I.account_id and a.owner_id=desk.actor()
        )))',tbl,tbl,tbl);
    end if;
  end loop;
end $$;
create policy job_create on desk.jobs for insert to desk_app with check (org_id=desk.tenant() and desk.actor_role()='master');
create policy job_worker on desk.jobs for update to desk_app using (org_id=desk.tenant() and desk.actor_role()='worker');
create policy venue_create on desk.venue_orders for insert to desk_app with check (org_id=desk.tenant() and desk.actor_role()='worker');
create policy fill_create on desk.fills for insert to desk_app with check (org_id=desk.tenant() and desk.actor_role()='worker');
create policy position_worker on desk.positions to desk_app using (org_id=desk.tenant() and desk.actor_role()='worker');
create policy event_create on desk.events for insert to desk_app with check (
  org_id=desk.tenant() and (desk.operates() or exists (
    select from desk.accounts a where a.org_id=events.org_id and a.id=events.account_id and a.owner_id=desk.actor()
  ))
);
create policy venue_stop_operator on desk.venue_stops to desk_app using (org_id=desk.tenant() and desk.actor_role()='master');
grant select on all tables in schema desk to desk_app;
grant update(stopped) on desk.organizations to desk_app;
grant insert on desk.accounts, desk.commands, desk.jobs, desk.venue_orders, desk.fills, desk.events, desk.positions, desk.venue_stops to desk_app;
grant update on desk.accounts,desk.jobs,desk.positions,desk.venue_stops to desk_app;
grant usage on sequence desk.events_id_seq to desk_app;
commit;
