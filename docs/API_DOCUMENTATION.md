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
- `GET /api/v1/accounts` — List client accounts (scoped by role)
- `POST /api/v1/accounts/:id/toggle-automation` — Enable/disable automated trading
- `GET /api/v1/exchanges` — Exchange adapter registry & status
- `POST /api/v1/exchanges/:code/pause` — Pause/resume an exchange adapter
- `POST /api/v1/trading/preview` — Pre-trade risk & sizing preview
- `POST /api/v1/trading/execute` — Dispatch Master BUY/SELL/EXIT command
- `POST /api/v1/trading/emergency-stop` — Activate/deactivate global emergency stop
- `GET /api/v1/executions` — Execution job statuses & fills
- `GET /api/v1/positions` — Platform-managed open positions
- `GET /api/v1/analytics/latency` — Latency telemetry
- `GET /api/v1/notifications` — Notification delivery log
- `GET /api/v1/audit` — Security & operational audit logs

See [`openapi.yaml`](./openapi.yaml) for the OpenAPI 3.0 specification.
