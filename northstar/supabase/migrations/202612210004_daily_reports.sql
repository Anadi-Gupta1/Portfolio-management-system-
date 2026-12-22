begin;
create table desk.report_runs (
  org_id uuid not null references desk.organizations,
  report_day date not null,
  fills bigint not null check(fills>=0),
  realized numeric not null,
  fees numeric not null check(fees>=0),
  generated_at timestamptz not null default clock_timestamp(),
  primary key(org_id,report_day)
);
create table desk.deliveries (
  org_id uuid not null,
  report_day date not null,
  channel text not null check(channel in ('email','whatsapp')),
  status text not null default 'QUEUED' check(status in ('QUEUED','SENDING','ACCEPTED','REJECTED','UNKNOWN')),
  provider_id text,
  updated_at timestamptz not null default clock_timestamp(),
  primary key(org_id,report_day,channel),
  foreign key(org_id,report_day) references desk.report_runs
);
create index queued_report_delivery on desk.deliveries(org_id,updated_at) where status in ('QUEUED','SENDING');
alter table desk.report_runs enable row level security;
alter table desk.deliveries enable row level security;
create policy report_read on desk.report_runs for select to desk_app using(org_id=desk.tenant() and desk.operates());
create policy report_insert on desk.report_runs for insert to desk_app with check(org_id=desk.tenant() and desk.actor_role()='worker');
create policy delivery_read on desk.deliveries for select to desk_app using(org_id=desk.tenant() and desk.operates());
create policy delivery_worker on desk.deliveries to desk_app using(org_id=desk.tenant() and desk.actor_role()='worker');
grant select,insert on desk.report_runs,desk.deliveries to desk_app;
grant update on desk.deliveries to desk_app;
commit;
