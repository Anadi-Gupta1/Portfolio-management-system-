# API reference

Routes start in [router.go](../backend/internal/api/router.go). Account controls use [account_connections.go](../backend/internal/api/account_connections.go) and session analytics uses [latency.go](../backend/internal/api/latency.go). [OpenAPI](openapi.yaml) covers a subset. Paths below use `/api/v1`. Health checks at GET `/health/live` and `/health/ready` also work at the root.

In development DEMO only, POST `/auth/login` issues a local session. For other modes complete Supabase password and TOTP authentication. Send `Authorization: Bearer <access-token>` and optional `X-Organization`. GET `/auth/me` returns the resolved membership. At root `/ws`, send a first JSON frame with `token` and `organization`. Never put credentials in the URL.

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/dashboard`, `/accounts`, `/exchanges` | Role-scoped monitoring and connections |
| POST | `/clients` | Operator links an existing client profile |
| POST | `/accounts/:id/connect`, `/accounts/:id/revoke` | Connect or revoke account credentials |
| POST | `/accounts/:id/toggle-automation` | Boolean `enabled` controls client consent or operator pause according to role |
| PUT | `/accounts/:id/limits` | Send decimal strings `quantity`, `value`, `loss`, integer `leverage` and flags `buy`, `sell`, `exit`, `spot`, `derivatives`. Operators may only tighten limits |
| POST | `/accounts/:id/verify-permissions` | In-memory demonstration only |
| GET, POST | `/master/connection` | Operator reads status or connects the exchange |
| POST | `/master/connection/test`, `/master/connection/revoke` | Check or remove the master connection |
| POST | `/master/automation`, `/master/reconcile` | Configure `auto_copy_enabled` and `replication_policy` or request reconciliation |
| GET | `/master/events`, `/master/positions`, `/audit` | Operator monitoring |
| POST | `/trading/emergency-stop` | Supply `active` and `reason` |
| POST | `/exchanges/:code/pause` | Supply `paused`. Registry state is process-wide |
| GET | `/executions`, `/positions`, `/analytics/latency` | Clients see personal execution timing. Aggregate latency is operator-facing |
| GET | `/reports/confirmations` | RFC3339 `from` inclusive and `to` exclusive, at most 366 days |
| GET | `/notifications` | History and daily receipt status |
| GET, PUT | `/notifications/daily` | Own preferences with flags `inApp`, `email`, `whatsapp` |

There is no master order submission endpoint. Exchange events initiate copying.

## Account maintenance

POST `/accounts/:id/rotate-credentials` accepts the connection body with `exchange_code`, `api_key`, `api_secret` and optional `passphrase`. It requires an authenticated client owner and an active credential. Successful replacement increments the encrypted revision. The old exchange key must be retired separately at the exchange.

POST `/accounts/:id/sync` takes no body. It requests a scoped refresh of a connected account using the same checks as the scheduled sweep. Busy, inaccessible, disconnected or failed requests return 409. Reload GET `/accounts` to inspect `sync_state`, `last_sync_at`, balance and permission evidence. SYNCED describes account evidence only. Client consent, operator pause, emergency stop and risk still apply.

## Analysis filters

GET `/latency/percentiles` accepts `account` and `master` IDs, `symbol` substring, `exchange`, `status`, `side`, `order_type`, `action` (entry or exit), `metric` (worker_latency_ms or api_submission_ms) and optional RFC3339 `from` and `to` dispatch boundaries. Exit selects reduce-only jobs. The response includes authorized session samples, integer nearest ranks 1–100, mean and P99.9 in milliseconds. Empty sets have null mean and P99.9. The dashboard computes spread from actual dispatch timestamps.

GET `/reports/confirmations` additionally supports `group` (client, coin or master), optional `period` (hour, day, week or month), exact `symbol`, `account` and `master` IDs. UTC periods start at the truncated observation time. Weeks start Monday. Pair, market and fee asset stay separate to avoid adding incompatible units. The default is per client across the entire requested interval. CSV and print use the selected rows.
