# Northstar Trading Operations

Cryptocurrency execution workspace with multi-account practice trading and a separate live Shark futures ticket. Uses React, Vite, TypeScript, Go, Gin, PostgreSQL and Supabase Auth.

For real Shark trading, see [Enable live Shark trading](docs/SHARK_VERIFICATION.md#enable-live-shark-trading).

## Run the demo

Requirements are Go 1.26.12, Node 24, npm and PostgreSQL 18 or a compatible Supabase PostgreSQL instance. The demo binds to loopback.

```sh
export MIGRATION_DATABASE_URL='postgres://LOCAL_MIGRATOR@127.0.0.1:55491/northstar'
./scripts/migrate.sh
psql -X -v ON_ERROR_STOP=1 "$MIGRATION_DATABASE_URL" -f scripts/demo-seed.sql
```

Start the API from the project root.

```sh
cd backend
APP_MODE=demo APP_ADDR=127.0.0.1:8080 APP_ORIGIN=http://127.0.0.1:5173 \
  DATABASE_URL="$MIGRATION_DATABASE_URL" go run ./cmd/api
```

Optional sample history for the demo is in `scripts/demo-history.sql`. Apply it after the demo seed to populate the performance chart with synthetic fill records.

In another terminal, run `cd frontend && npm ci && npm run dev`, then open <http://127.0.0.1:5173>. Use Trading terminal to preview and queue a BUY on several accounts. Execution monitor displays acceptance, rejection and fills. Open Positions offers managed EXIT. Settings switches between the demo master and client where the latter sees only their assigned account.

| Documentation | Focus |
| --- | --- |
| [Implementation status](docs/IMPLEMENTATION_STATUS.md) | Delivered behavior, test evidence and remaining work |
| [Architecture](docs/ARCHITECTURE.md) | API, database, worker and browser architecture |
| [Trading workflow](docs/TRADING_WORKFLOW.md) | Sizing, execution and P&L |
| [API specification](docs/API_SPECIFICATION.md) | REST contract and WebSocket behavior |
| [Shark verification](docs/SHARK_VERIFICATION.md) | Signed real-account probe, explicit order verification and timeout recovery |
| [Deployment](docs/DEPLOYMENT.md) | Runtime configuration and environment dependencies |
| [Testing](docs/TESTING.md) | Test commands and local setup |
