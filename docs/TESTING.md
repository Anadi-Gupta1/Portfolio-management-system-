# Testing Guide

## Frontend Tests (Vitest + React Testing Library)
```bash
cd frontend
npm run lint
npm run test
npm run build
```

## Backend Tests (Go + Race Detector)
```bash
cd backend
go vet ./...
go test -race -v ./...
```

## Coverage Areas
- **Risk Engine (`internal/risk/engine_test.go`)**: Valid orders, global emergency stop, unsafe withdrawal-enabled API keys.
- **Execution State Machine (`internal/execution/statemachine_test.go`)**: Valid and invalid state transitions.
- **P&L Engine (`internal/pnl/calculator_test.go`)**: Weighted-average cost basis, partial closes, fee accounting.
- **Credential Security (`internal/security/crypto_test.go`)**: AES-256-GCM envelope encryption round-trip and masking.
- **Multi-Client Parallel Execution (`internal/trading/service_test.go`)**: 10-client fan-out, partial fill + timeout reconciliation, idempotency, and client-to-client isolation.
- **Frontend (`src/test/app.test.tsx`)**: Protected routes, Light/Dark theme persistence, DEMO workflow navigation, decimal-safe math.

## PostgreSQL integration tests

Use two different empty disposable local databases with names beginning with `apex_`. Export PGHOST as an absolute local Unix socket directory and set PGPORT and PGUSER. Apply the [migration sequence](DEPLOYMENT.md) to each database separately. The tests commit fixture rows. Run from backend, substituting the names you created.

```bash
PGDATABASE=apex_recovery APEX_TEST_DB=apex_recovery go test -race -count=1 -v -run TestDurableRecovery ./internal/repository
PGDATABASE=apex_flow APEX_FLOW_DB=apex_flow go test -race -count=1 -v -run TestExchangeWorkflow ./internal/trading
go build ./cmd/...
```

Check for PASS on each named test. Missing environment guards cause SKIP. These tests use HTTP fixtures and simulated execution. Use a new database for every repetition.

## Browser tests

From frontend after `npm ci`, install Chromium with `npx playwright install chromium` and run `npm run test:e2e`. The login tests intercept network responses for password and an existing TOTP factor. Verify enrollment and recovery separately on an isolated hosted tenant.
