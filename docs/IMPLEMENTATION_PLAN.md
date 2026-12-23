# ApexSync enhancement implementation plan

**Goal** — Replicate authorized exchange-originated orders with attributable evidence for every submission, fill, position and notification.

**Architecture** — Keep the existing Gin API, listener manager, trading service, exchange registry, worker pool, PostgreSQL queue, Supabase policies, WebSocket hub, React/Vite pages and Zustand store. The master trades externally. Preserve DEMO, PAPER and LIVE. No ticket or new broker.

**Spec** — [Implementation request](IMPLEMENTATION_SPEC.md). Base 40839c4, reference 2578118 under northstar/. This is a local branch. External orders and deliveries require separate authorization.

## Baseline and constraints

The API process starts the listener and workers. The standalone worker currently polls database health. The listener persists cumulative deltas before dispatch. The database worker decrypts at claim time, then queues credentials in memory. Failed jobs can return to submission after uncertain transport failures. Client permissions are manually asserted. Login uses a local endpoint that refuses LIVE. Notifications set SENT without calling a provider. The UI already includes the copy monitor.

A fresh PostgreSQL run stopped at 009 line 53. The 001 execution_attempts table lacks organization_id, so 009 skips creation and fails adding a policy. Keep 001–009 byte-identical. Supply an idempotent pre-009 compatibility step and an incremental repair for upgrades. Refuse ambiguous historical mappings. Frontend build and four tests passed. Backend initially lacks go.sum. Resolve checksums and record actual baseline results.

## Review focus

- Revocation or key rotation after enqueue must invalidate eligibility at submission.
- A lost acknowledgement followed by a lease expiry must select reconciliation only.
- Duplicate fills from the stream and REST must produce one accounting entry.
- A closing order on a mixed manual and managed position must preserve unrelated exposure.
- Cross-tenant HTTP, WebSocket and database access must fail, including after membership changes.

## Tasks

For each task write a regression test, observe the failure, implement, rerun the scoped suite and commit only the task files. All migrations after 009 are additive. Preserve existing public interfaces with compatible extensions.

1. **Identity and consent.** Extend backend/internal/{middleware,api,websocket,repository,trading}, frontend/src/{pages/LoginPage.tsx,pages/ClientsPage.tsx,stores/useAppStore.ts,lib/api.ts}. Verify Supabase identity and derive membership from organization_members. Gate sensitive writes on AAL2. Bind session, socket and database to the same owner. Test login, recovery, MFA, cross-client reads, consent and pause.
2. **Credential lifecycle.** Extend internal/security/crypto.go and repository/postgres.go with versioned context-bound envelopes and revision checks. Verify legacy reads, constrained migration, rotation, stale writes and redaction.
3. **Account sync.** Extend existing adapter capabilities and trading service with bounded refresh, freshness and evidence states. Persist revision-scoped balances, orders and positions. Test stale, unsupported and rejected permission evidence and loss of connectivity.
4. **Exchange contract.** Verify Shark signed requests, identifiers, listen-key lifecycle, wallet fields, precision and position responses in internal/exchanges and listener against official examples. Block unsupported LIVE capabilities. Use local HTTP and socket fixtures.
5. **Recovery.** Extend execution/worker.go, trading/service.go and repository/postgres.go. Persist intent before I/O, fence claims, recheck current eligibility and route every uncertain result to reconciliation. Test duplicate events, interruption, stale claims, partial acknowledgements and cancellation.
6. **Position exits.** Extend listener, trading and pnl to attribute fills to account, strategy, symbol, position and direction. Test partials, reversals, manual changes, missing positions and reductions bounded by actual managed exposure.
7. **Timing.** Store T0–T13 in the existing telemetry model where observable. Expose scoped range percentiles and dispatch spread in API and monitoring pages. Test clocks, missing samples, filters and P1–100.
8. **Risk.** Persist and enforce account, market and organization limits in risk/engine.go and worker preflight. Test blocked entries, authorized reductions, stale balances and stop/resume.
9. **Reporting.** Extend immutable fills, ledger and snapshots. Group exact decimals by currency, client, event, market, strategy and interval. Verify partial-fill accounting, UTC boundaries, restart, CSV and print.
10. **Delivery.** Extend notifications/service.go and cmd/worker with opt-in durable email and WhatsApp delivery. Test provider acceptance, uncertainty, duplicate schedules and failure isolation.
11. **Benchmarks.** Exercise fixture batches at 1, 5, 10, 25, 50, 100, 250 and 500. Record timing distributions, resource usage, recovery and missing/duplicate counts with explicit measurement scope.
12. **Regression.** Run go vet ./..., go test -race ./..., PostgreSQL migration and restart tests, frontend TypeScript, ESLint, Vitest, production build and Playwright. Record measured outcomes, feature matrix, environment, API, rollback and live verification gaps in docs. Review the full branch before handoff.
