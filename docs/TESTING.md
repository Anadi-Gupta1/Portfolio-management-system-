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
