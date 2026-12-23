# ApexSync engineering handbook

The master trades in the exchange app. ApexSync observes those trades and distributes eligible copies. Its dashboard manages accounts, risk, reports and monitoring. The supported master listener is Shark. Local demonstrations and PAPER fills do not establish live exchange readiness.

## Context and trust boundaries

The level 0 diagram shows where control originates. The master configures the connection. Only clients can supply their own exchange credentials in the authenticated workflow.

```mermaid
flowchart LR
  M([Master trader]) -->|Places orders| EX[Shark exchange]
  M -->|Policy and pause| SYS[[ApexSync]]
  C([Client]) -->|Consent and credentials| SYS
  EX -->|Stream and REST| SYS
  SYS -->|Eligible copies| AD[Client adapter]
  SYS <-->|AAL2 session| SA[Supabase Auth]
  SYS -->|Scoped monitoring| C
  SYS -->|Operations| M
```

The Go API verifies Supabase sessions against the Auth user endpoint and resolves active organization membership. WebSockets authenticate in the first frame. The separate daily report worker uses opt-in preferences. Its external delivery flag defaults to off.

## Subsystems and data stores

The level 1 diagram separates account maintenance from order dispatch. Manual and scheduled checks share eight refresh slots and reject stale credential revisions. The order path uses the existing worker pool and exchange concurrency limits.

```mermaid
flowchart TB
  A[Owner controls] --> K[(Credentials and consent)]
  K --> R[Account readiness]
  L[Shark listener] --> D[(Event deltas)]
  D --> T[Replication and risk checks]
  R --> T
  T --> Q[(Client jobs)]
  Q --> W[Leased workers]
  W --> S[(Attempts)]
  W --> X[Client adapter]
  X --> F[(Execution confirmations)]
  F --> B[Managed positions and reports]
  W --> U[Session timing and monitoring]
```

## Order lifecycle

The default ON_FILL policy copies incremental filled quantity. ON_ACCEPT can also propagate cancellation. The listener processes external orders without a dashboard order ticket.

```mermaid
sequenceDiagram
    participant L as Listener
    participant T as Trading service
    participant DB as PostgreSQL
    participant W as Worker
    participant X as Client adapter
    L->>DB: Persist event and deduplicate
    L->>T: Normalized delta
    T->>DB: Save command and eligible jobs
    T-->>W: Wake after commit
    W->>DB: Claim with lease
    W->>DB: Recheck eligibility and record intent
    W->>X: Submit once
    alt Confirmed response
        X-->>W: Order and fill evidence
        W->>DB: Apply cumulative changes
    else Unknown outcome
        W->>DB: Preserve pending attempt
        W->>X: Look up known identity
    end
```

A local commit or worker completion wakes the queue. A one-second poll covers missed signals. Independent workers can start at different times. Measure dispatch spread separately from exchange round-trip time.

## Recovery decisions

The diagram highlights decisions that matter after interruption. A lease fences stale completions. Unresolved submissions need order evidence before any further action.

```mermaid
stateDiagram-v2
    [*] --> QUEUED
    QUEUED --> CLAIMED
    CLAIMED --> SUBMITTING: Intent recorded
    SUBMITTING --> REJECTED: Explicit rejection
    SUBMITTING --> ACCEPTED
    ACCEPTED --> PARTIALLY_FILLED
    PARTIALLY_FILLED --> FILLED
    SUBMITTING --> FILLED
    SUBMITTING --> RECONCILIATION_REQUIRED: Uncertain outcome
    RECONCILIATION_REQUIRED --> FILLED: Confirmed lookup
    RECONCILIATION_REQUIRED --> CANCELLED: Confirmed cancellation
```

Shark status lookup accepts single orders, lists and data wrappers. A missing, duplicated or symbol-mismatched identity stays unresolved. The adapter still lacks verified caller-selected retry identity. Keep live execution disabled.

## Credentials and authorization

Owners can replace a connected key. Validation precedes replacement. The storage transaction checks ownership and locks the account before committing a new revision. Rotation replaces local credentials. Retire the previous key separately on the exchange.

```mermaid
flowchart LR
    P[Client credentials] --> D[Seal with random data key]
    K[Server master key] --> W[Wrap the data key]
    B[Owner and revision context] --> D
    B --> W
    D --> S[(Encrypted credential record)]
    W --> S
```

The format 2 envelope binds purpose, organization, account, owner, exchange and revision. Legacy format 1 is still readable. Back up keys separately from data. Operators can pause copying and tighten limits. A successful refresh does not grant consent or establish missing permissions.

## Repository map and verification

- **backend/internal/api** holds account connection and latency handlers. **middleware** resolves sessions. **trading** owns orchestration, sync state and scoped timing calculations.
- **listener**, **execution**, **risk** and **exchanges** handle native events, bounded dispatch, client checks and adapter contracts. **repository** owns the confirmation report and transaction boundaries.
- **frontend/src/pages** separates clients, latency, risk and profit and loss. Both reports and profit and loss reuse **components/reports/ConfirmationReport.tsx**.
- **supabase** keeps the local migration line through 015. Follow the compatibility step before 009 in DEPLOYMENT.md for new databases.

### Reading the numbers

The timing screen uses session data. P99.9 selects the nearest rank. Small samples can return the maximum. Reports use UTC observation time, inclusive start and exclusive end. Group by client, pair or master trade and interval. Gross realized amounts precede fees. Keep markets and fee currencies separate.

### Verification boundaries

The 20-account local fixture covers healthy streaming and dropped-stream recovery. The separate PostgreSQL workflow covers consent, rotation, duplicate events, lost acknowledgement and restored exits. Staging still needs hosted MFA, role grants, real wallet and permission evidence, exchange status identity and recovery drills. See PRODUCTION_READINESS.md before any pilot.
