# MASTER IMPLEMENTATION PROMPT — APEXSYNC FEATURE ENHANCEMENT

## 1. Project objective

Enhance the existing ApexSync platform by selectively incorporating
the missing capabilities and superior implementations from Northstar.

ApexSync is the PRIMARY and AUTHORITATIVE codebase.
Northstar is a REFERENCE implementation only.

The objective is to deliver a production-ready, multi-client automated
copy-trading platform capable of real exchange execution, parallel
order distribution, independent account risk management, precise
latency measurement, secure credential management and financial reporting.

## 2. Repository references

Repository:
https://github.com/Anadi-Gupta1/Portfolio-management-system-

Primary branch:
devanshu-apexsync-platform

Reference branch:
abhigyan6/northstar-workflow

Northstar source directory:
northstar/

Create a new implementation branch from the latest ApexSync branch:

abhigyan6/apexsync-enhancements

Do not modify either original branch directly.

## 3. NON-NEGOTIABLE ARCHITECTURE REQUIREMENTS

Preserve the existing ApexSync architecture, execution model,
business logic, directory structure and operational workflow.

Do not:

- Rewrite ApexSync from scratch.
- Replace its architecture with Northstar's architecture.
- Merge the entire Northstar codebase.
- Introduce a second backend or execution engine.
- Replace the existing master exchange listener.
- Replace the existing replication engine.
- Replace the existing worker pool.
- Replace the existing PostgreSQL job queue.
- Replace the existing recovery mechanism.
- Introduce a separate authentication application.
- Introduce duplicate database tables for existing entities.
- Change existing API contracts unnecessarily.
- Replace frontend design conventions or state management.
- Introduce Redis, Kafka or RabbitMQ without demonstrated necessity.
- Add a master BUY, SELL or EXIT trading terminal.
- Introduce an alternative trade origination workflow.
- Make simulation the primary execution path.
- Remove existing DEMO, PAPER or LIVE modes.

All enhancements must integrate into ApexSync's existing modules,
interfaces, services, repositories, middleware and database model.

Prefer extending existing implementations over creating replacements.

Existing migrations must remain immutable. Add new incremental
migrations using ApexSync's migration conventions.

## 4. ORIGINAL TRADING WORKFLOW — MUST BE PRESERVED

The Master Trader places trades directly through the exchange's
official application or website, such as Shark Exchange or Binance.

ApexSync observes authorized exchange activity and automatically
replicates eligible trades across connected client accounts.

The required workflow is:

1. Master Trader authenticates with ApexSync.
2. Master Trader completes MFA.
3. Master Trader connects an authorized exchange account.
4. Clients connect their independently authorized exchange accounts.
5. ApexSync synchronizes account readiness and permissions.
6. Master Trader executes a trade on the exchange's own interface.
7. ApexSync detects the exchange event.
8. The existing listener normalizes and persists the event.
9. The existing replication engine calculates client instructions.
10. The existing risk engine validates each account independently.
11. The existing execution engine distributes eligible orders in parallel.
12. Each client's exchange processes its independent order.
13. ApexSync monitors acknowledgements, fills and failures.
14. Master position reductions and exits are detected automatically.
15. Corresponding managed client positions are reduced or closed.
16. ApexSync calculates performance, fees, latency and reports.

The dashboard serves as an authentication, administration,
configuration, monitoring, analytics and reporting interface.

Trade origination remains entirely exchange-driven.

## 5. PHASE ZERO — MANDATORY CODEBASE AUDIT

Before implementing changes:

- Read all applicable AGENTS.md instructions.
- Inspect both branches at their current commit SHAs.
- Read ApexSync's actual source code and migrations.
- Trace the complete production execution path.
- Inspect Northstar implementations corresponding to each requirement.
- Identify existing ApexSync functionality before adding new code.
- Verify which features are functional, partial, mocked or disconnected.
- Identify implementation differences between documentation and code.
- Document baseline test and build results.
- Review the existing database schema and RLS policies.
- Review all LIVE execution gates and recovery mechanisms.

Create an implementation plan containing:

- Existing functionality.
- Missing functionality.
- Files requiring modification.
- Database changes.
- Backward compatibility considerations.
- Acceptance tests.
- Execution risks.

Maintain a clear distinction between implemented capabilities,
tested capabilities and real-exchange-verified capabilities.

## 6. FEATURE 1 — SUPABASE AUTHENTICATION AND MFA

Priority: P0

Reference Northstar's authenticated session management and MFA flow.

Implement within ApexSync's existing authentication architecture:

- Real Supabase email/password authentication.
- Secure login and logout.
- Password recovery.
- TOTP authenticator enrollment.
- QR-based MFA setup.
- MFA verification.
- Existing-factor challenge during login.
- Session expiration handling.
- Secure session refresh.
- Assurance-level verification.
- Server-side role verification.
- Organization membership verification.
- Tenant isolation.

Require verified AAL2 authentication for sensitive actions:

- Connecting exchange credentials.
- Replacing credentials.
- Revoking exchange access.
- Granting client authorization.
- Enabling automated replication.
- Changing risk limits.
- Changing live execution settings.
- Resuming emergency-stopped trading.
- Performing sensitive administrative actions.

Preserve ApexSync's existing roles:

- master_trader
- client
- platform_admin

Integrate with the existing middleware, route protection,
frontend session store and navigation.

Prevent demo authentication and fallback sessions from granting
access to production or LIVE resources.

## 7. FEATURE 2 — CLIENT-CONTROLLED AUTHORIZATION

Priority: P0

Implement individual client account ownership and consent using
Northstar's authorization model as a reference.

Each client must be able to:

- Authenticate independently.
- Access only their authorized accounts.
- Connect their own exchange API credentials.
- Verify their exchange connection.
- Grant copy-trading authorization.
- Revoke authorization.
- Pause their participation.
- Resume permitted participation.
- Rotate their API credentials.
- Disconnect their exchange account.
- View their executions, positions and financial reports.

Master Traders must be able to:

- Register and manage client relationships.
- View sanitized connection information.
- View account readiness.
- Configure permitted execution settings.
- Configure risk limits within client-authorized boundaries.
- Pause individual client participation.
- Monitor client execution performance.

Master Traders and administrators must never receive plaintext
client credentials through the dashboard or API responses.

Implement database-level ownership isolation and server-side
authorization checks.

Authorization revocation must immediately prevent new submissions,
including previously queued jobs.

Revalidate authorization immediately before exchange submission.

Preserve reconciliation for orders already accepted by exchanges.

## 8. FEATURE 3 — CREDENTIAL ENCRYPTION AND SECURITY

Priority: P0

Preserve ApexSync's existing AES-256-GCM envelope encryption.

Retain:

- Key Encryption Key (KEK).
- Individual Data Encryption Keys (DEKs).
- Random nonces.
- Encrypted credential envelopes.
- Key version metadata.

Incorporate Northstar's credential ownership binding and
credential lifecycle protections.

Add authenticated context binding using:

- Organization ID.
- Account ID.
- Credential owner ID.
- Exchange identifier.
- Credential revision.
- Credential purpose.
- Encryption format version.

Implement:

- Credential revision control.
- Concurrent-update protection.
- Stale credential detection.
- Key rotation support.
- Secure credential replacement.
- Secure credential revocation.
- Restricted worker access.
- Sanitized credential metadata.
- Secret redaction in logs and error responses.

Maintain backward compatibility with existing encrypted records.

Use a versioned migration strategy for existing credentials.
Verify successful decryption and re-encryption before retiring
previous credential formats.

Use established cryptographic libraries and standard authenticated
encryption APIs.

Never expose secrets through frontend bundles, source control,
logs, analytics, notifications or API responses.

## 9. FEATURE 4 — AUTOMATIC ACCOUNT SYNCHRONIZATION

Priority: P0

Extend ApexSync's existing exchange adapter interfaces and
account management services.

Implement automatic synchronization for:

- API connectivity.
- Credential validity.
- Wallet balance.
- Available trading balance.
- Locked balance.
- Margin balance.
- Available margin.
- Open positions.
- Open orders.
- Account trading status.
- Trading permissions.
- Last successful synchronization.
- Last synchronization failure.
- Exchange connectivity health.

Support synchronization through:

- Initial account connection.
- Credential replacement.
- Configurable background refresh.
- Supported authenticated exchange streams.
- Manual synchronization.
- Reconnection recovery.
- Pre-execution freshness checks.

Use bounded background concurrency and exchange-specific rate limits.

Avoid unnecessary synchronous network calls inside the critical
execution path.

Maintain an explicit freshness policy for cached account data.

Display unavailable or stale balances accurately.

Never treat total wallet balance as available trading balance unless
the exchange explicitly defines it that way.

Expose clear account states:

- CONNECTED
- DISCONNECTED
- SYNCING
- READY
- STALE
- INVALID_CREDENTIALS
- INSUFFICIENT_BALANCE
- PERMISSION_REQUIRED
- TRADING_DISABLED
- AUTHORIZATION_REVOKED
- EXCHANGE_UNAVAILABLE

Integrate these states with the existing client dashboard,
risk engine and execution eligibility logic.

## 10. FEATURE 5 — ACTUAL TRADING PERMISSION VERIFICATION

Priority: P0

Review ApexSync's current permission verification implementation.

Replace unsupported assumptions with exchange-provided evidence.

Verify where supported:

- Account identity.
- Read permission.
- Trading permission.
- Spot trading permission.
- Futures trading permission.
- API restrictions.
- Withdrawal permission status.
- Account suspension status.
- Symbol and market eligibility.

Model permission evidence explicitly:

- VERIFIED
- UNVERIFIED
- REJECTED
- EXPIRED
- UNSUPPORTED

Store:

- Verification timestamp.
- Verification source.
- Credential revision.
- Exchange response classification.
- Applicable permissions.

A successful wallet read proves wallet access only.

An operator-entered permission value must remain distinguishable
from exchange-verified permission evidence.

If an exchange does not provide a permission introspection endpoint,
document the limitation and implement an appropriate controlled
verification process.

Do not submit real orders solely to discover trading permissions.

Retain restrictive execution gates whenever required permission
evidence is unavailable.

## 11. FEATURE 6 — REAL EXCHANGE ADAPTER CORRECTNESS

Priority: P0

Audit every existing exchange adapter against current official
exchange documentation.

Start with Shark Exchange.

Official reference:
https://docs.sharkexchange.in/

Verify:

- Production API origin.
- Authentication and documented request signing.
- Required request headers.
- Request and response fields.
- Timestamp format.
- Order placement parameters.
- Margin asset requirements.
- Contract symbol format.
- Quantity precision.
- Tick size.
- Minimum order value.
- Market and limit order behavior.
- Exchange-assigned order identifiers.
- Client-provided identifier support.
- Order status lookup.
- Position lookup.
- Cancellation behavior.
- Partial fills.
- Reduce-only behavior.
- WebSocket or Socket.IO event formats.
- Listen-key creation and renewal.
- Reconnection behavior.
- Rate limits.

Correct existing implementation discrepancies.

Do not assume Shark uses Binance-compatible API contracts.

Investigate existing parsing of fields such as:

- orderId
- clientOrderId
- executedQty
- filledAmount
- filledQty
- avgPrice
- placeType
- marginAsset
- reduceOnly
- positionId

Use exchange-specific normalization through ApexSync's existing
adapter architecture.

Keep Binance, Bybit and OKX compatible with the existing registry.

Clearly identify incomplete adapters and prevent them from being
advertised as production-ready.

## 12. FEATURE 7 — EXECUTION INTEGRITY AND CRASH RECOVERY

Priority: P0

Preserve and strengthen the existing ApexSync execution engine.

Retain:

- Master event listener.
- Incremental fill replication.
- Durable master event ledger.
- Deduplication.
- Execution job persistence.
- Bounded worker pool.
- Exchange concurrency controls.
- Worker leases.
- Execution attempt records.
- Reconciliation workers.
- Cancellation propagation.
- Startup recovery.
- Multi-organization support.

Incorporate Northstar's conservative unknown-submission handling.

Ensure the following scenarios cannot cause duplicate orders:

- Exchange timeout after order acceptance.
- Connection reset during submission.
- Response body read failure.
- Malformed exchange acknowledgement.
- Backend restart after submission.
- Worker crash before acknowledgement persistence.
- Duplicate WebSocket events.
- REST and WebSocket event overlap.
- Replayed master events.
- Expired worker leases.
- Concurrent reconciliation workers.

Persist execution intent before external submission.

Maintain distinct states for:

- QUEUED
- VALIDATING
- SUBMITTING
- ACCEPTED
- PARTIALLY_FILLED
- FILLED
- REJECTED
- CANCELLED
- FAILED
- UNKNOWN
- RECONCILIATION_REQUIRED

Map these into ApexSync's existing state machine.

Unknown submission outcomes must enter reconciliation.

Automatic resubmission requires definitive evidence that the
original order was never accepted or documented exchange-side
idempotency guarantees.

Ambiguous submissions require controlled operator review.

Recheck immediately before submission:

- Active authorization.
- Account enabled status.
- Credential revision.
- Emergency stop.
- Exchange availability.
- Risk limits.
- Permission validity.
- Balance freshness.
- Market constraints.

Ensure individual client failures remain isolated.

## 13. FEATURE 8 — MASTER EXIT AND POSITION SYNCHRONIZATION

Priority: P0

All position reductions and exits originate from the Master's
actual exchange activity.

Preserve the existing exchange-driven event listener.

Implement reliable handling of:

- Full position closure.
- Partial position closure.
- Long position reduction.
- Short position reduction.
- Master order cancellation.
- Master partial fills.
- Master position reversal.
- Client-specific partial fills.
- Client-specific failed entry orders.
- Manual client position changes.
- Exchange-side liquidation events.

Calculate each client exit using its actual corresponding
managed position.

Track:

- Master position identity.
- Client position identity.
- Master strategy or replication group.
- Exchange account identity.
- Position direction.
- Original copied quantity.
- Filled quantity.
- Remaining quantity.
- Closed quantity.

Requirements:

- Never blindly convert every EXIT into SELL.
- Never close unrelated client positions.
- Never exceed the verified remaining managed quantity.
- Use exchange-supported position-specific operations.
- Use reduce-only semantics where supported.
- Respect exchange position modes.
- Reconcile client exposure after execution.

Handle a client having no corresponding open position safely.

## 14. FEATURE 9 — LATENCY ANALYTICS P1–P100

Priority: P1

Integrate Northstar's percentile analytics into ApexSync's
existing latency system.

Capture accurate timestamps for:

T0 — Master exchange event timestamp.
T1 — ApexSync receives the event.
T2 — Event normalization completes.
T3 — Durable event persistence completes.
T4 — Replication instructions are generated.
T5 — Client job enters the queue.
T6 — Worker claims the job.
T7 — Risk validation completes.
T8 — Exchange submission begins.
T9 — Exchange acknowledgement arrives.
T10 — First fill is confirmed.
T11 — Final fill is confirmed.
T12 — Position reconciliation completes.
T13 — Dashboard receives the update.

Calculate:

- Exchange event detection latency.
- Event processing latency.
- Persistence latency.
- Replication generation latency.
- Queue latency.
- Worker latency.
- Risk validation latency.
- API submission latency.
- Exchange acknowledgement latency.
- First-fill latency.
- Final-fill latency.
- Exit latency.
- Notification latency.
- End-to-end replication latency.
- Parallel distribution skew.

Distribution skew must measure the difference between the
earliest and latest client submissions for the same master event.

Support:

- P1 through P100.
- Minimum.
- Maximum.
- Mean.
- Median.
- P90.
- P95.
- P99.
- P99.9 where sample size permits.
- Sample counts.

Provide filters for:

- Individual client.
- Exchange.
- Symbol.
- Master event.
- Order type.
- Entry and exit.
- Time range.
- Successful and failed execution.

Use server-side aggregation across complete selected datasets.

Exclude missing measurements rather than recording fake zeroes.

Separate exchange timestamps, server timestamps and browser
timestamps into their respective clock domains.

Do not claim to measure the Master's physical click timestamp
inside an external exchange application unless the exchange
actually provides that information.

## 15. FEATURE 10 — DIGITAL CLOCK AND EXECUTION MONITORING

Priority: P1

Enhance ApexSync's existing dashboard and Master Copy Monitor.

Add:

- Live UTC clock.
- Local timezone display.
- Millisecond execution timestamps.
- Exchange event timestamp.
- Last successful synchronization.
- Master listener connection status.
- Last received master event.
- Listener reconnection status.
- Account readiness count.
- Eligible client count.
- Submitted client count.
- Filled client count.
- Failed client count.
- Pending reconciliation count.
- Distribution latency.
- Execution skew.

For each master trade, display a synchronized execution table:

Client
Exchange
Symbol
Side
Requested quantity
Submitted quantity
Filled quantity
Average fill price
Order status
Submission timestamp
Acknowledgement timestamp
Fill timestamp
Latency
Slippage
Fees
Failure reason
Reconciliation status

Use ApexSync's existing WebSocket infrastructure for real-time
updates and REST snapshots for recovery.

Preserve the current dashboard design system and navigation.

## 16. FEATURE 11 — ADVANCED P&L AND FINANCIAL REPORTING

Priority: P1

Integrate Northstar's time-range reporting and immutable
fill-accounting capabilities into ApexSync.

Calculate using actual confirmed fill evidence:

- Realized profit and loss.
- Unrealized profit and loss.
- Gross profit.
- Gross loss.
- Net profit and loss.
- Trading fees.
- Funding payments.
- Applicable exchange charges.
- Slippage.
- Average entry price.
- Average exit price.
- Open exposure.
- Closed trade performance.
- Return percentages where the denominator is defined.

Support reporting by:

- Individual client.
- All clients consolidated.
- Master trade.
- Exchange.
- Coin or contract.
- Strategy group.
- Hour.
- Day.
- Week.
- Month.
- Custom start and end timestamps.

Support reports answering:

- How much profit was generated today?
- How much loss occurred today?
- Which client performed best or worst?
- Which coin generated the highest profit?
- What happened between two specific timestamps?
- How much was spent on fees?
- How much performance was lost through replication latency?
- How accurately did clients replicate the master?

Track partial fills accurately.

Use exact decimal arithmetic throughout financial calculations.

Preserve original currency denominations and document conversion
rates before combining different settlement currencies.

Ensure historical P&L survives application restarts.

Add:

- CSV export.
- PDF or print-ready reports.
- Daily snapshots.
- Historical trade ledger.
- Consolidated client summaries.

## 17. FEATURE 12 — RISK MANAGEMENT ENHANCEMENTS

Priority: P1

Extend the existing ApexSync risk engine with relevant
Northstar risk controls.

Support configurable:

- Maximum quantity per order.
- Maximum notional value.
- Maximum account exposure.
- Maximum daily loss.
- Maximum daily trades.
- Maximum simultaneous positions.
- Maximum leverage.
- Per-symbol restrictions.
- Per-exchange restrictions.
- Minimum available balance.
- Maximum acceptable slippage.
- Maximum account synchronization age.
- Client-specific allocation.
- Client-specific multiplication factor.
- BUY, SELL and EXIT permissions.

Support:

- Global emergency stop.
- Organization emergency stop.
- Exchange-level pause.
- Individual client pause.
- Automatic risk-triggered suspension.
- Risk violation notifications.
- Risk decision audit history.

Ensure exposure-increasing risk restrictions do not unnecessarily
prevent authorized risk-reducing operations.

Persist risk configuration and enforce it inside the existing
execution workflow.

## 18. FEATURE 13 — NOTIFICATIONS AND DAILY REPORTS

Priority: P2

Integrate Northstar's notification provider implementation
into ApexSync's existing notification service.

Support:

- In-app notifications.
- Email notifications.
- WhatsApp notifications.
- Daily scheduled reports.
- Client-specific reports.
- Consolidated master reports.

Notify on:

- Master connection failure.
- Client disconnection.
- Credential expiration.
- Permission failure.
- Insufficient balance.
- Order rejection.
- Partial execution.
- Execution timeout.
- Reconciliation required.
- Excessive latency.
- Risk limit violation.
- Emergency stop.
- Completed master trade replication.
- Daily profit and loss summary.

Implement persistent delivery tracking and provider acknowledgements.

Distinguish:

- QUEUED
- PROVIDER_ACCEPTED
- DELIVERED
- FAILED
- RETRY_PENDING
- DELIVERY_UNKNOWN

Prevent duplicate notification delivery.

Use opt-in recipient configuration.

Notification failures must never block execution workers.

## 19. FEATURE 14 — PERFORMANCE AND LOAD TESTING

Priority: P1

Benchmark the existing architecture before introducing
additional infrastructure.

Run controlled tests using isolated exchange fixtures for:

- 1 client.
- 5 clients.
- 10 clients.
- 25 clients.
- 50 clients.
- 100 clients.
- 250 clients.
- 500 clients, where resources permit.

Measure:

- Master event detection time.
- Parallel distribution skew.
- Throughput.
- Queue depth.
- Execution latency percentiles.
- Database utilization.
- CPU consumption.
- Memory consumption.
- Goroutine count.
- Exchange rate-limit behavior.
- WebSocket delivery latency.
- Recovery time after worker interruption.
- Duplicate order count.
- Lost event count.

Test failure scenarios:

- Exchange API timeout.
- WebSocket disconnection.
- Exchange rate limiting.
- Database interruption.
- Worker crash.
- Backend restart.
- Invalid credentials.
- Simultaneous master events.
- Duplicate events.
- Out-of-order events.
- Partial fills.
- Account authorization revocation during execution.

Document measured performance honestly.

The goal is minimum achievable distribution skew with reliable
and independent parallel execution.

Do not promise mathematically simultaneous fills across external
exchange accounts.

## 20. DATABASE REQUIREMENTS

Use ApexSync's existing Supabase PostgreSQL architecture.

Inspect all existing migrations, including migrations 001–009.

Add incremental migrations starting after the latest existing
migration at implementation time.

Extend existing entities wherever possible.

Support:

- Client authorization records.
- Credential revisions.
- Versioned encryption metadata.
- Account synchronization records.
- Permission verification evidence.
- Execution timestamps.
- Position attribution.
- Immutable fill evidence.
- Financial report snapshots.
- Notification delivery records.
- Risk decision history.

Requirements:

- Backward-compatible migrations.
- Composite tenant and account constraints.
- Appropriate indexes.
- Row-level security.
- Least-privilege database access.
- UTC timestamps.
- Exact numeric financial fields.
- Transactional consistency.
- Idempotent event processing.
- Safe concurrent worker claims.

Do not import Northstar's entire database schema.

## 21. TESTING AND VERIFICATION

Implement and execute:

Backend:

- Go unit tests.
- Go integration tests.
- Go race detection.
- Go vet.
- Exchange adapter contract tests.
- PostgreSQL integration tests.
- Execution state-machine tests.
- Authorization isolation tests.
- Credential encryption lifecycle tests.
- Crash recovery tests.
- Idempotency tests.
- Reconciliation tests.

Frontend:

- TypeScript validation.
- ESLint.
- Unit tests.
- Production build.
- Playwright browser tests.
- Login and MFA tests.
- Client authorization tests.
- Account synchronization tests.
- Master copy monitoring tests.
- Latency analytics tests.
- Financial report tests.
- Responsive dashboard tests.

End-to-end:

Simulate a master exchange event through the existing listener
and verify the complete workflow:

Master exchange event
→ Event persistence
→ Deduplication
→ Client eligibility
→ Risk assessment
→ Parallel client dispatch
→ Exchange acknowledgement
→ Partial or complete fills
→ Position updates
→ P&L calculation
→ Notifications
→ Dashboard updates
→ Master exit detection
→ Client position closure
→ Final report generation

Verify database persistence after restarting the services.

Use isolated local infrastructure, contract fixtures and approved
exchange test environments for automated testing.

Do not submit real-money orders without explicit authorization
for the specific live verification activity.

Never claim live exchange verification based solely on mock tests.

## 22. IMPLEMENTATION SEQUENCE

Execute the work in this order:

Phase 0 — Architecture audit and baseline verification.
Phase 1 — Authentication, MFA and client ownership.
Phase 2 — Credential security and lifecycle management.
Phase 3 — Account synchronization and permission verification.
Phase 4 — Exchange adapter correctness.
Phase 5 — Execution integrity and recovery.
Phase 6 — Position reconciliation and automatic EXIT.
Phase 7 — Latency analytics and monitoring.
Phase 8 — Risk enhancements.
Phase 9 — Financial accounting and reporting.
Phase 10 — Notifications and scheduled reports.
Phase 11 — Load testing and performance optimization.
Phase 12 — Full regression and deployment readiness verification.

Complete each phase with relevant tests before moving forward.

Use small, logically scoped commits.

## 23. REQUIRED DELIVERABLES

Deliver:

1. Enhanced ApexSync source code.
2. Backward-compatible database migrations.
3. Updated API documentation.
4. Updated environment variable examples without secrets.
5. Updated architecture documentation.
6. Updated exchange integration documentation.
7. Security and authorization documentation.
8. Complete test results.
9. Performance benchmark report.
10. Production readiness assessment.
11. Outstanding real-exchange verification requirements.
12. Deployment and rollback instructions.
13. Feature comparison matrix showing incorporated Northstar capabilities.

Create or update the following documentation:

docs/IMPLEMENTATION_PLAN.md
docs/IMPLEMENTATION_STATUS.md
docs/WORKFLOW_ALIGNMENT.md
docs/SECURITY.md
docs/EXCHANGE_INTEGRATION.md
docs/PERFORMANCE_BENCHMARKS.md
docs/PRODUCTION_READINESS.md

## 24. DEFINITION OF DONE

The implementation is complete when:

- ApexSync remains the primary architecture.
- Existing exchange-driven trade origination is preserved.
- No manual master trading terminal has been introduced.
- Master Traders can authenticate securely with MFA.
- Clients can independently authorize and revoke participation.
- Exchange account readiness is synchronized automatically.
- Trade permissions are represented honestly.
- Exchange events are processed idempotently.
- Eligible clients receive independent parallel execution jobs.
- Duplicate master events cannot create duplicate client submissions.
- Ambiguous submissions enter reconciliation.
- Client positions are accurately attributed.
- Automatic EXIT respects actual managed positions.
- Latency analytics support P1 through P100.
- Financial reporting uses confirmed fill evidence.
- Notifications have accurate provider-delivery states.
- Existing functionality passes regression tests.
- Verified capabilities and remaining external dependencies are documented.

## 25. FINAL ENGINEERING DIRECTIVE

Preserve ApexSync's architectural identity throughout this work.

Use Northstar as a source of proven implementation patterns,
security controls, analytics and operational improvements.

Do not blindly copy files, duplicate services or combine two
independent applications.

Every feature must fit naturally into ApexSync's original
architecture and exchange-driven workflow.

The final product should allow a Master Trader to trade normally
on their exchange while ApexSync automatically manages authorized
client replication, execution integrity, risk, monitoring,
reconciliation and reporting.

Inspect the codebase, prepare the implementation plan, and then
implement the required enhancements end to end.

Do not stop after producing a plan or architecture proposal.
