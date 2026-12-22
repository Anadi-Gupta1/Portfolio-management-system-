begin;
create policy job_stop on desk.jobs for update to desk_app
  using (org_id=desk.tenant() and desk.actor_role()='master' and state='QUEUED')
  with check (org_id=desk.tenant() and desk.actor_role()='master' and state='REJECTED' and submitted_at is null);
commit;
