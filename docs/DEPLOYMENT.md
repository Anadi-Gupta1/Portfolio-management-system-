# Staging deployment and rollback

Start with an isolated PostgreSQL database. Use the pinned application lockfiles. Run migrations as a schema owner, with a backup and a record of the last successfully applied version. Do not reapply earlier numbered migrations to an existing database.

For an empty database, run the following from the repository root in Bash with the PostgreSQL environment already pointing to the intended database.

```bash
set -e
for migration in supabase/migrations/*.sql; do
  if [[ "$migration" == */009_* ]]; then
    psql -X -1 -v ON_ERROR_STOP=1 -f supabase/compat/before_009.sql
  fi
  psql -X -1 -v ON_ERROR_STOP=1 -f "$migration"
done
```

An installation through 008 needs the compatibility file immediately before 009 because the original attempts table lacks organization_id. An installation already through 009 starts at 010. The old migrations are unchanged. Check for duplicate active keys and ambiguous attempts before upgrading. The new unique indexes and ownership constraints intentionally stop on inconsistent data. The generic migration glob alone misses the compatibility step.

Grant the trusted API role execution of apex_membership(uuid,text,text) and app_list_active_master_connections(). Verify table and sequence grants and RLS with realistic roles. Create matching Supabase users, active profiles and organization memberships before onboarding. The organization mode must match the backend. Assign the client role before linking a client by email.

Set TRADING_MODE=PAPER, LIVE_TRADING_ENABLED=false and APEX_EXTERNAL_DELIVERY=false. Configure the variables in [the template](../.env.example) through the runtime. Point Shark origins at local fixtures for isolated testing. PAPER client orders use mock adapters. The master listener can still contact the configured exchange.

From backend run `go build ./cmd/...`, then run the API and the optional report worker as separate processes. Check /health/live and /health/ready. From frontend run `npm ci`, `npm run lint`, `npm test` and `npm run build`. Serve dist with SPA fallback and TLS. Configure the Auth recovery redirect for /login. Confirm protected requests and WebSocket upgrades before admitting users.

See [production gates and rollback](PRODUCTION_READINESS.md).
