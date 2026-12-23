# ApexSync Feature Enhancement — Implementation Plan

## 1. Baseline Audit Summary
- **Primary Branch:** `devanshu-apexsync-platform` (Round 2.1 & 2.2 execution integrity, multi-org `ListenerManager`, `execution_attempts`, worker leases, Socket.IO `/auth-stream/{listenKey}` namespace handling, `001`–`009` migrations).
- **Reference Branch:** `abhigyan6/northstar-workflow` (`northstar/` directory inspected for Supabase `/auth/v1/user` + AAL2 verification, SharkExchange `Private` client validation, `notify` provider delivery states, `trade/read.go` SQL analytics, and `trade/daily.go` reporting).
- **Implementation Branch:** `abhigyan6/apexsync-enhancements`.

## 2. Existing vs Missing Capabilities
| Area | Existing in ApexSync | Enhancement to Integrate |
|---|---|---|
| Auth & MFA | Local HS256 JWT + `/auth/login` (disabled in prod/LIVE) | Supabase `/auth/v1/user` + AAL2 enforcement (`RequireAAL2`), TOTP MFA enroll/verify endpoints & UI |
| Client Authorization | `automated_trading_enabled` + `RevokeClientAPI` | Client-owned `copy_authorized`, `authorize`/`revoke-authorization`, credential rotation, pre-submit revalidation |
| Credential Security | AES-256-GCM envelope (`DEK` + `KEK`) | AAD context binding (`org`, `account`, `owner`, `exchange`, `revision`, `purpose`, `format`), secret redaction |
| Account Sync & Permissions | `ConnectClientAPI` + `UNKNOWN` permission gate | Background `SyncManager`, explicit account readiness states, `PermissionEvidence` (`VERIFIED`..`UNSUPPORTED`) |
| Latency Analytics | `WorkerLatencyMs`, `APISubmissionMs`, basic P50/P95/P99 | T0–T13 timestamps, P1–P100 percentiles, distribution skew, server-side filters |
| P&L & Reporting | `PositionBook` weighted-average + CSV export | Time-range & grouped P&L reports (client, coin, master trade, hour/day/week/month) |
| Risk Engine | Global/Org emergency stop, qty/notional/exposure/loss/leverage | `MinAvailableBalanceUSDT`, `MaxSyncAgeSeconds`, `MaxSlippagePct`, risk decision audit log |
| Notifications | In-memory `IN_APP`/`EMAIL`/`WHATSAPP` stubs | `PROVIDER_ACCEPTED`/`DELIVERY_UNKNOWN`, dedup keys, Resend & Meta Cloud API providers |

## 3. Database Changes
- Add incremental migration `supabase/migrations/010_apexsync_enhancements.sql` extending `client_accounts`, `encrypted_exchange_credentials`, `account_exchange_connections`, `latency_metrics`, and adding `notification_deliveries`, `financial_report_snapshots`, and `risk_decision_logs` with RLS.

## 4. Backward Compatibility & Execution Risks
- Existing `001`–`009` migrations remain untouched.
- v1 encrypted credentials (without AAD) remain decryptable via fallback in `EnvelopeEncryptor.DecryptWithContext`.
- `LIVE_TRADING_ENABLED=false` remains enforced by default.
- Local Go compilation/test execution is currently blocked by Windows Application Control on `compile.exe` (documented in verification results).
