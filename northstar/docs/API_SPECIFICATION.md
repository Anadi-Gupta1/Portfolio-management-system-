# API specification

The [OpenAPI document](openapi.yaml) covers the implemented REST routes. JSON responses have a `success` flag and `request_id`. Successful responses include `data`. Errors add a stable `error_code` and human-readable `message`. Financial quantities are strings so decimal precision survives JSON transport.

For authenticated routes, send `Authorization: Bearer <Supabase access token>`. An optional `X-Organization` selects a verified membership. Demo accepts fixture identities on local connections only. Master's trading, risk and account writes and client's consent and participation changes require MFA assurance level 2. An absent membership is forbidden. An account outside the visible scope returns 404. Admin membership currently authorizes access to system health and own session metadata.

`POST /trading/preview` receives a command and returns per-account quantities and blocked reasons. `POST /trading/commands` receives that command and its preview, plus an `Idempotency-Key` UUID. The same key and normalized command retrieve the original command ID. Reuse with different command content returns `IDEMPOTENCY_CONFLICT`. A changed preflight returns `PREVIEW_CHANGED`. A workspace stop returns `EMERGENCY_STOP`.

Read endpoints accept `offset` and, where applicable, an optional `id` filter. A page contains up to 200 rows. Filter interpretation is specific to the route. The execution monitor accepts a command, execution or account UUID. Fills accept an account UUID. Date, status, side and text controls filter the visible browser page.

Open a same-origin WebSocket at `/api/v1/stream` and send `{"token":"<access token>","org_id":"<membership UUID>"}` in the first five seconds. Each message has a `type` of `changed` and opaque `sequence`. On receipt and reconnect, retrieve current state from REST. The stream uses heartbeat pings and a connection limit. Rejecting a role or expiring its token closes the stream.

`GET /reports/daily` lists scheduled consolidated snapshots for the workspace master. `GET /notifications/deliveries` reads outbound report status for that master. `PATCH /settings` updates authenticated user preferences with optional `report_timezone` and `in_app` fields.

`GET /exchanges/shark/connection` returns enablement and sanitized status for a workspace master. In a configured paper deployment, the AAL2-gated `PUT` verifies and saves a key pair, `POST /exchanges/shark/connection/recheck` checks the current pair, and `DELETE /exchanges/shark/connection` removes it. Mutations carry the displayed connection revision to reject stale updates. Initial connect takes an empty revision. Secrets, wallet balances, and provider response bodies are never part of these API responses.

## Master trader workflow reads

- `GET /api/v1/executions/batches/{id}` provides master-scoped simulated batch timing. Distribution is measured between the first and latest submissions and requires two submitted jobs.
- `GET /api/v1/analytics/profile` provides nearest-rank P1 through P100 for the last 24 hours, with workspace dispatch distribution available to the master.
- `GET /api/v1/reports/range?from=…&to=…&id=…` accepts two RFC 3339 timestamps for a half-open range up to 31 days. Optional `id` filters by account. Each row labels its total, client, market or UTC hour dimension and returns exact monetary strings. Client reports respect account RLS.
- `GET /api/v1/accounts/{id}/shark` returns current wallet metadata and the latest verified wallet and margin balances. Clients see their own connections. Masters see metadata only. The owner can use `PUT` to connect or rotate, `POST …/recheck` to refresh, and `DELETE` to disconnect. These operations require AAL2, a configured authenticated workspace, and the latest connection revision for an existing connection. Wallet checks use a read-only Shark request.
