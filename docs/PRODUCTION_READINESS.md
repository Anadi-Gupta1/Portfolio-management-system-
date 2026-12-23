# Production readiness

**Release decision — keep live execution disabled.** This branch is suitable for isolated engineering validation. No real exchange order, provider send, hosted migration or deployment was performed.

## Before a live pilot

1. Provision a dedicated staging database and verify tenant policies using the actual runtime, worker, authenticated and anonymous roles. Exercise two organizations, multiple users and socket expiry. Verify hosted enrollment, recovery, logout, revoked membership and token refresh.
2. Confirm the exchange permits delegated replication. Obtain permission evidence, withdrawal restrictions, product capability, wallet availability, precision, minimum order, symbol and rate-limit rules. Verify cancellation and status lookup against real provider-defined identifiers using an approved environment. Shark currently fails the live submission gate.
3. Prove unique identity and recovery after a lost acknowledgement, listener gaps, worker termination, database outage and overlapping replicas. Reconcile all outstanding orders and retired-key cases before resuming.
4. Validate external/manual exposure, position identity, hedge mode, strategy attribution, concurrent limits and fee corrections against exchange statements. Rehearse a partial reduction and full close.
5. Validate opt-in contacts, delivery receipts and callbacks. Measure database-to-exchange dispatch and browser delivery under the intended workload. Set alert thresholds using those results.
6. Rehearse database and key restoration. Run the regression suite on the deployment toolchain. Review remaining gaps in [workflow alignment](WORKFLOW_ALIGNMENT.md).

## Rollback

Stop new copying and disable external delivery. Quiesce workers. Snapshot outstanding jobs, attempt IDs, confirmations and provider receipts. Preserve the KEK and database backup. Roll back the UI separately if needed. An older API cannot decrypt format 2 or enforce the new submission fences. Keep execution off during a rollback and restore a compatible application and database pair in isolation. Reconcile orders against the exchange before accepting new work. Never replay a queue from a backup directly into an exchange.
