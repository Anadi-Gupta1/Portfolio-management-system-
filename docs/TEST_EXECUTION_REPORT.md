# ApexSync test execution report

**Result — passed locally on 23 December 2026.** The application under test was integration commit `8111f3a`. The test branch is `abhigyan6/apexsync-test-coverage`. Changes are limited to tests, runners and documentation.

| Suite | Passed | Failed |
| --- | ---: | ---: |
| Go tests including named subcases | 166 | 0 |
| Separate PostgreSQL workflows | 2 | 0 |
| Vitest | 15 | 0 |
| Playwright Chromium | 5 | 0 |
| **Total** | **188** | **0** |

The Go count uses 51 passing top-level tests, replacing 10 parent tests with their 125 named subtests. Loops inside tests count once. The two guarded database tests skipped the ordinary Go run and passed separately against freshly migrated databases. The totals include existing and new tests. Repeated runs are counted once.

Go formatting, vet, race detection, command builds, TypeScript, ESLint and the Vite production build passed. Go statement coverage was **37.0%** for the standard instrumented run, excluding separate database workflows. Browser runs used local Auth and API fixtures. The build warned about the 878.51 kB JavaScript bundle. The local readiness check reported DEMO_IN_MEMORY and live trading disabled.

## Reproduce

Run `./scripts/test-all.sh` from the repository root with Go and its race toolchain, Node, frontend dependencies, Playwright Chromium, PostgreSQL server and client tools on PATH. Install frontend dependencies with `npm ci` and Chromium with `npx playwright install chromium` from frontend. Run as a non-root user. The database runner creates a temporary Unix-socket-only PostgreSQL cluster, applies the pre-009 compatibility step and migrations through 015 to two independent databases, checks for explicit PASS results and cleans up its cluster. It can also run separately with `./scripts/test-postgres.sh`.

## Database workflows executed

- **TestDurableRecovery** passed. Covered AAL2 membership, wrong organization, rotation without an active key, operator replacement denial, stale revision rejection, consent, risk tightening, event deduplication, expired claims, reconciliation, restored exposure, report filters, mode isolation and daily delivery deduplication.
- **TestExchangeWorkflow** passed. Covered typed Shark event parsing, owner-only refresh, key revision replacement, two consenting clients out of three, duplicate replay, lost acknowledgement, position reconstruction, managed exit and four recorded attempts. The PAPER adapter handled orders.

## Frontend cases executed

The following 15 Vitest cases passed.

1. Protected route redirects to login.
2. Theme toggles and persists locally.
3. Demo master reaches the copy monitor without a manual trade ticket.
4. Decimal calculations preserve financial precision.
5. Nearest ranks cover P1–P100, P99.9 and missing samples.
6. Dispatch spread excludes unrelated events and missing timestamps.
7. HTTP 401 clears the matching expired session.
8. HTTP 403 preserves the session and error metadata.
9. HTTP 409 preserves the session and error metadata.
10. HTTP 429 preserves the session without retrying.
11. HTTP 503 preserves the session and error metadata.
12. A late 401 cannot clear a refreshed session.
13. Rotation sends credentials in the POST body with the correct tenant.
14. Initial connection uses the correct separate endpoint.
15. Request timeout aborts without replay.

The following five Chromium cases passed.

1. Private route redirect and rejected password.
2. Recovery request with local sign-in redirect.
3. First enrollment QR display and rejected TOTP without session activation.
4. Master sign-in, MFA, refresh, rotation visibility, latency filter, weekly report, CSV contents and invalid date handling.
5. Mobile client sign-in, MFA, restricted navigation and token storage check.

## Remaining verification

Hosted Supabase recovery and factor changes, restricted PostgreSQL runtime roles, real Shark permission and wallet evidence, exchange-side order identity, live fills, provider delivery, process termination during submission, network partitions and sustained multi-replica load remain unverified. No real orders or external notifications were sent. Simulated 20-client stream loss and worker batches through 500 clients do not establish real exchange capacity.

## Go execution inventory

Each entry below passed. The inventory comes from the instrumented Go JSON test output. Individual subcases are shown in place of their parent tests.

### api (47)

- `TestSessionRoutes//audit`
- `TestSessionRoutes//clients`
- `TestSessionRoutes//exchanges/shark/pause`
- `TestSessionRoutes//master/automation`
- `TestSessionRoutes//master/connection`
- `TestSessionRoutes//master/events`
- `TestSessionRoutes//master/positions`
- `TestSessionRoutes//master/reconcile`
- `TestSessionRoutes//trading/emergency-stop`
- `TestSessionRoutes/LIVE`
- `TestSessionRoutes/PAPER`
- `TestSessionRoutes/action=unknown`
- `TestSessionRoutes/from=2025-01-01T00:00:00Z&to=2025-01-01T00:00:00Z`
- `TestSessionRoutes/from=yesterday`
- `TestSessionRoutes/metric=fee`
- `TestSessionRoutes/to=later`
- `TestUnauthenticatedRoutes/GET_/accounts`
- `TestUnauthenticatedRoutes/GET_/analytics/latency`
- `TestUnauthenticatedRoutes/GET_/audit`
- `TestUnauthenticatedRoutes/GET_/auth/me`
- `TestUnauthenticatedRoutes/GET_/dashboard`
- `TestUnauthenticatedRoutes/GET_/exchanges`
- `TestUnauthenticatedRoutes/GET_/executions`
- `TestUnauthenticatedRoutes/GET_/latency/percentiles`
- `TestUnauthenticatedRoutes/GET_/master/connection`
- `TestUnauthenticatedRoutes/GET_/master/events`
- `TestUnauthenticatedRoutes/GET_/master/positions`
- `TestUnauthenticatedRoutes/GET_/notifications`
- `TestUnauthenticatedRoutes/GET_/notifications/daily`
- `TestUnauthenticatedRoutes/GET_/positions`
- `TestUnauthenticatedRoutes/GET_/reports/confirmations`
- `TestUnauthenticatedRoutes/POST_/accounts/fixture/connect`
- `TestUnauthenticatedRoutes/POST_/accounts/fixture/revoke`
- `TestUnauthenticatedRoutes/POST_/accounts/fixture/rotate-credentials`
- `TestUnauthenticatedRoutes/POST_/accounts/fixture/sync`
- `TestUnauthenticatedRoutes/POST_/accounts/fixture/toggle-automation`
- `TestUnauthenticatedRoutes/POST_/accounts/fixture/verify-permissions`
- `TestUnauthenticatedRoutes/POST_/clients`
- `TestUnauthenticatedRoutes/POST_/exchanges/shark/pause`
- `TestUnauthenticatedRoutes/POST_/master/automation`
- `TestUnauthenticatedRoutes/POST_/master/connection`
- `TestUnauthenticatedRoutes/POST_/master/connection/revoke`
- `TestUnauthenticatedRoutes/POST_/master/connection/test`
- `TestUnauthenticatedRoutes/POST_/master/reconcile`
- `TestUnauthenticatedRoutes/POST_/trading/emergency-stop`
- `TestUnauthenticatedRoutes/PUT_/accounts/fixture/limits`
- `TestUnauthenticatedRoutes/PUT_/notifications/daily`

### config (7)

- `TestModeGuards/LIVE_unexpected`
- `TestModeGuards/LiVe_`
- `TestModeGuards/_`
- `TestModeGuards/_demo__false`
- `TestModeGuards/live_false`
- `TestModeGuards/paper_false`
- `TestModeGuards/unknown_false`

### exchanges (21)

- `TestBinanceAdapter_RejectsWithdrawalEnabledKey`
- `TestBybitAdapter_ValidatesReadTradeNoWithdraw`
- `TestMatchSharkOrder`
- `TestOKXAdapter_RequiresPassphrase`
- `TestSharkAdapter_GETSigningHeadersAndTimestamp`
- `TestSharkAdapter_POSTListenKeyAndPlaceOrderSigning`
- `TestSharkAdapter_UnknownPermissionsAndMarketType`
- `TestSharkReadAndWalletEvidence/available`
- `TestSharkReadAndWalletEvidence/known_zero`
- `TestSharkReadAndWalletEvidence/malformed`
- `TestSharkReadAndWalletEvidence/missing`
- `TestSharkReadAndWalletEvidence/negative`
- `TestSharkReadAndWalletEvidence/wallet_only`
- `TestSharkReadAndWalletEvidence/wrong_currency`
- `TestSharkStatusUnavailable/401`
- `TestSharkStatusUnavailable/403`
- `TestSharkStatusUnavailable/404`
- `TestSharkStatusUnavailable/408`
- `TestSharkStatusUnavailable/429`
- `TestSharkStatusUnavailable/500`
- `TestSharkStatusUnavailable/503`

### execution (31)

- `TestDispatchFailureMatrix/lost_ack`
- `TestDispatchFailureMatrix/missing_key`
- `TestDispatchFailureMatrix/missing_key_on_restart`
- `TestDispatchFailureMatrix/normal`
- `TestDispatchFailureMatrix/partial`
- `TestDispatchFailureMatrix/pending_lookup`
- `TestDispatchFailureMatrix/rejected`
- `TestDispatchFailureMatrix/revoked`
- `TestDispatchFailureMatrix/throttled`
- `TestDispatchFailureMatrix/uncertain_on_restart`
- `TestExchangeEvidence/ACCEPTED_0@0`
- `TestExchangeEvidence/ACCEPTED_1@100`
- `TestExchangeEvidence/CANCELLED_-1@100`
- `TestExchangeEvidence/CANCELLED_1@100`
- `TestExchangeEvidence/CANCELLED_3@100`
- `TestExchangeEvidence/FILLED_1@100`
- `TestExchangeEvidence/FILLED_2@0`
- `TestExchangeEvidence/FILLED_2@100`
- `TestExchangeEvidence/PARTIALLY_FILLED_0.001@100`
- `TestExchangeEvidence/PARTIALLY_FILLED_0@0`
- `TestExchangeEvidence/PARTIALLY_FILLED_2@100`
- `TestExchangeEvidence/REJECTED_0@0`
- `TestExchangeEvidence/REJECTED_1@100`
- `TestExchangeEvidence/SUBMITTED_0@0`
- `TestExchangeEvidence/UNKNOWN_0@0`
- `TestParallelBatches`
- `TestRevokeWhileQueued`
- `TestStateTransitions`
- `TestTerminalAndRecoveryStates`
- `TestWorkerPool_ExpiredLeaseBlocksSubmissionAndRecordsAttempt`
- `TestWorkerPool_ReconciliationRequiredNeverCallsPlaceOrder`

### listener (7)

- `TestListenerManager_ThreeOrganizationsConcurrent`
- `TestSharkMasterListener_AllDocumentedEventFixturesAndPolicies`
- `TestSharkMasterListener_MissingPositionSideAndNewTradeRESTRecovery`
- `TestSharkMasterListener_MockSocketIOStreamIntegration`
- `TestSharkMasterListener_OnAcceptAndCancelRemainingPolicy`
- `TestSharkMasterListener_RejectsRootNamespaceAck`
- `TestSharkMasterListener_UnknownMarketTypeRejected`

### middleware (1)

- `TestDemoIdentityBoundary`

### notifications (1)

- `TestReceipts`

### pnl (4)

- `TestCashFlowConservation`
- `TestInvalidFillIsInert`
- `TestPositionBook_WeightedAverageAndRealizedPnL`
- `TestShortAndReverse`

### risk (25)

- `TestEntryAndExitBoundaries/exact_limits`
- `TestEntryAndExitBoundaries/exit_after_revoke`
- `TestEntryAndExitBoundaries/exit_while_stopped`
- `TestEntryAndExitBoundaries/exposure`
- `TestEntryAndExitBoundaries/frequency`
- `TestEntryAndExitBoundaries/insufficient`
- `TestEntryAndExitBoundaries/leverage`
- `TestEntryAndExitBoundaries/loss`
- `TestEntryAndExitBoundaries/margin`
- `TestEntryAndExitBoundaries/max_size`
- `TestEntryAndExitBoundaries/negative`
- `TestEntryAndExitBoundaries/no_price`
- `TestEntryAndExitBoundaries/outage`
- `TestEntryAndExitBoundaries/paused`
- `TestEntryAndExitBoundaries/positions`
- `TestEntryAndExitBoundaries/price_deviation`
- `TestEntryAndExitBoundaries/reduce_while_capped`
- `TestEntryAndExitBoundaries/unknown_permissions`
- `TestEntryAndExitBoundaries/value`
- `TestEntryAndExitBoundaries/wrong_exchange`
- `TestEntryAndExitBoundaries/zero`
- `TestValidate_EnforcesAllClientPermissionsAndLimitPrice`
- `TestValidate_GlobalEmergencyStopBlocks`
- `TestValidate_PassesValidOrder`
- `TestValidate_WithdrawalEnabledRejected`

### security (2)

- `TestBoundEnvelope`
- `TestEnvelopeEncryptionRoundTrip`

### trading (17)

- `TestAllSyncStates/BALANCE_UNKNOWN`
- `TestAllSyncStates/NOT_CONNECTED`
- `TestAllSyncStates/PENDING`
- `TestAllSyncStates/READ_ONLY`
- `TestAllSyncStates/STALE`
- `TestAllSyncStates/SYNCED`
- `TestAllSyncStates/SYNC_FAILED`
- `TestAllSyncStates/UNVERIFIED`
- `TestAllSyncStates/WITHDRAWAL_ENABLED`
- `TestAutoCopy_MultiTenantIsolationAndAllClientPermissions`
- `TestAutoCopy_OffAndEmergencyStopStillPropagateCancellations`
- `TestAutoCopy_OnAcceptCancellationPropagatesToClientExchange`
- `TestLatencyFilterExclusions`
- `TestScopedTiming`
- `TestSyncStates`
- `TestVirtualEnvironment_MasterNetworkConditions/Degraded_Master_Network_HighPing_350ms_And_WSDrop_RESTFallback`
- `TestVirtualEnvironment_MasterNetworkConditions/Healthy_Master_Network_30ms`

### websocket (3)

- `TestAuthenticatedSocketLifecycle`
- `TestConcurrentHistory`
- `TestScopedFanout`
