# ApexSync Implementation Status & Northstar Feature Matrix

| Feature | ApexSync Base | Northstar Pattern Integrated | Status |
|---|---|---|---|
| Supabase Auth & AAL2 MFA | HS256 JWT + DEMO fallback | `/auth/v1/user` verification + `RequireAAL2` | Implemented (Go + middleware) |
| Client-Controlled Authorization | `automated_trading_enabled` | `copy_authorized`, self-service authorize/revoke/rotate, pre-submit revalidation | Implemented |
| Credential Security | AES-256-GCM DEK/KEK | Format v2 AAD context binding, revision tracking, secret redaction | Implemented + unit tested |
| Automatic Account Sync | Connect-time balance read | Bounded background `SyncManager`, explicit 11 sync states, `MaxSyncAge` | Implemented |
| Permission Evidence | `UNKNOWN` gate on Shark | `PermissionEvidence` (`VERIFIED`..`UNSUPPORTED`), `VerificationSource` separation | Implemented |
| Execution Integrity & Recovery | `FOR UPDATE SKIP LOCKED` + leases | Deterministic SHA1 idempotency, `execution_attempts`, `reconcileOnly` guard | Implemented + unit tested |
| Latency Analytics (P1–P100) | `WorkerLatencyMs`, `APISubmissionMs` | T0–T13 schema, P1–P100 server aggregation, distribution skew, filters | Implemented + UI wired |
| P&L & Time-Range Reporting | `PositionBook` weighted-average | `GeneratePnLReport` (hour/day/week/month, client/coin/master, CSV) | Implemented |
| Notifications | In-memory dispatch | `PROVIDER_ACCEPTED`, `DELIVERY_UNKNOWN`, dedup, Resend & Meta WhatsApp | Implemented + unit tested |
| Migrations | `001`–`009` | `010_apexsync_enhancements.sql` (backward-compatible, RLS enabled) | Created (pending DB run) |
