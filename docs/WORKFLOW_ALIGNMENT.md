# Workflow Alignment — Exchange-Driven Master-to-Client Replication

ApexSync preserves its exchange-driven trade origination model:
1. Master Trader places trades directly on SharkExchange's official UI/app.
2. `ListenerManager` maintains independent per-organization `SharkMasterListener` instances over Engine.IO v4 + Socket.IO `/auth-stream/{listenKey}` with `PUT /v1/retail/listen-key` renewal and REST reconciliation.
3. Events are normalized, deduplicated, and persisted to `master_detected_events` before advancing `master_listener_cursors`.
4. `Service.dispatchCopyExecution` validates each client independently via `risk.Validate` (including `CopyAuthorized`, `PermissionEvidenceStatus`, `SyncStatus`, `MinAvailableBalanceUSDT`, `MaxSyncAgeSeconds`) and writes `master_trade_commands` + `execution_jobs` with deterministic idempotency keys.
5. PostgreSQL (`ClaimQueuedExecutionJobs` / `ClaimExpiredOrReconcilableJobs` with `FOR UPDATE SKIP LOCKED` and 30s worker leases) is the single authoritative queue.
6. `WorkerPool` records `execution_attempts`, isolates `RECONCILIATION_REQUIRED` jobs to `reconcileOnly`, and propagates `ON_ACCEPT` cancellations even when Auto-Copy is OFF or Emergency Stop is active.
