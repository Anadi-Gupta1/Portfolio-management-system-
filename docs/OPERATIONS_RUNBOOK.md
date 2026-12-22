# Operations Runbook

## Emergency Stop Procedure
1. Click **Emergency Stop** in the dashboard header (or `POST /api/v1/trading/emergency-stop` with `{"active": true, "reason": "..."}`).
2. Verify `global_emergency_stop: true` on `/api/v1/dashboard`.
3. Inspect `RECONCILIATION_REQUIRED` jobs in Live Execution Monitor before resuming.

## Pausing a Single Exchange
- Use `POST /api/v1/exchanges/shark/pause` with `{"paused": true}` to halt submissions to Shark Exchange without affecting other adapters.

## Daily Report Schedule
- Daily snapshots and reports run in `Asia/Kolkata` (`IST`, UTC+05:30).
