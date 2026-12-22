begin;
create table desk.shark_live_settings (
  org_id uuid primary key references desk.organizations on delete cascade,
  revision uuid not null default gen_random_uuid(),
  connection_revision uuid not null,
  symbol text not null check (symbol ~ '^[A-Z0-9]{3,24}$'),
  max_quantity numeric(40,18) not null check (max_quantity > 0),
  enabled boolean not null,
  updated_at timestamptz not null default clock_timestamp()
);

create table desk.shark_live_orders (
  org_id uuid not null references desk.organizations on delete cascade,
  request_id uuid not null,
  settings_revision uuid not null,
  connection_revision uuid not null,
  user_id uuid not null,
  order_body jsonb not null,
  created_at timestamptz not null default clock_timestamp(),
  updated_at timestamptz not null default clock_timestamp(),
  state text not null check (state in ('pending','unknown','acknowledged','not_sent','reviewed')),
  exchange_id text,
  exchange_status jsonb,
  primary key (org_id,request_id),
  foreign key (org_id,user_id) references desk.memberships
);
create unique index shark_live_unresolved on desk.shark_live_orders(org_id)
  where state in ('pending','unknown');
create unique index shark_live_exchange_order on desk.shark_live_orders(org_id,connection_revision,exchange_id)
  where exchange_id is not null;
create index shark_live_history on desk.shark_live_orders(org_id,created_at desc);

do $$
declare tbl text;
begin
  foreach tbl in array array['shark_live_settings','shark_live_orders'] loop
    execute format('alter table desk.%I enable row level security',tbl);
    execute format(
      'create policy shark_live_master on desk.%I to desk_app using (
        org_id=desk.tenant() and desk.actor_role()=''master'' and current_setting(''desk.mode'',true)=''paper''
        and exists (select from desk.organizations o where o.id=%I.org_id and o.mode=''paper'')
        and exists (select from desk.memberships m where m.org_id=%I.org_id and m.user_id=desk.actor() and m.role=''master'')
      )',tbl,tbl,tbl);
    execute format('grant select,insert,update on desk.%I to desk_app',tbl);
  end loop;
end $$;
commit;
