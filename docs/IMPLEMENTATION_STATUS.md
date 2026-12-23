# ApexSync implementation status

Local branch `abhigyan6/apexsync-integration` preserves the local enhancements at `582bb9c` and incorporates selected improvements from GitHub `fbdfe47`. Both builds share `devanshu-apexsync-platform` at `40839c4`. Northstar `2578118` supplied reference patterns. The original exchange-driven workflow remains in place. No dashboard ticket was added.

**Engineering validation passed locally. Live release remains blocked.** No hosted database, GitHub branch, deployment, real exchange account or external notification recipient was changed.

## Integration changes

The integration keeps migrations 001–015 and the existing listener and queue. No remote SQL needs to run. The [handbook](APEXSYNC_HANDBOOK.md) adapts the GitHub system diagrams to the local implementation.

- Owner-only rotation and shared manual refresh use the existing credential and sync paths. The PostgreSQL fixture checks client isolation and the replacement revision.
- The latency endpoint filters scoped session executions before computing nearest ranks. P99.9 and dispatch spread use separate measurements. Historical latency remains outside this change.
- Reports use confirmed changes within the requested UTC interval. Database tests cover three groupings, four periods and exclusion by time, owner and symbol. Browser fixtures exercise refresh, role visibility, latency filters and weekly master-trade grouping.
- Status lookup accepts alternative response shapes with strict identity matching. Local stream fixtures cover healthy and degraded connections for 20 accounts. No changes to the live Shark capability gate.

## Implemented

- Supabase authentication and TOTP screens, API and socket membership checks, client consent independent of operator pause, scoped credential encryption and replacement.
- Bounded account refresh, persistent risk ceilings, fail-closed evidence checks and revision checks at dispatch.
- PostgreSQL jobs with bounded parallelism, submission fencing, ambiguous outcome lookup and restored managed positions.
- UTC clock, dispatch spread, P1–P100 session metrics, confirmation-based reports, CSV and print, opt-in daily summaries and provider attempt states.

## Local evidence

| Check | Result and scope |
| --- | --- |
| PostgreSQL 18 | Fresh databases migrated through 015 with the pre-009 bridge. Existing production data upgrades and restricted runtime grants remain untested. |
| Go 1.26.12 macOS arm64 | Formatting clean. Vet, race suite and command builds passed. Packages without test files have compile coverage only. |
| Durable recovery | Passed with local Auth responses and database-backed membership, encryption, consent, risk, duplicate event handling, expired submission recovery, stale lease rejection, scoped reports and daily deduplication. |
| Exchange workflow | Passed in 0.15 s locally. Typed Shark frames entered the listener. Two of three clients consented. A duplicate event and lost acknowledgement produced no extra submissions. After service reconstruction, reductions closed the restored positions. Four attempts total across entry and exit. PAPER adapter only. |
| Frontend | TypeScript, ESLint, six Vitest tests and Vite production build passed. The main JS bundle was 878.51 kB before compression. Vitest emitted a chart sizing warning. |
| Chromium | Two Playwright tests passed using mocked password and existing TOTP responses for master and mobile client. DEMO smoke checked navigation, clock and percentile control. |
| Performance | Eight synthetic worker batches from 1 to 500 clients completed with unique results. See [measurement boundaries](PERFORMANCE_BENCHMARKS.md). |

## Open work

Hosted MFA enrollment and recovery, real role isolation, Shark permissions and order identity, periodic exchange position reconciliation, manual and hedge exposure, concurrent aggregate risk reservations, full historical timing, funding and fee reconciliation, and provider delivery callbacks remain open. The service reconstruction test does not exercise a forced process kill. Hosted CI, live orders and external deliveries were not run.

See [feature matrix](WORKFLOW_ALIGNMENT.md), [test reproduction](TESTING.md), [deployment](DEPLOYMENT.md) and [release gates and rollback](PRODUCTION_READINESS.md).
