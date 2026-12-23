# API reference

The route source is [router.go](../backend/internal/api/router.go). [OpenAPI](openapi.yaml) covers a subset. Paths below use `/api/v1`. Health checks at GET `/health/live` and `/health/ready` also work at the root.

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
