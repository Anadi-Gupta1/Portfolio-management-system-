# API Documentation

All endpoints are versioned under `/api/v1` and return a consistent envelope:

```json
{
  "success": true,
  "message": "Operation completed",
  "data": {},
  "request_id": "uuid"
}
```

## Endpoints
- `GET /health/live` — Liveness probe
- `GET /health/ready` — Readiness probe (verifies PostgreSQL connectivity)
- `GET /ws?token=<jwt>` — Authenticated WebSocket stream (org + client scoped)
- `POST /api/v1/auth/login` — Authenticate and obtain JWT
- `GET /api/v1/auth/me` — Current authenticated user context
- `GET /api/v1/dashboard` — Consolidated KPI metrics
- `GET /api/v1/master/connection` — Get Master SharkExchange connection & listener status
- `POST /api/v1/master/connection` — Validate (read-only), encrypt, persist Master SharkExchange API credentials, and start listener
- `POST /api/v1/master/connection/test` — Live-test Master SharkExchange API connection
- `POST /api/v1/master/connection/revoke` — Stop listener and revoke Master SharkExchange API credentials
- `POST /api/v1/master/automation` — Enable/disable automatic copy trading and set policy (`ON_FILL` / `ON_ACCEPT`)
- `POST /api/v1/master/reconcile` — Trigger immediate REST reconciliation of Master orders
- `GET /api/v1/master/events` — List detected Master SharkExchange events & copy status
- `GET /api/v1/accounts` — List client accounts (scoped by role)
- `POST /api/v1/clients` — Create a new client and SharkExchange account record (`PENDING` until API credentials are validated)
- `POST /api/v1/accounts/:id/connect` — Validate client API credentials against SharkExchange, reject withdrawal-enabled keys, encrypt with AES-256-GCM, persist in PostgreSQL, and retrieve initial balance
- `POST /api/v1/accounts/:id/revoke` — Revoke active client API credentials, disconnect account, and disable automated trading
- `POST /api/v1/accounts/:id/toggle-automation` — Enable/disable automated trading
- `GET /api/v1/exchanges` — Exchange adapter registry & status
- `POST /api/v1/exchanges/:code/pause` — Pause/resume an exchange adapter
- `POST /api/v1/trading/emergency-stop` — Activate/deactivate global emergency stop
- `GET /api/v1/executions` — Execution job statuses & fills
- `GET /api/v1/positions` — Platform-managed open positions
- `GET /api/v1/analytics/latency` — Latency telemetry
- `GET /api/v1/notifications` — Notification delivery log
- `GET /api/v1/audit` — Security & operational audit logs

See [`openapi.yaml`](./openapi.yaml) for the OpenAPI 3.0 specification.
