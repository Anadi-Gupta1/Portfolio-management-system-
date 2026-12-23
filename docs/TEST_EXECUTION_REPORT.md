# ApexSync — Test Execution Report & Test Case Explanation

**Branch Tested:** `abhigyan6/apexsync-integration` (`8111f3a`)  
**Date:** 23 December 2026  
**Environment:** WSL2 Ubuntu (`go1.23.6` / `go1.25.0`, `PostgreSQL 18.7`), Windows (`Node v26.13.1`, `Playwright Chromium 161.0.8219.4`)  
**Live Trading Flag:** `LIVE_TRADING_ENABLED=false`

---

## 1. Executive Summary

All automated backend, PostgreSQL database, load/virtual-environment, frontend, and browser E2E test suites passed with **0 failures** and **0 data races**.

| Suite | Command / Target | Status | Timing / Coverage |
|---|---|---|---|
| **Go Static Analysis & Builds** | `go vet ./...` + `go build ./cmd/api ./cmd/worker` | **PASSED** | `VET_AND_BUILD_OK` |
| **Go Race & Coverage Suite** | `go test -race -cover -count=1 ./...` | **PASSED** | All 10 tested packages green, 0 races |
| **PostgreSQL Migrations (`001`–`015`)** | `001`–`008` → `compat/before_009.sql` → `009`–`015` on clean DBs | **PASSED** | `BOTH_TEST_DBS_READY` (`apex_integ_test`, `apex_integ_flow`) |
| **PostgreSQL Durable Recovery** | `TestDurableRecovery` (`./internal/repository/...`) | **PASSED** | `0.34 s` (`1.412 s` pkg) |
| **PostgreSQL End-to-End Copy Workflow** | `TestExchangeWorkflow` (`./internal/trading/...`) | **PASSED** | `0.47 s` (`1.546 s` pkg) |
| **Master Network Virtual Env** | `TestVirtualEnvironment_MasterNetworkConditions` | **PASSED** | `1.77 s` (`2.836 s` pkg) |
| **Parallel Load Test (1–500 Clients)** | `TestParallelBatches` (`./internal/execution/...`) | **PASSED** | `0.86 s` (`1.888 s` pkg) |
| **Frontend Lint** | `tsc --noEmit && eslint src` | **PASSED** | 0 errors |
| **Frontend Unit Tests** | `vitest run` | **PASSED** | `2` files, `6/6` tests |
| **Frontend Production Build** | `tsc -b && vite build` | **PASSED** | Built `dist/` in `9.46 s` |
| **Playwright Chromium E2E** | `npx playwright test` (`e2e/login.spec.ts`) | **PASSED** | `2/2` specs in `36.8 s` |

---

## 2. Master-to-Client Order Locking & Latency Analysis

### Does a Master Trader's order lock & execute in client accounts?
**Yes.** Verified end-to-end against real PostgreSQL 18 (`TestExchangeWorkflow`):
- When the Master Trader placed a `BUY 0.01 BTC/USDT` order (`entry`), **both consenting clients** (`2/3`; the 3rd non-consenting client was blocked) had `execution_jobs` persisted in PostgreSQL, atomically locked by workers (`FOR UPDATE SKIP LOCKED`), and filled (`2/2` open positions created and preserved across service restart).
- When the Master Trader placed a `SELL reduceOnly` order (`exit`), **both client positions closed** (`0` remaining exposure, `4` `execution_attempts` recorded, `0` duplicates on event replay).

### Observed Latency (`ms` and `s`)

1. **Real PostgreSQL End-to-End (`TestExchangeWorkflow`):**
   - Full cycle (Master `entry` + restart + position restore + `exit` + audit verification across 2 consenting clients): **`470 ms` (`0.47 s`)**.

2. **Virtual Environment — Master Network Conditions (`TestVirtualEnvironment_MasterNetworkConditions`, 20 uniform server-dispatched clients):**

| Scenario | Master Detection | Dispatch Spread | Total End-to-End (20 Clients Filled) | Duplicates |
|---|---:|---:|---:|---:|
| **Healthy Master Stream (`30 ms`)** | `36.1 ms` (`0.0361 s`) | `9.39 ms` (`0.0094 s`) | **`105.13 ms` (`0.1051 s`)** | `0` |
| **Degraded Master (`350 ms` ping + WS Drop → REST Fallback)** | `1,496.5 ms` (`1.4965 s`) | `6.28 ms` (`0.0063 s`) | **`1,562.63 ms` (`1.5626 s`)** | `0` |

3. **High-Scale Parallel Load (`TestParallelBatches`, 1 to 500 concurrent clients):**

| Clients | Dispatch Spread (`ms`) | P50 (`ms`) | P99 (`ms`) | Total Batch Time (`ms` / `s`) |
|---:|---:|---:|---:|---:|
| **1** | `0.000 ms` | `13 ms` | `34 ms` | `7 ms` (`0.007 s`) |
| **5** | `0.491 ms` | `13 ms` | `34 ms` | `16 ms` (`0.016 s`) |
| **10** | `0.313 ms` | `13 ms` | `34 ms` | `27 ms` (`0.027 s`) |
| **25** | `13.292 ms` | `25 ms` | `34 ms` | `56 ms` (`0.056 s`) |
| **50** | `39.747 ms` | `26 ms` | `34 ms` | `112 ms` (`0.112 s`) |
| **100** | `78.983 ms` | `25 ms` | `34 ms` | `217 ms` (`0.217 s`) |
| **250** | `195.616 ms` | `25 ms` | `34 ms` | `542 ms` (`0.542 s`) |
| **500** | `407.283 ms` | `26 ms` | `34 ms` | `1,094 ms` (`1.094 s`) |

---

## 3. Detailed Test Case Explanations by Package

### A. PostgreSQL Integration & Crash Recovery (`internal/repository`, `internal/trading`)
- **`TestDurableRecovery` (`recovery_test.go`):** Verifies AAL2 membership enforcement, cross-organization rejection, credential rotation without an active key, operator replacement denial, stale credential revision rejection, client consent vs operator pause, risk limit tightening, event deduplication, expired lease claim recovery, reconciliation, restored exposure, report filters, `PAPER`/`LIVE` mode isolation, and daily notification delivery deduplication.
- **`TestExchangeWorkflow` (`workflow_test.go`):** Verifies typed Shark event parsing, owner-only account sync refresh, key revision rotation (`Revision == 2`), selective execution for 2 consenting clients out of 3, duplicate replay rejection, lost acknowledgement recovery, open position reconstruction across restart, managed `EXIT` closure, and 4 persisted `execution_attempts`.

### B. Exchange Adapters (`internal/exchanges`, coverage `23.4%`)
- **`TestSharkAdapter_GETSigningHeadersAndTimestamp` / `TestSharkAdapter_POSTListenKeyAndPlaceOrderSigning`:** Asserts exact `api-key` and `signature` HMAC-SHA256 headers, query-string signing for `GET`, and compact JSON string `timestamp` for `POST`.
- **`TestSharkAdapter_UnknownPermissionsAndMarketType`:** Confirms read-only `/v1/order/open-orders` returns `UNKNOWN` permissions (never assuming `READ_TRADE`), and unrecognized market types return `UNKNOWN` (never defaulting to `SPOT`).
- **`TestMatchSharkOrder` / `TestSharkReadAndWalletEvidence` / `TestSharkStatusUnavailable`:** Tests Shark order matching across array/wrapped responses, wallet/read evidence edge cases (`available`, `known_zero`, `malformed`, `missing`, `negative`, `wallet_only`, `wrong_currency`), and HTTP `401`/`403`/`404`/`408`/`429`/`500`/`503` handling.
- **Registry Adapter Tests:** `TestBinanceAdapter_RejectsWithdrawalEnabledKey`, `TestBybitAdapter_ValidatesReadTradeNoWithdraw`, `TestOKXAdapter_RequiresPassphrase`.

### C. Execution Engine & Worker Pool (`internal/execution`, coverage `67.1%`)
- **`TestStateTransitions` & `TestTerminalAndRecoveryStates`:** Enforces valid state transitions (`QUEUED` → `CLAIMED` → `SUBMITTING` → `ACCEPTED` / `PARTIALLY_FILLED` / `FILLED` / `RECONCILIATION_REQUIRED` / `CANCEL_PENDING` / `CANCELLED`) and blocks invalid transitions.
- **`TestWorkerPool_ReconciliationRequiredNeverCallsPlaceOrder` & `TestWorkerPool_ExpiredLeaseBlocksSubmissionAndRecordsAttempt`:** Proves `RECONCILIATION_REQUIRED` and expired-lease jobs call `GetOrderStatus` (`reconcileOnly`) and never blindly resubmit `PlaceOrder`.
- **`TestDispatchFailureMatrix` & `TestExchangeEvidence` & `TestRevokeWhileQueued`:** Covers `lost_ack`, `missing_key`, `missing_key_on_restart`, `partial`, `pending_lookup`, `rejected`, `revoked`, `throttled`, `uncertain_on_restart`, and verifies queued jobs are cancelled if client authorization is revoked before submission.
- **`TestParallelBatches`:** Benchmarks parallel dispatch across `1` to `500` clients.

### D. Master Stream Listener & Multi-Tenancy (`internal/listener`, coverage `72.3%`)
- **`TestListenerManager_ThreeOrganizationsConcurrent`:** Runs 3 organizations simultaneously and proves stopping `org-B` leaves `org-A` and `org-C` active without data races.
- **`TestSharkMasterListener_MockSocketIOStreamIntegration` & `TestSharkMasterListener_RejectsRootNamespaceAck`:** Validates Engine.IO v4 handshake (`0{...}`), exact `/auth-stream/{listenKey}` namespace `40` CONNECT/ACK, `2`/`3` ping/pong, `PUT /v1/retail/listen-key` renewal, and rejection of root `40` ACKs.
- **`TestSharkMasterListener_AllDocumentedEventFixturesAndPolicies` & `TestSharkMasterListener_MissingPositionSideAndNewTradeRESTRecovery` & `TestSharkMasterListener_OnAcceptAndCancelRemainingPolicy` & `TestSharkMasterListener_UnknownMarketTypeRejected`:** Validates incremental delta copying across `newOrder`, `orderPartiallyFilled`, `newTrade`, `orderFilled`, `updateOrder`, `orderCancelled`, `orderFailed`, `newPosition`, `updatePosition`, `closePosition`, and `sessionExpired`, plus REST metadata recovery and `ON_ACCEPT` cancellation detection.

### E. Risk, Security, Middleware, P&L & Notifications
- **Risk (`internal/risk`, `66.2%`):** `TestEntryAndExitBoundaries` (21 boundary cases: exact limits, exit after revoke, exit while stopped, exposure, frequency, insufficient balance, leverage, loss, margin, max size, negative, no price, outage, paused, positions, price deviation, reduce while capped, unknown permissions, value, wrong exchange, zero) + `TestValidate_*`.
- **Security (`internal/security`, `77.6%`):** `TestEnvelopeEncryptionRoundTrip` & `TestBoundEnvelope` (AES-256-GCM DEK/KEK encryption and AAD context binding).
- **Middleware (`internal/middleware`):** `TestDemoIdentityBoundary` (prevents DEMO identity leakage into non-DEMO/production contexts).
- **P&L (`internal/pnl`, `75.0%`):** `TestPositionBook_WeightedAverageAndRealizedPnL`, `TestCashFlowConservation`, `TestInvalidFillIsInert`, `TestShortAndReverse`.
- **Notifications (`internal/notifications`, `34.5%`):** `TestReceipts` (provider receipt tracking and deduplication).
- **Trading & Latency (`internal/trading`, `39.4%`):** `TestAllSyncStates` (9 sync states), `TestAutoCopy_MultiTenantIsolationAndAllClientPermissions`, `TestAutoCopy_OffAndEmergencyStopStillPropagateCancellations`, `TestVirtualEnvironment_MasterNetworkConditions`, and `latency_test.go`.

### F. Frontend Unit & Browser E2E (`frontend/`)
- **Vitest (`6/6` passed):**
  - `src/test/app.test.tsx` (`4` tests): unauthenticated redirect to `/login`, theme toggle persistence, DEMO Master navigation without manual trade ticket, and API/session error handling.
  - `src/lib/timing.test.ts` (`2` tests): P1–P100 nearest-rank percentile math and dispatch spread excluding missing timestamps.
- **Playwright Chromium E2E (`2/2` specs passed in `36.8 s`):**
  - `e2e/login.spec.ts`: Full Chromium login + TOTP MFA flow for both `master_trader` and `client` roles using local Auth and API fixtures.

---

## 4. Remaining External Verification Before Live Trading
- Hosted Supabase Auth recovery & live factor enrollment/verification.
- Restricted (non-superuser) PostgreSQL runtime role verification under RLS.
- Authorized **SharkExchange** sandbox / micro-capital verification (real `/v1/retail/listen-key`, `/auth-stream/{listenKey}` live payloads, `PlaceOrder`, `GetOrderStatus`, `CancelOrder`, and operator permission attestation).
- Real email/WhatsApp provider delivery verification.
