# Implementation milestones

1. Create isolated project, baseline docs, build tooling and local verification.
2. Create organization, identity, mode, account, command, fill and event schemas. Verify cross-tenant and client-level RLS using PostgreSQL.
3. Build navigation, dark/light tokens, auth entry and operational workspace.
4. Add account onboarding, consent, participation, per-account stop and permissions. Add the read-only Shark research adapter pending verified credentials and market contract.
5. Test sizing, BUY, SELL, EXIT, duplicate submission and partial-fill accounting. Persist one job per target, assign bounded workers, write venue evidence and reconcile it transactionally.
6. Verify risk re-checks, emergency stop, job recovery, unknown submissions and multi-client isolation.
7. Add WebSocket invalidation, latency, reporting and in-app notifications.
8. Verify local workflows through REST and browser, then validate container preparation and document readiness gaps.

9. Align master onboarding, client-owned wallet checks, simulated batch dispatch timing, EXIT and UTC interval reporting with [the master trader workflow](WORKFLOW_ALIGNMENT.md).
10. Verify live account capability, attribution and settlement contracts before extending the single-account Shark order journal to client batches.
