begin;
create table desk.preferences (
  org_id uuid not null,
  user_id uuid not null,
  report_timezone text not null default 'Asia/Kolkata'
    check (report_timezone in ('Asia/Kolkata','UTC','America/New_York','Europe/London','Asia/Singapore')),
  in_app boolean not null default true,
  primary key(org_id,user_id),
  foreign key (org_id,user_id) references desk.memberships on delete cascade
);
alter table desk.preferences enable row level security;
create policy own_preferences on desk.preferences to desk_app
  using(org_id=desk.tenant() and user_id=desk.actor());
grant select,insert,update on desk.preferences to desk_app;
commit;
