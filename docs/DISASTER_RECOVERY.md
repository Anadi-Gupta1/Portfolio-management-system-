# Disaster Recovery

## Database Backups & PITR
- Supabase PostgreSQL Point-in-Time Recovery (PITR) must be enabled in production.
- Never modify production schema outside `supabase/migrations/`.

## Application Restart Recovery
- `execution_jobs` are persisted atomically before worker dispatch.
- On restart, any job in `SUBMITTING` or `UNKNOWN` is reconciled via `GetOrderStatus(clientOrderID)` before any retry.
