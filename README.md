# Multi-Client Automated Crypto Trading Platform

ApexSync observes trades placed on the master exchange and distributes eligible copies through bounded workers. The dashboard manages account access, risk and monitoring. See [local verification](docs/IMPLEMENTATION_STATUS.md) and [live release blockers](docs/PRODUCTION_READINESS.md).

## Architecture Overview

- **Frontend (`frontend/`)**: React 18, Vite, strict TypeScript, Tailwind CSS, TanStack Query, Zustand, React Hook Form + Zod, Recharts, Lucide Icons, WebSocket client.
- **Backend (`backend/`)**: Go (Golang), Gin framework, `pgx/v5`, `gorilla/websocket`, structured `slog` logging, AES-256-GCM credential encryption, bounded concurrent worker pools, durable PostgreSQL job queue, and exchange adapters (Shark Exchange + Mock/Paper adapter + extensible Binance/Bybit/OKX interfaces).
- **Database (`supabase/`)**: Supabase PostgreSQL schema with `NUMERIC` financial precision, Row Level Security (RLS), tenant isolation, immutable financial ledger, and transactional outbox.

See [Delta India client setup and verification](docs/DELTA_INDIA.md) for Shark master accounts.

## Trading Modes

1. **DEMO**: Simulated market data & mock execution; zero external exchange calls.
2. **PAPER**: Dedicated paper execution engine / sandbox; records simulated fills separately from live fills.
3. **LIVE**: Disabled by default (`LIVE_TRADING_ENABLED=false`). Requires explicit administrator activation, verified exchange permissions, active client authorization, and configured risk limits.

## Quick Start (Local Development)

1. Copy environment variables:
   ```bash
   cp .env.example .env
   ```
2. Follow [database setup](docs/DEPLOYMENT.md) through 016, including the pre-009 compatibility step. Export the configured backend variables in the API shell and provide only public Vite settings to the frontend.
3. Start the Go backend:
   ```bash
   cd backend
   go run ./cmd/api
   ```
4. Start the React frontend:
   ```bash
   cd frontend
   npm install
   npm run dev
   ```

## Documentation

See [`docs/`](docs/) for complete architectural, database, API, security, exchange integration, testing, and operations documentation:

- [Engineering handbook](docs/APEXSYNC_HANDBOOK.md) · [Illustrated PDF](docs/APEXSYNC_HANDBOOK.pdf)
- [Architecture](docs/ARCHITECTURE.md)
- [Database Schema](docs/DATABASE_SCHEMA.md)
- [API Documentation](docs/API_DOCUMENTATION.md)
- [Exchange Integration](docs/EXCHANGE_INTEGRATION.md)
- [Trading Workflow](docs/TRADING_WORKFLOW.md)
- [Execution State Machine](docs/EXECUTION_STATE_MACHINE.md)
- [Security](docs/SECURITY.md)
- [Deployment](docs/DEPLOYMENT.md)
- [Environment Variables](docs/ENVIRONMENT_VARIABLES.md)
- [Testing](docs/TESTING.md)
- [Operations Runbook](docs/OPERATIONS_RUNBOOK.md)
- [Disaster Recovery](docs/DISASTER_RECOVERY.md)
- [Troubleshooting](docs/TROUBLESHOOTING.md)
